package ghost

import (
	"context"
	"errors"
	"testing"

	omnidriver "github.com/bytebase/omni/driver"
	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/db"
)

type fakeBinlogDriver struct {
	db.Driver
	access omnidriver.BinlogAccess
	err    error
}

func (d *fakeBinlogDriver) BinlogAccess(context.Context) (omnidriver.BinlogAccess, error) {
	return d.access, d.err
}

func TestSupportsEngine(t *testing.T) {
	tests := map[storepb.Engine]bool{
		storepb.Engine_MYSQL:              true,
		storepb.Engine_MARIADB:            true,
		storepb.Engine_TIDB:               false,
		storepb.Engine_OCEANBASE:          false,
		storepb.Engine_STARROCKS:          false,
		storepb.Engine_POSTGRES:           false,
		storepb.Engine_SPANNER:            false,
		storepb.Engine_COCKROACHDB:        false,
		storepb.Engine_ENGINE_UNSPECIFIED: false,
	}
	for engine, want := range tests {
		t.Run(engine.String(), func(t *testing.T) {
			require.Equal(t, want, SupportsEngine(engine))
		})
	}
}

func TestValidateBinlogAccess(t *testing.T) {
	tests := []struct {
		name   string
		access omnidriver.BinlogAccess
		err    error
		want   string
	}{
		{
			name:   "readable",
			access: omnidriver.BinlogAccess{Enabled: true, Listable: true, Granted: true, Format: "MIXED"},
		},
		{
			name: "query failed",
			err:  errors.New("failed to check user grants: access denied"),
			want: "Validation failed: failed to check user grants: access denied",
		},
		{
			name: "binary logging disabled",
			want: "Binary logging is not enabled on this MySQL instance.",
		},
		{
			name:   "binary logs inaccessible",
			access: omnidriver.BinlogAccess{Enabled: true},
			want:   "Cannot access binary log status. Ensure the Bytebase admin user has REPLICATION CLIENT privilege.",
		},
		{
			name:   "missing replication privilege",
			access: omnidriver.BinlogAccess{Enabled: true, Listable: true},
			want:   "Database user is missing required privilege: REPLICATION SLAVE\nPlease grant REPLICATION SLAVE or an equivalent replication privilege to the Bytebase admin user.",
		},
		{
			name:   "unsupported binlog format",
			access: omnidriver.BinlogAccess{Enabled: true, Listable: true, Granted: true, Format: "statement"},
			want:   "Current binlog_format is statement, but gh-ost requires ROW or MIXED format.\nPlease change it with:\nSET GLOBAL binlog_format='ROW'",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.Equal(t, tt.want, ValidateBinlogAccess(context.Background(), &fakeBinlogDriver{access: tt.access, err: tt.err}))
		})
	}
	require.Equal(t, "Validation failed: the driver cannot report binary log access", ValidateBinlogAccess(context.Background(), nil))
}
