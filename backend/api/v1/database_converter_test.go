package v1

import (
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/testing/protocmp"

	metadatapb "github.com/bytebase/omni/metadata"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/plugin/parser"
	"github.com/bytebase/bytebase/backend/store"
)

func srid(v uint32) *uint32 { return &v }

// TestConvertColumnMetadataSRIDInvisibleRoundTrip closes gap (a) at the unit level: the
// v1 converters (convertStoreColumnMetadata store->v1, convertV1ColumnMetadata v1->store)
// must carry the spatial SRID (presence + value, including the valid explicit SRID 0) and
// the INVISIBLE flag in BOTH directions. Before the fix these converters silently dropped
// the fields, so any metadata crossing the v1 API boundary (Schema Editor, DiffMetadata)
// lost them.
func TestConvertColumnMetadataSRIDInvisibleRoundTrip(t *testing.T) {
	testCases := []struct {
		name string
		in   *metadatapb.ColumnMetadata
	}{
		{
			name: "spatial_srid_4326",
			in:   &metadatapb.ColumnMetadata{Name: "pt", Type: "point", Nullable: false, Srid: srid(4326)},
		},
		{
			// Explicit SRID 0 is a valid spatial reference system, distinct from "no SRID".
			// Presence (not a zero sentinel) must survive the round-trip.
			name: "explicit_srid_zero",
			in:   &metadatapb.ColumnMetadata{Name: "g", Type: "geometry", Nullable: false, Srid: srid(0)},
		},
		{
			// Custom SRSs may exceed int32 range; the value must not be squeezed.
			name: "srid_above_int32",
			in:   &metadatapb.ColumnMetadata{Name: "g", Type: "geometry", Nullable: false, Srid: srid(3000000000)},
		},
		{
			name: "invisible_column",
			in:   &metadatapb.ColumnMetadata{Name: "secret", Type: "int", Nullable: false, IsInvisible: true},
		},
		{
			// No SRID declared: presence must stay unset (nil), not collapse to SRID 0.
			name: "no_srid_visible",
			in:   &metadatapb.ColumnMetadata{Name: "c", Type: "int", Nullable: true},
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			v1Col := convertStoreColumnMetadata(tc.in)
			// store -> v1 preserves the fields.
			if tc.in.Srid == nil {
				require.Nil(t, v1Col.Srid, "no-SRID column must stay unset after store->v1")
			} else {
				require.NotNil(t, v1Col.Srid)
				require.Equal(t, *tc.in.Srid, *v1Col.Srid)
			}
			require.Equal(t, tc.in.IsInvisible, v1Col.IsInvisible)

			// v1 -> store round-trips back to the original.
			out := convertV1ColumnMetadata(v1Col)
			if tc.in.Srid == nil {
				require.Nil(t, out.Srid, "no-SRID column must stay unset after v1->store")
			} else {
				require.NotNil(t, out.Srid)
				require.Equal(t, *tc.in.Srid, *out.Srid)
			}
			require.Equal(t, tc.in.IsInvisible, out.IsInvisible)
		})
	}
}

