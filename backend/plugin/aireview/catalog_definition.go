package aireview

import (
	"fmt"
	"slices"
	"strings"
	"unicode"

	metadatapb "github.com/bytebase/omni/metadata"
	"google.golang.org/protobuf/proto"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/schema"
)

// index lists every object of the database on the first call.
func (c *catalogTools) index() []*catalogObject {
	if !c.indexed {
		c.indexed = true
		for _, s := range c.schema.GetSchemas() {
			c.indexSchema(s)
		}
		c.indexDatabase()
	}
	return c.objects
}

// indexDatabase lists the objects that belong to the database, not to one of
// its schemas.
func (c *catalogTools) indexDatabase() {
	for _, trigger := range c.schema.GetEventTriggers() {
		c.objects = append(c.objects, &catalogObject{kind: kindEventTrigger, name: trigger.GetName(), render: func() string {
			definition := trigger.GetDefinition()
			if !trigger.GetEnabled() {
				definition += "\nDISABLED"
			}
			return join(definition, extensionMember(trigger.GetSkipDump()), plainFact("COMMENT", trigger.GetComment()))
		}})
	}
	for _, link := range c.schema.GetLinkedDatabases() {
		c.objects = append(c.objects, &catalogObject{kind: kindDatabaseLink, name: link.GetName(), render: func() string {
			definition := "DATABASE LINK " + ident(link.GetName())
			if username := link.GetUsername(); username != "" {
				definition += " CONNECT TO " + ident(username)
			}
			if host := link.GetHost(); host != "" {
				definition += " USING " + sqlString(host)
			}
			return definition
		}})
	}
	for _, extension := range c.schema.GetExtensions() {
		c.objects = append(c.objects, &catalogObject{kind: kindExtension, schema: extension.GetSchema(), name: extension.GetName(), render: func() string {
			definition := fmt.Sprintf("EXTENSION %s VERSION %s", qualify(extension.GetSchema(), extension.GetName()), extension.GetVersion())
			return join(definition, plainFact("COMMENT", extension.GetDescription()))
		}})
	}
}

