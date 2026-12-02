package schema

import (
	metadatapb "github.com/bytebase/omni/metadata"
	oraclecatalog "github.com/bytebase/omni/oracle/catalog"
	"google.golang.org/protobuf/proto"
)

func oracleTableDefinition(_ string, table *metadatapb.TableMetadata, _ []*metadatapb.SequenceMetadata) (string, error) {
	if table.GetSkipDump() {
		return "", nil
	}
	out := proto.CloneOf(table)
	oracleStripTableFacts(out)
	return oraclecatalog.GetTableDefinition("", out, nil)
}

func oracleMaterializedViewDefinition(_ string, view *metadatapb.MaterializedViewMetadata) (string, error) {
	out := proto.CloneOf(view)
	showIndexes(out.GetIndexes())
	return oraclecatalog.GetMaterializedViewDefinition("", out)
}

// oracleStripUnrenderedFacts keeps identity clauses and index visibility out of
// the definition until #22119 fixes them.
func oracleStripUnrenderedFacts(metadata *metadatapb.DatabaseSchemaMetadata) *metadatapb.DatabaseSchemaMetadata {
	out := proto.CloneOf(metadata)
	for _, schema := range out.GetSchemas() {
		for _, table := range schema.GetTables() {
			oracleStripTableFacts(table)
		}
		for _, view := range schema.GetMaterializedViews() {
			showIndexes(view.GetIndexes())
		}
	}
	return out
}

func oracleStripTableFacts(table *metadatapb.TableMetadata) {
	for _, column := range table.GetColumns() {
		column.IsIdentity = false
		column.IdentityGeneration = metadatapb.ColumnMetadata_BY_DEFAULT
		column.IdentitySeed = 0
		column.IdentityIncrement = 0
	}
	showIndexes(table.GetIndexes())
}

func showIndexes(indexes []*metadatapb.IndexMetadata) {
	for _, index := range indexes {
		index.Visible = true
	}
}
