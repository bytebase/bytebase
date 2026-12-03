package drivers

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"strings"

	odriver "github.com/bytebase/omni/driver"
	elasticsearchdriver "github.com/bytebase/omni/elasticsearch/driver"
	"github.com/pkg/errors"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/plugin/db"
	"github.com/bytebase/bytebase/backend/plugin/db/util"
)

// elasticsearchSpec opens without reaching the endpoint, though an SSH data
// source dials its jump host and an AWS IAM login resolves its credentials.
var elasticsearchSpec = spec{
	explainFormats: elasticsearchdriver.ExplainFormats(),
	config:         elasticsearchConfig,
	open: func(ctx context.Context, cfg odriver.Config, config db.ConnectionConfig) (odriver.Driver, error) {
		if !isOpenSearchIAM(config.DataSource) {
			return elasticsearchdriver.Open(ctx, cfg)
		}
		sigV4, err := openSearchSigV4(ctx, config)
		if err != nil {
			return nil, err
		}
		return elasticsearchdriver.Open(ctx, cfg, elasticsearchdriver.Options{OpenSearch: true, SigV4: sigV4})
	},
	query: elasticsearchQuery,
	ping: func(ctx context.Context, d *Driver) error {
		if err := d.Driver.Ping(ctx); err != nil {
			return openSearchConnectionError(d.config.DataSource, err)
		}
		return nil
	},
}

func elasticsearchConfig(_ context.Context, d *Driver, config db.ConnectionConfig) (odriver.Config, error) {
	ds := config.DataSource
	cfg := baseConfig(config)
	if elasticsearchSecure(ds) {
		cfg.TLS = func(host string) (*tls.Config, error) {
			return elasticsearchTLSConfig(ds, host)
		}
	}
	if isOpenSearchIAM(ds) {
		cfg.User, cfg.Password = "", ""
		return cfg, nil
	}
	err := d.tunnel(ds, &cfg, true)
	return cfg, err
}

// isOpenSearchIAM reports whether the endpoint is a managed OpenSearch domain
// reached with SigV4.
func isOpenSearchIAM(dataSource *storepb.DataSource) bool {
	return dataSource.GetAuthenticationType() == storepb.DataSource_AWS_RDS_IAM
}

// elasticsearchSecure reports whether the endpoint is reached over https:
// use_ssl asks for it, a managed OpenSearch domain requires it, and so does a
// host that names https in its own scheme.
func elasticsearchSecure(dataSource *storepb.DataSource) bool {
	return dataSource.GetUseSsl() ||
		isOpenSearchIAM(dataSource) ||
		strings.HasPrefix(strings.ToLower(strings.TrimSpace(dataSource.GetHost())), "https://")
}

// elasticsearchTLSConfig returns the TLS settings host is verified with. A data
// source with no TLS settings encrypts without verifying, and a CA certificate
// joins the endpoint's roots whether or not verification is on.
func elasticsearchTLSConfig(ds *storepb.DataSource, host string) (*tls.Config, error) {
	tlsConfig, err := util.GetTLSConfigForHost(ds, host)
	if err != nil {
		return nil, err
	}
	if tlsConfig == nil {
		tlsConfig = &tls.Config{InsecureSkipVerify: true}
	}
	if ca := ds.GetSslCa(); ca != "" {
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
func openSearchSigV4(ctx context.Context, config db.ConnectionConfig) (*elasticsearchdriver.SigV4, error) {
	if config.DataSource.GetRegion() == "" {
		return nil, errors.New("region is required for AWS IAM authentication")
	}
	awsCfg, err := util.LoadAWSConfig(ctx, config)
	if err != nil {
		return nil, err
	}
	if _, err := awsCfg.Credentials.Retrieve(ctx); err != nil {
		return nil, errors.Wrap(err, "failed to retrieve AWS credentials")
	}
	return &elasticsearchdriver.SigV4{Region: awsCfg.Region, Credentials: awsCfg.Credentials}, nil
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
	results, err := d.querySession(ctx, statement, queryOptions(queryContext))
	if err == nil {
		err = firstError(results)
	}
	if err != nil {
		return nil, err
	}
	return d.spec.queryResults(results, queryContext.MaximumSQLResultSize), nil
}
