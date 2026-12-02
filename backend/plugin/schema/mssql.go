package schema

import (
	metadatapb "github.com/bytebase/omni/metadata"
	mssqlcatalog "github.com/bytebase/omni/mssql/catalog"
)

// mssqlDatabaseDefinition ignores the definition context, since SQL Server has
// no SDL form or session preamble, and writes module text as stored.
func mssqlDatabaseDefinition(_ GetDefinitionContext, metadata *metadatapb.DatabaseSchemaMetadata) (string, error) {
	return mssqlcatalog.DatabaseDefinition(metadata, mssqlcatalog.DefinitionOptions{StoredModuleText: true})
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