func (c *catalogTools) indexSchema(s *metadatapb.SchemaMetadata) {
	schemaName := s.GetName()
	// The prompt names every schema already, so a schema is an object of its
	// own only when the sync holds its owner, its comment, or that an
	// extension owns it.
	if schemaName != "" && (s.GetOwner() != "" || s.GetComment() != "" || s.GetSkipDump()) {
		c.objects = append(c.objects, &catalogObject{kind: kindSchema, name: schemaName, render: func() string {
			definition := "SCHEMA " + ident(schemaName)
			if owner := s.GetOwner(); owner != "" {
				definition += " OWNER " + owner
			}
			return join(definition, extensionMember(s.GetSkipDump()), plainFact("COMMENT", s.GetComment()))
		}})
	}
	add := func(kind string, object interface{ GetName() string }, render func() string) {
		entry := &catalogObject{kind: kind, schema: schemaName, name: object.GetName(), render: render}
		if routine, ok := object.(interface{ GetSignature() string }); ok {
			entry.signature = routine.GetSignature()
		}
		if table, ok := object.(*metadatapb.TableMetadata); ok {
			entry.statistics = c.statisticsOf(table)
		}
		c.objects = append(c.objects, entry)
	}
	// addMember is add for a kind PostgreSQL marks when an extension owns the
	// object. The schema renderers do not write the mark, so it follows the
	// definition.
	addMember := func(kind string, object interface {
		GetName() string
		GetSkipDump() bool
	}, render func() string) {
		add(kind, object, func() string { return join(render(), extensionMember(object.GetSkipDump())) })
	}
	owned := make(map[string][]*metadatapb.SequenceMetadata)
	for _, sequence := range s.GetSequences() {
		if table := sequence.GetOwnerTable(); table != "" {
			owned[table] = append(owned[table], sequence)
		}
	}
	for _, table := range s.GetTables() {
		addMember(kindTable, table, func() string { return c.tableDefinition(schemaName, table, owned[table.GetName()]) })
	}
	for _, table := range s.GetExternalTables() {
		add(kindExternalTable, table, func() string {
			return join(plainExternalTable(c.engine, schemaName, table), columnComments(table.GetColumns()))
		})
	}
	for _, view := range s.GetViews() {
		addMember(kindView, view, func() string { return c.viewDefinition(schemaName, view) })
	}
	for _, view := range s.GetMaterializedViews() {
		addMember(kindMaterializedView, view, func() string { return c.materializedViewDefinition(schemaName, view) })
	}
	for _, function := range s.GetFunctions() {
		addMember(kindFunction, function, func() string {
			type functionpb = metadatapb.FunctionMetadata
			// Each creation setting is its own part, so one a renderer
			// leaves out, such as MySQL's database collation, is still shown.
			return complete(c.engine, schemaName, function, schema.GetFunctionDefinition, function.GetDefinition(),
				extra[*functionpb]{strip: func(f *functionpb) { f.SqlMode = "" }, text: createdWith("sql_mode", function.GetSqlMode())},
				extra[*functionpb]{strip: func(f *functionpb) { f.CharacterSetClient = "" }, text: createdWith("character_set_client", function.GetCharacterSetClient())},
				extra[*functionpb]{strip: func(f *functionpb) { f.CollationConnection = "" }, text: createdWith("collation_connection", function.GetCollationConnection())},
				extra[*functionpb]{strip: func(f *functionpb) { f.DatabaseCollation = "" }, text: createdWith("database_collation", function.GetDatabaseCollation())},
				extra[*functionpb]{strip: func(f *functionpb) { f.Comment = "" }, text: plainFact("COMMENT", function.GetComment())},
			)
		})
	}
	for _, procedure := range s.GetProcedures() {
		addMember(kindProcedure, procedure, func() string {
			type procedurepb = metadatapb.ProcedureMetadata
			// Each creation setting is its own part, so one a renderer
			// leaves out, such as MySQL's database collation, is still shown.
			return complete(c.engine, schemaName, procedure, schema.GetProcedureDefinition, procedure.GetDefinition(),
				extra[*procedurepb]{strip: func(p *procedurepb) { p.SqlMode = "" }, text: createdWith("sql_mode", procedure.GetSqlMode())},
				extra[*procedurepb]{strip: func(p *procedurepb) { p.CharacterSetClient = "" }, text: createdWith("character_set_client", procedure.GetCharacterSetClient())},
				extra[*procedurepb]{strip: func(p *procedurepb) { p.CollationConnection = "" }, text: createdWith("collation_connection", procedure.GetCollationConnection())},
				extra[*procedurepb]{strip: func(p *procedurepb) { p.DatabaseCollation = "" }, text: createdWith("database_collation", procedure.GetDatabaseCollation())},
				extra[*procedurepb]{strip: func(p *procedurepb) { p.Comment = "" }, text: plainFact("COMMENT", procedure.GetComment())},
			)
		})
	}
	for _, sequence := range s.GetSequences() {
		addMember(kindSequence, sequence, func() string {
			type sequencepb = metadatapb.SequenceMetadata
			return complete(c.engine, schemaName, sequence, schema.GetSequenceDefinition, plainSequence(schemaName, sequence),
				extra[*sequencepb]{strip: func(s *sequencepb) { s.Comment = "" }, text: plainFact("COMMENT", sequence.GetComment())},
				// The position as of the sync, which the definition does not
				// carry.
				extra[*sequencepb]{strip: func(s *sequencepb) { s.LastValue = "" }, text: plainFact("LAST VALUE AT SYNC", sequence.GetLastValue())},
			)
		})
	}
	for _, pkg := range s.GetPackages() {
		add(kindPackage, pkg, pkg.GetDefinition)
	}
	for _, event := range s.GetEvents() {
		add(kindEvent, event, func() string {
			context := createdWith("sql_mode", event.GetSqlMode(), "character_set_client", event.GetCharacterSetClient(), "collation_connection", event.GetCollationConnection(), "time_zone", event.GetTimeZone())
			return join(event.GetDefinition(), context, plainFact("COMMENT", event.GetComment()))
		})
	}
	for _, stream := range s.GetStreams() {
		add(kindStream, stream, func() string {
			// The definition is the stream's DDL, which says neither who owns
			// it nor whether it went stale.
			var stale string
			if stream.GetStale() {
				stale = "STALE: the stream can no longer return the changes since its offset"
			}
			return join(stream.GetDefinition(), plainFact("OWNER", stream.GetOwner()), stale, plainFact("COMMENT", stream.GetComment()))
		})
	}
	for _, task := range s.GetTasks() {
		add(kindTask, task, func() string {
			// The definition is the task's DDL, which says neither who owns
			// it nor whether it is running.
			var state string
			switch task.GetState() {
			case metadatapb.TaskMetadata_STATE_STARTED:
				state = "STATE: started"
			case metadatapb.TaskMetadata_STATE_SUSPENDED:
				state = "STATE: suspended"
			default:
			}
			return join(task.GetDefinition(), plainFact("OWNER", task.GetOwner()), state, plainFact("COMMENT", task.GetComment()))
		})
	}
	for _, enum := range s.GetEnumTypes() {
		addMember(kindEnumType, enum, func() string {
			definition := fmt.Sprintf("ENUM TYPE %s: %s", qualify(schemaName, enum.GetName()), list(enum.GetValues(), ", ", sqlString))
			return join(definition, plainFact("COMMENT", enum.GetComment()))
		})
	}
	for _, composite := range s.GetCompositeTypes() {
		addMember(kindCompositeType, composite, func() string {
			attributes := list(composite.GetAttributes(), ", ", func(attribute *metadatapb.CompositeTypeAttribute) string {
				text := ident(attribute.GetName()) + " " + attribute.GetType()
				if collation := attribute.GetCollation(); collation != "" {
					text += " COLLATE " + collation
				}
				return text
			})
			comments := list(composite.GetAttributes(), "\n", func(attribute *metadatapb.CompositeTypeAttribute) string {
				return plainFact("COMMENT ON ATTRIBUTE "+ident(attribute.GetName()), attribute.GetComment())
			})
			return join(
				fmt.Sprintf("COMPOSITE TYPE %s (%s)", qualify(schemaName, composite.GetName()), attributes),
				plainFact("COMMENT", composite.GetComment())+"\n"+comments,
			)
		})
	}
}

