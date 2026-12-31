package v1

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	omnianalysis "github.com/bytebase/omni/analysis"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/permission"
	"github.com/bytebase/bytebase/backend/store"
)

const wantAuditMark = "the audit interceptor stamps a refusal WARNING only when the request is marked"

func TestRemoteColumnRefusal(t *testing.T) {
	const connected = "oracle-dblink"
	local := omnianalysis.ColumnResource{Database: "ALLOWED_S", Table: "ALLOWED_T"}
	sameInstance := omnianalysis.ColumnResource{Instance: connected, Server: "REMOTE", Database: "SECRET_SCHEMA", Table: "SECRET_T"}
	otherInstance := omnianalysis.ColumnResource{Instance: "oracle-remote", Server: "REMOTE3", Database: "APP", Table: "T"}
	unresolved := omnianalysis.ColumnResource{Server: "REMOTE2", Database: "SECRET_SCHEMA", Table: "SECRET_T"}
	unresolvedUnqualified := omnianalysis.ColumnResource{Server: "REMOTE2", Table: "SECRET_T"}
	unresolvedLocalName := omnianalysis.ColumnResource{Server: "REMOTE2", Database: "ALLOWED_S", Table: "ALLOWED_T"}

	tests := []struct {
		name    string
		columns []omnianalysis.ColumnResource
		want    string
	}{
		{"local only", []omnianalysis.ColumnResource{local}, ""},
		{"link resolved to the connected instance", []omnianalysis.ColumnResource{local, sameInstance}, ""},
		{"link resolved to another instance", []omnianalysis.ColumnResource{local, otherInstance}, `table APP.T reached through database link "REMOTE3" is on instance "oracle-remote"`},
		{"unresolved link", []omnianalysis.ColumnResource{local, unresolved}, `table SECRET_SCHEMA.SECRET_T reached through database link "REMOTE2" cannot be authorized: Bytebase could not establish which database it reaches. A link is authorized when the connect string Bytebase synced for it names the host, port and service of a data source of exactly one instance`},
		{"unresolved link, unqualified table", []omnianalysis.ColumnResource{unresolvedUnqualified}, `table SECRET_T reached through database link "REMOTE2"`},
		{"unresolved link naming a local database", []omnianalysis.ColumnResource{unresolvedLocalName}, `table ALLOWED_S.ALLOWED_T reached through database link "REMOTE2"`},
	}
	for _, tc := range tests {
		columns := make(omnianalysis.ColumnSet, len(tc.columns))
		for _, column := range tc.columns {
			columns[column] = true
		}
		marked := false
		ctx := common.WithSetPermissionDenied(context.Background(), func() { marked = true })
		got := remoteColumnRefusal(ctx, columns, connected, permission.SQLSelect)
		if tc.want == "" {
			require.Nil(t, got, tc.name)
			require.False(t, marked, tc.name)
			continue
		}
		require.NotNil(t, got, tc.name)
		require.Contains(t, got.Error(), tc.want, tc.name)
		require.Nil(t, got.resources, "%s: the refusal must offer no resource to request access to", tc.name)
		require.Equal(t, permission.SQLSelect, got.permission, tc.name)
		require.True(t, marked, "%s: %s", tc.name, wantAuditMark)
	}
}

func TestLinkedTargetProjectRefusal(t *testing.T) {
	column := omnianalysis.ColumnResource{Instance: "oracle-dblink", Server: "REMOTE", Database: "SECRET_SCHEMA", Table: "SECRET_T"}
	tests := []struct {
		name   string
		target *store.DatabaseMessage
		want   string
	}{
		{"target in the request's project", &store.DatabaseMessage{ProjectID: "default"}, ""},
		{"target Bytebase does not track", nil, `SECRET_SCHEMA.SECRET_T reached through database link "REMOTE" is in a database Bytebase does not track`},
		{"target in another project", &store.DatabaseMessage{ProjectID: "other"}, `is in project "other"`},
	}
	for _, tc := range tests {
		marked := false
		ctx := common.WithSetPermissionDenied(context.Background(), func() { marked = true })
		got := linkedTargetProjectRefusal(ctx, column, tc.target, "default", permission.SQLSelect)
		if tc.want == "" {
			require.Nil(t, got, tc.name)
			require.False(t, marked, tc.name)
			continue
		}
		require.NotNil(t, got, tc.name)
		require.Contains(t, got.Error(), tc.want, tc.name)
		require.Nil(t, got.resources, "%s: the refusal must offer no resource to request access to", tc.name)
		require.Equal(t, permission.SQLSelect, got.permission, tc.name)
		require.True(t, marked, "%s: %s", tc.name, wantAuditMark)
	}
}
