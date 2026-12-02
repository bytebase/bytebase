package schema

import (
	metadatapb "github.com/bytebase/omni/metadata"
	mssqlcatalog "github.com/bytebase/omni/mssql/catalog"
	"google.golang.org/protobuf/proto"
)

// The SQL Server dump stays byte-identical to the renderer before the omni
// cutover: the definition context is ignored (SQL Server has no SDL form or
// session preamble), module text is written as stored, and the facts
// mssqlStripUnrenderedFacts removes stay out until each fix ships with its own
// release note.
func mssqlDatabaseDefinition(_ GetDefinitionContext, metadata *metadatapb.DatabaseSchemaMetadata) (string, error) {
	return mssqlcatalog.DatabaseDefinition(mssqlStripUnrenderedFacts(metadata), mssqlcatalog.DefinitionOptions{StoredModuleText: true})
}

func mssqlTableDefinition(schemaName string, table *metadatapb.TableMetadata, sequences []*metadatapb.SequenceMetadata) (string, error) {
	if table != nil {
		table = proto.CloneOf(table)
		mssqlStripTableFacts(table)
	}
	return mssqlcatalog.GetTableDefinition(schemaName, table, sequences)
}

// mssqlViewDefinition, mssqlFunctionDefinition and mssqlProcedureDefinition
// return the stored text as the dump writes it.
func mssqlViewDefinition(_ string, view *metadatapb.ViewMetadata) (string, error) {
	return view.GetDefinition() + ";\n\nGO\n\n", nil
}

func mssqlFunctionDefinition(_ string, function *metadatapb.FunctionMetadata) (string, error) {
	return function.GetDefinition() + "\n\nGO\n\n", nil
}

func mssqlProcedureDefinition(_ string, procedure *metadatapb.ProcedureMetadata) (string, error) {
	return procedure.GetDefinition() + "\n\nGO\n\n", nil
}

// mssqlStripUnrenderedFacts removes what the pre-cutover dump never wrote:
// sequences, synonyms, triggers, extended-property comments, the
// default-constraint name of a column, and every SkipDump flag.
func mssqlStripUnrenderedFacts(metadata *metadatapb.DatabaseSchemaMetadata) *metadatapb.DatabaseSchemaMetadata {
	if metadata == nil {
		return nil
	}
	out := proto.CloneOf(metadata)
	for _, schema := range out.GetSchemas() {
		schema.SkipDump = false
		schema.Comment = ""
		schema.Sequences = nil
		schema.Synonyms = nil
		for _, table := range schema.GetTables() {
			mssqlStripTableFacts(table)
		}
		for _, view := range schema.GetViews() {
			view.SkipDump = false
			view.Comment = ""
			view.Triggers = nil
			for _, index := range view.GetIndexes() {
				index.Comment = ""
			}
		}
		for _, function := range schema.GetFunctions() {
			function.SkipDump = false
			function.Comment = ""
		}
		for _, procedure := range schema.GetProcedures() {
			procedure.SkipDump = false
			procedure.Comment = ""
		}
	}
	return out
}

func mssqlStripTableFacts(table *metadatapb.TableMetadata) {
	table.SkipDump = false
	table.Comment = ""
	table.Triggers = nil
	for _, column := range table.GetColumns() {
		column.Comment = ""
		column.DefaultConstraintName = ""
	}
	for _, index := range table.GetIndexes() {
		index.Comment = ""
	}
	for _, check := range table.GetCheckConstraints() {
		check.Comment = ""
	}
	for _, fk := range table.GetForeignKeys() {
		fk.Comment = ""
	}
}