// statisticsOf returns the statistics the sync holds of a table. A value the
// engine's sync reads is shown even when it reads 0. Another value is shown
// only when it is not 0, because 0 is also what an unread value holds.
func (c *catalogTools) statisticsOf(table *metadatapb.TableMetadata) *tableStatistics {
	rows, data, index := c.syncedStatistics()
	value := func(synced bool, v int64) *int64 {
		if !synced && v == 0 {
			return nil
		}
		return &v
	}
	statistics := &tableStatistics{
		Rows:       value(rows, table.GetRowCount()),
		DataBytes:  value(data, table.GetDataSize()),
		IndexBytes: value(index, table.GetIndexSize()),
	}
	if statistics.Rows == nil && statistics.DataBytes == nil && statistics.IndexBytes == nil {
		return nil
	}
	return statistics
}

// syncedStatistics reports which table statistics the sync of this database
// reads. Redshift reads the row count and writes 0 for the sizes, and reads
// nothing for a datashare database.
func (c *catalogTools) syncedStatistics() (rows, data, index bool) {
	switch c.engine {
	case storepb.Engine_POSTGRES, storepb.Engine_MYSQL, storepb.Engine_MARIADB, storepb.Engine_OCEANBASE,
		storepb.Engine_TIDB, storepb.Engine_STARROCKS, storepb.Engine_DORIS, storepb.Engine_MONGODB:
		return true, true, true
	case storepb.Engine_SNOWFLAKE, storepb.Engine_CLICKHOUSE, storepb.Engine_BIGQUERY, storepb.Engine_HIVE, storepb.Engine_ELASTICSEARCH:
		return true, true, false
	case storepb.Engine_REDSHIFT:
		return !c.schema.GetDatashare(), false, false
	case storepb.Engine_MSSQL, storepb.Engine_ORACLE, storepb.Engine_COCKROACHDB, storepb.Engine_DYNAMODB:
		return true, false, false
	default:
		return false, false, false
	}
}

// extra is a part of an object that a renderer can leave out, such as its
// triggers or its comment. strip removes the part from the object, and text is
// what the tools write for it.
type extra[T proto.Message] struct {
	strip func(T)
	text  string
}

// complete returns the rendering of an object with the extras the renderer
// leaves out, which are the ones it renders the object the same without. The
// renderers write a schema dump, so they leave out what a dump does not need,
// such as a trigger an extension owns. An engine without a renderer gets the
// plain listing and every extra. The test is a second rendering because the
// text of an extra can stand in the definition for another reason, as a
// comment that repeats a name does.
func complete[T proto.Message](engine storepb.Engine, schemaName string, object T, render func(storepb.Engine, string, T) (string, error), plain string, extras ...extra[T]) string {
	definition, err := render(engine, schemaName, object)
	rendered := err == nil && strings.TrimSpace(definition) != ""
	if !rendered {
		definition = plain
	}
	parts := []string{definition}
	for _, extra := range extras {
		if extra.text == "" {
			continue
		}
		if rendered {
			bare := proto.CloneOf(object)
			extra.strip(bare)
			if without, err := render(engine, schemaName, bare); err != nil || without != definition {
				continue
			}
		}
		parts = append(parts, extra.text)
	}
	return join(parts...)
}

