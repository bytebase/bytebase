package v1

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/pkg/errors"
	"google.golang.org/protobuf/proto"

	"github.com/bytebase/bytebase/backend/component/masker"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/store"
)

// catalogTagSettingFromRequest validates an UpdateSetting value for
// settings/CATALOG_TAGS and returns what to store. Built-in semantic types may
// be sent back unchanged; they are never stored.
func catalogTagSettingFromRequest(v1Setting *v1pb.CatalogTagSetting) (*storepb.CatalogTagSetting, error) {
	builtins := make(map[string]*storepb.CatalogTagSetting_SemanticType)
	for _, semanticType := range masker.BuiltinSemanticTypes() {
		builtins[semanticType.GetId()] = semanticType
	}

	result := &storepb.CatalogTagSetting{}
	seenTypes := make(map[string]bool)
	for _, semanticType := range v1Setting.GetSemanticTypes() {
		id := semanticType.GetId()
		if id == "" {
			return nil, errors.New("semantic type id must not be empty")
		}
		if seenTypes[id] {
			return nil, errors.Errorf("duplicate semantic type id %q", id)
		}
		seenTypes[id] = true
		stored := &storepb.CatalogTagSetting_SemanticType{
			Id:          id,
			Title:       semanticType.GetTitle(),
			Description: semanticType.GetDescription(),
			Icon:        semanticType.GetIcon(),
		}
		if masker.IsBuiltinSemanticTypeID(id) {
			builtin, ok := builtins[id]
			if !ok {
				return nil, errors.Errorf("semantic type id %q uses the reserved %q prefix", id, masker.BuiltinTagPrefix)
			}
			if !proto.Equal(builtin, stored) {
				return nil, errors.Errorf("built-in semantic type %q is read-only", id)
			}
			continue
		}
		if stored.Title == "" {
			return nil, errors.Errorf("semantic type %q must have a title", id)
		}
		result.SemanticTypes = append(result.SemanticTypes, stored)
	}

	seenLevels := make(map[int32]bool)
	for _, level := range v1Setting.GetLevels() {
		if seenLevels[level.GetLevel()] {
			return nil, errors.Errorf("duplicate level %d", level.GetLevel())
		}
		seenLevels[level.GetLevel()] = true
		if level.GetTitle() == "" {
			return nil, errors.Errorf("level %d must have a title", level.GetLevel())
		}
		result.Levels = append(result.Levels, &storepb.CatalogTagSetting_Level{Level: level.GetLevel(), Title: level.GetTitle()})
	}
	for i := 1; i <= len(result.Levels); i++ {
		if !seenLevels[int32(i)] {
			return nil, errors.Errorf("levels must be consecutive integers starting from 1, missing level %d", i)
		}
	}
	slices.SortFunc(result.Levels, func(a, b *storepb.CatalogTagSetting_Level) int { return int(a.GetLevel() - b.GetLevel()) })

	seenKeys := make(map[string]bool)
	for _, tag := range v1Setting.GetCustomTags() {
		key := tag.GetKey()
		if !masker.IsValidCustomTagKey(key) {
			return nil, errors.Errorf("custom tag key %q must be non-empty, contain no \".\", and not be %q", key, "bb")
		}
		if seenKeys[key] {
			return nil, errors.Errorf("duplicate custom tag key %q", key)
		}
		seenKeys[key] = true
		if len(tag.GetAllowedValues()) == 0 {
			return nil, errors.Errorf("custom tag %q must have at least one allowed value", key)
		}
		seenValues := make(map[string]bool)
		for _, value := range tag.GetAllowedValues() {
			if value == "" {
				return nil, errors.Errorf("custom tag %q has an empty allowed value", key)
			}
			if seenValues[value] {
				return nil, errors.Errorf("custom tag %q has duplicate allowed value %q", key, value)
			}
			seenValues[value] = true
		}
		result.CustomTags = append(result.CustomTags, &storepb.CatalogTagSetting_CustomTag{
			Key:           key,
			Title:         tag.GetTitle(),
			AllowedValues: slices.Clone(tag.GetAllowedValues()),
		})
	}
	return result, nil
}

// removedCatalogTags lists the definitions that next drops from prev, as the
// tag values a database catalog would attach for them.
type removedCatalogTags struct {
	semanticTypes map[string]bool
	levels        map[int32]bool
	// customValues maps a custom tag key to its dropped values; a nil set means
	// the whole tag is dropped.
	customValues map[string]map[string]bool
}

