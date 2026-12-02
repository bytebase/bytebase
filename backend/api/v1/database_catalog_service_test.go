package v1

import (
	"testing"

	metadatapb "github.com/bytebase/omni/metadata"
	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
)

func TestValidateCatalogSchemaNames(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		config   *storepb.DatabaseConfig
		metadata *metadatapb.DatabaseSchemaMetadata
		unsynced bool
		wantErr  bool
	}{
		{
			name: "named schemas pass",
			config: &storepb.DatabaseConfig{
				Schemas: []*storepb.SchemaCatalog{
					{Name: "public", Tables: []*storepb.TableCatalog{{Name: "users"}}},
				},
			},
			metadata: &metadatapb.DatabaseSchemaMetadata{
				Schemas: []*metadatapb.SchemaMetadata{
					{Name: "public", Tables: []*metadatapb.TableMetadata{{Name: "users"}}},
				},
			},
			wantErr: false,
		},
		{
			name: "empty schema rejected for named-schema engine",
			config: &storepb.DatabaseConfig{
				Schemas: []*storepb.SchemaCatalog{
					{Name: "", Tables: []*storepb.TableCatalog{{Name: "users"}}},
				},
			},
			metadata: &metadatapb.DatabaseSchemaMetadata{
				Schemas: []*metadatapb.SchemaMetadata{
					{Name: "public", Tables: []*metadatapb.TableMetadata{{Name: "users"}}},
				},
			},
			wantErr: true,
		},
		{
			name: "empty schema allowed when metadata has empty schema",
			config: &storepb.DatabaseConfig{
				Schemas: []*storepb.SchemaCatalog{
					{Name: "", Tables: []*storepb.TableCatalog{{Name: "users"}}},
				},
			},
			metadata: &metadatapb.DatabaseSchemaMetadata{
				Schemas: []*metadatapb.SchemaMetadata{
					{Name: "", Tables: []*metadatapb.TableMetadata{{Name: "users"}}},
				},
			},
			wantErr: false,
		},
		{
			name: "empty schema allowed before the first sync",
			config: &storepb.DatabaseConfig{
				Schemas: []*storepb.SchemaCatalog{
					{Name: "", Tables: []*storepb.TableCatalog{{Name: "users"}}},
				},
			},
			unsynced: true,
			wantErr:  false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := validateCatalogSchemaNames(tc.config, tc.metadata, !tc.unsynced)
			if tc.wantErr {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
			}
		})
	}
}