func (c *catalogTools) tableDefinition(schemaName string, table *metadatapb.TableMetadata, owned []*metadatapb.SequenceMetadata) string {
	type (
		tablepb  = metadatapb.TableMetadata
		columnpb = metadatapb.ColumnMetadata
		indexpb  = metadatapb.IndexMetadata
	)
	// The renderer writes the ownership of every sequence it is given, so it
	// gets the ones this table owns.
	render := func(engine storepb.Engine, schemaName string, table *tablepb) (string, error) {
		return schema.GetTableDefinition(engine, schemaName, table, owned)
	}
	parts := []extra[*tablepb]{
		{strip: func(table *tablepb) { table.Indexes = nil }, text: plainIndexes(table.GetIndexes(), table.GetColumns())},
		{strip: func(table *tablepb) { table.ForeignKeys = nil }, text: plainForeignKeys(table.GetForeignKeys())},
		{strip: func(table *tablepb) { table.CheckConstraints = nil }, text: plainConstraints("CHECK", table.GetCheckConstraints())},
		{strip: func(table *tablepb) { table.ExcludeConstraints = nil }, text: plainConstraints("EXCLUDE", table.GetExcludeConstraints())},
		{strip: func(table *tablepb) { table.Partitions = nil }, text: plainPartitions(table.GetPartitions())},
		{strip: func(table *tablepb) { table.Rules = nil }, text: plainRules(table.GetRules())},
		{strip: func(table *tablepb) { each(table.GetRules(), enableRule) }, text: disabledRules(table.GetRules())},
		{strip: func(table *tablepb) { table.Comment = "" }, text: plainFact("COMMENT", table.GetComment())},
		{strip: func(table *tablepb) { table.Owner = "" }, text: plainFact("OWNER", table.GetOwner())},
		{strip: func(table *tablepb) { each(table.GetIndexes(), func(i *indexpb) { i.Visible = true }) }, text: invisibleIndexes(c.engine, table.GetIndexes())},
		{strip: func(table *tablepb) { each(table.GetColumns(), func(c *columnpb) { c.DefaultConstraintName = "" }) }, text: defaultConstraintNames(table.GetColumns())},
		{strip: func(table *tablepb) { table.SortingKeys = nil }, text: plainFact("SORTING KEY", strings.Join(table.GetSortingKeys(), ", "))},
		{strip: func(table *tablepb) { table.ShardingInfo = "" }, text: plainFact("SHARDING", table.GetShardingInfo())},
		{strip: func(table *tablepb) { table.PrimaryKeyType = "" }, text: plainFact("PRIMARY KEY TYPE", table.GetPrimaryKeyType())},
		{strip: func(table *tablepb) { each(table.GetColumns(), clearColumnComment) }, text: columnComments(table.GetColumns())},
		{strip: func(table *tablepb) { each(table.GetIndexes(), clearIndexComment) }, text: indexComments(table.GetIndexes())},
	}
	parts = append(parts, partitionParts(table.GetPartitions(), table.GetColumns())...)
	parts = append(parts, triggerParts(qualify(schemaName, table.GetName()), table,
		func(table *tablepb, triggers []*metadatapb.TriggerMetadata) { table.Triggers = triggers })...)
	return complete(c.engine, schemaName, table, render, plainTable(c.engine, schemaName, table), parts...)
}

func (c *catalogTools) viewDefinition(schemaName string, view *metadatapb.ViewMetadata) string {
	type viewpb = metadatapb.ViewMetadata
	on := qualify(schemaName, view.GetName())
	parts := []extra[*viewpb]{
		{strip: func(view *viewpb) { view.Rules = nil }, text: plainRules(view.GetRules())},
		{strip: func(view *viewpb) { each(view.GetRules(), enableRule) }, text: disabledRules(view.GetRules())},
		{strip: func(view *viewpb) { view.Comment = "" }, text: plainFact("COMMENT", view.GetComment())},
		// The columns are the only schema left of a view whose definition is
		// hidden, such as an encrypted SQL Server view.
		{strip: func(view *viewpb) { view.Columns = nil }, text: viewColumns(view.GetColumns())},
		{strip: func(view *viewpb) { each(view.GetColumns(), clearColumnComment) }, text: columnComments(view.GetColumns())},
	}
	parts = append(parts, triggerParts(on, view,
		func(view *viewpb, triggers []*metadatapb.TriggerMetadata) { view.Triggers = triggers })...)
	return complete(c.engine, schemaName, view, schema.GetViewDefinition, fmt.Sprintf("VIEW %s AS\n%s", on, view.GetDefinition()), parts...)
}

func (c *catalogTools) materializedViewDefinition(schemaName string, view *metadatapb.MaterializedViewMetadata) string {
	type viewpb = metadatapb.MaterializedViewMetadata
	on := qualify(schemaName, view.GetName())
	parts := []extra[*viewpb]{
		{strip: func(view *viewpb) { view.Indexes = nil }, text: plainIndexes(view.GetIndexes(), nil)},
		{strip: func(view *viewpb) { view.Comment = "" }, text: plainFact("COMMENT", view.GetComment())},
		{strip: func(view *viewpb) { each(view.GetIndexes(), clearIndexComment) }, text: indexComments(view.GetIndexes())},
	}
	parts = append(parts, triggerParts(on, view,
		func(view *viewpb, triggers []*metadatapb.TriggerMetadata) { view.Triggers = triggers })...)
	return complete(c.engine, schemaName, view, schema.GetMaterializedViewDefinition, fmt.Sprintf("MATERIALIZED VIEW %s AS\n%s", on, view.GetDefinition()), parts...)
}

// partitionParts returns what hangs on the partitions of a table as extras:
// their indexes, the comments of those, and their constraints.
func partitionParts(partitions []*metadatapb.TablePartitionMetadata, columns []*metadatapb.ColumnMetadata) []extra[*metadatapb.TableMetadata] {
	type partitionpb = metadatapb.TablePartitionMetadata
	part := func(strip func(*partitionpb), text func(*partitionpb) string) extra[*metadatapb.TableMetadata] {
		return extra[*metadatapb.TableMetadata]{
			strip: func(table *metadatapb.TableMetadata) { each(allPartitions(table.GetPartitions()), strip) },
			text: list(allPartitions(partitions), "\n", func(partition *partitionpb) string {
				text := text(partition)
				if text == "" {
					return ""
				}
				return fmt.Sprintf("ON PARTITION %s:\n  %s", ident(partition.GetName()), strings.ReplaceAll(text, "\n", "\n  "))
			}),
		}
	}
	return []extra[*metadatapb.TableMetadata]{
		part(func(p *partitionpb) { p.Indexes = nil }, func(p *partitionpb) string { return plainIndexes(p.GetIndexes(), columns) }),
		part(func(p *partitionpb) { each(p.GetIndexes(), clearIndexComment) }, func(p *partitionpb) string { return indexComments(p.GetIndexes()) }),
		part(func(p *partitionpb) { p.CheckConstraints = nil }, func(p *partitionpb) string { return plainConstraints("CHECK", p.GetCheckConstraints()) }),
		part(func(p *partitionpb) { p.ExcludeConstraints = nil }, func(p *partitionpb) string { return plainConstraints("EXCLUDE", p.GetExcludeConstraints()) }),
	}
}