func diffCatalogTags(prev, next *storepb.CatalogTagSetting) *removedCatalogTags {
	removed := &removedCatalogTags{
		semanticTypes: make(map[string]bool),
		levels:        make(map[int32]bool),
		customValues:  make(map[string]map[string]bool),
	}
	nextTypes := make(map[string]bool)
	for _, semanticType := range next.GetSemanticTypes() {
		nextTypes[semanticType.GetId()] = true
	}
	for _, semanticType := range prev.GetSemanticTypes() {
		if !nextTypes[semanticType.GetId()] {
			removed.semanticTypes[semanticType.GetId()] = true
		}
	}
	for level := int32(len(next.GetLevels())) + 1; level <= int32(len(prev.GetLevels())); level++ {
		removed.levels[level] = true
	}
	nextTags := make(map[string]*storepb.CatalogTagSetting_CustomTag)
	for _, tag := range next.GetCustomTags() {
		nextTags[tag.GetKey()] = tag
	}
	for _, tag := range prev.GetCustomTags() {
		nextTag, ok := nextTags[tag.GetKey()]
		if !ok {
			removed.customValues[tag.GetKey()] = nil
			continue
		}
		for _, value := range tag.GetAllowedValues() {
			if !slices.Contains(nextTag.GetAllowedValues(), value) {
				if removed.customValues[tag.GetKey()] == nil {
					removed.customValues[tag.GetKey()] = make(map[string]bool)
				}
				removed.customValues[tag.GetKey()][value] = true
			}
		}
	}
	return removed
}

func (r *removedCatalogTags) empty() bool {
	return len(r.semanticTypes) == 0 && len(r.levels) == 0 && len(r.customValues) == 0
}

// inUse adds to used a description of each removed definition that config
// still attaches.
func (r *removedCatalogTags) inUse(config *storepb.DatabaseConfig, used map[string]bool) {
	checkTags := func(tags map[string]*storepb.TagValue) {
		for key, value := range tags {
			switch key {
			case masker.SemanticTypeTagKey:
				if r.semanticTypes[value.GetStringValue()] {
					used[fmt.Sprintf("semantic type %q", value.GetStringValue())] = true
				}
			case masker.LevelTagKey:
				if r.levels[value.GetIntValue()] {
					used[fmt.Sprintf("level %d", value.GetIntValue())] = true
				}
			default:
				values, ok := r.customValues[key]
				if !ok {
					continue
				}
				if values == nil {
					used[fmt.Sprintf("custom tag %q", key)] = true
				} else if values[value.GetStringValue()] {
					used[fmt.Sprintf("custom tag %q value %q", key, value.GetStringValue())] = true
				}
			}
		}
	}
	var checkObjectSchema func(*storepb.ObjectSchema)
	checkObjectSchema = func(objectSchema *storepb.ObjectSchema) {
		if objectSchema == nil {
			return
		}
		if r.semanticTypes[objectSchema.GetSemanticType()] {
			used[fmt.Sprintf("semantic type %q", objectSchema.GetSemanticType())] = true
		}
		for _, child := range objectSchema.GetStructKind().GetProperties() {
			checkObjectSchema(child)
		}
		checkObjectSchema(objectSchema.GetArrayKind().GetKind())
	}
	checkTags(config.GetTags())
	for _, schema := range config.GetSchemas() {
		checkTags(schema.GetTags())
		for _, table := range schema.GetTables() {
			checkTags(table.GetTags())
			checkObjectSchema(table.GetObjectSchema())
			for _, column := range table.GetColumns() {
				checkTags(column.GetTags())
				checkObjectSchema(column.GetObjectSchema())
			}
		}
	}
}

// checkCatalogTagsNotInUse refuses an update that drops a definition some
// database catalog in the workspace still attaches. Catalog updates validate
// against the setting alone, so a dropped level would otherwise linger in a
// catalog where masking rules no longer expect it.
func checkCatalogTagsNotInUse(ctx context.Context, stores *store.Store, workspaceID string, prev, next *storepb.CatalogTagSetting) error {
	removed := diffCatalogTags(prev, next)
	if removed.empty() {
		return nil
	}
	used := make(map[string]bool)
	if err := stores.ForEachDatabaseConfig(ctx, workspaceID, func(config *storepb.DatabaseConfig) {
		removed.inUse(config, used)
	}); err != nil {
		return err
	}
	if len(used) == 0 {
		return nil
	}
	descriptions := make([]string, 0, len(used))
	for description := range used {
		descriptions = append(descriptions, description)
	}
	slices.Sort(descriptions)
	return &catalogTagInUseError{descriptions: descriptions}
}

type catalogTagInUseError struct {
	descriptions []string
}

func (e *catalogTagInUseError) Error() string {
	return "cannot remove tag definitions still attached in database catalogs: " + strings.Join(e.descriptions, ", ")
}

