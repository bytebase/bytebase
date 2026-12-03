package drivers

import (
	"cmp"
	"context"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"sync"

	odriver "github.com/bytebase/omni/driver"
	"github.com/pkg/errors"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/db"
)

// hiveParams asks HiveServer2 for a Kerberos login when the data source has
// one; the extra parameters override it. Hive's client cannot dial through a
// tunnel.
func hiveParams(o *opening) error {
	ds := o.ds
	if ds.GetSshHost() != "" {
		return errors.Errorf("an SSH data source is not supported for Hive: forward a local port to %s:%s and use the forwarded host and port instead", ds.GetHost(), cmp.Or(ds.GetPort(), "10000"))
	}
	if krb := ds.GetSaslConfig().GetKrbConfig(); krb != nil {
		o.setParam("auth", "KERBEROS")
		if krb.Primary != "" {
			o.setParam("service", krb.Primary)
		}
	}
	return mergeExtraParams(o)
}

// hiveOpen opens and pings HiveServer2. With Kerberos, kerberosLock is held from
// the environment bootstrap until the ping answers.
func hiveOpen(ctx context.Context, engine odriver.Engine, cfg odriver.Config, config db.ConnectionConfig) (odriver.Driver, error) {
	if krb, ok := config.DataSource.GetSaslConfig().GetMechanism().(*storepb.SASLConfig_KrbConfig); ok {
		kerberosLock.Lock()
		defer kerberosLock.Unlock()
		if err := bootKerberosEnv(krb); err != nil {
			return nil, errors.Wrapf(err, "failed to init SASL environment")
		}
	}
	impl, err := engine.Open(ctx, cfg)
	if err != nil {
		return nil, err
	}
	if err := impl.Ping(ctx); err != nil {
		_ = impl.Close()
		return nil, errors.Wrap(err, "failed to ping hive server")
	}
	return impl, nil
}

// There are two places where the KRB5_CONFIG is needed:
//  1. The 'kinit' command in the subprocess.
//  2. gohive.Connect() in the same process.
func init() {
	if err := os.Setenv("KRB5_CONFIG", tmpKrbConfPath); err != nil {
		panic(fmt.Sprintf("failed to set env %s: %s", "KRB5_CONFIG", tmpKrbConfPath))
	}
}

var (
	kerberosLock = sync.Mutex{}

	// The principal is in {primary}/{instance}@{realm} or {primary}@{realm} format, for example:
	// 'root/admin@EXAMPLE.COM' or 'root@EXAMPLE.COM'.
	principalWithoutInstanceFmt = "%s@%s"
	principalWithInstanceFmt    = "%s/%s@%s"
	// We have to specify the path of 'krb5.conf' for the 'kinit' command.
	tmpKrbConfPath = "/tmp/krb5.conf"
	tmpKeytabPath  = "/tmp/tmp.keytab"
)

func bootKerberosEnv(cfg *storepb.SASLConfig_KrbConfig) error {
	// Create a krb5.conf file.
	// content format of a krb5.conf file:
	// [libdefaults]
	//   default_realm = {realm}
	// [realms]
	//   {realm} = {
	//	   kdc = {transport_protocol}/{host}:{port}
	// 	 }
	protocol := ""
	// This will force kinit client to communicate with KDC over tcp as Darwin
	// doesn't has fall-down mechanism if it fails to communicate over udp.
	// However, Linux doesn't need this.
	if cfg.KrbConfig.KdcTransportProtocol == "tcp" && runtime.GOOS == "darwin" {
		protocol = "tcp/"
	}
	cfgContent := fmt.Sprintf(`[libdefaults]
	default_realm = %s
[realms]
	%s = {
		kdc = %s%s:%s
	}
`,
		cfg.KrbConfig.Realm,
		cfg.KrbConfig.Realm,
		protocol, cfg.KrbConfig.KdcHost, cfg.KrbConfig.KdcPort,
	)
	if err := os.WriteFile(tmpKrbConfPath, []byte(cfgContent), 0o666); err != nil {
		return err
	}
	if err := os.WriteFile(tmpKeytabPath, cfg.KrbConfig.Keytab, 0o666); err != nil {
		return err
	}

	// kinit -kt {keytab file path} {principal}.
	var principal string
	if cfg.KrbConfig.Instance == "" {
		principal = fmt.Sprintf(principalWithoutInstanceFmt, cfg.KrbConfig.Primary, cfg.KrbConfig.Realm)
	} else {
		principal = fmt.Sprintf(principalWithInstanceFmt, cfg.KrbConfig.Primary, cfg.KrbConfig.Instance, cfg.KrbConfig.Realm)
	}
	args := []string{
		"kinit",
		"-kt",
		tmpKeytabPath,
		principal,
	}
	cmd := exec.Command("kinit", args...)
	if output, err := cmd.CombinedOutput(); err != nil {
		return errors.Wrapf(err, "failed to execute command kinit: %s", output)
	}

	return nil
}