// allPartitions returns the partitions, each followed by the ones inside it.
func allPartitions(partitions []*metadatapb.TablePartitionMetadata) []*metadatapb.TablePartitionMetadata {
	var all []*metadatapb.TablePartitionMetadata
	for _, partition := range partitions {
		all = append(append(all, partition), allPartitions(partition.GetSubpartitions())...)
	}
	return all
}

// triggered is an object that triggers can be set on.
type triggered interface {
	proto.Message
	GetTriggers() []*metadatapb.TriggerMetadata
}

// triggerParts returns the triggers of an object and their comments as
// extras. The triggers a dump skips are extras of their own, since a renderer
// that writes the others leaves those out.
func triggerParts[T triggered](on string, object T, set func(T, []*metadatapb.TriggerMetadata)) []extra[T] {
	type triggerpb = metadatapb.TriggerMetadata
	var parts []extra[T]
	for _, skipped := range []bool{false, true} {
		in := func(trigger *triggerpb) bool { return trigger.GetSkipDump() == skipped }
		out := func(trigger *triggerpb) bool { return !in(trigger) }
		kept := slices.DeleteFunc(slices.Clone(object.GetTriggers()), out)
		parts = append(parts,
			extra[T]{
				strip: func(object T) { set(object, slices.DeleteFunc(object.GetTriggers(), in)) },
				text:  plainTriggers(on, kept),
			},
			extra[T]{
				strip: func(object T) {
					each(slices.DeleteFunc(slices.Clone(object.GetTriggers()), out), func(trigger *triggerpb) { trigger.Comment = "" })
				},
				text: list(kept, "\n", func(trigger *triggerpb) string {
					return plainFact("COMMENT ON TRIGGER "+ident(trigger.GetName()), trigger.GetComment())
				}),
			},
		)
	}
	return parts
}

func columnComments(columns []*metadatapb.ColumnMetadata) string {
	return list(columns, "\n", func(column *metadatapb.ColumnMetadata) string {
		return plainFact("COMMENT ON COLUMN "+ident(column.GetName()), column.GetComment())
	})
}

func clearColumnComment(column *metadatapb.ColumnMetadata) { column.Comment = "" }

func indexComments(indexes []*metadatapb.IndexMetadata) string {
	return list(indexes, "\n", func(index *metadatapb.IndexMetadata) string {
		return plainFact("COMMENT ON INDEX "+ident(index.GetName()), index.GetComment())
	})
}

func clearIndexComment(index *metadatapb.IndexMetadata) { index.Comment = "" }

func each[T any](items []T, do func(T)) {
	for _, item := range items {
		do(item)
	}
}

// list joins the texts of the items that are not empty.
func list[T any](items []T, separator string, text func(T) string) string {
	texts := make([]string, 0, len(items))
	for _, item := range items {
		if text := text(item); text != "" {
			texts = append(texts, text)
		}
	}
	return strings.Join(texts, separator)
}

// join puts the parts of a definition one blank line apart.
func join(parts ...string) string {
	return list(parts, "\n\n", strings.TrimSpace)
}

func plainTriggers(on string, triggers []*metadatapb.TriggerMetadata) string {
	return list(triggers, "\n\n", func(trigger *metadatapb.TriggerMetadata) string {
		body := strings.TrimSpace(trigger.GetBody())
		if body == "" {
			return ""
		}
		// PostgreSQL syncs the whole statement as the body.
		if len(body) < 6 || !strings.EqualFold(body[:6], "CREATE") {
			body = fmt.Sprintf("TRIGGER %s %s %s ON %s\n%s", ident(trigger.GetName()), trigger.GetTiming(), trigger.GetEvent(), on, body)
		}
		context := createdWith("sql_mode", trigger.GetSqlMode(), "character_set_client", trigger.GetCharacterSetClient(), "collation_connection", trigger.GetCollationConnection())
		return join(body, context, extensionMember(trigger.GetSkipDump()))
	})
}

// createdWith names the settings a MySQL-family program was created under,
// given as names and values. They change how its body parses, compares, and
// schedules.
func createdWith(namesAndValues ...string) string {
	var settings []string
	for i := 0; i < len(namesAndValues); i += 2 {
		if value := namesAndValues[i+1]; value != "" {
			settings = append(settings, namesAndValues[i]+"="+value)
		}
	}
	if len(settings) == 0 {
		return ""
	}
	return "-- created with " + strings.Join(settings, ", ")
}

