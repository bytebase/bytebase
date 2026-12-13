package model

import (
	"cmp"
	"slices"
	"strings"

	omnianalysis "github.com/bytebase/omni/analysis"
	metadatapb "github.com/bytebase/omni/metadata"
	"google.golang.org/protobuf/proto"

	"github.com/bytebase/bytebase/backend/common/engines"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
)

// DatabaseMetadata is the unified database schema including metadata, config, and raw dump.
type DatabaseMetadata struct {
	proto   *metadatapb.DatabaseSchemaMetadata
	config  *storepb.DatabaseConfig
	rawDump []byte

	isObjectCaseSensitive bool
	isDetailCaseSensitive bool
	// isDatabaseNameCaseSensitive is whether the server compares database
	// names as written, which SQL Server decides apart from the database's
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
// A partition inherits column catalog metadata from its root table when untagged.
type TableMetadata struct {
	isDetailCaseSensitive bool
	proto                 *metadatapb.TableMetadata
	config                *storepb.TableCatalog
	parentConfig          *storepb.TableCatalog
}

// ColumnMetadata is the unified metadata for a column, combining proto metadata and catalog config.
type ColumnMetadata struct {
	proto  *metadatapb.ColumnMetadata
	config *storepb.ColumnCatalog
}

func findLast[T interface{ GetName() string }](items []T, name string, caseSensitive bool) T {
	for _, item := range slices.Backward(items) {
		if sameObjectName(item.GetName(), name, caseSensitive) {
			return item
		}
	}
	var zero T
	return zero
}

func sameObjectName(a, b string, caseSensitive bool) bool {
	if caseSensitive {
		return a == b
	}
	return strings.EqualFold(a, b)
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
// instance's.
func (d *DatabaseMetadata) ReplaceFrom(other *DatabaseMetadata) {
	d.proto = other.proto
	d.config = other.config
	d.rawDump = other.rawDump
	d.isObjectCaseSensitive = other.isObjectCaseSensitive
	d.isDetailCaseSensitive = other.isDetailCaseSensitive
	d.lookup = other.lookup
}

func (d *DatabaseMetadata) GetRawDump() []byte                 { return d.rawDump }
func (d *DatabaseMetadata) GetConfig() *storepb.DatabaseConfig { return d.config }
func (d *DatabaseMetadata) DatabaseName() string               { return d.GetProto().GetName() }
func (d *DatabaseMetadata) GetIsObjectCaseSensitive() bool     { return d.isObjectCaseSensitive }

func (d *DatabaseMetadata) SetDatabaseNameCaseSensitive(caseSensitive bool) {
	d.isDatabaseNameCaseSensitive = caseSensitive
}

// Omni is the database as omni reads it, nil when it is not synced.
func (d *DatabaseMetadata) Omni() *omnianalysis.Database {
	if d == nil {
		return nil
	}
	return &omnianalysis.Database{Name: d.DatabaseName(), Metadata: d.proto, ObjectCaseSensitive: d.isObjectCaseSensitive}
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
		config:                findLast(d.config.GetSchemas(), schema.Proto().GetName(), true),
	}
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
	rootConfig := findLast(s.config.GetTables(), table.GetName(), true)
	if sameObjectName(table.GetName(), name, s.isObjectCaseSensitive) {
		return &TableMetadata{
			isDetailCaseSensitive: s.isDetailCaseSensitive,
			proto:                 table,
			config:                rootConfig,
		}
	}
	return &TableMetadata{
		isDetailCaseSensitive: s.isDetailCaseSensitive,
		proto:                 table,
		config:                findLast(s.config.GetTables(), name, s.isObjectCaseSensitive),
		parentConfig:          rootConfig,
	}
}

// GetPartitionTable resolves a PostgreSQL partition in schemaName whose root
// partitioned table lives in another schema, inheriting the root table's catalog
// when the partition itself is untagged.
func (d *DatabaseMetadata) GetPartitionTable(schemaName, tableName string) *TableMetadata {
	if d == nil || d.proto == nil {
		return nil
	}
	for _, sc := range d.proto.GetSchemas() {
		for _, tbl := range sc.GetTables() {
			if hasPartitionInSchema(tbl.GetPartitions(), sc.GetName(), schemaName, tableName, d.isObjectCaseSensitive) {
				parentSchemaCfg := findLast(d.config.GetSchemas(), sc.GetName(), true)
				ownSchemaCfg := findLast(d.config.GetSchemas(), schemaName, d.isObjectCaseSensitive)
				return &TableMetadata{
					isDetailCaseSensitive: d.isDetailCaseSensitive,
					proto:                 tbl,
					config:                findLast(ownSchemaCfg.GetTables(), tableName, d.isObjectCaseSensitive),
					parentConfig:          findLast(parentSchemaCfg.GetTables(), tbl.GetName(), true),
				}
			}
		}
	}
	return nil
}

func hasPartitionInSchema(partitions []*metadatapb.TablePartitionMetadata, defaultSchema, targetSchema, targetTable string, caseSensitive bool) bool {
	return slices.ContainsFunc(partitions, func(p *metadatapb.TablePartitionMetadata) bool {
		schema := cmp.Or(p.GetSchema(), defaultSchema)
		return (sameObjectName(schema, targetSchema, caseSensitive) &&
			sameObjectName(p.GetName(), targetTable, caseSensitive)) ||
			hasPartitionInSchema(p.GetSubpartitions(), schema, targetSchema, targetTable, caseSensitive)
	})
}

func (s *SchemaMetadata) GetSequencesByOwnerTable(name string) []*metadatapb.SequenceMetadata {
	var result []*metadatapb.SequenceMetadata
	for _, seq := range s.Proto().GetSequences() {
		if sameObjectName(seq.OwnerTable, name, s.isObjectCaseSensitive) {
			result = append(result, seq)
		}
	}
	return result
}

func (t *TableMetadata) GetColumn(name string) *ColumnMetadata {
	if t == nil {
		return nil
	}
	col := findLast(t.proto.GetColumns(), name, t.isDetailCaseSensitive)
	if col == nil {
		return nil
	}
	cfg := findLast(t.config.GetColumns(), col.GetName(), true)
	if t.parentConfig != nil {
		cfg = mergeColumnCatalog(cfg, findLast(t.parentConfig.GetColumns(), col.GetName(), true))
	}
	return &ColumnMetadata{proto: col, config: cfg}
}

func mergeColumnCatalog(own, parent *storepb.ColumnCatalog) *storepb.ColumnCatalog {
	if own == nil {
		return parent
	}
	if parent == nil || (own.SemanticType != "" && own.Classification != "") {
		return own
	}
	merged := proto.CloneOf(own)
	merged.SemanticType = cmp.Or(own.SemanticType, parent.SemanticType)
	merged.Classification = cmp.Or(own.Classification, parent.Classification)
	return merged
}

func (t *TableMetadata) GetProto() *metadatapb.TableMetadata { return t.proto }

func (t *TableMetadata) GetCatalog() *storepb.TableCatalog {
	if t == nil {
		return nil
	}
	return t.config
}

func (c *ColumnMetadata) GetProto() *metadatapb.ColumnMetadata { return c.proto }
func (c *ColumnMetadata) GetCatalog() *storepb.ColumnCatalog   { return c.config }
