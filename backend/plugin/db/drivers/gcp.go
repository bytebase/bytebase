package drivers

import (
	"cmp"
	"context"
	"net"

	"cloud.google.com/go/cloudsqlconn"
	"github.com/pkg/errors"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
)

// gcpCredential falls back to the data source's service account JSON when the
// caller resolved no credential.
func gcpCredential(o *opening) error {
	o.cfg.Password = cmp.Or(o.config.Password, o.ds.GetGcpCredential().GetContent())
	return nil
}

// cloudSQLDial dials the data source's Cloud SQL instance with IAM
// authentication, using the data source's service account key for the Cloud
// SQL Admin API when it has one.
func cloudSQLDial(o *opening) error {
	opts := []cloudsqlconn.Option{
		cloudsqlconn.WithIAMAuthN(),
		// cloudsqlconn v1.26.0 turned built-in metrics on by default, which exports
		// to Cloud Monitoring with the operator's credentials every minute and needs
		// IAM and billing they may not have granted. Opt out until it is an explicit
		// choice.
		cloudsqlconn.WithBuiltInMetrics(false),
	}
	if content := o.ds.GetGcpCredential().GetContent(); content != "" {
		opts = append(opts, cloudsqlconn.WithCredentialsJSON([]byte(content)))
	}
	opts = append(opts, cloudSQLDialOptions(o.ds)...)
	dialer, err := cloudsqlconn.NewDialer(o.ctx, opts...)
	if err != nil {
		return errors.Wrap(err, "load gcp config failed")
	}
	o.d.closers = append(o.d.closers, dialer.Close)
	instance := o.ds.GetHost()
	o.cfg.Dial = func(ctx context.Context, _, _ string) (net.Conn, error) {
		return dialer.Dial(ctx, instance)
	}
	return nil
}

// cloudSQLDialOptions selects the Cloud SQL IP type (private or PSC). Public IP
// is the cloudsqlconn default, so no option is needed for PUBLIC or unspecified.
func cloudSQLDialOptions(ds *storepb.DataSource) []cloudsqlconn.Option {
	switch ds.GetCloudSqlIpType() {
	case storepb.DataSource_PRIVATE:
		return []cloudsqlconn.Option{cloudsqlconn.WithDefaultDialOptions(cloudsqlconn.WithPrivateIP())}
	case storepb.DataSource_PSC:
		return []cloudsqlconn.Option{cloudsqlconn.WithDefaultDialOptions(cloudsqlconn.WithPSC())}
	default:
		return nil
	}
}
