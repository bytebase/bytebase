package v1

import (
	"context"
	"strings"

	"connectrpc.com/connect"
	metadatapb "github.com/bytebase/omni/metadata"
	"github.com/pkg/errors"

	"github.com/bytebase/bytebase/backend/common"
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

	databaseConfig := convertDatabaseCatalog(req.Msg.GetCatalog())

	catalogTags, err := s.store.GetCatalogTagSetting(ctx, common.GetWorkspaceIDFromContext(ctx))
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to get catalog tag setting"))
	}

	var metadata *metadatapb.DatabaseSchemaMetadata
	synced := false
	if dbMetadata != nil {
		metadata, synced = dbMetadata.GetProto(), dbMetadata.IsSynced()
	}
	if err := validateCatalogSchemaNames(databaseConfig, metadata, synced); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	if err := validateCatalogTags(databaseConfig, catalogTags); err != nil {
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
		Tags: convertStoreTags(config.GetTags()),
	}
	for _, sc := range config.GetSchemas() {
		s := &v1pb.SchemaCatalog{Name: sc.Name, Tags: convertStoreTags(sc.GetTags())}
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
		Tags: convertStoreTags(t.GetTags()),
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
		Name:         c.Name,
		Labels:       c.Labels,
		Tags:         convertStoreTags(c.GetTags()),
		ObjectSchema: convertStoreObjectSchema(c.ObjectSchema),
	}
}

func convertStoreTags(tags map[string]*storepb.TagValue) map[string]*v1pb.TagValue {
	if len(tags) == 0 {
		return nil
	}
	result := make(map[string]*v1pb.TagValue, len(tags))
	for key, value := range tags {
		switch v := value.GetValue().(type) {
		case *storepb.TagValue_StringValue:
			result[key] = &v1pb.TagValue{Value: &v1pb.TagValue_StringValue{StringValue: v.StringValue}}
		case *storepb.TagValue_IntValue:
			result[key] = &v1pb.TagValue{Value: &v1pb.TagValue_IntValue{IntValue: v.IntValue}}
		default:
		}
	}
	return result
}

func convertV1Tags(tags map[string]*v1pb.TagValue) map[string]*storepb.TagValue {
	if len(tags) == 0 {
		return nil
	}
	result := make(map[string]*storepb.TagValue, len(tags))
	for key, value := range tags {
		switch v := value.GetValue().(type) {
		case *v1pb.TagValue_StringValue:
			result[key] = &storepb.TagValue{Value: &storepb.TagValue_StringValue{StringValue: v.StringValue}}
		case *v1pb.TagValue_IntValue:
			result[key] = &storepb.TagValue{Value: &storepb.TagValue_IntValue{IntValue: v.IntValue}}
		default:
			// An unset value fails validation instead of reading as untagged.
			result[key] = &storepb.TagValue{}
		}
	}
	return result
}

func convertStoreObjectSchema(objectSchema *storepb.ObjectSchema) *v1pb.ObjectSchema {
	if objectSchema == nil {
		return nil
	}
	o := &v1pb.ObjectSchema{}
	switch objectSchema.Type {
	case storepb.ObjectSchema_STRING:
		o.Type = v1pb.ObjectSchema_STRING
	case storepb.ObjectSchema_NUMBER:
		o.Type = v1pb.ObjectSchema_NUMBER
	case storepb.ObjectSchema_BOOLEAN:
		o.Type = v1pb.ObjectSchema_BOOLEAN
	case storepb.ObjectSchema_OBJECT:
		o.Type = v1pb.ObjectSchema_OBJECT
	case storepb.ObjectSchema_ARRAY:
		o.Type = v1pb.ObjectSchema_ARRAY
	default:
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
	o.SemanticType = objectSchema.SemanticType
	return o
}

func convertDatabaseCatalog(catalog *v1pb.DatabaseCatalog) *storepb.DatabaseConfig {
	c := &storepb.DatabaseConfig{Tags: convertV1Tags(catalog.GetTags())}
	for _, sc := range catalog.Schemas {
		s := &storepb.SchemaCatalog{Name: sc.Name, Tags: convertV1Tags(sc.GetTags())}
		for _, tc := range sc.Tables {
			s.Tables = append(s.Tables, convertV1TableCatalog(tc))
		}
		c.Schemas = append(c.Schemas, s)
	}
	return c
}

// validateCatalogSchemaNames rejects empty schema names for engines that use
// named schemas. Engines like Cassandra/MySQL, whose synced metadata has one
// schema with an empty name, are allowed through. Before the first sync the
// engine's convention is unknown, so any name is accepted.
func validateCatalogSchemaNames(config *storepb.DatabaseConfig, metadata *metadatapb.DatabaseSchemaMetadata, synced bool) error {
	if !hasEmptySchemaName(config.Schemas) {
		return nil
	}
	if !synced || hasEmptySchemaName(metadata.GetSchemas()) {
		return nil
	}
	return errors.Errorf("schema name must not be empty for database %v", strings.TrimSuffix(config.Name, common.CatalogSuffix))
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
		Tags: convertV1Tags(t.GetTags()),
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
		Name:         c.Name,
		Labels:       c.Labels,
		Tags:         convertV1Tags(c.GetTags()),
		ObjectSchema: convertV1ObjectSchema(c.GetObjectSchema()),
	}
}

func convertV1ObjectSchema(objectSchema *v1pb.ObjectSchema) *storepb.ObjectSchema {
	if objectSchema == nil {
		return nil
	}
	o := &storepb.ObjectSchema{}
	switch objectSchema.Type {
	case v1pb.ObjectSchema_STRING:
		o.Type = storepb.ObjectSchema_STRING
	case v1pb.ObjectSchema_NUMBER:
		o.Type = storepb.ObjectSchema_NUMBER
	case v1pb.ObjectSchema_BOOLEAN:
		o.Type = storepb.ObjectSchema_BOOLEAN
	case v1pb.ObjectSchema_OBJECT:
		o.Type = storepb.ObjectSchema_OBJECT
	case v1pb.ObjectSchema_ARRAY:
		o.Type = storepb.ObjectSchema_ARRAY
	default:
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
	o.SemanticType = objectSchema.SemanticType
	return o
}
