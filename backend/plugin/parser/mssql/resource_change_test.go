package mssql

import (
	"testing"

	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/parser/base"
	"github.com/bytebase/bytebase/backend/store/model"
)

func TestExtractChangedResourcesSeam(t *testing.T) {
	parsed, err := base.ParseStatements(storepb.Engine_MSSQL, "UPDATE users SET id = 2; INSERT INTO users VALUES (1);")
	require.NoError(t, err)

	summary, err := base.ExtractChangedResources(storepb.Engine_MSSQL, "app", "sales", nil, base.ExtractASTs(parsed), "")
	require.NoError(t, err)
	require.Equal(t, 1, summary.DMLCount)
	require.Equal(t, 1, summary.InsertCount)
	require.Equal(t, []string{"UPDATE users SET id = 2;"}, summary.DMLStatements)

	want := model.NewChangedResources(nil)
	want.AddTable("app", "sales", &storepb.ChangedResourceTable{Name: "users"}, false)
	require.Equal(t, want, summary.ChangedResources)
}
