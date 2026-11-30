package omnicatalog

import (
	"testing"

	metadatapb "github.com/bytebase/omni/metadata"
	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/schema"
)

func TestDefinitionAdaptersAndRegistrations(t *testing.T) {
	require.Nil(t, ignoreTableScope(nil))
	require.Nil(t, ignoreObjectScope[string](nil))

	const testDefEngine = storepb.Engine(99901)
	schema.Register(schema.Engine{
		Definitions: MySQLFamilyDefinitions{
			Database: func(ctx schema.GetDefinitionContext, meta *metadatapb.DatabaseSchemaMetadata) (string, error) {
				if ctx.SDLFormat {
					return "sdl:" + meta.GetName(), nil
				}
				return "dump:" + meta.GetName(), nil
			},
			Table:     func(tbl *metadatapb.TableMetadata) (string, error) { return "table:" + tbl.GetName(), nil },
			View:      func(v *metadatapb.ViewMetadata) (string, error) { return "view:" + v.GetName(), nil },
			Function:  func(fn *metadatapb.FunctionMetadata) (string, error) { return "fn:" + fn.GetName(), nil },
			Procedure: func(p *metadatapb.ProcedureMetadata) (string, error) { return "proc:" + p.GetName(), nil },
		}.SchemaDefinitions(),
	}, testDefEngine)

	got, err := schema.GetDatabaseDefinition(testDefEngine, schema.GetDefinitionContext{SDLFormat: true}, &metadatapb.DatabaseSchemaMetadata{Name: "db"})
	require.NoError(t, err)
	require.Equal(t, "sdl:db", got)

	got, err = schema.GetTableDefinition(testDefEngine, "ignored", &metadatapb.TableMetadata{Name: "t"}, nil)
	require.NoError(t, err)
	require.Equal(t, "table:t", got)

	got, err = schema.GetViewDefinition(testDefEngine, "ignored", &metadatapb.ViewMetadata{Name: "v"})
	require.NoError(t, err)
	require.Equal(t, "view:v", got)

	got, err = schema.GetFunctionDefinition(testDefEngine, "ignored", &metadatapb.FunctionMetadata{Name: "f"})
	require.NoError(t, err)
	require.Equal(t, "fn:f", got)

	got, err = schema.GetProcedureDefinition(testDefEngine, "ignored", &metadatapb.ProcedureMetadata{Name: "p"})
	require.NoError(t, err)
	require.Equal(t, "proc:p", got)

	_, err = schema.GetSequenceDefinition(testDefEngine, "", &metadatapb.SequenceMetadata{Name: "s"})
	require.ErrorContains(t, err, "is not supported")
}
