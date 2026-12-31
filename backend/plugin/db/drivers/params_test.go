package drivers

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
)

func TestValidateParamsForSaaS(t *testing.T) {
	validate := func(engine storepb.Engine, username, key, value string) error {
		return ValidateParamsForSaaS(engine, &storepb.DataSource{
			Username:                  username,
			ExtraConnectionParameters: map[string]string{key: value},
		})
	}
	for engine, names := range saasBlockedParams {
		for _, name := range names {
			require.Error(t, validate(engine, "", " "+strings.ToUpper(name), "/f"), "%s %s", engine, name)
		}
	}

	pg, mongo, mssql, oracle := storepb.Engine_POSTGRES, storepb.Engine_MONGODB, storepb.Engine_MSSQL, storepb.Engine_ORACLE
	for _, tc := range []struct {
		engine               storepb.Engine
		username, key, value string
		refused              bool
	}{
		{engine: pg, key: "a=b sslrootcert", value: "/f", refused: true},
		{engine: pg, key: "application_name", value: "a sslrootcert=/f", refused: true},
		{engine: pg, key: "application_name", value: "'a'sslrootcert\v=/f", refused: true},
		{engine: pg, key: " ", value: "/f", refused: true},
		{engine: pg, key: "options", value: "'-c jit=off'"},
		{engine: pg, key: "myapp.tenant", value: "a"},
		{engine: pg, key: "host", value: "h1,h2"},

		{engine: mongo, key: "authMechanism", value: "MONGODB-OIDC", refused: true},
		{engine: mongo, key: "authMechanism", value: "mongodb-aws", refused: true},
		{engine: mongo, key: "authMechanism", value: "MONGODB-AWS", username: "key-id"},
		{engine: mongo, key: "readPreference", value: "secondary"},

		{engine: mssql, key: "TrustServerCertificate", value: "false"},

		{engine: oracle, key: "CID=a&TRACE%20FILE", value: "/f", refused: true},
		{engine: oracle, key: "SERVER", value: "h1:1521,h2:1521"},
		{engine: oracle, key: "RE-TRY TIME", value: "3"},

		{engine: storepb.Engine_MYSQL, key: "sql_mode", value: "ANSI"},
	} {
		err := validate(tc.engine, tc.username, tc.key, tc.value)
		require.Equal(t, tc.refused, err != nil, "%s %s=%s: %v", tc.engine, tc.key, tc.value, err)
	}
}
