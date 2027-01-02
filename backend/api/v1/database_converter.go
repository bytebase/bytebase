package v1

import (
	"strings"

	metadatapb "github.com/bytebase/omni/metadata"

	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
)

func convertStoreDatabaseMetadata(metadata *metadatapb.DatabaseSchemaMetadata, filter *metadataFilter, limit int) *v1pb.DatabaseMetadata {
	m := &v1pb.DatabaseMetadata{
		CharacterSet:          metadata.CharacterSet,
		Collation:             metadata.Collation,
		Owner:                 metadata.Owner,
		SearchPath:            metadata.SearchPath,
		Datashare:             metadata.Datashare,
		ServiceName:           metadata.ServiceName,
		DefaultSchema:         metadata.DefaultSchema,
		PlacementPolicy:       metadata.PlacementPolicy,
		TiflashReplicaCount:   metadata.TiflashReplica,
		TiflashLocationLabels: metadata.TiflashLocationLabels,
		Alters:                metadata.Alters,
		OtherObjects:          convertStoreObjects(metadata.OtherObjects),
		GrantStatements:       metadata.GrantStatements,
	}
	for _, trigger := range metadata.EventTriggers {
		if trigger == nil {
			continue
		}
		m.EventTriggers = append(m.EventTriggers, &v1pb.EventTriggerMetadata{
			Name:           trigger.Name,
			Event:          trigger.Event,
			Tags:           trigger.Tags,
			FunctionSchema: trigger.FunctionSchema,
			FunctionName:   trigger.FunctionName,
			Enabled:        trigger.Enabled,
			Comment:        trigger.Comment,
			SkipDump:       trigger.SkipDump,
			EnableMode:     trigger.EnableMode,
		})
	}
	for _, link := range metadata.LinkedDatabases {
		if link == nil {
			continue
		}
		m.LinkedDatabases = append(m.LinkedDatabases, &v1pb.LinkedDatabaseMetadata{
			Name:     link.Name,
			Username: link.Username,
			Host:     link.Host,
		})
	}
	for _, server := range metadata.ForeignServers {
		if server == nil {
			continue
		}
		m.ForeignServers = append(m.ForeignServers, &v1pb.ForeignServerMetadata{
			Name:    server.Name,
			Fdw:     server.Fdw,
			Options: server.Options,
			Type:    server.Type,
			Version: server.Version,
		})
	}
	for _, wrapper := range metadata.ForeignDataWrappers {
		if wrapper == nil {
			continue
		}
		m.ForeignDataWrappers = append(m.ForeignDataWrappers, &v1pb.ForeignDataWrapperMetadata{
			Name:      wrapper.Name,
			Handler:   wrapper.Handler,
			Validator: wrapper.Validator,
			Options:   wrapper.Options,
		})
	}

	for _, schema := range metadata.Schemas {
		if schema == nil {
			continue
		}
		if filter != nil && filter.schema != nil {
			if schema.Name != *filter.schema {
				continue
			}
		}
		s := &v1pb.SchemaMetadata{
			Name:     schema.Name,
			Owner:    schema.Owner,
			Comment:  schema.Comment,
			SkipDump: schema.SkipDump,
			Kind:     schema.Kind,
			Clauses:  schema.Clauses,
			Alters:   schema.Alters,
		}
		for _, table := range schema.Tables {
			if table == nil {
				continue
			}
			if filter != nil && filter.table != nil {
				if !filter.table.wildcard {
					if table.Name != filter.table.name {
						continue
					}
				} else {
					if !strings.Contains(strings.ToLower(table.Name), filter.table.name) {
						continue
					}
				}
			}
			s.Tables = append(s.Tables, convertStoreTableMetadata(table))
			if limit > 0 && len(s.Tables) >= limit {
				break
			}
		}
		for _, externalTable := range schema.ExternalTables {
			if externalTable == nil {
				continue
			}
			s.ExternalTables = append(s.ExternalTables, convertStoreExternalTableMetadata(externalTable))
		}
		// Only return table for request with a filter.
		if filter != nil {
			m.Schemas = append(m.Schemas, s)
			continue
		}

		for _, view := range schema.Views {
			if view == nil {
				continue
			}
			v1View := &v1pb.ViewMetadata{
				Name:         view.Name,
				Definition:   view.Definition,
				Comment:      view.Comment,
				SkipDump:     view.SkipDump,
				Rules:        convertStoreRules(view.Rules),
				Algorithm:    view.Algorithm,
				SqlSecurity:  view.SqlSecurity,
				CheckOption:  view.CheckOption,
				ListsColumns: view.ListsColumns,
				Clauses:      view.Clauses,
				Kind:         view.Kind,
				Alters:       view.Alters,
				SqlMode:      view.SqlMode,
				Mongodb:      convertStoreMongoDBView(view.Mongodb),
			}
			for _, index := range view.Indexes {
				if index == nil {
					continue
				}
				v1View.Indexes = append(v1View.Indexes, convertStoreIndexMetadata(index))
			}

			for _, column := range view.Columns {
				if column == nil {
					continue
				}
				v1View.Columns = append(v1View.Columns, convertStoreColumnMetadata(column))
			}

			for _, dependencyColumn := range view.DependencyColumns {
				if dependencyColumn == nil {
					continue
				}
				v1View.DependencyColumns = append(v1View.DependencyColumns, &v1pb.DependencyColumn{
					Schema: dependencyColumn.Schema,
					Table:  dependencyColumn.Table,
					Column: dependencyColumn.Column,
				})
			}

			for _, trigger := range view.Triggers {
				if trigger == nil {
					continue
				}

				v1View.Triggers = append(v1View.Triggers, convertStoreTriggerMetadata(trigger))
			}

			s.Views = append(s.Views, v1View)
		}
		for _, function := range schema.Functions {
			if function == nil {
				continue
			}
			v1Func := &v1pb.FunctionMetadata{
				Name:                function.Name,
				Definition:          function.Definition,
				Signature:           function.Signature,
				CharacterSetClient:  function.CharacterSetClient,
				CollationConnection: function.CollationConnection,
				DatabaseCollation:   function.DatabaseCollation,
				SqlMode:             function.SqlMode,
				Comment:             function.Comment,
				SkipDump:            function.SkipDump,
				Alters:              function.Alters,
			}
			for _, dep := range function.DependencyTables {
				v1Func.DependencyTables = append(v1Func.DependencyTables, &v1pb.DependencyTable{
					Schema: dep.Schema,
					Table:  dep.Table,
				})
			}
			s.Functions = append(s.Functions, v1Func)
		}
		for _, procedure := range schema.Procedures {
			if procedure == nil {
				continue
			}
			v1Procedure := &v1pb.ProcedureMetadata{
				Name:                procedure.Name,
				Definition:          procedure.Definition,
				Signature:           procedure.Signature,
				CharacterSetClient:  procedure.CharacterSetClient,
				CollationConnection: procedure.CollationConnection,
				DatabaseCollation:   procedure.DatabaseCollation,
				SqlMode:             procedure.SqlMode,
				Comment:             procedure.Comment,
				SkipDump:            procedure.SkipDump,
				Alters:              procedure.Alters,
			}
			s.Procedures = append(s.Procedures, v1Procedure)
		}
		for _, p := range schema.Packages {
			if p == nil {
				continue
			}
			v1Package := &v1pb.PackageMetadata{
				Name:                p.Name,
				Definition:          p.Definition,
				CharacterSetClient:  p.CharacterSetClient,
				CollationConnection: p.CollationConnection,
				DatabaseCollation:   p.DatabaseCollation,
				SqlMode:             p.SqlMode,
			}
			if b := p.Body; b != nil {
				v1Package.Body = &v1pb.PackageBodyMetadata{
					Definition:          b.Definition,
					CharacterSetClient:  b.CharacterSetClient,
					CollationConnection: b.CollationConnection,
					SqlMode:             b.SqlMode,
				}
			}
			s.Packages = append(s.Packages, v1Package)
		}
		for _, task := range schema.Tasks {
			if task == nil {
				continue
			}
			v1Task := &v1pb.TaskMetadata{
				Name:         task.Name,
				Id:           task.Id,
				Owner:        task.Owner,
				Comment:      task.Comment,
				Warehouse:    task.Warehouse,
				Schedule:     task.Schedule,
				Predecessors: task.Predecessors,
				State:        v1pb.TaskMetadata_State(task.State),
				Condition:    task.Condition,
				Definition:   task.Definition,
				Body:         task.Body,
				Clauses:      task.Clauses,
			}
			s.Tasks = append(s.Tasks, v1Task)
		}
		for _, stream := range schema.Streams {
			if stream == nil {
				continue
			}
			v1Stream := &v1pb.StreamMetadata{
				Name:       stream.Name,
				TableName:  stream.TableName,
				Owner:      stream.Owner,
				Comment:    stream.Comment,
				Type:       v1pb.StreamMetadata_Type(stream.Type),
				Stale:      stream.Stale,
				Mode:       v1pb.StreamMetadata_Mode(stream.Mode),
				Definition: stream.Definition,
				SourceType: stream.SourceType,
				Alters:     stream.Alters,
			}
			s.Streams = append(s.Streams, v1Stream)
		}

		for _, sequence := range schema.Sequences {
			if sequence == nil {
				continue
			}
			v1Sequence := &v1pb.SequenceMetadata{
				Name:        sequence.Name,
				DataType:    sequence.DataType,
				Start:       sequence.Start,
				MinValue:    sequence.MinValue,
				MaxValue:    sequence.MaxValue,
				Increment:   sequence.Increment,
				Cycle:       sequence.Cycle,
				CacheSize:   sequence.CacheSize,
				LastValue:   sequence.LastValue,
				OwnerTable:  sequence.OwnerTable,
				OwnerColumn: sequence.OwnerColumn,
				Comment:     sequence.Comment,
				SkipDump:    sequence.SkipDump,
				Order:       sequence.Order,
				Keep:        sequence.Keep,
				Scale:       sequence.Scale,
				Extend:      sequence.Extend,
				Session:     sequence.Session,
				Sharded:     sequence.Sharded,
				Unlogged:    sequence.Unlogged,
				Clauses:     sequence.Clauses,
			}
			s.Sequences = append(s.Sequences, v1Sequence)
		}

		for _, event := range schema.Events {
			if event == nil {
				continue
			}
			v1Event := &v1pb.EventMetadata{
				Name:                 event.Name,
				TimeZone:             event.TimeZone,
				Definition:           event.Definition,
				SqlMode:              event.SqlMode,
				CharacterSetClient:   event.CharacterSetClient,
				CollationConnection:  event.CollationConnection,
				Comment:              event.Comment,
				Definer:              event.Definer,
				ExecuteAt:            event.ExecuteAt,
				IntervalValue:        event.IntervalValue,
				IntervalField:        event.IntervalField,
				Starts:               event.Starts,
				Ends:                 event.Ends,
				Status:               convertStoreEventStatus(event.Status),
				OnCompletionPreserve: event.OnCompletionPreserve,
				Body:                 event.Body,
			}
			s.Events = append(s.Events, v1Event)
		}

		for _, enum := range schema.EnumTypes {
			if enum == nil {
				continue
			}
			v1Enum := &v1pb.EnumTypeMetadata{
				Name:     enum.Name,
				Values:   enum.Values,
				Comment:  enum.Comment,
				SkipDump: enum.SkipDump,
			}
			s.EnumTypes = append(s.EnumTypes, v1Enum)
		}

		for _, composite := range schema.CompositeTypes {
			if composite == nil {
				continue
			}
			v1Composite := &v1pb.CompositeTypeMetadata{
				Name:     composite.Name,
				Comment:  composite.Comment,
				SkipDump: composite.SkipDump,
			}
			for _, attribute := range composite.Attributes {
				if attribute == nil {
					continue
				}
				v1Composite.Attributes = append(v1Composite.Attributes, &v1pb.CompositeTypeAttribute{
					Name:      attribute.Name,
					Type:      attribute.Type,
					Collation: attribute.Collation,
					Comment:   attribute.Comment,
				})
			}
			s.CompositeTypes = append(s.CompositeTypes, v1Composite)
		}

		for _, matview := range schema.MaterializedViews {
			if matview == nil {
				continue
			}
			v1Matview := &v1pb.MaterializedViewMetadata{
				Name:              matview.Name,
				Definition:        matview.Definition,
				Comment:           matview.Comment,
				SkipDump:          matview.SkipDump,
				Tablespace:        matview.Tablespace,
				StorageParameters: matview.StorageParameters,
				Refresh:           matview.Refresh,
				ForeignKeys:       convertStoreForeignKeys(matview.ForeignKeys),
				SortingKeys:       matview.SortingKeys,
				Clauses:           matview.Clauses,
				PartitionBy:       matview.PartitionBy,
				Kind:              matview.Kind,
				Elements:          matview.Elements,
				Alters:            matview.Alters,
			}
			for _, column := range matview.Columns {
				if column == nil {
					continue
				}
				v1Matview.Columns = append(v1Matview.Columns, convertStoreColumnMetadata(column))
			}
			for _, partition := range matview.Partitions {
				if partition == nil {
					continue
				}
				v1Matview.Partitions = append(v1Matview.Partitions, convertStoreTablePartitionMetadata(partition))
			}

			for _, dependencyColumn := range matview.DependencyColumns {
				if dependencyColumn == nil {
					continue
				}
				v1Matview.DependencyColumns = append(v1Matview.DependencyColumns,
					&v1pb.DependencyColumn{
						Schema: dependencyColumn.Schema,
						Table:  dependencyColumn.Table,
						Column: dependencyColumn.Column,
					})
			}

			for _, index := range matview.Indexes {
				if index == nil {
					continue
				}
				v1Matview.Indexes = append(v1Matview.Indexes, convertStoreIndexMetadata(index))
			}

			for _, trigger := range matview.Triggers {
				if trigger == nil {
					continue
				}
				v1Matview.Triggers = append(v1Matview.Triggers, convertStoreTriggerMetadata(trigger))
			}

			s.MaterializedViews = append(s.MaterializedViews, v1Matview)
		}

		s.Synonyms = convertStoreSynonyms(schema.Synonyms)
		s.OtherObjects = convertStoreObjects(schema.OtherObjects)
		for _, collation := range schema.Collations {
			if collation == nil {
				continue
			}
			s.Collations = append(s.Collations, &v1pb.CollationMetadata{
				Name:          collation.Name,
				Provider:      collation.Provider,
				Locale:        collation.Locale,
				LcCollate:     collation.LcCollate,
				LcCtype:       collation.LcCtype,
				Deterministic: collation.Deterministic,
				Comment:       collation.Comment,
				SkipDump:      collation.SkipDump,
				Rules:         collation.Rules,
			})
		}
		for _, rangeType := range schema.RangeTypes {
			if rangeType == nil {
				continue
			}
			s.RangeTypes = append(s.RangeTypes, &v1pb.RangeTypeMetadata{
				Name:           rangeType.Name,
				Subtype:        rangeType.Subtype,
				SubtypeOpclass: rangeType.SubtypeOpclass,
				Collation:      rangeType.Collation,
				Canonical:      rangeType.Canonical,
				SubtypeDiff:    rangeType.SubtypeDiff,
				MultirangeName: rangeType.MultirangeName,
				Comment:        rangeType.Comment,
				SkipDump:       rangeType.SkipDump,
			})
		}
		for _, domain := range schema.Domains {
			if domain == nil {
				continue
			}
			s.Domains = append(s.Domains, &v1pb.DomainMetadata{
				Name:             domain.Name,
				BaseType:         domain.BaseType,
				Collation:        domain.Collation,
				Default:          domain.Default,
				NotNull:          domain.NotNull,
				CheckConstraints: convertStoreCheckConstraints(domain.CheckConstraints),
				Comment:          domain.Comment,
				SkipDump:         domain.SkipDump,
			})
		}
		for _, userType := range schema.UserDefinedTypes {
			if userType == nil {
				continue
			}
			v1UserType := &v1pb.UserDefinedTypeMetadata{
				Name:             userType.Name,
				BaseType:         userType.BaseType,
				Nullable:         userType.Nullable,
				CheckConstraints: convertStoreCheckConstraints(userType.CheckConstraints),
			}
			for _, column := range userType.Columns {
				if column != nil {
					v1UserType.Columns = append(v1UserType.Columns, convertStoreColumnMetadata(column))
				}
			}
			for _, index := range userType.Indexes {
				if index != nil {
					v1UserType.Indexes = append(v1UserType.Indexes, convertStoreIndexMetadata(index))
				}
			}
			s.UserDefinedTypes = append(s.UserDefinedTypes, v1UserType)
		}
		for _, index := range schema.OtherIndexes {
			if index == nil {
				continue
			}
			v1Index := &v1pb.SchemaIndexMetadata{
				Schema: index.Schema,
				Table:  index.Table,
			}
			if index.Index != nil {
				v1Index.Index = convertStoreIndexMetadata(index.Index)
			}
			s.OtherIndexes = append(s.OtherIndexes, v1Index)
		}

		m.Schemas = append(m.Schemas, s)
	}
	for _, extension := range metadata.Extensions {
		if extension == nil {
			continue
		}
		m.Extensions = append(m.Extensions, &v1pb.ExtensionMetadata{
			Name:        extension.Name,
			Schema:      extension.Schema,
			Version:     extension.Version,
			Description: extension.Description,
		})
	}
	return m
}

