package v1

import (
	"context"
	"strings"

	"connectrpc.com/connect"
	metadatapb "github.com/bytebase/omni/metadata"
	"github.com/pkg/errors"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/component/query"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/generated-go/v1/v1connect"
	"github.com/bytebase/bytebase/backend/store"
)

// DatabaseCatalogService implements the database catalog service.
type DatabaseCatalogService struct {
	v1connect.UnimplementedDatabaseCatalogServiceHandler
	store *store.Store
}

// NewDatabaseCatalogService creates a new DatabaseCatalogService.
func NewDatabaseCatalogService(store *store.Store) *DatabaseCatalogService {
	return &DatabaseCatalogService{
		store: store,
	}
}

func (s *DatabaseCatalogService) findDatabaseForResource(
	ctx context.Context,
	projectID *string,
	instanceID,
	databaseID string,
	showDeleted bool,
) (*store.DatabaseMessage, *store.InstanceMessage, error) {
	database, err := s.store.GetDatabase(ctx, &store.FindDatabaseMessage{
		Workspace:    common.GetWorkspaceIDFromContext(ctx),
		InstanceID:   &instanceID,
		DatabaseName: &databaseID,
		ShowDeleted:  showDeleted,
	})
	if err != nil || database == nil {
		return database, nil, err
	}
	instance, err := s.store.GetInstance(ctx, &store.FindInstanceMessage{
		Workspace:  common.GetWorkspaceIDFromContext(ctx),
		ResourceID: &instanceID,
	})
	if err != nil {
		return nil, nil, err
	}
	if instance == nil {
		return nil, nil, errors.Errorf("instance %q not found", instanceID)
	}
	if projectID == nil && instance.ProjectID != nil {
		return nil, nil, errors.Errorf("instance %q must be addressed through its project", instanceID)
	}
	if projectID != nil && (instance.ProjectID == nil || *projectID != *instance.ProjectID) {
		return nil, nil, errors.Errorf("project in database resource name does not own instance %q", instanceID)
	}
	return database, instance, nil
}

// GetDatabaseCatalog gets a database catalog.
func (s *DatabaseCatalogService) GetDatabaseCatalog(ctx context.Context, req *connect.Request[v1pb.GetDatabaseCatalogRequest]) (*connect.Response[v1pb.DatabaseCatalog], error) {
	projectID, instanceID, databaseID, err := common.GetDatabaseResourceNameWithSuffix(req.Msg.Name, common.CatalogSuffix)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.Wrapf(err, "failed to parse %q", req.Msg.Name))
	}
	database, instance, err := s.findDatabaseForResource(ctx, projectID, instanceID, databaseID, true)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrapf(err, "failed to get database"))
	}
	if database == nil {
		return nil, connect.NewError(connect.CodeNotFound, errors.Errorf("database %q not found", req.Msg.Name))
	}
	dbMetadata, err := s.store.GetDBSchema(ctx, &store.FindDBSchemaMessage{
		Workspace:    common.GetWorkspaceIDFromContext(ctx),
		InstanceID:   database.InstanceID,
		DatabaseName: database.DatabaseName,
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	if dbMetadata == nil {
		return connect.NewResponse(&v1pb.DatabaseCatalog{
			Name: formatDatabaseResourceName(instance, database) + common.CatalogSuffix,
		}), nil
	}

	return connect.NewResponse(convertDatabaseConfig(instance, database, dbMetadata.GetConfig())), nil
}

// UpdateDatabaseCatalog updates a database catalog.
func (s *DatabaseCatalogService) UpdateDatabaseCatalog(ctx context.Context, req *connect.Request[v1pb.UpdateDatabaseCatalogRequest]) (*connect.Response[v1pb.DatabaseCatalog], error) {
	projectID, instanceID, databaseID, err := common.GetDatabaseResourceNameWithSuffix(req.Msg.GetCatalog().GetName(), common.CatalogSuffix)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.Wrapf(err, "failed to parse %q", req.Msg.GetCatalog().GetName()))
	}
	database, instance, err := s.findDatabaseForResource(ctx, projectID, instanceID, databaseID, false)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrapf(err, "failed to get database"))
	}
	if database == nil {
		return nil, connect.NewError(connect.CodeNotFound, errors.Errorf("database %q not found", req.Msg.GetCatalog().GetName()))
	}

	dbMetadata, err := s.store.GetDBSchema(ctx, &store.FindDBSchemaMessage{
		Workspace:    common.GetWorkspaceIDFromContext(ctx),
		InstanceID:   database.InstanceID,
		DatabaseName: database.DatabaseName,
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	if dbMetadata == nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("database schema metadata not found"))
	}

	databaseConfig := convertDatabaseCatalog(req.Msg.GetCatalog())

	semanticTypesSetting, err := query.SemanticTypesSetting(ctx, s.store)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to get semantic types setting"))
	}

	if err := validateCatalogSchemaNames(databaseConfig, dbMetadata.GetProto()); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	if err := validateCatalogSemanticTypeIDs(databaseConfig, semanticTypesSetting); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}

	if err := s.store.UpdateDBSchema(ctx, database.InstanceID, database.DatabaseName, &store.UpdateDBSchemaMessage{Config: databaseConfig}); err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}

	return connect.NewResponse(convertDatabaseConfig(instance, database, databaseConfig)), nil
}

