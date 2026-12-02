package model

import (
	"strings"

	omnianalysis "github.com/bytebase/omni/analysis"
	metadatapb "github.com/bytebase/omni/metadata"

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

	internal map[string]*SchemaMetadata
}

// SchemaMetadata is the unified metadata for a schema, combining proto metadata and catalog config.
type SchemaMetadata struct {
	isObjectCaseSensitive bool
	isDetailCaseSensitive bool
	internalTables        map[string]*TableMetadata
	// internalPartitionTables maps a partition name to its owning table, so a partition can
	// be resolved by name. It is kept apart from internalTables because partition names are
	// scoped per table and may collide with a real table's name; merging the two let a
	// partition shadow a root table and hand callers the wrong table's proto.
	internalPartitionTables  map[string]*TableMetadata
	internalExternalTable    map[string]*ExternalTableMetadata
	internalViews            map[string]*metadatapb.ViewMetadata
	internalMaterializedView map[string]*metadatapb.MaterializedViewMetadata
	internalProcedures       map[string]*metadatapb.ProcedureMetadata
	internalSequences        map[string]*metadatapb.SequenceMetadata

	proto  *metadatapb.SchemaMetadata
	config *storepb.SchemaCatalog
}

// TableMetadata is the unified metadata for a table, combining proto metadata and catalog config.
type TableMetadata struct {
	// If partitionOf is not nil, it means this table is a partition table.
	partitionOf *TableMetadata

	isDetailCaseSensitive bool
	internalColumn        map[string]*ColumnMetadata

	proto  *metadatapb.TableMetadata
	config *storepb.TableCatalog
}

// ExternalTableMetadata is the metadata for a external table.
type ExternalTableMetadata struct {
	isDetailCaseSensitive bool
	internal              map[string]*metadatapb.ColumnMetadata
	proto                 *metadatapb.ExternalTableMetadata
}

// ColumnMetadata is the unified metadata for a column, combining proto metadata and catalog config.
type ColumnMetadata struct {
	proto  *metadatapb.ColumnMetadata
	config *storepb.ColumnCatalog
}

// normalizeNameByCaseSensitivity normalizes a name based on case sensitivity.
// If caseSensitive is true, returns the name as-is; otherwise returns lowercase.
func normalizeNameByCaseSensitivity(name string, caseSensitive bool) string {
	if caseSensitive {
		return name
	}
	return strings.ToLower(name)
}

func NewDatabaseMetadata(
	metadata *metadatapb.DatabaseSchemaMetadata,
	schema []byte,
	config *storepb.DatabaseConfig,
	engine storepb.Engine,
	isObjectCaseSensitive bool,
) *DatabaseMetadata {
	isDatabaseNameCaseSensitive := isObjectCaseSensitive
	isObjectCaseSensitive, isDetailCaseSensitive := omnianalysis.DatabaseNameCase(engine.String(), isObjectCaseSensitive, metadata)
	dbMetadata := &DatabaseMetadata{
		proto:                       metadata,
		rawDump:                     schema,
		config:                      config,
		isObjectCaseSensitive:       isObjectCaseSensitive,
		isDetailCaseSensitive:       isDetailCaseSensitive,
		isDatabaseNameCaseSensitive: isDatabaseNameCaseSensitive,
		internal:                    make(map[string]*SchemaMetadata),
	}

	// Build a map of schema catalogs for quick lookup
	schemaCatalogMap := make(map[string]*storepb.SchemaCatalog)
	if config != nil {
		for _, schemaCatalog := range config.Schemas {
			schemaCatalogMap[schemaCatalog.Name] = schemaCatalog
		}
	}

	// Build schema metadata maps
	for _, s := range metadata.Schemas {
		// Get matching schema catalog if it exists
		schemaCatalog := schemaCatalogMap[s.Name]

		// Build a map of table catalogs for this schema
		tableCatalogMap := make(map[string]*storepb.TableCatalog)
		if schemaCatalog != nil {
			for _, tableCatalog := range schemaCatalog.Tables {
				tableCatalogMap[tableCatalog.Name] = tableCatalog
			}
		}

		schemaMetadata := &SchemaMetadata{
			isObjectCaseSensitive:    isObjectCaseSensitive,
			isDetailCaseSensitive:    isDetailCaseSensitive,
			internalTables:           make(map[string]*TableMetadata),
			internalPartitionTables:  make(map[string]*TableMetadata),
			internalExternalTable:    make(map[string]*ExternalTableMetadata),
			internalViews:            make(map[string]*metadatapb.ViewMetadata),
			internalMaterializedView: make(map[string]*metadatapb.MaterializedViewMetadata),
			internalProcedures:       make(map[string]*metadatapb.ProcedureMetadata),
			internalSequences:        make(map[string]*metadatapb.SequenceMetadata),
			proto:                    s,
			config:                   schemaCatalog,
		}
		for _, table := range s.Tables {
			tableCatalog := tableCatalogMap[table.Name]
			tables, names := buildTablesMetadata(table, tableCatalog, isDetailCaseSensitive)
			for i, table := range tables {
				tableID := normalizeNameByCaseSensitivity(names[i], isObjectCaseSensitive)
				if table.partitionOf != nil {
					schemaMetadata.internalPartitionTables[tableID] = table
					continue
				}
				schemaMetadata.internalTables[tableID] = table
			}
		}
		for _, externalTable := range s.ExternalTables {
			externalTableMetadata := &ExternalTableMetadata{
				isDetailCaseSensitive: isDetailCaseSensitive,
				internal:              make(map[string]*metadatapb.ColumnMetadata),
				proto:                 externalTable,
			}
			for _, column := range externalTable.Columns {
				columnID := normalizeNameByCaseSensitivity(column.Name, isDetailCaseSensitive)
				externalTableMetadata.internal[columnID] = column
			}
			tableID := normalizeNameByCaseSensitivity(externalTable.Name, isObjectCaseSensitive)
			schemaMetadata.internalExternalTable[tableID] = externalTableMetadata
		}
		for _, view := range s.Views {
			viewID := normalizeNameByCaseSensitivity(view.Name, isObjectCaseSensitive)
			schemaMetadata.internalViews[viewID] = view
		}
		for _, materializedView := range s.MaterializedViews {
			viewID := normalizeNameByCaseSensitivity(materializedView.Name, isObjectCaseSensitive)
			schemaMetadata.internalMaterializedView[viewID] = materializedView
		}
		for _, procedure := range s.Procedures {
			procedureID := normalizeNameByCaseSensitivity(procedure.Name, isDetailCaseSensitive)
			schemaMetadata.internalProcedures[procedureID] = procedure
		}
		for _, sequence := range s.Sequences {
			sequenceID := normalizeNameByCaseSensitivity(sequence.Name, isDetailCaseSensitive)
			schemaMetadata.internalSequences[sequenceID] = sequence
		}
		schemaID := normalizeNameByCaseSensitivity(s.Name, isObjectCaseSensitive)
		dbMetadata.internal[schemaID] = schemaMetadata
	}

	return dbMetadata
}