func convertStoreIndexMetadata(index *metadatapb.IndexMetadata) *v1pb.IndexMetadata {
	return &v1pb.IndexMetadata{
		Name:              index.Name,
		Expressions:       index.Expressions,
		KeyLength:         index.KeyLength,
		Descending:        index.Descending,
		Type:              index.Type,
		Unique:            index.Unique,
		Primary:           index.Primary,
		Visible:           index.Visible,
		Comment:           index.Comment,
		Definition:        index.Definition,
		ParentIndexSchema: index.ParentIndexSchema,
		ParentIndexName:   index.ParentIndexName,
		Granularity:       index.Granularity,
		IsConstraint:      index.IsConstraint,
		SpatialConfig:     convertStoreSpatialIndexConfig(index.SpatialConfig),
		OpclassNames:      index.OpclassNames,
		OpclassDefaults:   index.OpclassDefaults,
		Constraints:       convertStoreIndexConstraints(index.Constraints),
		Vector:            index.IsVector,
		Global:            index.IsGlobal,
		Scope:             index.Scope,
		StoringColumns:    index.StoringColumns,
		VectorParams:      index.VectorParams,
		Parser:            index.Parser,
		ParserProperties:  index.ParserProperties,
		KeyBlockSize:      index.KeyBlockSize,
		WithoutOverlaps:   index.WithoutOverlaps,
		DataCompression:   index.DataCompression,
		Deferrable:        index.Deferrable,
		InitiallyDeferred: index.InitiallyDeferred,
		ConstraintComment: index.ConstraintComment,
		Predicate:         index.Predicate,
		Options:           index.Options,
		Rely:              index.Rely,
		Collations:        index.Collations,
		NullsFirst:        index.NullsFirst,
		Clauses:           index.Clauses,
		Disabled:          index.Disabled,
		NotEnforced:       index.NotEnforced,
		NotValidated:      index.NotValidated,
	}
}

func convertStoreIndexConstraints(constraints []*metadatapb.IndexConstraintMetadata) []*v1pb.IndexConstraintMetadata {
	var result []*v1pb.IndexConstraintMetadata
	for _, constraint := range constraints {
		if constraint == nil {
			continue
		}
		result = append(result, &v1pb.IndexConstraintMetadata{
			Name:    constraint.Name,
			Columns: constraint.Columns,
			Primary: constraint.Primary,
		})
	}
	return result
}

func convertStoreSynonyms(synonyms []*metadatapb.SynonymMetadata) []*v1pb.SynonymMetadata {
	var result []*v1pb.SynonymMetadata
	for _, synonym := range synonyms {
		if synonym == nil {
			continue
		}
		result = append(result, &v1pb.SynonymMetadata{
			Name:           synonym.Name,
			TargetSchema:   synonym.TargetSchema,
			TargetName:     synonym.TargetName,
			TargetDbLink:   synonym.TargetDbLink,
			TargetDatabase: synonym.TargetDatabase,
			TargetServer:   synonym.TargetServer,
		})
	}
	return result
}

func convertStoreRules(rules []*metadatapb.RuleMetadata) []*v1pb.RuleMetadata {
	var result []*v1pb.RuleMetadata
	for _, rule := range rules {
		if rule == nil {
			continue
		}
		result = append(result, &v1pb.RuleMetadata{
			Name:       rule.Name,
			Event:      rule.Event,
			Condition:  rule.Condition,
			Action:     rule.Action,
			Instead:    rule.IsInstead,
			Enabled:    rule.IsEnabled,
			Definition: rule.Definition,
			EnableMode: rule.EnableMode,
		})
	}
	return result
}

