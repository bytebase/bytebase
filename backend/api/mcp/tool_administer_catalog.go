package mcp

import (
	"context"
	"fmt"
	"slices"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"

	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/generated-go/v1/v1connect"
)

// mergedCatalogRequest returns the update of a database catalog that applies
// what body names to the stored catalog. The API replaces the whole catalog, so
// a column the agent did not mention would lose its semantic type and stop being
// masked. It reads body as sent: once decoded, a field left out and an empty one
// look the same.
func (s *Server) mergedCatalogRequest(ctx context.Context, request *v1pb.UpdateDatabaseCatalogRequest, body map[string]any) (*v1pb.UpdateDatabaseCatalogRequest, error) {
	stored := &v1pb.DatabaseCatalog{}
	if err := s.readAPI(ctx, v1connect.DatabaseCatalogServiceGetDatabaseCatalogProcedure, map[string]any{"name": request.GetCatalog().GetName()}, stored); err != nil {
		return nil, err
	}
	sent := sentObject(body, "catalog")
	for i, schema := range request.GetCatalog().GetSchemas() {
		j := slices.IndexFunc(stored.Schemas, func(s *v1pb.SchemaCatalog) bool { return s.GetName() == schema.GetName() })
		if j < 0 {
			stored.Schemas = append(stored.Schemas, schema)
			continue
		}
		tables := sentList(sentItem(sent, "schemas", i), "tables")
		for k, table := range schema.GetTables() {
			if err := mergeTable(stored.Schemas[j], table, tables[k]); err != nil {
				return nil, err
			}
		}
	}
	return &v1pb.UpdateDatabaseCatalogRequest{Catalog: stored}, nil
}

func mergeTable(schema *v1pb.SchemaCatalog, table *v1pb.TableCatalog, sent map[string]any) error {
	i := slices.IndexFunc(schema.Tables, func(t *v1pb.TableCatalog) bool { return t.GetName() == table.GetName() })
	if i < 0 {
		schema.Tables = append(schema.Tables, table)
		return nil
	}
	stored := schema.Tables[i]
	name := table.GetName()
	if schema.GetName() != "" {
		name = schema.GetName() + "." + name
	}
	switch kind := table.GetKind().(type) {
	case *v1pb.TableCatalog_Columns_:
		if stored.GetObjectSchema() != nil {
			return &toolError{
				Code:       "INVALID_REQUEST",
				Message:    fmt.Sprintf("table %q has an object schema, and the request lists columns for it", name),
				Suggestion: "send the table's objectSchema instead",
			}
		}
		if stored.GetColumns() == nil {
			stored.Kind = &v1pb.TableCatalog_Columns_{Columns: &v1pb.TableCatalog_Columns{}}
		}
		columns := sentList(sentObject(sent, "columns"), "columns")
		for k, column := range kind.Columns.GetColumns() {
			mergeColumn(stored.GetColumns(), column, columns[k])
		}
	case *v1pb.TableCatalog_ObjectSchema:
		if len(stored.GetColumns().GetColumns()) > 0 {
			return &toolError{
				Code:       "INVALID_REQUEST",
				Message:    fmt.Sprintf("table %q lists columns, and the request sends an object schema for it", name),
				Suggestion: "send the table's columns instead",
			}
		}
		if stored.GetObjectSchema() == nil {
			stored.Kind = kind
			return nil
		}
		mergeObject(stored.GetObjectSchema(), kind.ObjectSchema, sentObject(sent, "object_schema"))
	default:
	}
	return nil
}

func mergeColumn(columns *v1pb.TableCatalog_Columns, column *v1pb.ColumnCatalog, sent map[string]any) {
	i := slices.IndexFunc(columns.Columns, func(c *v1pb.ColumnCatalog) bool { return c.GetName() == column.GetName() })
	if i < 0 {
		columns.Columns = append(columns.Columns, column)
		return
	}
	stored := columns.Columns[i]
	mergeScalar(stored, column, sent, "semantic_type")
	mergeScalar(stored, column, sent, "classification")
	switch {
	case !isSent(sent, "object_schema"):
	case column.GetObjectSchema() == nil || stored.GetObjectSchema() == nil:
		stored.ObjectSchema = column.GetObjectSchema()
	default:
		mergeObject(stored.GetObjectSchema(), column.GetObjectSchema(), sentObject(sent, "object_schema"))
	}
}

func mergeObject(stored, object *v1pb.ObjectSchema, sent map[string]any) {
	mergeScalar(stored, object, sent, "type")
	mergeScalar(stored, object, sent, "semantic_type")
	switch kind := object.GetKind().(type) {
	case *v1pb.ObjectSchema_StructKind_:
		properties := stored.GetStructKind().GetProperties()
		if properties == nil {
			stored.Kind = kind
			return
		}
		sentProperties := sentObject(sentObject(sent, "struct_kind"), "properties")
		for name, property := range kind.StructKind.GetProperties() {
			if properties[name] == nil {
				properties[name] = property
				continue
			}
			mergeObject(properties[name], property, sentObject(sentProperties, name))
		}
	case *v1pb.ObjectSchema_ArrayKind_:
		element := stored.GetArrayKind().GetKind()
		if element == nil {
			stored.Kind = kind
			return
		}
		if kind.ArrayKind.GetKind() != nil {
			mergeObject(element, kind.ArrayKind.GetKind(), sentObject(sentObject(sent, "array_kind"), "kind"))
		}
	default:
	}
}

// mergeScalar copies the field from one message to another of its type when the
// agent sent it, empty or not.
func mergeScalar(to, from proto.Message, sent map[string]any, field protoreflect.Name) {
	if isSent(sent, string(field)) {
		descriptor := to.ProtoReflect().Descriptor().Fields().ByName(field)
		to.ProtoReflect().Set(descriptor, from.ProtoReflect().Get(descriptor))
	}
}

// sentValue returns what body has for a field, which JSON may name in either
// case.
func sentValue(body map[string]any, field string) (any, bool) {
	if value, ok := body[field]; ok {
		return value, true
	}
	value, ok := body[camelCaseField(field)]
	return value, ok
}

func isSent(body map[string]any, field string) bool {
	_, ok := sentValue(body, field)
	return ok
}

func sentObject(body map[string]any, field string) map[string]any {
	value, _ := sentValue(body, field)
	return asObject(value)
}

// asObject returns value when it is a JSON object, and none otherwise.
func asObject(value any) map[string]any {
	object, ok := value.(map[string]any)
	if !ok {
		return nil
	}
	return object
}

func sentList(body map[string]any, field string) []map[string]any {
	value, _ := sentValue(body, field)
	list, ok := value.([]any)
	if !ok {
		return nil
	}
	objects := make([]map[string]any, len(list))
	for i, item := range list {
		objects[i] = asObject(item)
	}
	return objects
}

func sentItem(body map[string]any, field string, i int) map[string]any {
	return sentList(body, field)[i]
}

func camelCaseField(field string) string {
	return snakeCaseWord.ReplaceAllStringFunc(field, func(word string) string { return string(word[1] - 'a' + 'A') })
}
