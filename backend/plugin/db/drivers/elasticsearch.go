package drivers

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"net/url"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	odriver "github.com/bytebase/omni/driver"
	esdriver "github.com/bytebase/omni/elasticsearch/driver"
	"github.com/pkg/errors"
	"google.golang.org/protobuf/proto"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/plugin/db"
	"github.com/bytebase/bytebase/backend/plugin/db/util"
)

// elasticsearchSpec opens without reaching the endpoint, though an SSH data
// source dials its jump host and an AWS IAM login resolves its credentials.
var elasticsearchSpec = spec{
	explainFormats: esdriver.ExplainFormats(),
	open:           elasticsearchOpen,
	adapter:        util.AdapterOptions{WithInstanceMetadata: true},
	query:          elasticsearchQuery,
	ping: func(ctx context.Context, d *Driver) error {
		if err := d.OmniAdapter.Ping(ctx); err != nil {
			return openSearchConnectionError(d.config.DataSource, err)
		}
		return nil
	},
}

func elasticsearchOpen(ctx context.Context, d *Driver, config db.ConnectionConfig) (odriver.Driver, error) {
	dataSource := config.DataSource
	cfg := odriver.Config{
		Host: elasticsearchHost(dataSource),
		Port: dataSource.GetPort(),
	}
	if elasticsearchSecure(dataSource) {
		tlsConfig, err := elasticsearchTLSConfig(dataSource)
		if err != nil {
			return nil, err
		}
		cfg.TLS = func(string) (*tls.Config, error) { return tlsConfig, nil }
	}
	if !isOpenSearchIAM(dataSource) {
		cfg.User = dataSource.GetUsername()
		cfg.Password = config.Password
		if err := util.SetupSSHDial(dataSource, &cfg, &d.OmniAdapter, true); err != nil {
			return nil, err
		}
		return esdriver.Open(ctx, cfg, esdriver.Options{})
	}
	sigV4, err := openSearchSigV4(ctx, config)
	if err != nil {
		return nil, err
	}
	return esdriver.Open(ctx, cfg, esdriver.Options{OpenSearch: true, SigV4: sigV4})
}

// isOpenSearchIAM reports whether the endpoint is a managed OpenSearch domain
// reached with SigV4.
func isOpenSearchIAM(dataSource *storepb.DataSource) bool {
	return dataSource.GetAuthenticationType() == storepb.DataSource_AWS_RDS_IAM
}

// elasticsearchHost is the host with its port glued on when the host carries
// its own scheme: the contract then ignores Config.Port.
func elasticsearchHost(dataSource *storepb.DataSource) string {
	host := dataSource.GetHost()
	if port := dataSource.GetPort(); port != "" && strings.Contains(host, "://") {
		return host + ":" + port
	}
	return host
}

// elasticsearchSecure reports whether the endpoint is reached over https:
// use_ssl asks for it, a managed OpenSearch domain requires it, and so does a
// host that names https in its own scheme.
func elasticsearchSecure(dataSource *storepb.DataSource) bool {
	return dataSource.GetUseSsl() ||
		isOpenSearchIAM(dataSource) ||
		strings.HasPrefix(strings.ToLower(strings.TrimSpace(dataSource.GetHost())), "https://")
}

// elasticsearchTLSConfig returns the TLS settings the endpoint is verified
// with. A data source with no TLS settings encrypts without verifying, and a CA
// certificate joins the endpoint's roots whether or not verification is on.
func elasticsearchTLSConfig(dataSource *storepb.DataSource) (*tls.Config, error) {
	// The certificate is checked against the host's name, so a host that
	// carries its own scheme and port is checked by the name inside it.
	if host := dataSource.GetHost(); strings.Contains(host, "://") {
		u, err := url.Parse(strings.TrimSpace(host))
		if err != nil {
			return nil, errors.Wrapf(err, "failed to parse address %q", host)
		}
		dataSource = proto.CloneOf(dataSource)
		dataSource.Host = u.Hostname()
	}
	tlsConfig, err := util.GetTLSConfig(dataSource)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get TLS config")
	}
	if tlsConfig == nil {
		tlsConfig = &tls.Config{InsecureSkipVerify: true}
	}
	tlsConfig.MinVersion = tls.VersionTLS12
	if ca := dataSource.GetSslCa(); ca != "" {
		if tlsConfig.RootCAs == nil {
			tlsConfig.RootCAs = x509.NewCertPool()
		}
		if ok := tlsConfig.RootCAs.AppendCertsFromPEM([]byte(ca)); !ok {
			return nil, errors.New("failed to add CA certificate from PEM-encoded certificate")
		}
	}
	return tlsConfig, nil
}

// openSearchSigV4 resolves the AWS credentials a managed OpenSearch domain's
// requests are signed with, failing here rather than on the first request.
func openSearchSigV4(ctx context.Context, config db.ConnectionConfig) (*esdriver.SigV4, error) {
	if config.DataSource.GetRegion() == "" {
		return nil, errors.New("region is required for AWS IAM authentication")
	}
	awsCfg, err := util.LoadAWSConfig(ctx, config)
	if err != nil {
		return nil, err
	}
	if _, ok := awsCfg.Credentials.(*aws.CredentialsCache); !ok {
		awsCfg.Credentials = aws.NewCredentialsCache(awsCfg.Credentials)
	}
	if _, err := awsCfg.Credentials.Retrieve(ctx); err != nil {
		return nil, errors.Wrap(err, "failed to retrieve AWS credentials")
	}
	return &esdriver.SigV4{Region: awsCfg.Region, Credentials: awsCfg.Credentials}, nil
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

// elasticsearchQuery runs each request of a read-only script. A request that
// fails fails the call, so the results before it are not answered either.
func elasticsearchQuery(ctx context.Context, d *Driver, statement string, queryContext db.QueryContext) ([]*v1pb.QueryResult, error) {
	stmtResults, err := d.QueryEphemeralSession(ctx, statement, odriver.QueryOptions{
		Explain:        queryContext.Explain,
		MaxResultBytes: queryContext.MaximumSQLResultSize,
	})
	if err != nil {
		return nil, err
	}
	var results []*v1pb.QueryResult
	for _, stmtResult := range stmtResults {
		if stmtResult.Err != nil {
			return nil, stmtResult.Err
		}
		results = append(results, util.OmniResultToQueryResultWith(stmtResult, queryContext.MaximumSQLResultSize, util.QueryResultOptions{
			SkipColumnTypes:    true,
			SkipMessages:       true,
			TypedExplainPlan:   true,
			IncludePlanContent: true,
			TruncatedWins:      true,
			// Every answer is text: a JSON value re-encoded, or the body as the
			// endpoint wrote it.
			ConvertValue: func(value odriver.Value) *v1pb.RowValue {
				switch value.Kind {
				case odriver.Null:
					return util.NullRowValue
				case odriver.String:
					return stringValue(value.String)
				default:
					return printedValue(value)
				}
			},
		}))
	}
	return results, nil
}
