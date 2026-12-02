package parsercontext

import (
	"context"

	metadatapb "github.com/bytebase/omni/metadata"
	oracleanalysis "github.com/bytebase/omni/oracle/analysis"
	oracledriver "github.com/bytebase/omni/oracle/driver"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/store"
	"github.com/bytebase/bytebase/backend/store/model"
)

// oracleLinkResolution is the database an Oracle link resolves to. Meta is
// nil when it resolves to nothing, and Reason says why.
type oracleLinkResolution struct {
	InstanceID   string
	DatabaseName string
	Meta         *model.DatabaseMetadata
	Reason       string
}

// resolveOracleLink maps a database link named in a statement run against
// instanceID to the Bytebase database it reaches. The result may decide which
// grants apply to a linked table, so it never guesses: the link's connect
// string must name one service at addresses that a data source of exactly one
// candidate database matches exactly.
func resolveOracleLink(ctx context.Context, s *store.Store, workspaceID string, engine storepb.Engine, instanceID, linkName, schemaName string) (oracleLinkResolution, error) {
	databases, err := s.ListDatabases(ctx, &store.FindDatabaseMessage{
		Workspace:  workspaceID,
		InstanceID: &instanceID,
	})
	if err != nil {
		return oracleLinkResolution{}, err
	}
	// Every database of the instance synced the same ALL_DB_LINKS rows, so the
	// first one that names the link has every definition of it.
	var link *metadatapb.LinkedDatabaseMetadata
	for _, database := range databases {
		meta, err := s.GetDBSchema(ctx, &store.FindDBSchemaMessage{
			Workspace:    workspaceID,
			InstanceID:   database.InstanceID,
			DatabaseName: database.DatabaseName,
		})
		if err != nil {
			return oracleLinkResolution{}, err
		}
		if meta == nil {
			continue
		}
		candidate, found := oracleanalysis.SelectDatabaseLink(linkName, meta.GetProto().GetLinkedDatabases())
		if !found {
			continue
		}
		if candidate == nil {
			return oracleLinkResolution{Reason: "the link is defined more than once with different targets"}, nil
		}
		link = candidate
		break
	}
	if link == nil {
		return oracleLinkResolution{Reason: "no synced database of the instance defines the link"}, nil
	}
	target, ok := oracledriver.ParseConnectString(link.GetHost())
	if !ok {
		return oracleLinkResolution{Reason: "the link's connect string names no single service and host"}, nil
	}
	// The remote schema is the one the statement wrote, else the link's connect user.
	databaseName := link.GetUsername()
	if schemaName != "" {
		databaseName = schemaName
	}
	if databaseName == "" {
		return oracleLinkResolution{Reason: "the link has no connect user and the statement names no schema"}, nil
	}
	candidates, err := s.ListDatabases(ctx, &store.FindDatabaseMessage{
		Workspace:    workspaceID,
		DatabaseName: &databaseName,
		Engine:       &engine,
	})
	if err != nil {
		return oracleLinkResolution{}, err
	}
	var matches []*store.DatabaseMessage
	for _, database := range candidates {
		instance, err := s.GetInstance(ctx, &store.FindInstanceMessage{Workspace: workspaceID, ResourceID: &database.InstanceID})
		if err != nil {
			return oracleLinkResolution{}, err
		}
		if instance == nil {
			continue
		}
		for _, dataSource := range instance.Metadata.GetDataSources() {
			if target.Reaches(dataSource.GetHost(), dataSource.GetPort(), dataSource.GetSid(), dataSource.GetServiceName()) {
				matches = append(matches, database)
				break
			}
		}
	}
	switch len(matches) {
	case 0:
		return oracleLinkResolution{Reason: "no data source of any instance holding that database reaches the link's host, port and service"}, nil
	case 1:
	default:
		return oracleLinkResolution{Reason: "data sources of several instances reach the link"}, nil
	}
	linkedDatabase := matches[0]
	meta, err := s.GetDBSchema(ctx, &store.FindDBSchemaMessage{
		Workspace:    workspaceID,
		InstanceID:   linkedDatabase.InstanceID,
		DatabaseName: linkedDatabase.DatabaseName,
	})
	if err != nil {
		return oracleLinkResolution{}, err
	}
	if meta == nil {
		return oracleLinkResolution{Reason: "the linked database has not been synced"}, nil
	}
	return oracleLinkResolution{InstanceID: linkedDatabase.InstanceID, DatabaseName: linkedDatabase.DatabaseName, Meta: meta}, nil
}
