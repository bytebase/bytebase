package base

import (
	"testing"

	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
)

func TestBackupItemDatabases(t *testing.T) {
	for _, tc := range []struct {
		item *storepb.PriorBackupDetail_Item
		err  string
	}{
		{nil, "backup item is nil"},
		{&storepb.PriorBackupDetail_Item{}, "backup item source table is nil"},
		{&storepb.PriorBackupDetail_Item{SourceTable: &storepb.PriorBackupDetail_Item_Table{}}, "backup item target table is nil"},
		{&storepb.PriorBackupDetail_Item{
			SourceTable: &storepb.PriorBackupDetail_Item_Table{Database: "bad"},
			TargetTable: &storepb.PriorBackupDetail_Item_Table{},
		}, "failed to get source database ID for bad"},
		{&storepb.PriorBackupDetail_Item{
			SourceTable: &storepb.PriorBackupDetail_Item_Table{Database: "instances/i1/databases/src"},
			TargetTable: &storepb.PriorBackupDetail_Item_Table{Database: "bad"},
		}, "failed to get target database ID for bad"},
	} {
		_, _, err := backupItemDatabases(tc.item)
		require.ErrorContains(t, err, tc.err)
	}

	source, backup, err := backupItemDatabases(&storepb.PriorBackupDetail_Item{
		SourceTable: &storepb.PriorBackupDetail_Item_Table{Database: "instances/i1/databases/src"},
		TargetTable: &storepb.PriorBackupDetail_Item_Table{Database: "projects/p1/instances/i1/databases/bak"},
	})
	require.NoError(t, err)
	require.Equal(t, "src", source)
	require.Equal(t, "bak", backup)
}
