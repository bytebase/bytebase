package base

import (
	"context"

	omnianalysis "github.com/bytebase/omni/analysis"
	"github.com/pkg/errors"

	"github.com/bytebase/bytebase/backend/common"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
)

// HasBackupGenerator reports whether engine generates prior-backup statements.
func HasBackupGenerator(engine storepb.Engine) bool {
	return has[omnianalysis.BackupGenerator](engine)
}

// TransformDMLToSelect returns the statements that back up what the script's DML changes.
func TransformDMLToSelect(ctx context.Context, engine storepb.Engine, request omnianalysis.BackupRequest, script string) ([]omnianalysis.Backup, error) {
	generator, ok := Capability[omnianalysis.BackupGenerator](engine)
	if !ok {
		return nil, unsupported(engine)
	}
	return generator.Backups(ctx, request, script)
}

// BackupPosition is a backup's recorded position, nil when the engine could
// not place the statement.
func BackupPosition(p omnianalysis.Position) *storepb.Position {
	if p == (omnianalysis.Position{}) {
		return nil
	}
	return StorePosition(p)
}

// GenerateRestoreSQL returns the SQL that restores the rows of a prior backup of script.
func GenerateRestoreSQL(ctx context.Context, engine storepb.Engine, catalog omnianalysis.Catalog, caseSensitive bool, script string, backupItem *storepb.PriorBackupDetail_Item) (string, error) {
	generator, ok := Capability[omnianalysis.RestoreGenerator](engine)
	if !ok {
		return "", unsupported(engine)
	}
	sourceDatabase, backupDatabase, err := backupItemDatabases(backupItem)
	if err != nil {
		return "", err
	}
	return generator.RestoreSQL(ctx, omnianalysis.RestoreRequest{
		Script:         script,
		SourceDatabase: sourceDatabase,
		SourceSchema:   backupItem.SourceTable.Schema,
		SourceTable:    backupItem.SourceTable.Table,
		BackupDatabase: backupDatabase,
		BackupSchema:   backupItem.TargetTable.Schema,
		BackupTable:    backupItem.TargetTable.Table,
		Start:          omnianalysis.Position{Line: int(backupItem.StartPosition.GetLine()), Column: int(backupItem.StartPosition.GetColumn())},
		End:            omnianalysis.Position{Line: int(backupItem.EndPosition.GetLine()), Column: int(backupItem.EndPosition.GetColumn())},
		CaseSensitive:  caseSensitive,
		Catalog:        catalog,
	})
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
