package v1

import (
	"encoding/json"
	"testing"

	"github.com/bytebase/omni/document"
	"github.com/stretchr/testify/require"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/component/masker"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
)

// TestMaskersAreDisjoint holds the two masking registries apart across every
// engine the build knows.
//
// The query path checks the document masker first and reaches the column masker
// only in the else arm of queryRetry's masking block (sql_service.go), so an
// engine in both sets would take the document path and never be column-masked
// there. Nothing else asserts this; the branch order alone decides it.
func TestMaskersAreDisjoint(t *testing.T) {
	t.Parallel()
	values := storepb.Engine(0).Descriptor().Values()
	document := 0
	for i := range values.Len() {
		engine := storepb.Engine(values.Get(i).Number())
		if getDocumentMasker(engine) == nil {
			continue
		}
		document++
		require.False(t, common.EngineSupportMasking(engine),
			"%v routes to the document masker, so the column masker is never reached", engine)
	}
	require.Equal(t, 3, document, "cosmosdb, mongodb, elasticsearch")
}

func TestDocumentSchema(t *testing.T) {
	t.Parallel()
	require.Nil(t, documentSchema(nil))
	require.Equal(t,
		&document.Schema{Type: document.Object, Properties: map[string]*document.Schema{
			"email": {Tag: "PII"},
			"tags":  {Type: document.Array, Tag: "TAGS", Items: &document.Schema{}},
		}},
		documentSchema(&storepb.ObjectSchema{
			Type: storepb.ObjectSchema_OBJECT,
			Kind: &storepb.ObjectSchema_StructKind_{StructKind: &storepb.ObjectSchema_StructKind{Properties: map[string]*storepb.ObjectSchema{
				"email": {Type: storepb.ObjectSchema_STRING, SemanticType: "PII"},
				"tags":  {Type: storepb.ObjectSchema_ARRAY, SemanticType: "TAGS", Kind: &storepb.ObjectSchema_ArrayKind_{ArrayKind: &storepb.ObjectSchema_ArrayKind{Kind: &storepb.ObjectSchema{Type: storepb.ObjectSchema_STRING}}}},
			}}},
		}))
}

func TestDocumentMask(t *testing.T) {
	t.Parallel()
	inner, err := masker.NewInnerOuterMasker(storepb.Algorithm_InnerOuterMask_INNER, 1, 1, "*")
	require.NoError(t, err)
	mask := documentMask(map[string]masker.Masker{"PII": inner, "full": masker.NewDefaultFullMasker(), "none": masker.NewNoneMasker()})
	tests := []struct {
		semanticType string
		value        any
		want         any
		masked       bool
	}{
		{semanticType: "PII", value: "Alice", want: "A***e", masked: true},
		{semanticType: "PII", value: map[string]any{"street": "123 Main St", "city": "NYC"}, want: "{***********************************}", masked: true},
		{semanticType: "PII", value: []any{"tag1", "tag2"}, want: "[*************]", masked: true},
		{semanticType: "full", value: 42.0, want: "******", masked: true},
		{semanticType: "full", value: json.Number("42"), want: "******", masked: true},
		{semanticType: "full", value: json.Number("1e400"), want: "******", masked: true},
		{semanticType: "PII", value: json.Number("1e400"), want: "1***0", masked: true},
		{semanticType: "none", value: true, want: true, masked: true},
		{semanticType: "unknown", value: "Alice", want: "Alice"},
	}
	for _, tc := range tests {
		got, masked, err := mask(tc.semanticType, tc.value)
		require.NoError(t, err)
		require.Equal(t, tc.want, got)
		require.Equal(t, tc.masked, masked)
	}

	_, _, err = mask("full", struct{}{})
	require.Error(t, err)
}
