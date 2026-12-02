package store

import (
	"testing"

	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
)

func TestIsDatabaseNameCaseSensitive(t *testing.T) {
	for _, c := range []struct {
		metadata *storepb.Instance
		want     bool
	}{
		{&storepb.Instance{Engine: storepb.Engine_MSSQL}, false},
		{&storepb.Instance{Engine: storepb.Engine_MSSQL, CaseSensitiveDatabaseNames: true}, true},
		{&storepb.Instance{Engine: storepb.Engine_MYSQL}, true},
		{&storepb.Instance{Engine: storepb.Engine_MYSQL, MysqlLowerCaseTableNames: 1}, false},
		{&storepb.Instance{Engine: storepb.Engine_POSTGRES}, true},
	} {
		require.Equal(t, c.want, IsDatabaseNameCaseSensitive(&InstanceMessage{Metadata: c.metadata}), "%v", c.metadata)
	}
}