// TestDiffMetadataPreservesSRIDInvisible exercises the exact conversion + diff pipeline the
// DiffMetadata gRPC handler runs (convertV1DatabaseMetadata -> DiffMigration). A geometry
// column carrying SRID 4326 and an INVISIBLE column are unchanged between source and
// target while an UNRELATED attribute (the table comment on another column) is edited: the
// SRID/INVISIBLE fields must not be stripped by the v1->store conversion, so the diff shows
// only the intended change and never a spurious spatial/visibility MODIFY.
func TestDiffMetadataPreservesSRIDInvisible(t *testing.T) {
	t.Parallel()
	mkV1 := func(noteComment string) *v1pb.DatabaseMetadata {
		return &v1pb.DatabaseMetadata{
			Schemas: []*v1pb.SchemaMetadata{{
				Name: "",
				Tables: []*v1pb.TableMetadata{{
					Name: "geo",
					Columns: []*v1pb.ColumnMetadata{
						{Name: "id", Type: "int", Nullable: false},
						{Name: "pt", Type: "point", Nullable: false, Srid: srid(4326)},
						{Name: "secret", Type: "int", Nullable: false, IsInvisible: true},
						{Name: "note", Type: "int", Nullable: true, Comment: noteComment},
					},
				}},
			}},
		}
	}

	// The v1->store conversion the handler performs must retain SRID + INVISIBLE.
	storeSource := convertV1DatabaseMetadata(nil, mkV1("old"))
	cols := storeSource.Schemas[0].Tables[0].Columns
	require.NotNil(t, cols[1].Srid)
	require.Equal(t, uint32(4326), *cols[1].Srid)
	require.True(t, cols[2].IsInvisible)

	storeTarget := convertV1DatabaseMetadata(nil, mkV1("new"))

	source := store.NewDatabaseMetadata(storeSource, nil, nil, storepb.Engine_MYSQL, true)
	target := store.NewDatabaseMetadata(storeTarget, nil, nil, storepb.Engine_MYSQL, true)
	diff, err := parser.DiffMigration(storepb.Engine_MYSQL, source, target, "")
	require.NoError(t, err)

	// The only change is the unrelated comment edit; SRID/INVISIBLE stay put, so the diff
	// must not touch the spatial SRID or column visibility.
	require.NotContains(t, diff, "SRID", "unrelated edit must not produce a spatial SRID change")
	require.NotContains(t, diff, "INVISIBLE", "unrelated edit must not produce a visibility change")

	// Sanity: an identical source/target yields no diff at all — the SRID/INVISIBLE columns
	// are stable under the v1<->store conversion (no phantom churn).
	same := store.NewDatabaseMetadata(convertV1DatabaseMetadata(nil, mkV1("same")), nil, nil, storepb.Engine_MYSQL, true)
	sameDiff, err := parser.DiffMigration(storepb.Engine_MYSQL, same,
		store.NewDatabaseMetadata(convertV1DatabaseMetadata(nil, mkV1("same")), nil, nil, storepb.Engine_MYSQL, true), "")
	require.NoError(t, err)
	require.Empty(t, strings.TrimSpace(sameDiff), "identical metadata must self-diff empty")
}

// TestConvertDatabaseMetadataRoundTrip fails when the store metadata gains a
// field anywhere under DatabaseSchemaMetadata that the v1 API does not carry,
// or an enum value the converters do not map. The stored metadata supplies the
// name and public synonyms, as it does in DiffMetadata.
func TestConvertDatabaseMetadataRoundTrip(t *testing.T) {
	t.Parallel()
	for enumIndex := 0; ; enumIndex++ {
		in := &metadatapb.DatabaseSchemaMetadata{}
		moreEnumValues := fillAllFields(in.ProtoReflect(), enumIndex, map[protoreflect.FullName]bool{})
		out := convertV1DatabaseMetadata(in, convertStoreDatabaseMetadata(in, nil, 0))
		require.Empty(t, cmp.Diff(in, out, protocmp.Transform()), "enum value index %d", enumIndex)
		if !moreEnumValues {
			break
		}
	}
}

// TestConvertV1DatabaseMetadataRoundTrip fails when the v1 API gains a field
// anywhere under DatabaseMetadata that the store metadata does not keep. The
// ignored fields are the resource name, which the stored metadata supplies, and
// the deprecated fields no engine stores.
func TestConvertV1DatabaseMetadataRoundTrip(t *testing.T) {
	t.Parallel()
	for enumIndex := 0; ; enumIndex++ {
		in := &v1pb.DatabaseMetadata{}
		moreEnumValues := fillAllFields(in.ProtoReflect(), enumIndex, map[protoreflect.FullName]bool{})
		out := convertStoreDatabaseMetadata(convertV1DatabaseMetadata(nil, in), nil, 0)
		require.Empty(t, cmp.Diff(in, out, protocmp.Transform(),
			protocmp.IgnoreFields(&v1pb.DatabaseMetadata{}, "name"),
			protocmp.IgnoreFields(&v1pb.EventTriggerMetadata{}, "definition"),
			protocmp.IgnoreFields(&v1pb.SpatialIndexConfig{}, "engine_specific"),
			protocmp.IgnoreFields(&v1pb.StorageConfig{}, "buffering", "tablespace", "work_tablespace", "sdo_level", "commit_interval", "drop_existing"),
			protocmp.IgnoreFields(&v1pb.DimensionalConfig{}, "srid", "constraints", "operator_class", "layer_gtype", "parallel_build"),
		), "enum value index %d", enumIndex)
		if !moreEnumValues {
			break
		}
	}
}