func convertDatabaseConfig(instance *store.InstanceMessage, database *store.DatabaseMessage, config *storepb.DatabaseConfig) *v1pb.DatabaseCatalog {
	c := &v1pb.DatabaseCatalog{
		Name: formatDatabaseResourceName(instance, database) + common.CatalogSuffix,
	}
	for _, sc := range config.Schemas {
		s := &v1pb.SchemaCatalog{Name: sc.Name}
		for _, tc := range sc.Tables {
			s.Tables = append(s.Tables, convertTableCatalog(tc))
		}
		c.Schemas = append(c.Schemas, s)
	}
	return c
}

func convertTableCatalog(t *storepb.TableCatalog) *v1pb.TableCatalog {
	tc := &v1pb.TableCatalog{
		Name: t.Name,
	}
	if t.ObjectSchema != nil && len(t.Columns) == 0 {
		tc.Kind = &v1pb.TableCatalog_ObjectSchema{ObjectSchema: convertStoreObjectSchema(t.ObjectSchema)}
	} else {
		var columns []*v1pb.ColumnCatalog
		for _, cc := range t.Columns {
			columns = append(columns, convertColumnCatalog(cc))
		}
		tc.Kind = &v1pb.TableCatalog_Columns_{Columns: &v1pb.TableCatalog_Columns{
			Columns: columns,
		}}
	}
	return tc
}

func convertColumnCatalog(c *storepb.ColumnCatalog) *v1pb.ColumnCatalog {
	return &v1pb.ColumnCatalog{
		Name:           c.Name,
		SemanticType:   c.SemanticType,
		Labels:         c.Labels,
		Classification: c.Classification,
		ObjectSchema:   convertStoreObjectSchema(c.ObjectSchema),
	}
}

func convertStoreObjectSchema(objectSchema *storepb.ObjectSchema) *v1pb.ObjectSchema {
	if objectSchema == nil {
		return nil
	}
	o := &v1pb.ObjectSchema{
		Type:         v1pb.ObjectSchema_Type(objectSchema.Type),
		SemanticType: objectSchema.SemanticType,
	}
	switch objectSchema.Kind.(type) {
	case *storepb.ObjectSchema_StructKind_:
		properties := make(map[string]*v1pb.ObjectSchema)
		for k, v := range objectSchema.GetStructKind().Properties {
			properties[k] = convertStoreObjectSchema(v)
		}
		o.Kind = &v1pb.ObjectSchema_StructKind_{
			StructKind: &v1pb.ObjectSchema_StructKind{Properties: properties},
		}
	case *storepb.ObjectSchema_ArrayKind_:
		o.Kind = &v1pb.ObjectSchema_ArrayKind_{
			ArrayKind: &v1pb.ObjectSchema_ArrayKind{
				Kind: convertStoreObjectSchema(objectSchema.GetArrayKind().GetKind()),
			},
		}
	default:
	}
	return o
}

func convertDatabaseCatalog(catalog *v1pb.DatabaseCatalog) *storepb.DatabaseConfig {
	c := &storepb.DatabaseConfig{}
	for _, sc := range catalog.Schemas {
		s := &storepb.SchemaCatalog{Name: sc.Name}
		for _, tc := range sc.Tables {
			s.Tables = append(s.Tables, convertV1TableCatalog(tc))
		}
		c.Schemas = append(c.Schemas, s)
	}
	return c
}