// extensionMember marks an object PostgreSQL says an extension owns.
func extensionMember(skipDump bool) string {
	if !skipDump {
		return ""
	}
	return "MEMBER OF AN EXTENSION: the extension creates and upgrades it"
}

// ident writes a name as it is when it is a plain identifier, and quoted
// otherwise, so a name holding a comma or a space stays one name in a list.
func ident(name string) string {
	plain := name != ""
	for i, r := range name {
		if r != '_' && !unicode.IsLetter(r) && (i == 0 || (!unicode.IsDigit(r) && r != '$')) {
			plain = false
			break
		}
	}
	if plain {
		return name
	}
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
}

func idents(names []string) string {
	return list(names, ", ", ident)
}

// sqlString writes a value as a SQL string literal, so a value holding a comma
// or a quote stays one value.
func sqlString(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "''") + "'"
}

// viewColumns lists the synced columns of a view by name and type.
func viewColumns(columns []*metadatapb.ColumnMetadata) string {
	if len(columns) == 0 {
		return ""
	}
	return "COLUMNS:\n" + list(columns, "\n", func(column *metadatapb.ColumnMetadata) string {
		return fmt.Sprintf("  %s %s", ident(column.GetName()), column.GetType())
	})
}

// plainFact writes a fact the definition does not carry, such as an owner.
func plainFact(label string, value string) string {
	if value == "" {
		return ""
	}
	return label + ": " + value
}

func plainTable(engine storepb.Engine, schemaName string, table *metadatapb.TableMetadata) string {
	var b strings.Builder
	_, _ = fmt.Fprintf(&b, "TABLE %s (%s)", qualify(schemaName, table.GetName()), plainColumns(engine, table.GetColumns()))
	storage := table.GetEngine()
	// Hive's sync writes HDFS for every table without reading its storage.
	if engine == storepb.Engine_HIVE {
		storage = ""
	}
	for _, option := range []struct{ keyword, value string }{
		{keyword: "ENGINE=", value: storage},
		{keyword: "DEFAULT CHARSET=", value: table.GetCharset()},
		{keyword: "COLLATE=", value: table.GetCollation()},
		{keyword: "", value: table.GetCreateOptions()},
	} {
		if option.value != "" {
			_, _ = fmt.Fprintf(&b, " %s%s", option.keyword, option.value)
		}
	}
	return b.String()
}

// plainIndexes writes the indexes of an object whose columns are given. An
// expression that is one of those columns is a name and is quoted like one;
// any other expression is SQL and is written as synced.
func plainIndexes(indexes []*metadatapb.IndexMetadata, columns []*metadatapb.ColumnMetadata) string {
	columnNames := make(map[string]bool, len(columns))
	for _, column := range columns {
		columnNames[column.GetName()] = true
	}
	return list(indexes, "\n", func(index *metadatapb.IndexMetadata) string {
		// DynamoDB syncs an empty range index for a table with no range key.
		if index.GetDefinition() == "" && len(index.GetExpressions()) == 0 {
			return ""
		}
		return plainIndex(index, columnNames)
	})
}

func plainForeignKeys(keys []*metadatapb.ForeignKeyMetadata) string {
	return list(keys, "\n", func(key *metadatapb.ForeignKeyMetadata) string {
		definition := fmt.Sprintf("FOREIGN KEY %s (%s) REFERENCES %s (%s)", ident(key.GetName()), idents(key.GetColumns()), qualify(key.GetReferencedSchema(), key.GetReferencedTable()), idents(key.GetReferencedColumns()))
		matchType := key.GetMatchType()
		// MySQL and MariaDB report NONE, for a key declared with no MATCH.
		if strings.EqualFold(matchType, "NONE") {
			matchType = ""
		}
		for _, clause := range []struct{ keyword, value string }{
			{keyword: "MATCH", value: matchType},
			{keyword: "ON DELETE", value: key.GetOnDelete()},
			{keyword: "ON UPDATE", value: key.GetOnUpdate()},
		} {
			if clause.value != "" {
				definition += fmt.Sprintf(" %s %s", clause.keyword, clause.value)
			}
		}
		return definition
	})
}

func plainConstraints[T interface {
	GetName() string
	GetExpression() string
}](keyword string, constraints []T) string {
	return list(constraints, "\n", func(constraint T) string {
		return fmt.Sprintf("%s %s %s", keyword, ident(constraint.GetName()), constraint.GetExpression())
	})
}