// validateCatalogTags checks every tag a database catalog attaches against the
// workspace's tag definitions.
func validateCatalogTags(config *storepb.DatabaseConfig, setting *storepb.CatalogTagSetting) error {
	semanticTypes := make(map[string]bool)
	for _, semanticType := range masker.WithBuiltinSemanticTypes(setting.GetSemanticTypes()) {
		semanticTypes[semanticType.GetId()] = true
	}
	customTags := make(map[string]*storepb.CatalogTagSetting_CustomTag)
	for _, tag := range setting.GetCustomTags() {
		customTags[tag.GetKey()] = tag
	}
	maxLevel := int32(len(setting.GetLevels()))

	checkTags := func(scope string, tags map[string]*storepb.TagValue, isColumn bool) error {
		for key, value := range tags {
			switch key {
			case masker.SemanticTypeTagKey:
				if !isColumn {
					return errors.Errorf("%s: tag %q attaches to columns only", scope, key)
				}
				id, ok := value.GetValue().(*storepb.TagValue_StringValue)
				if !ok || !semanticTypes[id.StringValue] {
					return errors.Errorf("%s: tag %q must be a defined semantic type ID", scope, key)
				}
			case masker.LevelTagKey:
				if maxLevel == 0 {
					return errors.Errorf("%s: tag %q cannot be set because no sensitivity levels are defined", scope, key)
				}
				level, ok := value.GetValue().(*storepb.TagValue_IntValue)
				if !ok || level.IntValue < 1 || level.IntValue > maxLevel {
					return errors.Errorf("%s: tag %q must be an integer level between 1 and %d", scope, key, maxLevel)
				}
			default:
				tag, ok := customTags[key]
				if !ok {
					return errors.Errorf("%s: tag %q is not defined in settings/CATALOG_TAGS", scope, key)
				}
				s, ok := value.GetValue().(*storepb.TagValue_StringValue)
				if !ok || !slices.Contains(tag.GetAllowedValues(), s.StringValue) {
					return errors.Errorf("%s: tag %q must be one of its allowed values", scope, key)
				}
			}
		}
		return nil
	}
	var checkObjectSchema func(scope string, objectSchema *storepb.ObjectSchema) error
	checkObjectSchema = func(scope string, objectSchema *storepb.ObjectSchema) error {
		if objectSchema == nil {
			return nil
		}
		if id := objectSchema.GetSemanticType(); id != "" && !semanticTypes[id] {
			return errors.Errorf("%s: semantic type %q is not defined", scope, id)
		}
		for _, child := range objectSchema.GetStructKind().GetProperties() {
			if err := checkObjectSchema(scope, child); err != nil {
				return err
			}
		}
		return checkObjectSchema(scope, objectSchema.GetArrayKind().GetKind())
	}

	if err := checkTags("database", config.GetTags(), false); err != nil {
		return err
	}
	for _, schema := range config.GetSchemas() {
		schemaScope := "schema " + schema.GetName()
		if err := checkTags(schemaScope, schema.GetTags(), false); err != nil {
			return err
		}
		for _, table := range schema.GetTables() {
			tableScope := "table " + table.GetName()
			if err := checkTags(tableScope, table.GetTags(), false); err != nil {
				return err
			}
			if err := checkObjectSchema(tableScope, table.GetObjectSchema()); err != nil {
				return err
			}
			for _, column := range table.GetColumns() {
				columnScope := "column " + table.GetName() + "." + column.GetName()
				if err := checkTags(columnScope, column.GetTags(), true); err != nil {
					return err
				}
				if err := checkObjectSchema(columnScope, column.GetObjectSchema()); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func convertToV1CatalogTagSetting(setting *storepb.CatalogTagSetting) *v1pb.CatalogTagSetting {
	result := &v1pb.CatalogTagSetting{}
	for _, semanticType := range masker.WithBuiltinSemanticTypes(setting.GetSemanticTypes()) {
		result.SemanticTypes = append(result.SemanticTypes, &v1pb.CatalogTagSetting_SemanticType{
			Id:          semanticType.GetId(),
			Title:       semanticType.GetTitle(),
			Description: semanticType.GetDescription(),
			Icon:        semanticType.GetIcon(),
		})
	}
	for _, level := range setting.GetLevels() {
		result.Levels = append(result.Levels, &v1pb.CatalogTagSetting_Level{Level: level.GetLevel(), Title: level.GetTitle()})
	}
	for _, tag := range setting.GetCustomTags() {
		result.CustomTags = append(result.CustomTags, &v1pb.CatalogTagSetting_CustomTag{
			Key:           tag.GetKey(),
			Title:         tag.GetTitle(),
			AllowedValues: slices.Clone(tag.GetAllowedValues()),
		})
	}
	return result
}
