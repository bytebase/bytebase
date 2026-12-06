package model

import (
	"slices"
	"strings"

	omnianalysis "github.com/bytebase/omni/analysis"
	metadatapb "github.com/bytebase/omni/metadata"

	"github.com/bytebase/bytebase/backend/common/engines"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
)

// DatabaseMetadata is the unified database schema including metadata, config, and raw dump.
// This struct combines what were previously separate types: DatabaseMetadata, and DatabaseConfig.
type DatabaseMetadata struct {
	// Proto representations for serialization
	proto   *metadatapb.DatabaseSchemaMetadata
	config  *storepb.DatabaseConfig
	rawDump []byte

	// Case sensitivity flags
	isObjectCaseSensitive bool
	isDetailCaseSensitive bool
	// isDatabaseNameCaseSensitive is whether the server compares database
	// names as written, which a SQL Server decides apart from the database's
	// own collation.
	isDatabaseNameCaseSensitive bool

	lookup *omnianalysis.Lookup
}

// SchemaMetadata is the unified metadata for a schema, combining proto metadata and catalog config.
type SchemaMetadata struct {
	*omnianalysis.SchemaLookup
	isObjectCaseSensitive bool
	isDetailCaseSensitive bool
	config                *storepb.SchemaCatalog
}

// TableMetadata is the unified metadata for a table, combining proto metadata and catalog config.
// A partition's is its table's.
type TableMetadata struct {
	isDetailCaseSensitive bool
	proto                 *metadatapb.TableMetadata
	config                *storepb.TableCatalog
}

// ColumnMetadata is the unified metadata for a column, combining proto metadata and catalog config.
type ColumnMetadata struct {
	proto  *metadatapb.ColumnMetadata
	config *storepb.ColumnCatalog
}

// findLast returns the last item named name, or the zero value.
func findLast[T interface{ GetName() string }](items []T, name string) T {
	for _, item := range slices.Backward(items) {
		if item.GetName() == name {
			return item
		}
	}
	var zero T
	return zero
}

func NewDatabaseMetadata(
	metadata *metadatapb.DatabaseSchemaMetadata,
	schema []byte,
	config *storepb.DatabaseConfig,
	engine storepb.Engine,
	isObjectCaseSensitive bool,
) *DatabaseMetadata {
	objects, details := omnianalysis.DatabaseNameCase(engines.Kind(engine), isObjectCaseSensitive, metadata)
	return &DatabaseMetadata{
		proto:                       metadata,
		rawDump:                     schema,
		config:                      config,
		isObjectCaseSensitive:       objects,
		isDetailCaseSensitive:       details,
		isDatabaseNameCaseSensitive: isObjectCaseSensitive,
		lookup:                      omnianalysis.NewLookup(metadata, objects, details),
	}
}

func (d *DatabaseMetadata) GetProto() *metadatapb.DatabaseSchemaMetadata {
	if d == nil {
		return nil
	}
	return d.proto
}

// ReplaceFrom replaces the internal state of this DatabaseMetadata with that
// of another, keeping the receiver's database-name rule, which is the
// instance's. The receiver pointer remains stable so callers that hold a
// reference to it continue to see the updated state.
func (d *DatabaseMetadata) ReplaceFrom(other *DatabaseMetadata) {
	d.proto = other.proto
	d.config = other.config
	d.rawDump = other.rawDump
	d.isObjectCaseSensitive = other.isObjectCaseSensitive
	d.isDetailCaseSensitive = other.isDetailCaseSensitive
	d.lookup = other.lookup
}

func (d *DatabaseMetadata) GetRawDump() []byte {
	return d.rawDump
}

func (d *DatabaseMetadata) GetConfig() *storepb.DatabaseConfig {
	return d.config
}

func (d *DatabaseMetadata) GetSchemaMetadata(name string) *SchemaMetadata {
	schema := d.lookup.Schema(name)
	if schema == nil {
		return nil
	}
	return &SchemaMetadata{
		SchemaLookup:          schema,
		isObjectCaseSensitive: d.isObjectCaseSensitive,
		isDetailCaseSensitive: d.isDetailCaseSensitive,
		config:                findLast(d.config.GetSchemas(), schema.Proto().GetName()),
	}
}

func (d *DatabaseMetadata) DatabaseName() string {
	return d.GetProto().GetName()
}

// Omni is the database as omni reads it, nil when it is not synced.
func (d *DatabaseMetadata) Omni() *omnianalysis.Database {
	if d == nil {
		return nil
	}
	return &omnianalysis.Database{Name: d.DatabaseName(), Metadata: d.proto, ObjectCaseSensitive: d.isObjectCaseSensitive}
}

func (d *DatabaseMetadata) GetIsObjectCaseSensitive() bool {
	return d.isObjectCaseSensitive
}

// SetDatabaseNameCaseSensitive records the instance's database-name rule,
// which defaults to its object rule.
func (d *DatabaseMetadata) SetDatabaseNameCaseSensitive(caseSensitive bool) {
	d.isDatabaseNameCaseSensitive = caseSensitive
}

// GetTable gets the table, or the table of the partition, by name.
func (s *SchemaMetadata) GetTable(name string) *TableMetadata {
	if s == nil {
		return nil
	}
	table := s.Table(name)
	if table == nil {
		return nil
	}
	return &TableMetadata{
		isDetailCaseSensitive: s.isDetailCaseSensitive,
		proto:                 table,
		config:                findLast(s.config.GetTables(), table.GetName()),
	}
}

func (s *SchemaMetadata) GetSequencesByOwnerTable(name string) []*metadatapb.SequenceMetadata {
	var result []*metadatapb.SequenceMetadata
	for _, sequence := range s.Proto().GetSequences() {
		if sequence.OwnerTable == name || !s.isObjectCaseSensitive && strings.EqualFold(sequence.OwnerTable, name) {
			result = append(result, sequence)
		}
	}
	return result
}

// GetColumn gets the column by name.
func (t *TableMetadata) GetColumn(name string) *ColumnMetadata {
	if t == nil {
		return nil
	}
	if !t.isDetailCaseSensitive {
		name = strings.ToLower(name)
	}
	for _, column := range slices.Backward(t.proto.GetColumns()) {
		if column.GetName() == name || !t.isDetailCaseSensitive && strings.ToLower(column.GetName()) == name {
			return &ColumnMetadata{proto: column, config: findLast(t.config.GetColumns(), column.GetName())}
		}
	}
	return nil
}

func (t *TableMetadata) GetProto() *metadatapb.TableMetadata {
	return t.proto
}

func (c *ColumnMetadata) GetProto() *metadatapb.ColumnMetadata {
	return c.proto
}

func (c *ColumnMetadata) GetCatalog() *storepb.ColumnCatalog {
	return c.config
}