func convertStoreTableMetadata(table *metadatapb.TableMetadata) *v1pb.TableMetadata {
	t := &v1pb.TableMetadata{
		Name:          table.Name,
		Engine:        table.Engine,
		Collation:     table.Collation,
		RowCount:      table.RowCount,
		DataSize:      table.DataSize,
		IndexSize:     table.IndexSize,
		DataFree:      table.DataFree,
		CreateOptions: table.CreateOptions,
		Comment:       table.Comment,
		Charset:       table.Charset,
		Owner:         table.Owner,
		SortingKeys:   table.SortingKeys,
		SkipDump:      table.SkipDump,

		ShardingInfo:           table.ShardingInfo,
		PrimaryKeyType:         table.PrimaryKeyType,
		ColumnGroups:           table.ColumnGroups,
		GlobalTemporary:        table.IsGlobalTemporary,
		OnCommit:               table.OnCommit,
		PlacementPolicy:        table.PlacementPolicy,
		TtlColumn:              table.TtlColumn,
		TtlInterval:            table.TtlInterval,
		TtlEnabled:             table.TtlEnable,
		TtlJobInterval:         table.TtlJobInterval,
		AutoIdCache:            table.AutoIdCache,
		PreSplitRegions:        table.PreSplitRegions,
		TiflashReplicaCount:    table.TiflashReplica,
		TiflashLocationLabels:  table.TiflashLocationLabels,
		Tablespace:             table.Tablespace,
		HasMaterializedViewLog: table.HasMaterializedViewLog,
		StorageParameters:      table.StorageParameters,
		ExcludeConstraints:     convertStoreExcludeConstraints(table.ExcludeConstraints),
		Unlogged:               table.Unlogged,
		RowLevelSecurity:       table.RowLevelSecurity,
		ForceRowLevelSecurity:  table.ForceRowLevelSecurity,
		Policies:               convertStorePolicies(table.Policies),
		SystemTime:             convertStoreSystemTimeMetadata(table.SystemTime),
		DataCompression:        table.DataCompression,
		Kind:                   table.Kind,
		Elements:               table.Elements,
		Clauses:                table.Clauses,
		Query:                  table.Query,
		PartitionBy:            table.PartitionBy,
		Alters:                 table.Alters,
		ColumnsOmitted:         table.ColumnsOmitted,
	}
	if p := table.ApplicationPeriod; p != nil {
		t.ApplicationPeriod = &v1pb.PeriodMetadata{Name: p.Name, StartColumn: p.StartColumn, EndColumn: p.EndColumn}
	}
	for _, family := range table.ColumnFamilies {
		t.ColumnFamilies = append(t.ColumnFamilies, &v1pb.ColumnFamilyMetadata{Name: family.Name, Columns: family.Columns})
	}
	for _, partition := range table.Partitions {
		if partition == nil {
			continue
		}
		t.Partitions = append(t.Partitions, convertStoreTablePartitionMetadata(partition))
	}
	t.Rules = convertStoreRules(table.Rules)

	for _, column := range table.Columns {
		if column == nil {
			continue
		}
		t.Columns = append(t.Columns, convertStoreColumnMetadata(column))
	}
	for _, index := range table.Indexes {
		if index == nil {
			continue
		}
		t.Indexes = append(t.Indexes, convertStoreIndexMetadata(index))
	}
	t.ForeignKeys = convertStoreForeignKeys(table.ForeignKeys)
	t.CheckConstraints = convertStoreCheckConstraints(table.CheckConstraints)
	for _, trigger := range table.Triggers {
		if trigger == nil {
			continue
		}
		t.Triggers = append(t.Triggers, convertStoreTriggerMetadata(trigger))
	}
	for _, parent := range table.Inherits {
		if parent == nil {
			continue
		}
		t.Inherits = append(t.Inherits, &v1pb.DependencyTable{Schema: parent.Schema, Table: parent.Table})
	}
	return t
}

func convertStorePolicies(policies []*metadatapb.PolicyMetadata) []*v1pb.PolicyMetadata {
	var result []*v1pb.PolicyMetadata
	for _, p := range policies {
		if p == nil {
			continue
		}
		result = append(result, &v1pb.PolicyMetadata{
			Name:            p.Name,
			Restrictive:     p.Restrictive,
			Command:         p.Command,
			Roles:           p.Roles,
			UsingExpression: p.UsingExpression,
			CheckExpression: p.CheckExpression,
			Comment:         p.Comment,
		})
	}
	return result
}

func convertV1Policies(policies []*v1pb.PolicyMetadata) []*metadatapb.PolicyMetadata {
	var result []*metadatapb.PolicyMetadata
	for _, p := range policies {
		if p == nil {
			continue
		}
		result = append(result, &metadatapb.PolicyMetadata{
			Name:            p.Name,
			Restrictive:     p.Restrictive,
			Command:         p.Command,
			Roles:           p.Roles,
			UsingExpression: p.UsingExpression,
			CheckExpression: p.CheckExpression,
			Comment:         p.Comment,
		})
	}
	return result
}

func convertStoreSystemTimeMetadata(systemTime *metadatapb.SystemTimeMetadata) *v1pb.SystemTimeMetadata {
	if systemTime == nil {
		return nil
	}
	return &v1pb.SystemTimeMetadata{
		StartColumn:            systemTime.StartColumn,
		EndColumn:              systemTime.EndColumn,
		SystemVersioning:       systemTime.SystemVersioning,
		HistorySchema:          systemTime.HistorySchema,
		HistoryTable:           systemTime.HistoryTable,
		HistoryRetentionPeriod: systemTime.HistoryRetentionPeriod,
	}
}

func convertV1SystemTimeMetadata(systemTime *v1pb.SystemTimeMetadata) *metadatapb.SystemTimeMetadata {
	if systemTime == nil {
		return nil
	}
	return &metadatapb.SystemTimeMetadata{
		StartColumn:            systemTime.StartColumn,
		EndColumn:              systemTime.EndColumn,
		SystemVersioning:       systemTime.SystemVersioning,
		HistorySchema:          systemTime.HistorySchema,
		HistoryTable:           systemTime.HistoryTable,
		HistoryRetentionPeriod: systemTime.HistoryRetentionPeriod,
	}
}

func convertStoreObjects(objects []*metadatapb.ObjectMetadata) []*v1pb.ObjectMetadata {
	var result []*v1pb.ObjectMetadata
	for _, object := range objects {
		if object == nil {
			continue
		}
		result = append(result, &v1pb.ObjectMetadata{
			Type:       object.Type,
			Name:       object.Name,
			Definition: object.Definition,
			Clauses:    object.Clauses,
			Alters:     object.Alters,
		})
	}
	return result
}

func convertStoreMongoDBView(view *metadatapb.MongoDBViewMetadata) *v1pb.MongoDBViewMetadata {
	if view == nil {
		return nil
	}
	return &v1pb.MongoDBViewMetadata{
		ViewOn:   view.ViewOn,
		Pipeline: view.Pipeline,
		Options:  view.Options,
	}
}

func convertStoreTriggerMetadata(trigger *metadatapb.TriggerMetadata) *v1pb.TriggerMetadata {
	return &v1pb.TriggerMetadata{
		Name:                trigger.Name,
		Timing:              trigger.Timing,
		Event:               trigger.Event,
		Body:                trigger.Body,
		SqlMode:             trigger.SqlMode,
		CharacterSetClient:  trigger.CharacterSetClient,
		CollationConnection: trigger.CollationConnection,
		Comment:             trigger.Comment,
		SkipDump:            trigger.SkipDump,
		Disabled:            trigger.Disabled,
		Level:               trigger.Level,
		Condition:           trigger.Condition,
		Referencing:         trigger.Referencing,
		Clauses:             trigger.Clauses,
		EnableMode:          trigger.EnableMode,
		FiringOrder:         trigger.FiringOrder,
	}
}

func convertStoreExternalTableMetadata(externalTable *metadatapb.ExternalTableMetadata) *v1pb.ExternalTableMetadata {
	t := &v1pb.ExternalTableMetadata{
		Name:                 externalTable.Name,
		ExternalServerName:   externalTable.ExternalServerName,
		ExternalDatabaseName: externalTable.ExternalDatabaseName,
		Options:              externalTable.Options,
		Location:             externalTable.Location,
		Format:               externalTable.Format,
		SkipDump:             externalTable.SkipDump,
		CheckConstraints:     convertStoreCheckConstraints(externalTable.CheckConstraints),
		Pattern:              externalTable.Pattern,
		AutoRefresh:          externalTable.AutoRefresh,
		Comment:              externalTable.Comment,
		ForeignKeys:          convertStoreForeignKeys(externalTable.ForeignKeys),
		SortingKeys:          externalTable.SortingKeys,
		Kind:                 externalTable.Kind,
		Clauses:              externalTable.Clauses,
		PartitionBy:          externalTable.PartitionBy,
		Alters:               externalTable.Alters,
	}
	for _, trigger := range externalTable.Triggers {
		if trigger == nil {
			continue
		}
		t.Triggers = append(t.Triggers, convertStoreTriggerMetadata(trigger))
	}
	// Now we'd like to return column info for external table by default.
	for _, column := range externalTable.Columns {
		if column == nil {
			continue
		}
		t.Columns = append(t.Columns, convertStoreColumnMetadata(column))
	}
	for _, partition := range externalTable.Partitions {
		if partition == nil {
			continue
		}
		t.Partitions = append(t.Partitions, convertStoreTablePartitionMetadata(partition))
	}
	for _, index := range externalTable.Indexes {
		if index == nil {
			continue
		}
		t.Indexes = append(t.Indexes, convertStoreIndexMetadata(index))
	}
	return t
}

func convertV1ExternalTableMetadata(externalTable *v1pb.ExternalTableMetadata) *metadatapb.ExternalTableMetadata {
	t := &metadatapb.ExternalTableMetadata{
		Name:                 externalTable.Name,
		ExternalServerName:   externalTable.ExternalServerName,
		ExternalDatabaseName: externalTable.ExternalDatabaseName,
		Options:              externalTable.Options,
		Location:             externalTable.Location,
		Format:               externalTable.Format,
		SkipDump:             externalTable.SkipDump,
		CheckConstraints:     convertV1CheckConstraints(externalTable.CheckConstraints),
		Pattern:              externalTable.Pattern,
		AutoRefresh:          externalTable.AutoRefresh,
		Comment:              externalTable.Comment,
		ForeignKeys:          convertV1ForeignKeys(externalTable.ForeignKeys),
		SortingKeys:          externalTable.SortingKeys,
		Kind:                 externalTable.Kind,
		Clauses:              externalTable.Clauses,
		PartitionBy:          externalTable.PartitionBy,
		Alters:               externalTable.Alters,
	}
	for _, column := range externalTable.Columns {
		if column == nil {
			continue
		}
		t.Columns = append(t.Columns, convertV1ColumnMetadata(column))
	}
	for _, trigger := range externalTable.Triggers {
		if trigger == nil {
			continue
		}
		t.Triggers = append(t.Triggers, convertV1TriggerMetadata(trigger))
	}
	for _, partition := range externalTable.Partitions {
		if partition == nil {
			continue
		}
		t.Partitions = append(t.Partitions, convertV1TablePartitionMetadata(partition))
	}
	for _, index := range externalTable.Indexes {
		if index == nil {
			continue
		}
		t.Indexes = append(t.Indexes, convertV1IndexMetadata(index))
	}
	return t
}

