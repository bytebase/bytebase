package base

import (
	"github.com/pkg/errors"

	"github.com/bytebase/bytebase/backend/common"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
)

type RestoreContext struct {
	InstanceID              string
	GetDatabaseMetadataFunc GetDatabaseMetadataFunc
	ListDatabaseNamesFunc   ListDatabaseNamesFunc
	IsCaseSensitive         bool
}

// backupItemDatabases returns the IDs of a backup item's source and backup databases.
func backupItemDatabases(backupItem *storepb.PriorBackupDetail_Item) (string, string, error) {
	if backupItem == nil {
		return "", "", errors.New("backup item is nil")
	}
	if backupItem.SourceTable == nil {
		return "", "", errors.New("backup item source table is nil")
	}
	if backupItem.TargetTable == nil {
		return "", "", errors.New("backup item target table is nil")
	}
	_, _, source, err := common.GetDatabaseResourceName(backupItem.SourceTable.Database)
	if err != nil {
		return "", "", errors.Wrapf(err, "failed to get source database ID for %s", backupItem.SourceTable.Database)
	}
	_, _, backup, err := common.GetDatabaseResourceName(backupItem.TargetTable.Database)
	if err != nil {
		return "", "", errors.Wrapf(err, "failed to get target database ID for %s", backupItem.TargetTable.Database)
	}
	return source, backup, nil
}
