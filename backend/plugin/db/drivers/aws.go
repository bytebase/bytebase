package drivers

import (
	"context"
	"crypto/tls"
	"fmt"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/credentials/stscreds"
	"github.com/aws/aws-sdk-go-v2/feature/rds/auth"
	"github.com/aws/aws-sdk-go-v2/service/sts"
	odriver "github.com/bytebase/omni/driver"
	dynamodbdriver "github.com/bytebase/omni/dynamodb/driver"
	elasticsearchdriver "github.com/bytebase/omni/elasticsearch/driver"
	"github.com/pkg/errors"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/db"
)

// loadAWSConfig loads the AWS SDK configuration for the data source, assuming
// its role when it names one. Without an access key the default credential
// chain (EC2 instance role, env vars, etc.) signs, also as the base of a
// cross-account role.
func loadAWSConfig(ctx context.Context, connCfg db.ConnectionConfig) (aws.Config, error) {
	opts := []func(*config.LoadOptions) error{config.WithRegion(connCfg.DataSource.GetRegion())}
	awsCredential := connCfg.DataSource.GetAwsCredential()
	if awsCredential.GetAccessKeyId() != "" {
		opts = append(opts, config.WithCredentialsProvider(credentials.NewStaticCredentialsProvider(
			awsCredential.AccessKeyId,
			awsCredential.SecretAccessKey,
			awsCredential.SessionToken,
		)))
	}
	awsConfig, err := config.LoadDefaultConfig(ctx, opts...)
	if err != nil {
		return aws.Config{}, errors.Wrap(err, "failed to load AWS config")
	}
	if err := assumeRoleIfNeeded(ctx, &awsConfig, connCfg.ConnectionContext, awsCredential); err != nil {
		return aws.Config{}, err
	}
	return awsConfig, nil
}

// assumeRoleIfNeeded checks if role assumption is configured and updates the AWS config with assumed role credentials.
// Returns an error if role assumption fails.
func assumeRoleIfNeeded(ctx context.Context, awsCfg *aws.Config, connectionCtx db.ConnectionContext, awsCredential *storepb.DataSource_AWSCredential) error {
	// If no role ARN is provided, no assumption needed
	if awsCredential == nil || awsCredential.RoleArn == "" {
		return nil
	}

	roleArn := awsCredential.RoleArn

	// Create STS client with base credentials
	stsClient := sts.NewFromConfig(*awsCfg)

	// Generate descriptive session name for CloudTrail auditing
	sessionName := generateSessionName(connectionCtx.InstanceID)

	// Configure assume role provider
	assumeRoleProvider := stscreds.NewAssumeRoleProvider(stsClient, roleArn,
		func(o *stscreds.AssumeRoleOptions) {
			o.RoleSessionName = sessionName
			o.Duration = 1 * time.Hour // Temporary credentials valid for 1 hour

			// Add external ID if provided for additional security
			if externalID := awsCredential.ExternalId; externalID != "" {
				o.ExternalID = &externalID
			}
		})

	// Update config with assumed role credentials. The cache refreshes the
	// temporary credentials before expiry instead of calling STS AssumeRole on
	// every AWS API request.
	awsCfg.Credentials = aws.NewCredentialsCache(assumeRoleProvider)

	// Test credentials retrieval and provide context-specific error messages
	_, err := awsCfg.Credentials.Retrieve(ctx)
	if err != nil {
		return handleAssumeRoleError(err, roleArn, awsCredential.ExternalId)
	}

	return nil
}

// generateSessionName creates a descriptive session name for AWS CloudTrail auditing.
// Format: bytebase-{instance-id}-{timestamp}
// AWS constraints: 2-64 characters, matching pattern [\w+=,.@-]*
func generateSessionName(instanceID string) string {
	// Sanitize instance ID to ensure valid session name (alphanumeric, =,.@-)
	sanitizedID := "unknown"
	if instanceID != "" {
		sanitizedID = strings.Map(func(r rune) rune {
			if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' {
				return r
			}
			return '-'
		}, instanceID)
	}

	// Generate timestamp
	timestamp := fmt.Sprintf("%d", time.Now().Unix())

	// Calculate max length for instance ID to stay within 64 char limit
	// Format: "bytebase-" (9) + instanceID + "-" (1) + timestamp (10) = 20 overhead
	// So instanceID can be at most 44 characters (64 - 20)
	maxInstanceIDLength := 44
	if len(sanitizedID) > maxInstanceIDLength {
		// Truncate but keep the end part which is usually more unique
		sanitizedID = sanitizedID[len(sanitizedID)-maxInstanceIDLength:]
	}

	return fmt.Sprintf("bytebase-%s-%s", sanitizedID, timestamp)
}

// handleAssumeRoleError provides context-specific error messages for role assumption failures.
func handleAssumeRoleError(err error, roleArn string, externalID string) error {
	errStr := err.Error()

	switch {
	case strings.Contains(errStr, "AccessDenied"):
		if externalID != "" {
			return errors.Errorf("failed to assume role %s: access denied (external ID configured: %s)", roleArn, externalID)
		}
		return errors.Errorf("failed to assume role %s: access denied", roleArn)

	case strings.Contains(errStr, "InvalidParameterValue") && strings.Contains(errStr, "ExternalId"):
		return errors.Errorf("failed to assume role %s: external ID mismatch", roleArn)

	case strings.Contains(errStr, "NoSuchEntity") || strings.Contains(errStr, "not found"):
		return errors.Errorf("failed to assume role %s: role not found", roleArn)

	case strings.Contains(errStr, "ExpiredToken") || strings.Contains(errStr, "TokenRefreshRequired"):
		return errors.Errorf("failed to assume role %s: base AWS credentials expired", roleArn)

	case strings.Contains(errStr, "throttling") || strings.Contains(errStr, "TooManyRequests"):
		return errors.Errorf("failed to assume role %s: AWS API rate limit exceeded", roleArn)

	default:
		return errors.Wrapf(err, "failed to assume role %s", roleArn)
	}
}