func convertStoreTablePartitionMetadata(partition *metadatapb.TablePartitionMetadata) *v1pb.TablePartitionMetadata {
	metadata := &v1pb.TablePartitionMetadata{
		Name:               partition.Name,
		Expression:         partition.Expression,
		Value:              partition.Value,
		UseDefault:         partition.UseDefault,
		CheckConstraints:   convertStoreCheckConstraints(partition.CheckConstraints),
		ExcludeConstraints: convertStoreExcludeConstraints(partition.ExcludeConstraints),
		Schema:             partition.Schema,
		Comment:            partition.Comment,
		SplitSize:          partition.SplitSize,
		AutoSize:           partition.AutoSize,
		Algorithm:          partition.Algorithm,
		IntervalClause:     partition.IntervalClause,
		Tablespace:         partition.Tablespace,
		StorageParameters:  partition.StorageParameters,
		PlacementPolicy:    partition.PlacementPolicy,
		NotNullConstraints: convertStoreNotNullConstraints(partition.NotNullConstraints),
		Clauses:            partition.Clauses,
		Alters:             partition.Alters,
	}
	switch partition.Type {
	case metadatapb.TablePartitionMetadata_RANGE:
		metadata.Type = v1pb.TablePartitionMetadata_RANGE
	case metadatapb.TablePartitionMetadata_RANGE_COLUMNS:
		metadata.Type = v1pb.TablePartitionMetadata_RANGE_COLUMNS
	case metadatapb.TablePartitionMetadata_LIST:
		metadata.Type = v1pb.TablePartitionMetadata_LIST
	case metadatapb.TablePartitionMetadata_LIST_COLUMNS:
		metadata.Type = v1pb.TablePartitionMetadata_LIST_COLUMNS
	case metadatapb.TablePartitionMetadata_HASH:
		metadata.Type = v1pb.TablePartitionMetadata_HASH
	case metadatapb.TablePartitionMetadata_LINEAR_HASH:
		metadata.Type = v1pb.TablePartitionMetadata_LINEAR_HASH
	case metadatapb.TablePartitionMetadata_KEY:
		metadata.Type = v1pb.TablePartitionMetadata_KEY
	case metadatapb.TablePartitionMetadata_LINEAR_KEY:
		metadata.Type = v1pb.TablePartitionMetadata_LINEAR_KEY
	case metadatapb.TablePartitionMetadata_SYSTEM_TIME:
		metadata.Type = v1pb.TablePartitionMetadata_SYSTEM_TIME
	default:
		metadata.Type = v1pb.TablePartitionMetadata_TYPE_UNSPECIFIED
	}
	for _, index := range partition.Indexes {
		if index == nil {
			continue
		}
		metadata.Indexes = append(metadata.Indexes, convertStoreIndexMetadata(index))
	}
	for _, subpartition := range partition.Subpartitions {
		if subpartition == nil {
			continue
		}
		metadata.Subpartitions = append(metadata.Subpartitions, convertStoreTablePartitionMetadata(subpartition))
	}
	for _, subpartition := range partition.SubpartitionTemplate {
		if subpartition == nil {
			continue
		}
		metadata.TemplateSubpartitions = append(metadata.TemplateSubpartitions, convertStoreTablePartitionMetadata(subpartition))
	}
	return metadata
}

func convertStoreCheckConstraints(checks []*metadatapb.CheckConstraintMetadata) []*v1pb.CheckConstraintMetadata {
	var result []*v1pb.CheckConstraintMetadata
	for _, check := range checks {
		if check == nil {
			continue
		}
		result = append(result, &v1pb.CheckConstraintMetadata{
			Name:              check.Name,
			Expression:        check.Expression,
			Comment:           check.Comment,
			NotEnforced:       check.NotEnforced,
			NotValidated:      check.NotValidated,
			NotForReplication: check.NotForReplication,
			Inherited:         check.Inherited,
			Rely:              check.Rely,
			Deferrable:        check.Deferrable,
			InitiallyDeferred: check.InitiallyDeferred,
		})
	}
	return result
}

func convertStoreExcludeConstraints(excludes []*metadatapb.ExcludeConstraintMetadata) []*v1pb.ExcludeConstraintMetadata {
	var result []*v1pb.ExcludeConstraintMetadata
	for _, exclude := range excludes {
		if exclude == nil {
			continue
		}
		result = append(result, &v1pb.ExcludeConstraintMetadata{
			Name:       exclude.Name,
			Expression: exclude.Expression,
			Comment:    exclude.Comment,
		})
	}
	return result
}

func convertStoreNotNullConstraints(constraints []*metadatapb.NotNullConstraintMetadata) []*v1pb.NotNullConstraintMetadata {
	var result []*v1pb.NotNullConstraintMetadata
	for _, c := range constraints {
		if c == nil {
			continue
		}
		result = append(result, &v1pb.NotNullConstraintMetadata{
			Column:       c.Column,
			Name:         c.Name,
			NoInherit:    c.NoInherit,
			NotValidated: c.NotValidated,
			Comment:      c.Comment,
		})
	}
	return result
}

func convertStoreColumnMetadata(column *metadatapb.ColumnMetadata) *v1pb.ColumnMetadata {
	metadata := &v1pb.ColumnMetadata{
		Name:                  column.Name,
		Position:              column.Position,
		HasDefault:            column.Default != "",
		DefaultOnNull:         column.DefaultOnNull,
		OnUpdate:              column.OnUpdate,
		Nullable:              column.Nullable,
		Type:                  column.Type,
		CharacterSet:          column.CharacterSet,
		Collation:             column.Collation,
		Comment:               column.Comment,
		Generation:            convertStoreGenerationMetadata(column.Generation),
		IdentityGeneration:    v1pb.ColumnMetadata_IdentityGeneration(column.IdentityGeneration),
		IsIdentity:            column.IsIdentity,
		IdentitySeed:          column.IdentitySeed,
		IdentityIncrement:     column.IdentityIncrement,
		DefaultConstraintName: column.DefaultConstraintName,
		Default:               column.Default,
		Srid:                  column.Srid,
		IsInvisible:           column.IsInvisible,
		IsRowguidcol:          column.IsRowguidcol,

		Options:                      column.Options,
		CollationSchema:              column.CollationSchema,
		DefaultDropped:               column.DefaultDropped,
		GeneratedInvisiblePrimaryKey: column.IsGeneratedInvisiblePrimaryKey,
		NotSecondary:                 column.NotSecondary,
		CharacterSetInherited:        column.CharsetInherited,
		CollationInherited:           column.CollationInherited,
		WithoutSystemVersioning:      column.WithoutSystemVersioning,
		Sparse:                       column.IsSparse,
		Inherited:                    column.Inherited,
		NotNullConstraintName:        column.NotNullConstraintName,
		NotNullNoInherit:             column.NotNullNoInherit,
		NotNullNotValidated:          column.NotNullNotValidated,
		NotNullInherited:             column.NotNullInherited,
		NotNullConstraintComment:     column.NotNullConstraintComment,
		Clauses:                      column.Clauses,
		DeclaredType:                 column.DeclaredType,
	}
	switch column.IdentityGeneration {
	case metadatapb.ColumnMetadata_ALWAYS:
		metadata.IdentityGeneration = v1pb.ColumnMetadata_ALWAYS
	case metadatapb.ColumnMetadata_BY_DEFAULT:
		metadata.IdentityGeneration = v1pb.ColumnMetadata_BY_DEFAULT
	default:
		metadata.IdentityGeneration = v1pb.ColumnMetadata_IDENTITY_GENERATION_UNSPECIFIED
	}
	return metadata
}

func convertStoreGenerationMetadata(generation *metadatapb.GenerationMetadata) *v1pb.GenerationMetadata {
	if generation == nil {
		return nil
	}
	meta := &v1pb.GenerationMetadata{
		Expression: generation.Expression,
	}
	switch generation.Type {
	case metadatapb.GenerationMetadata_TYPE_VIRTUAL:
		meta.Type = v1pb.GenerationMetadata_VIRTUAL
	case metadatapb.GenerationMetadata_TYPE_STORED:
		meta.Type = v1pb.GenerationMetadata_STORED
	default:
		meta.Type = v1pb.GenerationMetadata_TYPE_UNSPECIFIED
	}
	return meta
}