// validateCatalogSchemaNames rejects empty schema names for engines that use
// named schemas. Engines like Cassandra/MySQL where metadata has empty schema
// names are allowed through.
func validateCatalogSchemaNames(config *storepb.DatabaseConfig, metadata *metadatapb.DatabaseSchemaMetadata) error {
	if !hasEmptySchemaName(config.Schemas) {
		return nil
	}
	// Engines like Cassandra/MySQL legitimately use empty schema names.
	if metadata != nil && hasEmptySchemaName(metadata.Schemas) {
		return nil
	}
	return errors.Errorf("schema name must not be empty for database %v", strings.TrimSuffix(config.Name, common.CatalogSuffix))
}

func validateCatalogSemanticTypeIDs(config *storepb.DatabaseConfig, setting *storepb.SemanticTypeSetting) error {
	if config == nil {
		return nil
	}
	valid := make(map[string]bool, len(setting.GetTypes()))
	for _, st := range setting.GetTypes() {
		valid[st.Id] = true
	}
	checkID := func(id string) error {
		if id != "" && !valid[id] {
			return errors.Errorf("semantic type id %q not found", id)
		}
		return nil
	}
	var checkObject func(*storepb.ObjectSchema) error
	checkObject = func(obj *storepb.ObjectSchema) error {
		if obj == nil {
			return nil
		}
		if err := checkID(obj.SemanticType); err != nil {
			return err
		}
		for name, prop := range obj.GetStructKind().GetProperties() {
			if err := checkObject(prop); err != nil {
				return errors.Wrapf(err, "invalid semantic type for object property %q", name)
			}
		}
		if err := checkObject(obj.GetArrayKind().GetKind()); err != nil {
			return errors.Wrap(err, "invalid semantic type for array element")
		}
		return nil
	}
	for _, schema := range config.GetSchemas() {
		for _, table := range schema.GetTables() {
			for _, col := range table.GetColumns() {
				if err := checkID(col.GetSemanticType()); err != nil {
					return errors.Wrapf(err, "invalid semantic type for column %q", col.GetName())
				}
				if err := checkObject(col.GetObjectSchema()); err != nil {
					return errors.Wrapf(err, "invalid object schema for column %q", col.GetName())
				}
			}
			if err := checkObject(table.GetObjectSchema()); err != nil {
				return err
			}
		}
	}
	return nil
}

func hasEmptySchemaName[T interface{ GetName() string }](schemas []T) bool {
	for _, s := range schemas {
		if s.GetName() == "" {
			return true
		}
	}
	return false
}

func convertV1TableCatalog(t *v1pb.TableCatalog) *storepb.TableCatalog {
	tc := &storepb.TableCatalog{
		Name: t.Name,
	}
	if t.GetObjectSchema() != nil && len(t.GetColumns().GetColumns()) == 0 {
		tc.ObjectSchema = convertV1ObjectSchema(t.GetObjectSchema())
	} else {
		for _, cc := range t.GetColumns().GetColumns() {
			tc.Columns = append(tc.Columns, convertV1ColumnCatalog(cc))
		}
	}
	return tc
}

func convertV1ColumnCatalog(c *v1pb.ColumnCatalog) *storepb.ColumnCatalog {
	return &storepb.ColumnCatalog{
		Name:           c.Name,
		SemanticType:   c.SemanticType,
		Labels:         c.Labels,
		Classification: c.Classification,
		ObjectSchema:   convertV1ObjectSchema(c.GetObjectSchema()),
	}
}

func convertV1ObjectSchema(objectSchema *v1pb.ObjectSchema) *storepb.ObjectSchema {
	if objectSchema == nil {
		return nil
	}
	o := &storepb.ObjectSchema{
		Type:         storepb.ObjectSchema_Type(objectSchema.Type),
		SemanticType: objectSchema.SemanticType,
	}
	switch objectSchema.Kind.(type) {
	case *v1pb.ObjectSchema_StructKind_:
		properties := make(map[string]*storepb.ObjectSchema)
		for k, v := range objectSchema.GetStructKind().Properties {
			properties[k] = convertV1ObjectSchema(v)
		}
		o.Kind = &storepb.ObjectSchema_StructKind_{
			StructKind: &storepb.ObjectSchema_StructKind{Properties: properties},
		}
	case *v1pb.ObjectSchema_ArrayKind_:
		o.Kind = &storepb.ObjectSchema_ArrayKind_{
			ArrayKind: &storepb.ObjectSchema_ArrayKind{
				Kind: convertV1ObjectSchema(objectSchema.GetArrayKind().GetKind()),
			},
		}
	default:
	}
	return o
}
