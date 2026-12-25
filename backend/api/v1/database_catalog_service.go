package v1

import (
	"context"
	"strings"

	"connectrpc.com/connect/v2"
	"github.com/pkg/errors"
	"google.golang.org/protobuf/proto"

	metadatapb "github.com/bytebase/omni/metadata"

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
func (s *DatabaseCatalogService) GetDatabaseCatalog(ctx context.Context, req *v1pb.GetDatabaseCatalogRequest) (*v1pb.DatabaseCatalog, error) {
	projectID, instanceID, databaseID, err := common.GetDatabaseResourceNameWithSuffix(req.Name, common.CatalogSuffix)
	if err != nil {
		return nil, connect.Errorf(connect.CodeInvalidArgument, "failed to parse %q: %v", req.Name, err).WithCause(err)
	}
	database, instance, err := s.findDatabaseForResource(ctx, projectID, instanceID, databaseID, true)
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to get database: %v", err).WithCause(err)
	}
	if database == nil {
		return nil, connect.Errorf(connect.CodeNotFound, "database %q not found", req.Name)
	}
	dbMetadata, err := s.store.GetDBSchema(ctx, &store.FindDBSchemaMessage{
		Workspace:    common.GetWorkspaceIDFromContext(ctx),
		InstanceID:   database.InstanceID,
		DatabaseName: database.DatabaseName,
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err.Error()).WithCause(err)
	}
	if dbMetadata == nil {
		return &v1pb.DatabaseCatalog{
			Name: formatDatabaseResourceName(instance, database) + common.CatalogSuffix,
		}, nil
	}

	return convertDatabaseConfig(instance, database, dbMetadata.GetConfig()), nil
}

// UpdateDatabaseCatalog updates a database catalog.
func (s *DatabaseCatalogService) UpdateDatabaseCatalog(ctx context.Context, req *v1pb.UpdateDatabaseCatalogRequest) (*v1pb.DatabaseCatalog, error) {
	projectID, instanceID, databaseID, err := common.GetDatabaseResourceNameWithSuffix(req.GetCatalog().GetName(), common.CatalogSuffix)
	if err != nil {
		return nil, connect.Errorf(connect.CodeInvalidArgument, "failed to parse %q: %v", req.GetCatalog().GetName(), err).WithCause(err)
	}
	database, instance, err := s.findDatabaseForResource(ctx, projectID, instanceID, databaseID, false)
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to get database: %v", err).WithCause(err)
	}
	if database == nil {
		return nil, connect.Errorf(connect.CodeNotFound, "database %q not found", req.GetCatalog().GetName())
	}

	dbMetadata, err := s.store.GetDBSchema(ctx, &store.FindDBSchemaMessage{
		Workspace:    common.GetWorkspaceIDFromContext(ctx),
		InstanceID:   database.InstanceID,
		DatabaseName: database.DatabaseName,
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err.Error()).WithCause(err)
	}
	if dbMetadata == nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, "database schema metadata not found")
	}

	databaseConfig := convertDatabaseCatalog(req.GetCatalog())

	semanticTypesSetting, err := query.SemanticTypesSetting(ctx, s.store)
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to get semantic types setting: %v", err).WithCause(err)
	}

	if err := validateCatalogSchemaNames(databaseConfig, dbMetadata.GetProto()); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}
	checked := databaseConfig
	if mcpSession(ctx) {
		// An MCP request carries the whole catalog, so a type removed since must
		// not block the columns it does change.
		checked = withoutStoredSemanticTypes(databaseConfig, dbMetadata.GetConfig())
	}
	if err := validateCatalogSemanticTypeIDs(checked, semanticTypesSetting); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}

	if err := endOfChecks(ctx); err != nil {
		return nil, err
	}
	if err := s.store.UpdateDBSchema(ctx, database.InstanceID, database.DatabaseName, &store.UpdateDBSchemaMessage{
		Config: databaseConfig,
		ValidateReplaced: func(previous *storepb.DatabaseConfig) error {
			if !storedAsConfirmed(ctx, convertDatabaseConfig(instance, database, previous)) {
				return errStoredChangedSinceAsked()
			}
			return nil
		},
	}); err != nil {
		var connectErr *connect.Error
		if errors.As(err, &connectErr) {
			return nil, connectErr
		}
		return nil, connect.NewError(connect.CodeInternal, err.Error()).WithCause(err)
	}

	return convertDatabaseConfig(instance, database, databaseConfig), nil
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

// withoutStoredSemanticTypes returns config without the semantic types that
// stored has in the same place.
func withoutStoredSemanticTypes(config, stored *storepb.DatabaseConfig) *storepb.DatabaseConfig {
	storedTypes := map[string]string{}
	eachSemanticType(stored, func(path string, semanticType *string) { storedTypes[path] = *semanticType })
	changed := proto.CloneOf(config)
	eachSemanticType(changed, func(path string, semanticType *string) {
		if storedTypes[path] == *semanticType {
			*semanticType = ""
		}
	})
	return changed
}

// eachSemanticType calls visit with every column and nested property, and a path
// that tells it from the others.
func eachSemanticType(config *storepb.DatabaseConfig, visit func(path string, semanticType *string)) {
	var walk func(path string, object *storepb.ObjectSchema)
	walk = func(path string, object *storepb.ObjectSchema) {
		if object == nil {
			return
		}
		visit(path, &object.SemanticType)
		for name, property := range object.GetStructKind().GetProperties() {
			walk(path+"\x00."+name, property)
		}
		walk(path+"\x00[]", object.GetArrayKind().GetKind())
	}
	for _, schema := range config.GetSchemas() {
		for _, table := range schema.GetTables() {
			path := schema.GetName() + "\x00" + table.GetName()
			walk(path, table.GetObjectSchema())
			for _, column := range table.GetColumns() {
				visit(path+"\x00"+column.GetName(), &column.SemanticType)
				walk(path+"\x00"+column.GetName()+"\x00$", column.GetObjectSchema())
			}
		}
	}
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