func TestConvertSubpartitionTemplateRoundTrip(t *testing.T) {
	t.Parallel()
	in := &metadatapb.TablePartitionMetadata{
		Name:       "p0",
		Type:       metadatapb.TablePartitionMetadata_RANGE,
		Expression: "id",
		Value:      "100",
		SubpartitionTemplate: []*metadatapb.TablePartitionMetadata{
			{Name: "sp0", Type: metadatapb.TablePartitionMetadata_HASH, Expression: "id"},
			{Name: "sp1", Type: metadatapb.TablePartitionMetadata_HASH, Expression: "id"},
		},
	}
	v1Partition := convertStoreTablePartitionMetadata(in)
	require.Len(t, v1Partition.TemplateSubpartitions, 2)
	require.Equal(t, "sp1", v1Partition.TemplateSubpartitions[1].Name)
	require.Empty(t, cmp.Diff(in, convertV1TablePartitionMetadata(v1Partition), protocmp.Transform()))
}

// fillAllFields sets every field of m to a non-zero value, except that an enum
// takes its value at enumIndex, or its last value past the end. A message field
// gets one element filled the same way, but one empty element when its type is
// already being filled further up, such as a partition's subpartitions, so the
// recursion ends. It reports whether some enum has a value past enumIndex.
func fillAllFields(m protoreflect.Message, enumIndex int, ancestors map[protoreflect.FullName]bool) bool {
	ancestors[m.Descriptor().FullName()] = true
	defer delete(ancestors, m.Descriptor().FullName())
	moreEnumValues := false
	fields := m.Descriptor().Fields()
	for i := range fields.Len() {
		fd := fields.Get(i)
		if fd.IsMap() {
			if fd.MapKey().Kind() != protoreflect.StringKind || fd.MapValue().Kind() != protoreflect.StringKind {
				panic("fillAllFields: unhandled map " + string(fd.FullName()))
			}
			m.Mutable(fd).Map().Set(protoreflect.ValueOfString("key").MapKey(), protoreflect.ValueOfString(string(fd.Name())))
			continue
		}
		var v protoreflect.Value
		switch fd.Kind() {
		case protoreflect.StringKind:
			v = protoreflect.ValueOfString(string(fd.Name()))
		case protoreflect.BoolKind:
			v = protoreflect.ValueOfBool(true)
		case protoreflect.Int32Kind:
			v = protoreflect.ValueOfInt32(int32(fd.Number()))
		case protoreflect.Int64Kind:
			v = protoreflect.ValueOfInt64(int64(fd.Number()))
		case protoreflect.Uint32Kind:
			v = protoreflect.ValueOfUint32(uint32(fd.Number()))
		case protoreflect.DoubleKind:
			v = protoreflect.ValueOfFloat64(float64(fd.Number()))
		case protoreflect.EnumKind:
			values := fd.Enum().Values()
			v = protoreflect.ValueOfEnum(values.Get(min(enumIndex, values.Len()-1)).Number())
			moreEnumValues = moreEnumValues || enumIndex < values.Len()-1
		case protoreflect.MessageKind:
			var sub protoreflect.Message
			if fd.IsList() {
				sub = m.NewField(fd).List().NewElement().Message()
			} else {
				sub = m.NewField(fd).Message()
			}
			if !ancestors[fd.Message().FullName()] {
				moreEnumValues = fillAllFields(sub, enumIndex, ancestors) || moreEnumValues
			}
			v = protoreflect.ValueOfMessage(sub)
		default:
			panic("fillAllFields: unhandled kind " + fd.Kind().String() + " of " + string(fd.FullName()))
		}
		if fd.IsList() {
			m.Mutable(fd).List().Append(v)
		} else {
			m.Set(fd, v)
		}
	}
	return moreEnumValues
}
