package v1

import (
	"context"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"github.com/stretchr/testify/require"

	metadatapb "github.com/bytebase/omni/metadata"

	"github.com/bytebase/bytebase/backend/api/auth"
	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/component/masker"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/generated-go/v1/v1connect"
	"github.com/bytebase/bytebase/backend/store"
)

func TestValidateCatalogSchemaNames(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		config   *storepb.DatabaseConfig
		metadata *metadatapb.DatabaseSchemaMetadata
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
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := validateCatalogSchemaNames(tc.config, tc.metadata)
			if tc.wantErr {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
			}
		})
	}
}

func TestValidateCatalogSemanticTypeIDs(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		config  *storepb.DatabaseConfig
		setting *storepb.SemanticTypeSetting
		wantErr string
	}{
		{
			name: "empty semantic type allowed",
			config: &storepb.DatabaseConfig{
				Schemas: []*storepb.SchemaCatalog{{
					Name: "public",
					Tables: []*storepb.TableCatalog{{
						Name:    "users",
						Columns: []*storepb.ColumnCatalog{{Name: "email"}},
					}},
				}},
			},
			setting: &storepb.SemanticTypeSetting{},
		},
		{
			name: "known column semantic type passes",
			config: &storepb.DatabaseConfig{
				Schemas: []*storepb.SchemaCatalog{{
					Name: "public",
					Tables: []*storepb.TableCatalog{{
						Name:    "users",
						Columns: []*storepb.ColumnCatalog{{Name: "email", SemanticType: "email"}},
					}},
				}},
			},
			setting: &storepb.SemanticTypeSetting{
				Types: []*storepb.SemanticTypeSetting_SemanticType{{Id: "email"}},
			},
		},
		{
			name: "built-in semantic types pass without workspace configuration",
			config: &storepb.DatabaseConfig{
				Schemas: []*storepb.SchemaCatalog{{
					Name: "public",
					Tables: []*storepb.TableCatalog{{
						Name: "users",
						Columns: []*storepb.ColumnCatalog{
							{Name: "email", SemanticType: masker.DefaultSemanticTypeID},
							{Name: "phone", SemanticType: masker.DefaultPartialSemanticTypeID},
						},
					}},
				}},
			},
			setting: &storepb.SemanticTypeSetting{Types: masker.WithBuiltinSemanticTypes(nil)},
		},
		{
			name: "unknown column semantic type rejected",
			config: &storepb.DatabaseConfig{
				Schemas: []*storepb.SchemaCatalog{{
					Name: "public",
					Tables: []*storepb.TableCatalog{{
						Name:    "users",
						Columns: []*storepb.ColumnCatalog{{Name: "email", SemanticType: "missing"}},
					}},
				}},
			},
			setting: &storepb.SemanticTypeSetting{
				Types: []*storepb.SemanticTypeSetting_SemanticType{{Id: "email"}},
			},
			wantErr: "invalid semantic type for column \"email\": semantic type id \"missing\" not found",
		},
		{
			name: "nested object semantic type rejected",
			config: &storepb.DatabaseConfig{
				Schemas: []*storepb.SchemaCatalog{{
					Name: "public",
					Tables: []*storepb.TableCatalog{{
						Name: "events",
						Columns: []*storepb.ColumnCatalog{{
							Name: "payload",
							ObjectSchema: &storepb.ObjectSchema{
								Type: storepb.ObjectSchema_OBJECT,
								Kind: &storepb.ObjectSchema_StructKind_{
									StructKind: &storepb.ObjectSchema_StructKind{
										Properties: map[string]*storepb.ObjectSchema{
											"email": {Type: storepb.ObjectSchema_STRING, SemanticType: "missing"},
										},
									},
								},
							},
						}},
					}},
				}},
			},
			setting: &storepb.SemanticTypeSetting{
				Types: []*storepb.SemanticTypeSetting_SemanticType{{Id: "email"}},
			},
			wantErr: "invalid object schema for column \"payload\": invalid semantic type for object property \"email\": semantic type id \"missing\" not found",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := validateCatalogSemanticTypeIDs(tc.config, tc.setting)
			if tc.wantErr != "" {
				require.EqualError(t, err, tc.wantErr)
				return
			}
			require.NoError(t, err)
		})
	}
}

func TestUpdateDatabaseCatalogOverMCP(t *testing.T) {
	t.Parallel()
	ctx, stores := newDatabaseBatchFixture(t)
	columns := func(columns ...*storepb.ColumnCatalog) *storepb.DatabaseConfig {
		return &storepb.DatabaseConfig{Schemas: []*storepb.SchemaCatalog{{Name: "public", Tables: []*storepb.TableCatalog{{Name: "people", Columns: columns}}}}}
	}
	_, err := stores.UpsertDBSchema(ctx, "prod", "app", &metadatapb.DatabaseSchemaMetadata{Name: "app", Schemas: []*metadatapb.SchemaMetadata{{Name: "public"}}}, nil, time.Now())
	require.NoError(t, err)
	save := func(config *storepb.DatabaseConfig) {
		require.NoError(t, stores.UpdateDBSchema(ctx, "prod", "app", &store.UpdateDBSchemaMessage{Config: config}))
	}
	service := NewDatabaseCatalogService(stores)
	mcpCtx := context.WithValue(ctx, common.AuthContextKey, &common.AuthContext{DelegatedGrant: &common.DelegatedGrant{}})
	catalog := func() *v1pb.DatabaseCatalog {
		response, err := service.GetDatabaseCatalog(ctx, &v1pb.GetDatabaseCatalogRequest{Name: prodApp + "/catalog"})
		require.NoError(t, err)
		return response
	}
	update := func(ctx context.Context, catalog *v1pb.DatabaseCatalog) error {
		_, err := service.UpdateDatabaseCatalog(ctx, &v1pb.UpdateDatabaseCatalogRequest{Catalog: catalog})
		return err
	}

	// The semantic type "removed" no longer exists.
	save(columns(&storepb.ColumnCatalog{Name: "email", SemanticType: "removed"}, &storepb.ColumnCatalog{Name: "phone"}))
	asked := catalog()
	request := catalog()
	people := request.GetSchemas()[0].GetTables()[0].GetColumns().GetColumns()
	people[1].SemanticType = masker.PhoneSemanticTypeID
	require.ErrorContains(t, update(ctx, request), `semantic type id "removed" not found`)
	require.NoError(t, update(mcpCtx, request), "an MCP request is checked only for what it sets")

	people[1].SemanticType = "removed"
	require.ErrorContains(t, update(mcpCtx, request), `semantic type id "removed" not found`)

	people[1].SemanticType = ""
	confirmed := auth.WithMCPConfirmedDecision(mcpCtx, auth.MCPConfirmedDecision{
		Procedure: v1connect.DatabaseCatalogServiceUpdateDatabaseCatalogProcedure,
		Request:   auth.MCPRequestDigest(&v1pb.UpdateDatabaseCatalogRequest{Catalog: request}),
		Digest:    auth.MCPValueDigest(asked),
	})
	err = update(confirmed, request)
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err), err)
	require.Equal(t, masker.PhoneSemanticTypeID, catalog().GetSchemas()[0].GetTables()[0].GetColumns().GetColumns()[1].GetSemanticType(), "the change made since stands")

	save(columns(&storepb.ColumnCatalog{Name: "email", SemanticType: "removed"}, &storepb.ColumnCatalog{Name: "phone"}))
	require.NoError(t, update(confirmed, request))
}
