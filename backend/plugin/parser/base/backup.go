package base

import (
	"context"
	"sync"

	omnianalysis "github.com/bytebase/omni/analysis"
	"github.com/pkg/errors"

	"github.com/bytebase/bytebase/backend/common"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
)

type TransformContext struct {
	// Version is the server version the instance last recorded, or empty.
	Version                 string
	InstanceID              string
	GetDatabaseMetadataFunc GetDatabaseMetadataFunc
	ListDatabaseNamesFunc   ListDatabaseNamesFunc
	// ListReferencingDatabasesFunc lists the databases that may hold a foreign
	// key into another database. MySQL-family prior backup reads only these
	// for keys that cascade into its tables; nil makes it read every database.
	ListReferencingDatabasesFunc ListDatabaseNamesFunc
	IsCaseSensitive              bool
	// CaseSensitiveDatabaseNames matches a database name only as written.
	CaseSensitiveDatabaseNames bool
	DatabaseName               string
}

type BackupStatement struct {
	Statement       string
	SourceSchema    string
	SourceTableName string
	TargetTableName string

	StartPosition *storepb.Position
	EndPosition   *storepb.Position
}

type RestoreContext struct {
	InstanceID              string
	GetDatabaseMetadataFunc GetDatabaseMetadataFunc
	ListDatabaseNamesFunc   ListDatabaseNamesFunc
	IsCaseSensitive         bool
}

// HasBackupGenerator reports whether engine generates prior-backup statements.
func HasBackupGenerator(engine storepb.Engine) bool {
	return has[omnianalysis.BackupGenerator](engine)
}

// TransformDMLToSelect transforms the DML statement to SELECT statement.
func TransformDMLToSelect(ctx context.Context, engine storepb.Engine, tCtx TransformContext, statement string, sourceDatabase string, targetDatabase string, tablePrefix string) ([]BackupStatement, error) {
	generator, ok := capability[omnianalysis.BackupGenerator](engine)
	if !ok {
		return nil, unsupported(engine)
	}
	request := omnianalysis.BackupRequest{
		DefaultDatabase:            tCtx.DatabaseName,
		SourceDatabase:             sourceDatabase,
		BackupDatabase:             targetDatabase,
		TablePrefix:                tablePrefix,
		CaseSensitive:              tCtx.IsCaseSensitive,
		CaseSensitiveDatabaseNames: tCtx.CaseSensitiveDatabaseNames,
		Version:                    tCtx.Version,
		Catalog:                    omniCatalog(tCtx.InstanceID, tCtx.GetDatabaseMetadataFunc, tCtx.ListDatabaseNamesFunc),
	}
	if list := tCtx.ListReferencingDatabasesFunc; list != nil {
		// The list does not depend on the database asked about.
		names := sync.OnceValues(func() ([]string, error) { return list(ctx, tCtx.InstanceID) })
		request.ReferencingDatabases = func(string) ([]string, error) { return names() }
	}
	backups, err := generator.Backups(ctx, request, statement)
	if err != nil || len(backups) == 0 {
		return nil, err
	}
	result := make([]BackupStatement, 0, len(backups))
	for _, backup := range backups {
		result = append(result, BackupStatement{
			Statement:       backup.Statement,
			SourceSchema:    backup.SourceSchema,
			SourceTableName: backup.SourceTable,
			TargetTableName: backup.BackupTable,
			StartPosition:   omniBackupPosition(backup.Start),
			EndPosition:     omniBackupPosition(backup.End),
		})
	}
	return result, nil
}

// omniBackupPosition is a backup's recorded position, nil when the engine could
// not place the statement.
func omniBackupPosition(p omnianalysis.Position) *storepb.Position {
	if p == (omnianalysis.Position{}) {
		return nil
	}
	return StorePosition(p)
}

func GenerateRestoreSQL(ctx context.Context, engine storepb.Engine, rCtx RestoreContext, statement string, backupItem *storepb.PriorBackupDetail_Item) (string, error) {
	generator, ok := capability[omnianalysis.RestoreGenerator](engine)
	if !ok {
		return "", unsupported(engine)
	}
	sourceDatabase, backupDatabase, err := backupItemDatabases(backupItem)
	if err != nil {
		return "", err
	}
	return generator.RestoreSQL(ctx, omnianalysis.RestoreRequest{
		Script:         statement,
		SourceDatabase: sourceDatabase,
		SourceSchema:   backupItem.SourceTable.Schema,
		SourceTable:    backupItem.SourceTable.Table,
		BackupDatabase: backupDatabase,
		BackupSchema:   backupItem.TargetTable.Schema,
		BackupTable:    backupItem.TargetTable.Table,
		Start:          omnianalysis.Position{Line: int(backupItem.StartPosition.GetLine()), Column: int(backupItem.StartPosition.GetColumn())},
		End:            omnianalysis.Position{Line: int(backupItem.EndPosition.GetLine()), Column: int(backupItem.EndPosition.GetColumn())},
		CaseSensitive:  rCtx.IsCaseSensitive,
		Catalog:        omniCatalog(rCtx.InstanceID, rCtx.GetDatabaseMetadataFunc, rCtx.ListDatabaseNamesFunc),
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
