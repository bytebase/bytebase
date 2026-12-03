package schema_test

import (
	"testing"

	metadatapb "github.com/bytebase/omni/metadata"
	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/schema"
)

// TestMSSQLDefinitionKeepsStoredModuleText pins the two module-text normalizations the
// catalog applies and this package undoes: an ALTER header and a stored trailing
// semicolon.
func TestMSSQLDefinitionKeepsStoredModuleText(t *testing.T) {
	meta := &metadatapb.DatabaseSchemaMetadata{Schemas: []*metadatapb.SchemaMetadata{{
		Name:  "dbo",
		Views: []*metadatapb.ViewMetadata{{Name: "v", Definition: "ALTER VIEW [dbo].[v] AS SELECT 1;"}},
		Procedures: []*metadatapb.ProcedureMetadata{{
			Name: "p", Definition: "ALTER PROCEDURE [dbo].[p] AS SELECT 1;",
		}},
	}}}
	got, err := schema.GetDatabaseDefinition(storepb.Engine_MSSQL, schema.GetDefinitionContext{}, meta)
	require.NoError(t, err)
	require.Contains(t, got, "ALTER VIEW [dbo].[v] AS SELECT 1;;", "stored text and its extra semicolon stay")
	require.Contains(t, got, "ALTER PROCEDURE [dbo].[p] AS SELECT 1;", "an ALTER header stays ALTER")
}

// TestMSSQLObjectDefinitionKeepsStoredText pins the single-object renderers to the
// stored text. The catalog's own renderers trim the extra semicolon and rewrite
// ALTER to CREATE.
func TestMSSQLObjectDefinitionKeepsStoredText(t *testing.T) {
	view, err := schema.GetViewDefinition(storepb.Engine_MSSQL, "dbo", &metadatapb.ViewMetadata{Name: "v", Definition: "CREATE VIEW [dbo].[v] AS SELECT 1;"})
	require.NoError(t, err)
	require.Equal(t, "CREATE VIEW [dbo].[v] AS SELECT 1;;\n\nGO\n\n", view)

	function, err := schema.GetFunctionDefinition(storepb.Engine_MSSQL, "dbo", &metadatapb.FunctionMetadata{Name: "f", Definition: "ALTER FUNCTION [dbo].[f]() RETURNS int AS BEGIN RETURN 1 END"})
	require.NoError(t, err)
	require.Equal(t, "ALTER FUNCTION [dbo].[f]() RETURNS int AS BEGIN RETURN 1 END\n\nGO\n\n", function)

	procedure, err := schema.GetProcedureDefinition(storepb.Engine_MSSQL, "dbo", &metadatapb.ProcedureMetadata{Name: "p", Definition: "CREATE PROCEDURE [dbo].[p] AS SELECT 1"})
	require.NoError(t, err)
	require.Equal(t, "CREATE PROCEDURE [dbo].[p] AS SELECT 1\n\nGO\n\n", procedure)
}