func (d *DatabaseMetadata) GetProto() *metadatapb.DatabaseSchemaMetadata {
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
	d.internal = other.internal
}

func (d *DatabaseMetadata) GetRawDump() []byte {
	return d.rawDump
}

func (d *DatabaseMetadata) GetConfig() *storepb.DatabaseConfig {
	return d.config
}

func (d *DatabaseMetadata) GetSchemaMetadata(name string) *SchemaMetadata {
	schemaID := normalizeNameByCaseSensitivity(name, d.isObjectCaseSensitive)
	return d.internal[schemaID]
}

func (d *DatabaseMetadata) DatabaseName() string {
	if d.proto == nil {
		return ""
	}
	return d.proto.Name
}

func (d *DatabaseMetadata) GetIsObjectCaseSensitive() bool {
	return d.isObjectCaseSensitive
}

// SetDatabaseNameCaseSensitive records the instance's database-name rule,
// which defaults to its object rule.
func (d *DatabaseMetadata) SetDatabaseNameCaseSensitive(caseSensitive bool) {
	d.isDatabaseNameCaseSensitive = caseSensitive
}

// GetTable gets the schema by name.
func (s *SchemaMetadata) GetTable(name string) *TableMetadata {
	if s == nil {
		return nil
	}
	nameID := normalizeNameByCaseSensitivity(name, s.isObjectCaseSensitive)
	if table, ok := s.internalTables[nameID]; ok {
		return table
	}
	return s.internalPartitionTables[nameID]
}

// GetView gets the view by name.
func (s *SchemaMetadata) GetView(name string) *metadatapb.ViewMetadata {
	nameID := normalizeNameByCaseSensitivity(name, s.isObjectCaseSensitive)
	return s.internalViews[nameID]
}

func (s *SchemaMetadata) GetProcedure(name string) *metadatapb.ProcedureMetadata {
	nameID := normalizeNameByCaseSensitivity(name, s.isDetailCaseSensitive)
	return s.internalProcedures[nameID]
}

// GetMaterializedView gets the materialized view by name.
func (s *SchemaMetadata) GetMaterializedView(name string) *metadatapb.MaterializedViewMetadata {
	nameID := normalizeNameByCaseSensitivity(name, s.isObjectCaseSensitive)
	return s.internalMaterializedView[nameID]
}

// GetExternalTable gets the external table by name.
func (s *SchemaMetadata) GetExternalTable(name string) *ExternalTableMetadata {
	nameID := normalizeNameByCaseSensitivity(name, s.isObjectCaseSensitive)
	return s.internalExternalTable[nameID]
}

// GetSequence gets the sequence by name.
func (s *SchemaMetadata) GetSequence(name string) *metadatapb.SequenceMetadata {
	nameID := normalizeNameByCaseSensitivity(name, s.isDetailCaseSensitive)
	return s.internalSequences[nameID]
}

