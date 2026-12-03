package model

import (
	"cmp"
	"slices"
	"strings"

	omnianalysis "github.com/bytebase/omni/analysis"
	metadatapb "github.com/bytebase/omni/metadata"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
)

// ChangedResources is the objects a script run in dbMetadata's database writes.
type ChangedResources struct {
	resources  []omnianalysis.ChangedResource
	dbMetadata *DatabaseMetadata
}

func NewChangedResources(dbMetadata *DatabaseMetadata, resources ...omnianalysis.ChangedResource) *ChangedResources {
	return &ChangedResources{resources: resources, dbMetadata: dbMetadata}
}

// Build returns the changed tables. It leaves out the databases GetDatabaseOnlyTargets returns.
func (r *ChangedResources) Build() *storepb.ChangedResources {
	var tables []omnianalysis.ChangedResource
	for _, resource := range r.resources {
		if !resource.DatabaseOnly {
			tables = append(tables, omnianalysis.ChangedResource{Database: resource.Database, Schema: resource.Schema, Table: resource.Table})
		}
	}
	slices.SortFunc(tables, func(a, b omnianalysis.ChangedResource) int {
		return cmp.Or(cmp.Compare(a.Database, b.Database), cmp.Compare(a.Schema, b.Schema), cmp.Compare(a.Table, b.Table))
	})

	changedResources := &storepb.ChangedResources{}
	var database *storepb.ChangedResourceDatabase
	var schema *storepb.ChangedResourceSchema
	for _, table := range slices.Compact(tables) {
		if database == nil || database.Name != table.Database {
			database, schema = &storepb.ChangedResourceDatabase{Name: table.Database}, nil
			changedResources.Databases = append(changedResources.Databases, database)
		}
		if schema == nil || schema.Name != table.Schema {
			schema = &storepb.ChangedResourceSchema{Name: table.Schema}
			database.Schemas = append(database.Schemas, schema)
		}
		schema.Tables = append(schema.Tables, &storepb.ChangedResourceTable{Name: table.Table, TableRows: r.tableMetadata(table).GetRowCount()})
	}
	return changedResources
}

// tableMetadata returns the synced metadata of a changed table. The metadata only
// describes the reviewed database, so a table qualified with another database has none,
// even when the reviewed database has a table of the same name.
func (r *ChangedResources) tableMetadata(resource omnianalysis.ChangedResource) *metadatapb.TableMetadata {
	if r.dbMetadata == nil {
		return nil
	}
	if name := r.dbMetadata.DatabaseName(); name != "" && resource.Database != name {
		if r.dbMetadata.isDatabaseNameCaseSensitive || !strings.EqualFold(resource.Database, name) {
			return nil
		}
	}
	if table := r.dbMetadata.GetSchemaMetadata(resource.Schema).GetTable(resource.Table); table != nil {
		return table.GetProto()
	}
	return nil
}

// GetDatabaseOnlyTargets returns the databases a qualified object DDL (CREATE VIEW, DROP
// PROCEDURE, ...) writes, whose only identity for authorization is its database.
func (r *ChangedResources) GetDatabaseOnlyTargets() []string {
	var databases []string
	for _, resource := range r.resources {
		if resource.DatabaseOnly {
			databases = append(databases, resource.Database)
		}
	}
	slices.Sort(databases)
	return slices.Compact(databases)
}

// CountAffectedTableRows sums the synced row counts of the tables changed by DDL. Partitions
// have no row count of their own and resolve to their table, which is counted once.
func (r *ChangedResources) CountAffectedTableRows() int64 {
	counted := make(map[*metadatapb.TableMetadata]bool)
	var totalAffectedRows int64
	for _, resource := range r.resources {
		if resource.DatabaseOnly || !resource.AffectsData {
			continue
		}
		if table := r.tableMetadata(resource); table != nil && !counted[table] {
			counted[table] = true
			totalAffectedRows += table.GetRowCount()
		}
	}
	return totalAffectedRows
}
