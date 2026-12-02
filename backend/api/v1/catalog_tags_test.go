package v1

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/bytebase/bytebase/backend/component/masker"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
)

func TestCatalogTagSettingFromRequest(t *testing.T) {
	builtins := convertToV1CatalogTagSetting(&storepb.CatalogTagSetting{}).GetSemanticTypes()
	valid := func() *v1pb.CatalogTagSetting {
		return &v1pb.CatalogTagSetting{
			SemanticTypes: append(builtins, &v1pb.CatalogTagSetting_SemanticType{Id: "custom_ssn", Title: "SSN"}),
			Levels: []*v1pb.CatalogTagSetting_Level{
				{Level: 2, Title: "Confidential"},
				{Level: 1, Title: "Public"},
			},
			CustomTags: []*v1pb.CatalogTagSetting_CustomTag{{Key: "classification", Title: "Classification", AllowedValues: []string{"Contact", "Health"}}},
		}
	}

	got, err := catalogTagSettingFromRequest(valid())
	require.NoError(t, err)
	require.Len(t, got.GetSemanticTypes(), 1, "built-in types are never stored")
	require.Equal(t, int32(1), got.GetLevels()[0].GetLevel(), "levels are stored in order")

	for name, mutate := range map[string]func(*v1pb.CatalogTagSetting){
		"edited built-in": func(s *v1pb.CatalogTagSetting) { s.SemanticTypes[0].Title = "Mail" },
		"unknown bb. id":  func(s *v1pb.CatalogTagSetting) { s.SemanticTypes[0].Id = "bb.custom" },
		"duplicate type": func(s *v1pb.CatalogTagSetting) {
			s.SemanticTypes = append(s.SemanticTypes, s.SemanticTypes[len(s.SemanticTypes)-1])
		},
		"untitled type":       func(s *v1pb.CatalogTagSetting) { s.SemanticTypes[len(s.SemanticTypes)-1].Title = "" },
		"level gap":           func(s *v1pb.CatalogTagSetting) { s.Levels[0].Level = 3 },
		"duplicate level":     func(s *v1pb.CatalogTagSetting) { s.Levels[0].Level = 1 },
		"dotted custom key":   func(s *v1pb.CatalogTagSetting) { s.CustomTags[0].Key = "a.b" },
		"reserved custom key": func(s *v1pb.CatalogTagSetting) { s.CustomTags[0].Key = "bb" },
		"no allowed values":   func(s *v1pb.CatalogTagSetting) { s.CustomTags[0].AllowedValues = nil },
		"duplicate value":     func(s *v1pb.CatalogTagSetting) { s.CustomTags[0].AllowedValues = []string{"a", "a"} },
		"empty value":         func(s *v1pb.CatalogTagSetting) { s.CustomTags[0].AllowedValues = []string{""} },
	} {
		setting := valid()
		mutate(setting)
		_, err := catalogTagSettingFromRequest(setting)
		require.Error(t, err, name)
	}
}

func TestRemovedCatalogTagsInUse(t *testing.T) {
	prev := &storepb.CatalogTagSetting{
		SemanticTypes: []*storepb.CatalogTagSetting_SemanticType{{Id: "a"}, {Id: "b"}},
		Levels:        masker.DefaultLevels(),
		CustomTags:    []*storepb.CatalogTagSetting_CustomTag{{Key: "classification", AllowedValues: []string{"Contact", "Health"}}, {Key: "domain", AllowedValues: []string{"x"}}},
	}
	next := &storepb.CatalogTagSetting{
		SemanticTypes: []*storepb.CatalogTagSetting_SemanticType{{Id: "a"}},
		Levels:        masker.DefaultLevels()[:2],
		CustomTags:    []*storepb.CatalogTagSetting_CustomTag{{Key: "classification", AllowedValues: []string{"Contact"}}},
	}
	removed := diffCatalogTags(prev, next)
	config := &storepb.DatabaseConfig{
		Tags: map[string]*storepb.TagValue{"domain": stringTag("x")},
		Schemas: []*storepb.SchemaCatalog{{Tables: []*storepb.TableCatalog{{
			Tags:         map[string]*storepb.TagValue{masker.LevelTagKey: intTag(4)},
			ObjectSchema: &storepb.ObjectSchema{Kind: &storepb.ObjectSchema_StructKind_{StructKind: &storepb.ObjectSchema_StructKind{Properties: map[string]*storepb.ObjectSchema{"p": {SemanticType: "b"}}}}},
			Columns: []*storepb.ColumnCatalog{{Tags: map[string]*storepb.TagValue{
				"classification":   stringTag("Health"),
				masker.LevelTagKey: intTag(2),
			}}},
		}}}},
	}
	used := make(map[string]bool)
	removed.inUse(config, used)
	require.Equal(t, map[string]bool{
		"custom tag domain":                      true,
		"level 4":                                true,
		"semantic type b":                        true,
		"custom tag classification value Health": true,
	}, used)
	require.True(t, diffCatalogTags(prev, prev).empty())
}

