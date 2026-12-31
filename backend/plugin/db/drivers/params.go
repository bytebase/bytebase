package drivers

import (
	"regexp"
	"slices"
	"strings"

	"github.com/pkg/errors"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
)

// saasBlockedParams lists, in lower case, the extra connection parameters that
// make an engine's client use a file or a socket on the Bytebase server. The
// drivers of the MySQL family refuse their only one, allowAllFiles, everywhere.
var saasBlockedParams = map[storepb.Engine][]string{
	storepb.Engine_MONGODB: {
		"sslcertificateauthorityfile", "sslclientcertificatekeyfile", "tlscafile", "tlscertificatefile",
		"tlscertificatekeyfile", "tlsprivatekeyfile",
	},
	storepb.Engine_MSSQL:    {"certificate", "servercertificate"},
	storepb.Engine_ORACLE:   {"trace dir", "trace directory", "trace file", "trace folder", "unix socket", "wallet"},
	storepb.Engine_POSTGRES: {"passfile", "service", "servicefile", "sslcert", "sslkey", "sslrootcert"},
}

var (
	// plainParamName matches every real parameter name. The PostgreSQL and Oracle
	// drivers do not escape names, so other text could hold a second parameter.
	plainParamName = regexp.MustCompile(`^[\w .-]+$`)
	// pgBlockedParam finds a blocked parameter inside a value, which the
	// PostgreSQL driver does not escape either.
	pgBlockedParam = regexp.MustCompile(`(?i)(` + strings.Join(saasBlockedParams[storepb.Engine_POSTGRES], "|") + `)[\s\v]*=`)
)

// ValidateParamsForSaaS refuses an extra connection parameter that makes the
// engine's client use the files or credentials of the Bytebase server, which
// SaaS tenants share.
func ValidateParamsForSaaS(engine storepb.Engine, ds *storepb.DataSource) error {
	blocked, ok := saasBlockedParams[engine]
	if !ok {
		return nil
	}
	for key, value := range ds.GetExtraConnectionParameters() {
		name := strings.ToLower(strings.TrimSpace(key))
		if slices.Contains(blocked, name) || !plainParamName.MatchString(name) ||
			engine == storepb.Engine_POSTGRES && pgBlockedParam.MatchString(value) ||
			engine == storepb.Engine_MONGODB && name == "authmechanism" && isServerLogin(value, ds.GetUsername()) {
			return errors.Errorf("connection parameter %q is not allowed in SaaS mode because it can use the Bytebase server's files or credentials", key)
		}
	}
	return nil
}

// isServerLogin reports whether a MongoDB mechanism logs in as the Bytebase
// server: OIDC, and AWS without an access key.
func isServerLogin(mechanism, username string) bool {
	return strings.EqualFold(mechanism, "MONGODB-OIDC") || strings.EqualFold(mechanism, "MONGODB-AWS") && username == ""
}