// convertV1DatabaseMetadata takes from the stored metadata what the v1 message
// does not carry: the database's own name, which Oracle resolves objects
// against while the v1 name is the resource name, and the instance's public
// synonyms, which can number in the tens of thousands and are not the
// database's to change. stored may be nil.
func convertV1DatabaseMetadata(stored *metadatapb.DatabaseSchemaMetadata, metadata *v1pb.DatabaseMetadata) *metadatapb.DatabaseSchemaMetadata {
	m := &metadatapb.DatabaseSchemaMetadata{
		Name:                  stored.GetName(),
		PublicSynonyms:        stored.GetPublicSynonyms(),
		CaseSensitiveNames:    stored.GetCaseSensitiveNames(),
		CharacterSet:          metadata.CharacterSet,
		Collation:             metadata.Collation,
		Owner:                 metadata.Owner,
		SearchPath:            metadata.SearchPath,
		Datashare:             metadata.Datashare,
		ServiceName:           metadata.ServiceName,
		DefaultSchema:         metadata.DefaultSchema,
		PlacementPolicy:       metadata.PlacementPolicy,
		TiflashReplica:        metadata.TiflashReplicaCount,
		TiflashLocationLabels: metadata.TiflashLocationLabels,
		Alters:                metadata.Alters,
		OtherObjects:          convertV1Objects(metadata.OtherObjects),
		GrantStatements:       metadata.GrantStatements,
	}
	for _, trigger := range metadata.EventTriggers {
		if trigger == nil {
			continue
		}
		m.EventTriggers = append(m.EventTriggers, &metadatapb.EventTriggerMetadata{
			Name:           trigger.Name,
			Event:          trigger.Event,
			Tags:           trigger.Tags,
			FunctionSchema: trigger.FunctionSchema,
			FunctionName:   trigger.FunctionName,
			Enabled:        trigger.Enabled,
			Comment:        trigger.Comment,
			SkipDump:       trigger.SkipDump,
			EnableMode:     trigger.EnableMode,
		})
	}
	for _, link := range metadata.LinkedDatabases {
		if link == nil {
			continue
		}
		m.LinkedDatabases = append(m.LinkedDatabases, &metadatapb.LinkedDatabaseMetadata{
			Name:     link.Name,
			Username: link.Username,
			Host:     link.Host,
		})
	}
	for _, server := range metadata.ForeignServers {
		if server == nil {
			continue
		}
		m.ForeignServers = append(m.ForeignServers, &metadatapb.ForeignServerMetadata{
			Name:    server.Name,
			Fdw:     server.Fdw,
			Options: server.Options,
			Type:    server.Type,
			Version: server.Version,
		})
	}
	for _, wrapper := range metadata.ForeignDataWrappers {
		if wrapper == nil {
			continue
		}
		m.ForeignDataWrappers = append(m.ForeignDataWrappers, &metadatapb.ForeignDataWrapperMetadata{
			Name:      wrapper.Name,
			Handler:   wrapper.Handler,
			Validator: wrapper.Validator,
			Options:   wrapper.Options,
		})
	}
	for _, schema := range metadata.Schemas {
		if schema == nil {
			continue
		}
		s := &metadatapb.SchemaMetadata{
			Name:     schema.Name,
			Owner:    schema.Owner,
			Comment:  schema.Comment,
			SkipDump: schema.SkipDump,
			Kind:     schema.Kind,
			Clauses:  schema.Clauses,
			Alters:   schema.Alters,
		}
		for _, table := range schema.Tables {
			if table == nil {
				continue
			}
			s.Tables = append(s.Tables, convertV1TableMetadata(table))
		}
		for _, externalTable := range schema.ExternalTables {
			if externalTable == nil {
				continue
			}
			s.ExternalTables = append(s.ExternalTables, convertV1ExternalTableMetadata(externalTable))
		}
		for _, view := range schema.Views {
			if view == nil {
				continue
			}
			storeView := &metadatapb.ViewMetadata{
				Name:         view.Name,
				Definition:   view.Definition,
				Comment:      view.Comment,
				SkipDump:     view.SkipDump,
				Rules:        convertV1Rules(view.Rules),
				Algorithm:    view.Algorithm,
				SqlSecurity:  view.SqlSecurity,
				CheckOption:  view.CheckOption,
				ListsColumns: view.ListsColumns,
				Clauses:      view.Clauses,
				Kind:         view.Kind,
				Alters:       view.Alters,
				SqlMode:      view.SqlMode,
				Mongodb:      convertV1MongoDBView(view.Mongodb),
			}
			for _, index := range view.Indexes {
				if index == nil {
					continue
				}
				storeView.Indexes = append(storeView.Indexes, convertV1IndexMetadata(index))
			}

			for _, column := range view.Columns {
				if column == nil {
					continue
				}
				storeView.Columns = append(storeView.Columns, convertV1ColumnMetadata(column))
			}

			for _, dependencyColumn := range view.DependencyColumns {
				storeView.DependencyColumns = append(storeView.DependencyColumns,
					&metadatapb.DependencyColumn{
						Schema: dependencyColumn.Schema,
						Table:  dependencyColumn.Table,
						Column: dependencyColumn.Column,
					})
			}

			for _, trigger := range view.Triggers {
				if trigger == nil {
					continue
				}
				storeView.Triggers = append(storeView.Triggers, convertV1TriggerMetadata(trigger))
			}

			s.Views = append(s.Views, storeView)
		}
		for _, materializedView := range schema.MaterializedViews {
			if materializedView == nil {
				continue
			}
			storeMaterializedView := &metadatapb.MaterializedViewMetadata{
				Name:              materializedView.Name,
				Definition:        materializedView.Definition,
				Comment:           materializedView.Comment,
				SkipDump:          materializedView.SkipDump,
				Tablespace:        materializedView.Tablespace,
				StorageParameters: materializedView.StorageParameters,
				Refresh:           materializedView.Refresh,
				ForeignKeys:       convertV1ForeignKeys(materializedView.ForeignKeys),
				SortingKeys:       materializedView.SortingKeys,
				Clauses:           materializedView.Clauses,
				PartitionBy:       materializedView.PartitionBy,
				Kind:              materializedView.Kind,
				Elements:          materializedView.Elements,
				Alters:            materializedView.Alters,
			}
			for _, column := range materializedView.Columns {
				if column == nil {
					continue
				}
				storeMaterializedView.Columns = append(storeMaterializedView.Columns, convertV1ColumnMetadata(column))
			}
			for _, partition := range materializedView.Partitions {
				if partition == nil {
					continue
				}
				storeMaterializedView.Partitions = append(storeMaterializedView.Partitions, convertV1TablePartitionMetadata(partition))
			}
			for _, dependencyColumn := range materializedView.DependencyColumns {
				if dependencyColumn == nil {
					continue
				}
				storeMaterializedView.DependencyColumns = append(storeMaterializedView.DependencyColumns,
					&metadatapb.DependencyColumn{
						Schema: dependencyColumn.Schema,
						Table:  dependencyColumn.Table,
						Column: dependencyColumn.Column,
					})
			}

			for _, index := range materializedView.Indexes {
				if index == nil {
					continue
				}
				storeMaterializedView.Indexes = append(storeMaterializedView.Indexes, convertV1IndexMetadata(index))
			}

			for _, trigger := range materializedView.Triggers {
				if trigger == nil {
					continue
				}
				storeMaterializedView.Triggers = append(storeMaterializedView.Triggers, convertV1TriggerMetadata(trigger))
			}

			s.MaterializedViews = append(s.MaterializedViews, storeMaterializedView)
		}
		for _, function := range schema.Functions {
			if function == nil {
				continue
			}
			storeFunc := &metadatapb.FunctionMetadata{
				Name:                function.Name,
				Definition:          function.Definition,
				Signature:           function.Signature,
				CharacterSetClient:  function.CharacterSetClient,
				CollationConnection: function.CollationConnection,
				DatabaseCollation:   function.DatabaseCollation,
				SqlMode:             function.SqlMode,
				Comment:             function.Comment,
				SkipDump:            function.SkipDump,
				Alters:              function.Alters,
			}
			for _, dep := range function.DependencyTables {
				storeFunc.DependencyTables = append(storeFunc.DependencyTables, &metadatapb.DependencyTable{
					Schema: dep.Schema,
					Table:  dep.Table,
				})
			}
			s.Functions = append(s.Functions, storeFunc)
		}
		for _, procedure := range schema.Procedures {
			if procedure == nil {
				continue
			}
			storeProcedure := &metadatapb.ProcedureMetadata{
				Name:                procedure.Name,
				Definition:          procedure.Definition,
				Signature:           procedure.Signature,
				CharacterSetClient:  procedure.CharacterSetClient,
				CollationConnection: procedure.CollationConnection,
				DatabaseCollation:   procedure.DatabaseCollation,
				SqlMode:             procedure.SqlMode,
				Comment:             procedure.Comment,
				SkipDump:            procedure.SkipDump,
				Alters:              procedure.Alters,
			}
			s.Procedures = append(s.Procedures, storeProcedure)
		}
		for _, p := range schema.Packages {
			if p == nil {
				continue
			}
			storePackage := &metadatapb.PackageMetadata{
				Name:                p.Name,
				Definition:          p.Definition,
				CharacterSetClient:  p.CharacterSetClient,
				CollationConnection: p.CollationConnection,
				DatabaseCollation:   p.DatabaseCollation,
				SqlMode:             p.SqlMode,
			}
			if b := p.Body; b != nil {
				storePackage.Body = &metadatapb.PackageBodyMetadata{
					Definition:          b.Definition,
					CharacterSetClient:  b.CharacterSetClient,
					CollationConnection: b.CollationConnection,
					SqlMode:             b.SqlMode,
				}
			}
			s.Packages = append(s.Packages, storePackage)
		}
		for _, task := range schema.Tasks {
			if task == nil {
				continue
			}
			storeTask := &metadatapb.TaskMetadata{
				Name:         task.Name,
				Id:           task.Id,
				Owner:        task.Owner,
				Comment:      task.Comment,
				Warehouse:    task.Warehouse,
				Schedule:     task.Schedule,
				Predecessors: task.Predecessors,
				State:        metadatapb.TaskMetadata_State(task.State),
				Condition:    task.Condition,
				Definition:   task.Definition,
				Body:         task.Body,
				Clauses:      task.Clauses,
			}
			s.Tasks = append(s.Tasks, storeTask)
		}
		for _, stream := range schema.Streams {
			if stream == nil {
				continue
			}
			storeStream := &metadatapb.StreamMetadata{
				Name:       stream.Name,
				TableName:  stream.TableName,
				Owner:      stream.Owner,
				Comment:    stream.Comment,
				Type:       metadatapb.StreamMetadata_Type(stream.Type),
				Stale:      stream.Stale,
				Mode:       metadatapb.StreamMetadata_Mode(stream.Mode),
				Definition: stream.Definition,
				SourceType: stream.SourceType,
				Alters:     stream.Alters,
			}
			s.Streams = append(s.Streams, storeStream)
		}
		for _, event := range schema.Events {
			if event == nil {
				continue
			}
			storeEvent := &metadatapb.EventMetadata{
				Name:                 event.Name,
				TimeZone:             event.TimeZone,
				Definition:           event.Definition,
				SqlMode:              event.SqlMode,
				CharacterSetClient:   event.CharacterSetClient,
				CollationConnection:  event.CollationConnection,
				Comment:              event.Comment,
				Definer:              event.Definer,
				ExecuteAt:            event.ExecuteAt,
				IntervalValue:        event.IntervalValue,
				IntervalField:        event.IntervalField,
				Starts:               event.Starts,
				Ends:                 event.Ends,
				Status:               convertV1EventStatus(event.Status),
				OnCompletionPreserve: event.OnCompletionPreserve,
				Body:                 event.Body,
			}
			s.Events = append(s.Events, storeEvent)
		}
		for _, enum := range schema.EnumTypes {
			if enum == nil {
				continue
			}
			storeEnum := &metadatapb.EnumTypeMetadata{
				Name:     enum.Name,
				Values:   enum.Values,
				Comment:  enum.Comment,
				SkipDump: enum.SkipDump,
			}
			s.EnumTypes = append(s.EnumTypes, storeEnum)
		}
		for _, composite := range schema.CompositeTypes {
			if composite == nil {
				continue
			}
			storeComposite := &metadatapb.CompositeTypeMetadata{
				Name:     composite.Name,
				Comment:  composite.Comment,
				SkipDump: composite.SkipDump,
			}
			for _, attribute := range composite.Attributes {
				if attribute == nil {
					continue
				}
				storeComposite.Attributes = append(storeComposite.Attributes, &metadatapb.CompositeTypeAttribute{
					Name:      attribute.Name,
					Type:      attribute.Type,
					Collation: attribute.Collation,
					Comment:   attribute.Comment,
				})
			}
			s.CompositeTypes = append(s.CompositeTypes, storeComposite)
		}
		for _, sequence := range schema.Sequences {
			if sequence == nil {
				continue
			}
			storeSequence := &metadatapb.SequenceMetadata{
				Name:        sequence.Name,
				DataType:    sequence.DataType,
				Start:       sequence.Start,
				MinValue:    sequence.MinValue,
				MaxValue:    sequence.MaxValue,
				Increment:   sequence.Increment,
				Cycle:       sequence.Cycle,
				CacheSize:   sequence.CacheSize,
				LastValue:   sequence.LastValue,
				OwnerTable:  sequence.OwnerTable,
				OwnerColumn: sequence.OwnerColumn,
				Comment:     sequence.Comment,
				SkipDump:    sequence.SkipDump,
				Order:       sequence.Order,
				Keep:        sequence.Keep,
				Scale:       sequence.Scale,
				Extend:      sequence.Extend,
				Session:     sequence.Session,
				Sharded:     sequence.Sharded,
				Unlogged:    sequence.Unlogged,
				Clauses:     sequence.Clauses,
			}
			s.Sequences = append(s.Sequences, storeSequence)
		}
		s.Synonyms = convertV1Synonyms(schema.Synonyms)
		s.OtherObjects = convertV1Objects(schema.OtherObjects)
		for _, collation := range schema.Collations {
			if collation == nil {
				continue
			}
			s.Collations = append(s.Collations, &metadatapb.CollationMetadata{
				Name:          collation.Name,
				Provider:      collation.Provider,
				Locale:        collation.Locale,
				LcCollate:     collation.LcCollate,
				LcCtype:       collation.LcCtype,
				Deterministic: collation.Deterministic,
				Comment:       collation.Comment,
				SkipDump:      collation.SkipDump,
				Rules:         collation.Rules,
			})
		}
		for _, rangeType := range schema.RangeTypes {
			if rangeType == nil {
				continue
			}
			s.RangeTypes = append(s.RangeTypes, &metadatapb.RangeTypeMetadata{
				Name:           rangeType.Name,
				Subtype:        rangeType.Subtype,
				SubtypeOpclass: rangeType.SubtypeOpclass,
				Collation:      rangeType.Collation,
				Canonical:      rangeType.Canonical,
				SubtypeDiff:    rangeType.SubtypeDiff,
				MultirangeName: rangeType.MultirangeName,
				Comment:        rangeType.Comment,
				SkipDump:       rangeType.SkipDump,
			})
		}
		for _, domain := range schema.Domains {
			if domain == nil {
				continue
			}
			s.Domains = append(s.Domains, &metadatapb.DomainMetadata{
				Name:             domain.Name,
				BaseType:         domain.BaseType,
				Collation:        domain.Collation,
				Default:          domain.Default,
				NotNull:          domain.NotNull,
				CheckConstraints: convertV1CheckConstraints(domain.CheckConstraints),
				Comment:          domain.Comment,
				SkipDump:         domain.SkipDump,
			})
		}
		for _, userType := range schema.UserDefinedTypes {
			if userType == nil {
				continue
			}
			storeUserType := &metadatapb.UserDefinedTypeMetadata{
				Name:             userType.Name,
				BaseType:         userType.BaseType,
				Nullable:         userType.Nullable,
				CheckConstraints: convertV1CheckConstraints(userType.CheckConstraints),
			}
			for _, column := range userType.Columns {
				if column != nil {
					storeUserType.Columns = append(storeUserType.Columns, convertV1ColumnMetadata(column))
				}
			}
			for _, index := range userType.Indexes {
				if index != nil {
					storeUserType.Indexes = append(storeUserType.Indexes, convertV1IndexMetadata(index))
				}
			}
			s.UserDefinedTypes = append(s.UserDefinedTypes, storeUserType)
		}
		for _, index := range schema.OtherIndexes {
			if index == nil {
				continue
			}
			storeIndex := &metadatapb.SchemaIndexMetadata{
				Schema: index.Schema,
				Table:  index.Table,
			}
			if index.Index != nil {
				storeIndex.Index = convertV1IndexMetadata(index.Index)
			}
			s.OtherIndexes = append(s.OtherIndexes, storeIndex)
		}
		m.Schemas = append(m.Schemas, s)
	}
	for _, extension := range metadata.Extensions {
		if extension == nil {
			continue
		}
		m.Extensions = append(m.Extensions, &metadatapb.ExtensionMetadata{
			Name:        extension.Name,
			Schema:      extension.Schema,
			Version:     extension.Version,
			Description: extension.Description,
		})
	}
	return m
}