func TestValidateCatalogTags(t *testing.T) {
	setting := &storepb.CatalogTagSetting{
		SemanticTypes: []*storepb.CatalogTagSetting_SemanticType{{Id: "custom_ssn", Title: "SSN"}},
		Levels:        masker.DefaultLevels(),
		CustomTags:    []*storepb.CatalogTagSetting_CustomTag{{Key: "classification", AllowedValues: []string{"Contact"}}},
	}
	column := func(tags map[string]*storepb.TagValue) *storepb.DatabaseConfig {
		return &storepb.DatabaseConfig{Schemas: []*storepb.SchemaCatalog{{Tables: []*storepb.TableCatalog{{Name: "t", Columns: []*storepb.ColumnCatalog{{Name: "c", Tags: tags}}}}}}}
	}
	require.NoError(t, validateCatalogTags(column(map[string]*storepb.TagValue{
		masker.SemanticTypeTagKey: stringTag(masker.EmailSemanticTypeID),
		masker.LevelTagKey:        intTag(4),
		"classification":          stringTag("Contact"),
	}), setting))
	require.NoError(t, validateCatalogTags(column(map[string]*storepb.TagValue{masker.SemanticTypeTagKey: stringTag("custom_ssn")}), setting))
	require.NoError(t, validateCatalogTags(&storepb.DatabaseConfig{Tags: map[string]*storepb.TagValue{masker.LevelTagKey: intTag(1)}}, setting))

	for name, config := range map[string]*storepb.DatabaseConfig{
		"unknown semantic type":     column(map[string]*storepb.TagValue{masker.SemanticTypeTagKey: stringTag("nope")}),
		"semantic type as int":      column(map[string]*storepb.TagValue{masker.SemanticTypeTagKey: intTag(1)}),
		"level out of range":        column(map[string]*storepb.TagValue{masker.LevelTagKey: intTag(5)}),
		"level zero":                column(map[string]*storepb.TagValue{masker.LevelTagKey: intTag(0)}),
		"unset value":               column(map[string]*storepb.TagValue{masker.LevelTagKey: {}}),
		"undefined custom tag":      column(map[string]*storepb.TagValue{"domain": stringTag("x")}),
		"disallowed custom value":   column(map[string]*storepb.TagValue{"classification": stringTag("Health")}),
		"semantic type on database": {Tags: map[string]*storepb.TagValue{masker.SemanticTypeTagKey: stringTag(masker.EmailSemanticTypeID)}},
		"undefined object schema type": {Schemas: []*storepb.SchemaCatalog{{Tables: []*storepb.TableCatalog{{
			ObjectSchema: &storepb.ObjectSchema{Kind: &storepb.ObjectSchema_ArrayKind_{ArrayKind: &storepb.ObjectSchema_ArrayKind{Kind: &storepb.ObjectSchema{SemanticType: "nope"}}}},
		}}}}},
	} {
		require.Error(t, validateCatalogTags(config, setting), name)
	}
}

func stringTag(value string) *storepb.TagValue {
	return &storepb.TagValue{Value: &storepb.TagValue_StringValue{StringValue: value}}
}

func intTag(value int32) *storepb.TagValue {
	return &storepb.TagValue{Value: &storepb.TagValue_IntValue{IntValue: value}}
}