// plainPartitions writes only the parts of a partition the sync holds. Hive
// syncs the names alone.
func plainPartitions(partitions []*metadatapb.TablePartitionMetadata) string {
	return list(partitions, "\n", func(partition *metadatapb.TablePartitionMetadata) string {
		definition := "PARTITION " + ident(partition.GetName())
		if kind := partition.GetType(); kind != metadatapb.TablePartitionMetadata_TYPE_UNSPECIFIED {
			definition += " BY " + strings.ReplaceAll(kind.String(), "_", " ")
		}
		if expression := partition.GetExpression(); expression != "" {
			definition += fmt.Sprintf(" (%s)", expression)
		}
		if value := partition.GetValue(); value != "" {
			definition += " VALUES " + value
		}
		// MySQL keeps the n of a PARTITIONS n clause here.
		if count := partition.GetUseDefault(); count != "" && count != "0" {
			definition += " PARTITIONS " + count
		}
		if subpartitions := plainPartitions(partition.GetSubpartitions()); subpartitions != "" {
			definition += "\n  " + strings.ReplaceAll(subpartitions, "\n", "\n  ")
		}
		return definition
	})
}

func plainRules(rules []*metadatapb.RuleMetadata) string {
	return list(rules, "\n", (*metadatapb.RuleMetadata).GetDefinition)
}

// invisibleIndexes names the indexes the optimizer ignores. Only the syncs
// below read visibility; another engine's index reads as invisible by default.
func invisibleIndexes(engine storepb.Engine, indexes []*metadatapb.IndexMetadata) string {
	switch engine {
	case storepb.Engine_MYSQL, storepb.Engine_MARIADB, storepb.Engine_OCEANBASE, storepb.Engine_ORACLE, storepb.Engine_TIDB:
	default:
		return ""
	}
	return list(indexes, "\n", func(index *metadatapb.IndexMetadata) string {
		if index.GetVisible() {
			return ""
		}
		return fmt.Sprintf("INDEX %s INVISIBLE", ident(index.GetName()))
	})
}

// defaultConstraintNames names the constraints that hold column defaults,
// which SQL Server syncs and a change to a default has to drop by name.
func defaultConstraintNames(columns []*metadatapb.ColumnMetadata) string {
	return list(columns, "\n", func(column *metadatapb.ColumnMetadata) string {
		name := column.GetDefaultConstraintName()
		if name == "" {
			return ""
		}
		return fmt.Sprintf("DEFAULT CONSTRAINT %s ON COLUMN %s", ident(name), ident(column.GetName()))
	})
}

// disabledRules names the rules that are switched off. Only PostgreSQL syncs
// rules, and it reads whether each one is enabled.
func disabledRules(rules []*metadatapb.RuleMetadata) string {
	return list(rules, "\n", func(rule *metadatapb.RuleMetadata) string {
		if rule.GetIsEnabled() {
			return ""
		}
		return fmt.Sprintf("RULE %s DISABLED", ident(rule.GetName()))
	})
}

func enableRule(rule *metadatapb.RuleMetadata) { rule.IsEnabled = true }

func plainExternalTable(engine storepb.Engine, schemaName string, table *metadatapb.ExternalTableMetadata) string {
	var b strings.Builder
	_, _ = fmt.Fprintf(&b, "EXTERNAL TABLE %s", qualify(schemaName, table.GetName()))
	if server := table.GetExternalServerName(); server != "" {
		_, _ = fmt.Fprintf(&b, " ON SERVER %s", ident(server))
	}
	if database := table.GetExternalDatabaseName(); database != "" {
		_, _ = fmt.Fprintf(&b, " DATABASE %s", ident(database))
	}
	_, _ = fmt.Fprintf(&b, " (%s)", plainColumns(engine, table.GetColumns()))
	return b.String()
}

// plainColumns writes the columns of a table on lines of their own.
func plainColumns(engine storepb.Engine, columns []*metadatapb.ColumnMetadata) string {
	return "\n" + list(columns, "", func(column *metadatapb.ColumnMetadata) string { return "  " + plainColumn(engine, column) + "\n" })
}

// syncsNullability reports whether the engine's sync reads column
// nullability. Where it does not, every column would read as NOT NULL, so the
// fallback writes no nullability at all.
func syncsNullability(engine storepb.Engine) bool {
	return engine != storepb.Engine_HIVE && engine != storepb.Engine_DYNAMODB
}