func convertV1IndexMetadata(index *v1pb.IndexMetadata) *metadatapb.IndexMetadata {
	return &metadatapb.IndexMetadata{
		Name:              index.Name,
		Expressions:       index.Expressions,
		KeyLength:         index.KeyLength,
		Descending:        index.Descending,
		Type:              index.Type,
		Unique:            index.Unique,
		Primary:           index.Primary,
		Visible:           index.Visible,
		Comment:           index.Comment,
		Definition:        index.Definition,
		ParentIndexSchema: index.ParentIndexSchema,
		ParentIndexName:   index.ParentIndexName,
		Granularity:       index.Granularity,
		IsConstraint:      index.IsConstraint,
		SpatialConfig:     convertV1SpatialIndexConfig(index.SpatialConfig),
		OpclassNames:      index.OpclassNames,
		OpclassDefaults:   index.OpclassDefaults,
		Constraints:       convertV1IndexConstraints(index.Constraints),
		IsVector:          index.Vector,
		IsGlobal:          index.Global,
		Scope:             index.Scope,
		StoringColumns:    index.StoringColumns,
		VectorParams:      index.VectorParams,
		Parser:            index.Parser,
		ParserProperties:  index.ParserProperties,
		KeyBlockSize:      index.KeyBlockSize,
		WithoutOverlaps:   index.WithoutOverlaps,
		DataCompression:   index.DataCompression,
		Deferrable:        index.Deferrable,
		InitiallyDeferred: index.InitiallyDeferred,
		ConstraintComment: index.ConstraintComment,
		Predicate:         index.Predicate,
		Options:           index.Options,
		Rely:              index.Rely,
		Collations:        index.Collations,
		NullsFirst:        index.NullsFirst,
		Clauses:           index.Clauses,
		Disabled:          index.Disabled,
		NotEnforced:       index.NotEnforced,
		NotValidated:      index.NotValidated,
	}
}

func convertV1IndexConstraints(constraints []*v1pb.IndexConstraintMetadata) []*metadatapb.IndexConstraintMetadata {
	var result []*metadatapb.IndexConstraintMetadata
	for _, constraint := range constraints {
		if constraint == nil {
			continue
		}
		result = append(result, &metadatapb.IndexConstraintMetadata{
			Name:    constraint.Name,
			Columns: constraint.Columns,
			Primary: constraint.Primary,
		})
	}
	return result
}

func convertV1Synonyms(synonyms []*v1pb.SynonymMetadata) []*metadatapb.SynonymMetadata {
	var result []*metadatapb.SynonymMetadata
	for _, synonym := range synonyms {
		if synonym == nil {
			continue
		}
		result = append(result, &metadatapb.SynonymMetadata{
			Name:           synonym.Name,
			TargetSchema:   synonym.TargetSchema,
			TargetName:     synonym.TargetName,
			TargetDbLink:   synonym.TargetDbLink,
			TargetDatabase: synonym.TargetDatabase,
			TargetServer:   synonym.TargetServer,
		})
	}
	return result
}

func convertV1Rules(rules []*v1pb.RuleMetadata) []*metadatapb.RuleMetadata {
	var result []*metadatapb.RuleMetadata
	for _, rule := range rules {
		if rule == nil {
			continue
		}
		result = append(result, &metadatapb.RuleMetadata{
			Name:       rule.Name,
			Event:      rule.Event,
			Condition:  rule.Condition,
			Action:     rule.Action,
			IsInstead:  rule.Instead,
			IsEnabled:  rule.Enabled,
			Definition: rule.Definition,
			EnableMode: rule.EnableMode,
		})
	}
	return result
}

func convertStoreSpatialIndexConfig(spatial *metadatapb.SpatialIndexConfig) *v1pb.SpatialIndexConfig {
	if spatial == nil {
		return nil
	}
	return &v1pb.SpatialIndexConfig{
		Method:       spatial.Method,
		Tessellation: convertStoreTessellationConfig(spatial.Tessellation),
		Storage:      convertStoreStorageConfig(spatial.Storage),
		Dimensional:  convertStoreDimensionalConfig(spatial.Dimensional),
	}
}

func convertV1SpatialIndexConfig(spatial *v1pb.SpatialIndexConfig) *metadatapb.SpatialIndexConfig {
	if spatial == nil {
		return nil
	}
	return &metadatapb.SpatialIndexConfig{
		Method:       spatial.Method,
		Tessellation: convertV1TessellationConfig(spatial.Tessellation),
		Storage:      convertV1StorageConfig(spatial.Storage),
		Dimensional:  convertV1DimensionalConfig(spatial.Dimensional),
	}
}

func convertStoreTessellationConfig(tessellation *metadatapb.TessellationConfig) *v1pb.TessellationConfig {
	if tessellation == nil {
		return nil
	}
	gridLevels := make([]*v1pb.GridLevel, len(tessellation.GridLevels))
	for i, level := range tessellation.GridLevels {
		gridLevels[i] = &v1pb.GridLevel{
			Level:   level.Level,
			Density: level.Density,
		}
	}
	return &v1pb.TessellationConfig{
		Scheme:         tessellation.Scheme,
		GridLevels:     gridLevels,
		CellsPerObject: tessellation.CellsPerObject,
		BoundingBox:    convertStoreBoundingBox(tessellation.BoundingBox),
	}
}

