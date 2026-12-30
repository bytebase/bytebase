package store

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
	// version identifies the db_schema row the metadata was read from.
	version string

	isObjectCaseSensitive bool
	isDetailCaseSensitive bool
	// isDatabaseNameCaseSensitive is whether the server compares database
	// names as written, which SQL Server decides apart from the database's
	// own collation.
	isDatabaseNameCaseSensitive bool

	lookup *omnianalysis.Lookup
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

// Schema finds the schema's synced objects by name, nil when there is no such
// schema or the database is not synced.
func (d *DatabaseMetadata) Schema(name string) *omnianalysis.SchemaLookup {
	if d == nil {
		return nil
	}
	return d.lookup.Schema(name)
}

// IsDatabase reports whether the server reads name as this database. Metadata
// without a database name matches any.
func (d *DatabaseMetadata) IsDatabase(name string) bool {
	own := d.DatabaseName()
	return own == "" || sameObjectName(name, own, d.isDatabaseNameCaseSensitive)
}

// Column returns a column and its catalog, nil when the database has no such
// column. A partition's column inherits what its catalog leaves unset from the
// root table's.
func (d *DatabaseMetadata) Column(schemaName, tableName, columnName string) (*metadatapb.ColumnMetadata, *storepb.ColumnCatalog) {
	table, own, root := d.tableCatalogs(schemaName, tableName)
	column := findLast(table.GetColumns(), columnName, d.isDetailCaseSensitive)
	if column == nil {
		return nil, nil
	}
	return column, mergeColumnCatalog(
		findLast(own.GetColumns(), column.GetName(), true),
		findLast(root.GetColumns(), column.GetName(), true),
	)
}

// TaggedColumns returns the catalogs of the columns that have a semantic type
// or a classification in the table, or the partition, of that name, whether or
// not the columns are synced, and the names of its schema and itself as the
// database spells them. table is empty when the database has no such table, and
// for a partition where another case names it too.
func (d *DatabaseMetadata) TaggedColumns(schemaName, tableName string) (schema, table string, tagged []*storepb.ColumnCatalog) {
	if d == nil {
		return "", "", nil
	}
	synced, own, root := d.tableCatalogs(schemaName, tableName)
	switch {
	case synced == nil:
		return "", "", nil
	case d.isObjectCaseSensitive:
		schema, table = schemaName, tableName
	case strings.EqualFold(synced.GetName(), tableName):
		schema, table = d.Schema(schemaName).Proto().GetName(), synced.GetName()
	default:
		return "", "", nil
	}
	seen := make(map[string]bool)
	for _, column := range slices.Concat(own.GetColumns(), root.GetColumns()) {
		if seen[column.GetName()] {
			continue
		}
		seen[column.GetName()] = true
		catalog := mergeColumnCatalog(findLast(own.GetColumns(), column.GetName(), true), findLast(root.GetColumns(), column.GetName(), true))
		if catalog.GetSemanticType() != "" || catalog.GetClassification() != "" {
			tagged = append(tagged, catalog)
		}
	}
	return schema, table, tagged
}

// tableCatalogs returns the table, or the root table of the partition, of that
// name with its catalog, and for a partition the root table's catalog.
func (d *DatabaseMetadata) tableCatalogs(schemaName, tableName string) (table *metadatapb.TableMetadata, own, root *storepb.TableCatalog) {
	if schema := d.Schema(schemaName); schema != nil {
		if table := schema.Table(tableName); table != nil {
			tables := findLast(d.config.GetSchemas(), schema.Proto().GetName(), true).GetTables()
			tableCatalog := findLast(tables, table.GetName(), true)
			if sameObjectName(table.GetName(), tableName, d.isObjectCaseSensitive) {
				return table, tableCatalog, nil
			}
			return table, findLast(tables, tableName, d.isObjectCaseSensitive), tableCatalog
		}
	}
	// A PostgreSQL partition can live in another schema than its root table.
	for _, schema := range d.proto.GetSchemas() {
		for _, table := range schema.GetTables() {
			if hasPartitionInSchema(table.GetPartitions(), schema.GetName(), schemaName, tableName, d.isObjectCaseSensitive) {
				return table,
					findLast(findLast(d.config.GetSchemas(), schemaName, d.isObjectCaseSensitive).GetTables(), tableName, d.isObjectCaseSensitive),
					findLast(findLast(d.config.GetSchemas(), schema.GetName(), true).GetTables(), table.GetName(), true)
			}
		}
	}
	return nil, nil, nil
}

func hasPartitionInSchema(partitions []*metadatapb.TablePartitionMetadata, defaultSchema, targetSchema, targetTable string, caseSensitive bool) bool {
	return slices.ContainsFunc(partitions, func(p *metadatapb.TablePartitionMetadata) bool {
		schema := cmp.Or(p.GetSchema(), defaultSchema)
		return (sameObjectName(schema, targetSchema, caseSensitive) &&
			sameObjectName(p.GetName(), targetTable, caseSensitive)) ||
			hasPartitionInSchema(p.GetSubpartitions(), schema, targetSchema, targetTable, caseSensitive)
	})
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