func plainColumn(engine storepb.Engine, column *metadatapb.ColumnMetadata) string {
	var b strings.Builder
	_, _ = fmt.Fprintf(&b, "%s %s", ident(column.GetName()), column.GetType())
	if value := column.GetCharacterSet(); value != "" {
		_, _ = fmt.Fprintf(&b, " CHARACTER SET %s", value)
	}
	if value := column.GetCollation(); value != "" {
		_, _ = fmt.Fprintf(&b, " COLLATE %s", value)
	}
	if generation := column.GetGeneration(); generation.GetExpression() != "" {
		_, _ = fmt.Fprintf(&b, " GENERATED ALWAYS AS (%s)", generation.GetExpression())
		switch generation.GetType() {
		case metadatapb.GenerationMetadata_TYPE_STORED:
			_, _ = b.WriteString(" STORED")
		case metadatapb.GenerationMetadata_TYPE_VIRTUAL:
			_, _ = b.WriteString(" VIRTUAL")
		default:
		}
	}
	if column.GetIsIdentity() {
		switch column.GetIdentityGeneration() {
		case metadatapb.ColumnMetadata_ALWAYS:
			_, _ = b.WriteString(" GENERATED ALWAYS AS IDENTITY")
		case metadatapb.ColumnMetadata_BY_DEFAULT:
			_, _ = b.WriteString(" GENERATED BY DEFAULT AS IDENTITY")
		default:
			_, _ = b.WriteString(" IDENTITY")
		}
	}
	if !column.GetNullable() && syncsNullability(engine) {
		_, _ = b.WriteString(" NOT NULL")
	}
	// The MySQL-family syncs keep AUTO_INCREMENT in the default. NULL is not
	// written: BigQuery stores it for a column with no default, and the
	// MySQL-family syncs cannot tell an explicit DEFAULT NULL from none.
	switch value := column.GetDefault(); {
	case value == "" || strings.EqualFold(value, "NULL"):
	case strings.EqualFold(value, "AUTO_INCREMENT"):
		_, _ = b.WriteString(" AUTO_INCREMENT")
	default:
		_, _ = fmt.Fprintf(&b, " DEFAULT %s", value)
	}
	if value := column.GetOnUpdate(); value != "" {
		_, _ = fmt.Fprintf(&b, " ON UPDATE %s", value)
	}
	if column.GetIsInvisible() {
		_, _ = b.WriteString(" INVISIBLE")
	}
	return b.String()
}

// plainIndex leaves visibility out: an engine whose sync never reads it would
// show every index as invisible.
func plainIndex(index *metadatapb.IndexMetadata, columnNames map[string]bool) string {
	kind := "INDEX"
	method := index.GetType()
	// The MySQL-family syncs keep FULLTEXT and SPATIAL as the type. They are
	// kinds of index, and their parts take no prefix length, though the sync
	// records one for a spatial part.
	keyLength := index.GetKeyLength()
	switch {
	case index.GetPrimary():
		kind = "PRIMARY KEY"
	case strings.EqualFold(method, "FULLTEXT"), strings.EqualFold(method, "SPATIAL"):
		kind = strings.ToUpper(method) + " INDEX"
		method = ""
		keyLength = nil
	case index.GetUnique():
		kind = "UNIQUE INDEX"
	default:
	}
	if definition := index.GetDefinition(); definition != "" {
		// Cassandra keeps the options of a secondary index here, as JSON.
		if strings.HasPrefix(strings.TrimSpace(definition), "{") {
			named := fmt.Sprintf("%s %s", kind, ident(index.GetName()))
			if method != "" {
				named += " USING " + method
			}
			return named + " OPTIONS " + definition
		}
		return definition
	}
	expressions := make([]string, 0, len(index.GetExpressions()))
	for i, expression := range index.GetExpressions() {
		if columnNames[expression] {
			expression = ident(expression)
		}
		if i < len(keyLength) && keyLength[i] > 0 {
			expression += fmt.Sprintf("(%d)", keyLength[i])
		}
		if i < len(index.GetDescending()) && index.GetDescending()[i] {
			expression += " DESC"
		}
		expressions = append(expressions, expression)
	}
	definition := fmt.Sprintf("%s %s", kind, ident(index.GetName()))
	if method != "" {
		definition += fmt.Sprintf(" USING %s", method)
	}
	definition = fmt.Sprintf("%s (%s)", definition, strings.Join(expressions, ", "))
	// Only ClickHouse syncs the granularity of a data-skipping index.
	if granularity := index.GetGranularity(); granularity > 0 {
		definition += fmt.Sprintf(" GRANULARITY %d", granularity)
	}
	return definition
}

func plainSequence(schemaName string, sequence *metadatapb.SequenceMetadata) string {
	var b strings.Builder
	_, _ = fmt.Fprintf(&b, "SEQUENCE %s", qualify(schemaName, sequence.GetName()))
	var missing []string
	for _, attribute := range []struct{ keyword, value, required string }{
		{keyword: "AS", value: sequence.GetDataType()},
		{keyword: "START", value: sequence.GetStart(), required: "start"},
		{keyword: "INCREMENT", value: sequence.GetIncrement(), required: "increment"},
		{keyword: "MINVALUE", value: sequence.GetMinValue()},
		{keyword: "MAXVALUE", value: sequence.GetMaxValue()},
		{keyword: "CACHE", value: sequence.GetCacheSize()},
	} {
		switch {
		case attribute.value != "":
			_, _ = fmt.Fprintf(&b, " %s %s", attribute.keyword, attribute.value)
		case attribute.required != "":
			missing = append(missing, attribute.required)
		default:
		}
	}
	if sequence.GetCycle() {
		_, _ = b.WriteString(" CYCLE")
	}
	if table := sequence.GetOwnerTable(); table != "" {
		_, _ = fmt.Fprintf(&b, " OWNED BY %s.%s", ident(table), ident(sequence.GetOwnerColumn()))
	}
	if len(missing) > 0 {
		_, _ = fmt.Fprintf(&b, "\n-- not synced: %s", strings.Join(missing, ", "))
	}
	return b.String()
}

func qualify(schemaName string, name string) string {
	if schemaName == "" {
		return ident(name)
	}
	return ident(schemaName) + "." + ident(name)
}