func convertV1TessellationConfig(tessellation *v1pb.TessellationConfig) *metadatapb.TessellationConfig {
	if tessellation == nil {
		return nil
	}
	gridLevels := make([]*metadatapb.GridLevel, len(tessellation.GridLevels))
	for i, level := range tessellation.GridLevels {
		gridLevels[i] = &metadatapb.GridLevel{
			Level:   level.Level,
			Density: level.Density,
		}
	}
	return &metadatapb.TessellationConfig{
		Scheme:         tessellation.Scheme,
		GridLevels:     gridLevels,
		CellsPerObject: tessellation.CellsPerObject,
		BoundingBox:    convertV1BoundingBox(tessellation.BoundingBox),
	}
}

func convertStoreBoundingBox(bbox *metadatapb.BoundingBox) *v1pb.BoundingBox {
	if bbox == nil {
		return nil
	}
	return &v1pb.BoundingBox{
		Xmin: bbox.Xmin,
		Ymin: bbox.Ymin,
		Xmax: bbox.Xmax,
		Ymax: bbox.Ymax,
	}
}

func convertV1BoundingBox(bbox *v1pb.BoundingBox) *metadatapb.BoundingBox {
	if bbox == nil {
		return nil
	}
	return &metadatapb.BoundingBox{
		Xmin: bbox.Xmin,
		Ymin: bbox.Ymin,
		Xmax: bbox.Xmax,
		Ymax: bbox.Ymax,
	}
}

func convertStoreStorageConfig(storage *metadatapb.StorageConfig) *v1pb.StorageConfig {
	if storage == nil {
		return nil
	}
	return &v1pb.StorageConfig{
		Fillfactor:      storage.Fillfactor,
		PadIndex:        storage.PadIndex,
		SortInTempdb:    storage.SortInTempdb,
		Online:          storage.Online,
		AllowRowLocks:   storage.AllowRowLocks,
		AllowPageLocks:  storage.AllowPageLocks,
		Maxdop:          storage.Maxdop,
		DataCompression: storage.DataCompression,
	}
}

func convertV1StorageConfig(storage *v1pb.StorageConfig) *metadatapb.StorageConfig {
	if storage == nil {
		return nil
	}
	return &metadatapb.StorageConfig{
		Fillfactor:      storage.Fillfactor,
		PadIndex:        storage.PadIndex,
		SortInTempdb:    storage.SortInTempdb,
		Online:          storage.Online,
		AllowRowLocks:   storage.AllowRowLocks,
		AllowPageLocks:  storage.AllowPageLocks,
		Maxdop:          storage.Maxdop,
		DataCompression: storage.DataCompression,
	}
}

func convertStoreDimensionalConfig(dimensional *metadatapb.DimensionalConfig) *v1pb.DimensionalConfig {
	if dimensional == nil {
		return nil
	}
	return &v1pb.DimensionalConfig{
		Dimensions: dimensional.Dimensions,
		DataType:   dimensional.DataType,
	}
}

func convertV1DimensionalConfig(dimensional *v1pb.DimensionalConfig) *metadatapb.DimensionalConfig {
	if dimensional == nil {
		return nil
	}
	return &metadatapb.DimensionalConfig{
		Dimensions: dimensional.Dimensions,
		DataType:   dimensional.DataType,
	}
}

func convertV1TableMetadata(table *v1pb.TableMetadata) *metadatapb.TableMetadata {
	t := &metadatapb.TableMetadata{
		Name:          table.Name,
		Engine:        table.Engine,
		Collation:     table.Collation,
		RowCount:      table.RowCount,
		DataSize:      table.DataSize,
		IndexSize:     table.IndexSize,
		DataFree:      table.DataFree,
		CreateOptions: table.CreateOptions,
		Comment:       table.Comment,
		Charset:       table.Charset,
		Owner:         table.Owner,
		SortingKeys:   table.SortingKeys,
		SkipDump:      table.SkipDump,

		ShardingInfo:           table.ShardingInfo,
		PrimaryKeyType:         table.PrimaryKeyType,
		ColumnGroups:           table.ColumnGroups,
		IsGlobalTemporary:      table.GlobalTemporary,
		OnCommit:               table.OnCommit,
		PlacementPolicy:        table.PlacementPolicy,
		TtlColumn:              table.TtlColumn,
		TtlInterval:            table.TtlInterval,
		TtlEnable:              table.TtlEnabled,
		TtlJobInterval:         table.TtlJobInterval,
		AutoIdCache:            table.AutoIdCache,
		PreSplitRegions:        table.PreSplitRegions,
		TiflashReplica:         table.TiflashReplicaCount,
		TiflashLocationLabels:  table.TiflashLocationLabels,
		Tablespace:             table.Tablespace,
		HasMaterializedViewLog: table.HasMaterializedViewLog,
		Unlogged:               table.Unlogged,
		RowLevelSecurity:       table.RowLevelSecurity,
		ForceRowLevelSecurity:  table.ForceRowLevelSecurity,
		Policies:               convertV1Policies(table.Policies),
		StorageParameters:      table.StorageParameters,
		ExcludeConstraints:     convertV1ExcludeConstraints(table.ExcludeConstraints),
		SystemTime:             convertV1SystemTimeMetadata(table.SystemTime),
		DataCompression:        table.DataCompression,
		Kind:                   table.Kind,
		Elements:               table.Elements,
		Clauses:                table.Clauses,
		Query:                  table.Query,
		PartitionBy:            table.PartitionBy,
		Alters:                 table.Alters,
		ColumnsOmitted:         table.ColumnsOmitted,
	}
	if p := table.ApplicationPeriod; p != nil {
		t.ApplicationPeriod = &metadatapb.PeriodMetadata{Name: p.Name, StartColumn: p.StartColumn, EndColumn: p.EndColumn}
	}
	for _, family := range table.ColumnFamilies {
		t.ColumnFamilies = append(t.ColumnFamilies, &metadatapb.ColumnFamilyMetadata{Name: family.Name, Columns: family.Columns})
	}
	for _, column := range table.Columns {
		if column == nil {
			continue
		}
		t.Columns = append(t.Columns, convertV1ColumnMetadata(column))
	}
	t.Rules = convertV1Rules(table.Rules)
	for _, index := range table.Indexes {
		if index == nil {
			continue
		}
		t.Indexes = append(t.Indexes, convertV1IndexMetadata(index))
	}
	t.ForeignKeys = convertV1ForeignKeys(table.ForeignKeys)
	for _, partition := range table.Partitions {
		if partition == nil {
			continue
		}
		t.Partitions = append(t.Partitions, convertV1TablePartitionMetadata(partition))
	}
	t.CheckConstraints = convertV1CheckConstraints(table.CheckConstraints)
	for _, trigger := range table.Triggers {
		if trigger == nil {
			continue
		}
		t.Triggers = append(t.Triggers, convertV1TriggerMetadata(trigger))
	}
	for _, parent := range table.Inherits {
		if parent == nil {
			continue
		}
		t.Inherits = append(t.Inherits, &metadatapb.DependencyTable{Schema: parent.Schema, Table: parent.Table})
	}
	return t
}

func convertV1Objects(objects []*v1pb.ObjectMetadata) []*metadatapb.ObjectMetadata {
	var result []*metadatapb.ObjectMetadata
	for _, object := range objects {
		if object == nil {
			continue
		}
		result = append(result, &metadatapb.ObjectMetadata{
			Type:       object.Type,
			Name:       object.Name,
			Definition: object.Definition,
			Clauses:    object.Clauses,
			Alters:     object.Alters,
		})
	}
	return result
}

func convertV1MongoDBView(view *v1pb.MongoDBViewMetadata) *metadatapb.MongoDBViewMetadata {
	if view == nil {
		return nil
	}
	return &metadatapb.MongoDBViewMetadata{
		ViewOn:   view.ViewOn,
		Pipeline: view.Pipeline,
		Options:  view.Options,
	}
}

func convertV1TriggerMetadata(trigger *v1pb.TriggerMetadata) *metadatapb.TriggerMetadata {
	return &metadatapb.TriggerMetadata{
		Name:                trigger.Name,
		Timing:              trigger.Timing,
		Event:               trigger.Event,
		Body:                trigger.Body,
		SqlMode:             trigger.SqlMode,
		CharacterSetClient:  trigger.CharacterSetClient,
		CollationConnection: trigger.CollationConnection,
		Comment:             trigger.Comment,
		SkipDump:            trigger.SkipDump,
		Disabled:            trigger.Disabled,
		Level:               trigger.Level,
		Condition:           trigger.Condition,
		Referencing:         trigger.Referencing,
		Clauses:             trigger.Clauses,
		EnableMode:          trigger.EnableMode,
		FiringOrder:         trigger.FiringOrder,
	}
}