// rdsAuthToken builds an AWS RDS IAM authentication token for the connection.
func rdsAuthToken(o *opening) (string, error) {
	ds := o.ds
	awsConfig, err := loadAWSConfig(o.ctx, o.config)
	if err != nil {
		return "", err
	}
	dbEndpoint := fmt.Sprintf("%s:%s", ds.GetHost(), ds.GetPort())
	token, err := auth.BuildAuthToken(o.ctx, dbEndpoint, ds.GetRegion(), ds.GetUsername(), awsConfig.Credentials)
	if err != nil {
		return "", errors.Wrap(err, "failed to create authentication token")
	}
	return token, nil
}

// dynamodbLogin reaches the endpoint without a round trip, though it reaches
// STS when the data source assumes a role, to resolve the role's keys.
func dynamodbLogin(o *opening) error {
	ds := o.ds
	awsConfig, err := loadAWSConfig(o.ctx, o.config)
	if err != nil {
		return err
	}
	o.setParam(dynamodbdriver.ParamRegion, awsConfig.Region)
	if accountID := ds.GetExtraConnectionParameters()["accountId"]; accountID != "" {
		o.setParam(dynamodbdriver.ParamAccountID, accountID)
	}
	o.cfg.TLS = dynamodbEndpointTLS(ds)
	// Both stay empty without a credential, so the omni driver reads the default
	// chain.
	o.cfg.User, o.cfg.Password = "", ""
	switch awsCredential := ds.GetAwsCredential(); {
	case awsCredential.GetRoleArn() != "":
		// The contract takes a key pair, so the assumed role's cached keys are
		// read once.
		value, err := awsConfig.Credentials.Retrieve(o.ctx)
		if err != nil {
			return errors.Wrap(err, "failed to retrieve AWS credentials")
		}
		o.cfg.User, o.cfg.Password = value.AccessKeyID, value.SecretAccessKey
		o.setParam(dynamodbdriver.ParamSessionToken, value.SessionToken)
	case awsCredential.GetAccessKeyId() != "":
		o.cfg.User, o.cfg.Password = awsCredential.GetAccessKeyId(), awsCredential.GetSecretAccessKey()
		o.setParam(dynamodbdriver.ParamSessionToken, awsCredential.GetSessionToken())
	default:
	}
	return nil
}

// dynamodbEndpointTLS makes the driver reach a bare host over https, or is nil
// to leave the endpoint's scheme and transport alone. The empty config verifies
// against the system roots and the host name, as the AWS SDK's transport does.
func dynamodbEndpointTLS(ds *storepb.DataSource) func(string) (*tls.Config, error) {
	host := ds.GetHost()
	if !ds.GetUseSsl() || host == "" || strings.Contains(host, "://") {
		return nil
	}
	return func(string) (*tls.Config, error) {
		return &tls.Config{}, nil
	}
}

// isOpenSearchIAM reports whether the endpoint is a managed OpenSearch domain
// reached with SigV4.
func isOpenSearchIAM(dataSource *storepb.DataSource) bool {
	return dataSource.GetAuthenticationType() == storepb.DataSource_AWS_RDS_IAM
}

// openSearchIAMOrTunnel signs a managed OpenSearch domain's requests with the
// data source's AWS credentials, which fail here rather than on the first
// request, and tunnels to any other endpoint.
func openSearchIAMOrTunnel(o *opening) error {
	if !isOpenSearchIAM(o.ds) {
		return tunnel(o)
	}
	o.cfg.User, o.cfg.Password = "", ""
	if o.ds.GetRegion() == "" {
		return errors.New("region is required for AWS IAM authentication")
	}
	awsConfig, err := loadAWSConfig(o.ctx, o.config)
	if err != nil {
		return err
	}
	if _, err := awsConfig.Credentials.Retrieve(o.ctx); err != nil {
		return errors.Wrap(err, "failed to retrieve AWS credentials")
	}
	o.setParam(elasticsearchdriver.ParamOpenSearch, "true")
	o.setParam(elasticsearchdriver.ParamRegion, awsConfig.Region)
	o.cfg.AccessKeyProvider = func(ctx context.Context) (odriver.AccessKey, error) {
		value, err := awsConfig.Credentials.Retrieve(ctx)
		return odriver.AccessKey{ID: value.AccessKeyID, Secret: value.SecretAccessKey, SessionToken: value.SessionToken}, err
	}
	return nil
}

// openSearchConnectionError names what a managed OpenSearch domain's refusal
// means, for a support case to read. The status is in the driver's error text.
func openSearchConnectionError(dataSource *storepb.DataSource, err error) error {
	if !isOpenSearchIAM(dataSource) {
		return err
	}
	text := err.Error()
	switch {
	case strings.Contains(text, "401") || strings.Contains(text, "403"):
		if roleARN := dataSource.GetAwsCredential().GetRoleArn(); roleARN != "" {
			return errors.Errorf("authentication failed: unable to assume role %s: %v", roleARN, err)
		}
		return errors.Errorf("authentication failed (consider using cross-account role if accessing different AWS account): %v", err)
	case strings.Contains(text, "404"):
		return errors.Errorf("endpoint not found (check if path is correct): %v", err)
	default:
		return errors.Wrapf(err, "failed to connect to OpenSearch")
	}
}