func (s *SchemaMetadata) GetSequencesByOwnerTable(name string) []*metadatapb.SequenceMetadata {
	var result []*metadatapb.SequenceMetadata
	for _, sequence := range s.internalSequences {
		if s.isObjectCaseSensitive {
			if sequence.OwnerTable == name {
				result = append(result, sequence)
			}
		} else {
			if strings.EqualFold(sequence.OwnerTable, name) {
				result = append(result, sequence)
			}
		}
	}
	return result
}

// GetProto gets the proto of SchemaMetadata.
func (s *SchemaMetadata) GetProto() *metadatapb.SchemaMetadata {
	return s.proto
}

// GetCatalog gets the catalog of SchemaMetadata.
func (s *SchemaMetadata) GetCatalog() *storepb.SchemaCatalog {
	return s.config
}

func buildTablesMetadata(table *metadatapb.TableMetadata, tableCatalog *storepb.TableCatalog, isDetailCaseSensitive bool) ([]*TableMetadata, []string) {
	if table == nil {
		return nil, nil
	}

	// Build a map of column catalogs
	columnCatalogMap := make(map[string]*storepb.ColumnCatalog)
	if tableCatalog != nil {
		for _, columnCatalog := range tableCatalog.Columns {
			columnCatalogMap[columnCatalog.Name] = columnCatalog
		}
	}

	var result []*TableMetadata
	var name []string
	tableMetadata := &TableMetadata{
		isDetailCaseSensitive: isDetailCaseSensitive,
		internalColumn:        make(map[string]*ColumnMetadata),
		proto:                 table,
		config:                tableCatalog,
	}
	for _, column := range table.Columns {
		columnCatalog := columnCatalogMap[column.Name]
		columnID := normalizeNameByCaseSensitivity(column.Name, isDetailCaseSensitive)
		tableMetadata.internalColumn[columnID] = &ColumnMetadata{
			proto:  column,
			config: columnCatalog,
		}
	}
	result = append(result, tableMetadata)
	name = append(name, table.Name)

	if table.Partitions != nil {
		partitionTables, partitionNames := buildTablesMetadataRecursive(table.Columns, columnCatalogMap, table.Partitions, tableMetadata, table, isDetailCaseSensitive)
		result = append(result, partitionTables...)
		name = append(name, partitionNames...)
	}
	return result, name
}

// buildTablesMetadataRecursive builds the partition tables recursively,
// returns the table metadata and the partition names, the length of them must be the same.
func buildTablesMetadataRecursive(originalColumn []*metadatapb.ColumnMetadata, columnCatalogMap map[string]*storepb.ColumnCatalog, partitions []*metadatapb.TablePartitionMetadata, root *TableMetadata, proto *metadatapb.TableMetadata, isDetailCaseSensitive bool) ([]*TableMetadata, []string) {
	if partitions == nil {
		return nil, nil
	}

	var tables []*TableMetadata
	var names []string

	for _, partition := range partitions {
		partitionMetadata := &TableMetadata{
			partitionOf:           root,
			isDetailCaseSensitive: isDetailCaseSensitive,
			internalColumn:        make(map[string]*ColumnMetadata),
			proto:                 proto,
		}
		for _, column := range originalColumn {
			columnCatalog := columnCatalogMap[column.Name]
			columnID := normalizeNameByCaseSensitivity(column.Name, isDetailCaseSensitive)
			partitionMetadata.internalColumn[columnID] = &ColumnMetadata{
				proto:  column,
				config: columnCatalog,
			}
		}
		tables = append(tables, partitionMetadata)
		names = append(names, partition.Name)
		if partition.Subpartitions != nil {
			subTables, subNames := buildTablesMetadataRecursive(originalColumn, columnCatalogMap, partition.Subpartitions, partitionMetadata, proto, isDetailCaseSensitive)
			tables = append(tables, subTables...)
			names = append(names, subNames...)
		}
	}
	return tables, names
}

func (t *TableMetadata) GetOwner() string {
	return t.proto.Owner
}

func (t *TableMetadata) GetTableComment() string {
	return t.proto.Comment
}

// GetColumn gets the column by name.
func (t *TableMetadata) GetColumn(name string) *ColumnMetadata {
	if t == nil {
		return nil
	}
	nameID := normalizeNameByCaseSensitivity(name, t.isDetailCaseSensitive)
	return t.internalColumn[nameID]
}

func (t *TableMetadata) GetProto() *metadatapb.TableMetadata {
	return t.proto
}

func (t *TableMetadata) GetCatalog() *storepb.TableCatalog {
	return t.config
}

func (t *ExternalTableMetadata) GetProto() *metadatapb.ExternalTableMetadata {
	return t.proto
}

// GetColumn gets the column by name.
func (t *ExternalTableMetadata) GetColumn(name string) *metadatapb.ColumnMetadata {
	nameID := normalizeNameByCaseSensitivity(name, t.isDetailCaseSensitive)
	return t.internal[nameID]
}

func (c *ColumnMetadata) GetProto() *metadatapb.ColumnMetadata {
	return c.proto
}

func (c *ColumnMetadata) GetCatalog() *storepb.ColumnCatalog {
	return c.config
}