func convertV1TablePartitionMetadata(tablePartition *v1pb.TablePartitionMetadata) *metadatapb.TablePartitionMetadata {
	metadata := &metadatapb.TablePartitionMetadata{
		Name:               tablePartition.Name,
		Expression:         tablePartition.Expression,
		Value:              tablePartition.Value,
		UseDefault:         tablePartition.UseDefault,
		CheckConstraints:   convertV1CheckConstraints(tablePartition.CheckConstraints),
		ExcludeConstraints: convertV1ExcludeConstraints(tablePartition.ExcludeConstraints),
		Schema:             tablePartition.Schema,
		Comment:            tablePartition.Comment,
		SplitSize:          tablePartition.SplitSize,
		AutoSize:           tablePartition.AutoSize,
		Algorithm:          tablePartition.Algorithm,
		IntervalClause:     tablePartition.IntervalClause,
		Tablespace:         tablePartition.Tablespace,
		StorageParameters:  tablePartition.StorageParameters,
		PlacementPolicy:    tablePartition.PlacementPolicy,
		NotNullConstraints: convertV1NotNullConstraints(tablePartition.NotNullConstraints),
		Clauses:            tablePartition.Clauses,
		Alters:             tablePartition.Alters,
	}
	switch tablePartition.Type {
	case v1pb.TablePartitionMetadata_RANGE:
		metadata.Type = metadatapb.TablePartitionMetadata_RANGE
	case v1pb.TablePartitionMetadata_RANGE_COLUMNS:
		metadata.Type = metadatapb.TablePartitionMetadata_RANGE_COLUMNS
	case v1pb.TablePartitionMetadata_LIST:
		metadata.Type = metadatapb.TablePartitionMetadata_LIST
	case v1pb.TablePartitionMetadata_LIST_COLUMNS:
		metadata.Type = metadatapb.TablePartitionMetadata_LIST_COLUMNS
	case v1pb.TablePartitionMetadata_HASH:
		metadata.Type = metadatapb.TablePartitionMetadata_HASH
	case v1pb.TablePartitionMetadata_LINEAR_HASH:
		metadata.Type = metadatapb.TablePartitionMetadata_LINEAR_HASH
	case v1pb.TablePartitionMetadata_KEY:
		metadata.Type = metadatapb.TablePartitionMetadata_KEY
	case v1pb.TablePartitionMetadata_LINEAR_KEY:
		metadata.Type = metadatapb.TablePartitionMetadata_LINEAR_KEY
	case v1pb.TablePartitionMetadata_SYSTEM_TIME:
		metadata.Type = metadatapb.TablePartitionMetadata_SYSTEM_TIME
	default:
		metadata.Type = metadatapb.TablePartitionMetadata_TYPE_UNSPECIFIED
	}
	for _, index := range tablePartition.Indexes {
		if index == nil {
			continue
		}
		metadata.Indexes = append(metadata.Indexes, convertV1IndexMetadata(index))
	}
	for _, subpartition := range tablePartition.Subpartitions {
		if subpartition == nil {
			continue
		}
		metadata.Subpartitions = append(metadata.Subpartitions, convertV1TablePartitionMetadata(subpartition))
	}
	for _, subpartition := range tablePartition.TemplateSubpartitions {
		if subpartition == nil {
			continue
		}
		metadata.SubpartitionTemplate = append(metadata.SubpartitionTemplate, convertV1TablePartitionMetadata(subpartition))
	}
	return metadata
}

func convertV1CheckConstraints(checks []*v1pb.CheckConstraintMetadata) []*metadatapb.CheckConstraintMetadata {
	var result []*metadatapb.CheckConstraintMetadata
	for _, check := range checks {
		if check == nil {
			continue
		}
		result = append(result, &metadatapb.CheckConstraintMetadata{
			Name:              check.Name,
			Expression:        check.Expression,
			Comment:           check.Comment,
			NotEnforced:       check.NotEnforced,
			NotValidated:      check.NotValidated,
			NotForReplication: check.NotForReplication,
			Inherited:         check.Inherited,
			Rely:              check.Rely,
			Deferrable:        check.Deferrable,
			InitiallyDeferred: check.InitiallyDeferred,
		})
	}
	return result
}

func convertV1ExcludeConstraints(excludes []*v1pb.ExcludeConstraintMetadata) []*metadatapb.ExcludeConstraintMetadata {
	var result []*metadatapb.ExcludeConstraintMetadata
	for _, exclude := range excludes {
		if exclude == nil {
			continue
		}
		result = append(result, &metadatapb.ExcludeConstraintMetadata{
			Name:       exclude.Name,
			Expression: exclude.Expression,
			Comment:    exclude.Comment,
		})
	}
	return result
}

func convertV1NotNullConstraints(constraints []*v1pb.NotNullConstraintMetadata) []*metadatapb.NotNullConstraintMetadata {
	var result []*metadatapb.NotNullConstraintMetadata
	for _, c := range constraints {
		if c == nil {
			continue
		}
		result = append(result, &metadatapb.NotNullConstraintMetadata{
			Column:       c.Column,
			Name:         c.Name,
			NoInherit:    c.NoInherit,
			NotValidated: c.NotValidated,
			Comment:      c.Comment,
		})
	}
	return result
}

func convertV1ColumnMetadata(column *v1pb.ColumnMetadata) *metadatapb.ColumnMetadata {
	metadata := &metadatapb.ColumnMetadata{
		Name:                  column.Name,
		Position:              column.Position,
		Nullable:              column.Nullable,
		DefaultOnNull:         column.DefaultOnNull,
		Type:                  column.Type,
		CharacterSet:          column.CharacterSet,
		Collation:             column.Collation,
		Comment:               column.Comment,
		OnUpdate:              column.OnUpdate,
		Generation:            convertV1GenerationMetadata(column.Generation),
		IdentityGeneration:    metadatapb.ColumnMetadata_IdentityGeneration(column.IdentityGeneration),
		IsIdentity:            column.IsIdentity,
		IdentitySeed:          column.IdentitySeed,
		IdentityIncrement:     column.IdentityIncrement,
		DefaultConstraintName: column.DefaultConstraintName,
		Default:               column.Default,
		Srid:                  column.Srid,
		IsInvisible:           column.IsInvisible,
		IsRowguidcol:          column.IsRowguidcol,

		Options:                        column.Options,
		CollationSchema:                column.CollationSchema,
		DefaultDropped:                 column.DefaultDropped,
		IsGeneratedInvisiblePrimaryKey: column.GeneratedInvisiblePrimaryKey,
		NotSecondary:                   column.NotSecondary,
		CharsetInherited:               column.CharacterSetInherited,
		CollationInherited:             column.CollationInherited,
		WithoutSystemVersioning:        column.WithoutSystemVersioning,
		IsSparse:                       column.Sparse,
		Inherited:                      column.Inherited,
		NotNullConstraintName:          column.NotNullConstraintName,
		NotNullNoInherit:               column.NotNullNoInherit,
		NotNullNotValidated:            column.NotNullNotValidated,
		NotNullInherited:               column.NotNullInherited,
		NotNullConstraintComment:       column.NotNullConstraintComment,
		Clauses:                        column.Clauses,
		DeclaredType:                   column.DeclaredType,
	}

	switch column.IdentityGeneration {
	case v1pb.ColumnMetadata_ALWAYS:
		metadata.IdentityGeneration = metadatapb.ColumnMetadata_ALWAYS
	case v1pb.ColumnMetadata_BY_DEFAULT:
		metadata.IdentityGeneration = metadatapb.ColumnMetadata_BY_DEFAULT
	default:
		metadata.IdentityGeneration = metadatapb.ColumnMetadata_IDENTITY_GENERATION_UNSPECIFIED
	}
	return metadata
}

func convertV1GenerationMetadata(generation *v1pb.GenerationMetadata) *metadatapb.GenerationMetadata {
	if generation == nil {
		return nil
	}
	meta := &metadatapb.GenerationMetadata{
		Expression: generation.Expression,
	}
	switch generation.Type {
	case v1pb.GenerationMetadata_VIRTUAL:
		meta.Type = metadatapb.GenerationMetadata_TYPE_VIRTUAL
	case v1pb.GenerationMetadata_STORED:
		meta.Type = metadatapb.GenerationMetadata_TYPE_STORED
	default:
		meta.Type = metadatapb.GenerationMetadata_TYPE_UNSPECIFIED
	}
	return meta
}

func convertStoreForeignKeys(foreignKeys []*metadatapb.ForeignKeyMetadata) []*v1pb.ForeignKeyMetadata {
	var result []*v1pb.ForeignKeyMetadata
	for _, foreignKey := range foreignKeys {
		if foreignKey == nil {
			continue
		}
		result = append(result, &v1pb.ForeignKeyMetadata{
			Name:               foreignKey.Name,
			Columns:            foreignKey.Columns,
			ReferencedSchema:   foreignKey.ReferencedSchema,
			ReferencedTable:    foreignKey.ReferencedTable,
			ReferencedColumns:  foreignKey.ReferencedColumns,
			OnDelete:           foreignKey.OnDelete,
			OnUpdate:           foreignKey.OnUpdate,
			MatchType:          foreignKey.MatchType,
			Comment:            foreignKey.Comment,
			NotEnforced:        foreignKey.NotEnforced,
			NotValidated:       foreignKey.NotValidated,
			NotForReplication:  foreignKey.NotForReplication,
			Deferrable:         foreignKey.Deferrable,
			InitiallyDeferred:  foreignKey.InitiallyDeferred,
			Period:             foreignKey.Period,
			Rely:               foreignKey.Rely,
			ReferencedDatabase: foreignKey.ReferencedDatabase,
		})
	}
	return result
}

func convertV1ForeignKeys(foreignKeys []*v1pb.ForeignKeyMetadata) []*metadatapb.ForeignKeyMetadata {
	var result []*metadatapb.ForeignKeyMetadata
	for _, foreignKey := range foreignKeys {
		if foreignKey == nil {
			continue
		}
		result = append(result, &metadatapb.ForeignKeyMetadata{
			Name:               foreignKey.Name,
			Columns:            foreignKey.Columns,
			ReferencedSchema:   foreignKey.ReferencedSchema,
			ReferencedTable:    foreignKey.ReferencedTable,
			ReferencedColumns:  foreignKey.ReferencedColumns,
			OnDelete:           foreignKey.OnDelete,
			OnUpdate:           foreignKey.OnUpdate,
			MatchType:          foreignKey.MatchType,
			Comment:            foreignKey.Comment,
			NotEnforced:        foreignKey.NotEnforced,
			NotValidated:       foreignKey.NotValidated,
			NotForReplication:  foreignKey.NotForReplication,
			Deferrable:         foreignKey.Deferrable,
			InitiallyDeferred:  foreignKey.InitiallyDeferred,
			Period:             foreignKey.Period,
			Rely:               foreignKey.Rely,
			ReferencedDatabase: foreignKey.ReferencedDatabase,
		})
	}
	return result
}

func convertStoreEventStatus(status metadatapb.EventMetadata_Status) v1pb.EventMetadata_Status {
	switch status {
	case metadatapb.EventMetadata_STATUS_ENABLED:
		return v1pb.EventMetadata_ENABLED
	case metadatapb.EventMetadata_STATUS_DISABLED:
		return v1pb.EventMetadata_DISABLED
	case metadatapb.EventMetadata_STATUS_REPLICA_DISABLED:
		return v1pb.EventMetadata_REPLICA_DISABLED
	default:
		return v1pb.EventMetadata_STATUS_UNSPECIFIED
	}
}

func convertV1EventStatus(status v1pb.EventMetadata_Status) metadatapb.EventMetadata_Status {
	switch status {
	case v1pb.EventMetadata_ENABLED:
		return metadatapb.EventMetadata_STATUS_ENABLED
	case v1pb.EventMetadata_DISABLED:
		return metadatapb.EventMetadata_STATUS_DISABLED
	case v1pb.EventMetadata_REPLICA_DISABLED:
		return metadatapb.EventMetadata_STATUS_REPLICA_DISABLED
	default:
		return metadatapb.EventMetadata_STATUS_UNSPECIFIED
	}
}
