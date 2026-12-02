package parsercontext

import (
	"cmp"
	"context"
	"slices"

	metadatapb "github.com/bytebase/omni/metadata"
	oracleanalysis "github.com/bytebase/omni/oracle/analysis"
	oracledriver "github.com/bytebase/omni/oracle/driver"

	"github.com/bytebase/bytebase/backend/common"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/store"
)

// resolveOracleLink maps a database link named in a statement run against
// instanceID to the Bytebase database it reaches. The result may decide which
// grants apply to a linked table, so it never guesses: the link's connect
// string must name one service at addresses that a data source of exactly one
// candidate database matches exactly. Otherwise the database is nil and the
// string says why.
func resolveOracleLink(ctx context.Context, s *store.Store, instanceID, linkName, schemaName string) (*store.DatabaseMessage, string, error) {
	workspaceID := common.GetWorkspaceIDFromContext(ctx)
	getDatabaseMetadata := BuildGetDatabaseMetadataFunc(s)
	databases, err := s.ListDatabases(ctx, &store.FindDatabaseMessage{
		Workspace:  workspaceID,
		InstanceID: &instanceID,
	})
	if err != nil {
		return nil, "", err
	}
	// Every database of the instance synced the same ALL_DB_LINKS rows, so the
	// first one that names the link has every definition of it.
	var link *metadatapb.LinkedDatabaseMetadata
	for _, database := range databases {
		_, meta, err := getDatabaseMetadata(ctx, database.InstanceID, database.DatabaseName)
		if err != nil {
			return nil, "", err
		}
		if meta == nil {
			continue
		}
		candidate, found := oracleanalysis.SelectDatabaseLink(linkName, meta.GetProto().GetLinkedDatabases())
		if !found {
			continue
		}
		if candidate == nil {
			return nil, "the link is defined more than once with different targets", nil
		}
		link = candidate
		break
	}
	if link == nil {
		return nil, "no synced database of the instance defines the link", nil
	}
	target, ok := oracledriver.ParseConnectString(link.GetHost())
	if !ok {
		return nil, "the link's connect string names no single service and host", nil
	}
	// The remote schema is the one the statement wrote, else the link's connect user.
	databaseName := cmp.Or(schemaName, link.GetUsername())
	if databaseName == "" {
		return nil, "the link has no connect user and the statement names no schema", nil
	}
	engine := storepb.Engine_ORACLE
	candidates, err := s.ListDatabases(ctx, &store.FindDatabaseMessage{
		Workspace:    workspaceID,
		DatabaseName: &databaseName,
		Engine:       &engine,
	})
	if err != nil {
		return nil, "", err
	}
	var matches []*store.DatabaseMessage
	for _, database := range candidates {
		instance, err := s.GetInstance(ctx, &store.FindInstanceMessage{Workspace: workspaceID, ResourceID: &database.InstanceID})
		if err != nil {
			return nil, "", err
		}
		if instance == nil {
			continue
		}
		if slices.ContainsFunc(instance.Metadata.GetDataSources(), func(d *storepb.DataSource) bool {
			return target.Reaches(d.GetHost(), d.GetPort(), d.GetSid(), d.GetServiceName())
		}) {
			matches = append(matches, database)
		}
	}
	switch len(matches) {
	case 0:
		return nil, "no data source of any instance holding that database reaches the link's host, port and service", nil
	case 1:
		return matches[0], "", nil
	default:
		return nil, "data sources of several instances reach the link", nil
	}
}
