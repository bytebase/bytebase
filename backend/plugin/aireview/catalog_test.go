package aireview

import (
	"context"
	"crypto/rand"
	jsonv2 "encoding/json/v2"
	"fmt"
	"math"
	"strings"
	"testing"
	"unicode/utf8"

	metadatapb "github.com/bytebase/omni/metadata"
	"github.com/bytebase/omni/metadata/describe"
	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
)

// shopSchema is a database with a large table, the objects that depend on it,
// and a second table of the same name in another schema. An engine without
// schemas passes "" for both names and gets one schema.
func shopSchema(schemaName string, archiveName string, trigger *metadatapb.TriggerMetadata) *metadatapb.DatabaseSchemaMetadata {
	schemas := []*metadatapb.SchemaMetadata{{
		Name: schemaName,
		Tables: []*metadatapb.TableMetadata{
			{
				Name: "orders",
				Columns: []*metadatapb.ColumnMetadata{
					{Name: "id", Type: "bigint"},
					{Name: "customer_id", Type: "bigint"},
					{Name: "legacy_status", Type: "text", Nullable: true, Comment: "replaced by status"},
				},
				Indexes: []*metadatapb.IndexMetadata{
					{Name: "orders_pkey", Expressions: []string{"id"}, Type: "btree", Unique: true, Primary: true, IsConstraint: true, Visible: true},
					{Name: "idx_orders_customer", Expressions: []string{"customer_id"}, Type: "btree", Visible: true},
				},
				ForeignKeys: []*metadatapb.ForeignKeyMetadata{{
					Name:              "orders_customer_fk",
					Columns:           []string{"customer_id"},
					ReferencedSchema:  schemaName,
					ReferencedTable:   "customers",
					ReferencedColumns: []string{"id"},
				}},
				Triggers:  []*metadatapb.TriggerMetadata{trigger},
				Comment:   "one row per order",
				RowCount:  52000000,
				DataSize:  9 << 30,
				IndexSize: 1 << 30,
			},
			{
				Name:    "customers",
				Columns: []*metadatapb.ColumnMetadata{{Name: "id", Type: "bigint"}},
				Indexes: []*metadatapb.IndexMetadata{
					{Name: "customers_pkey", Expressions: []string{"id"}, Type: "btree", Unique: true, Primary: true, IsConstraint: true, Visible: true},
				},
				RowCount: 1200,
			},
		},
		Views: []*metadatapb.ViewMetadata{{
			Name:       "revenue_by_status",
			Definition: "SELECT legacy_status, count(*) AS order_count FROM orders GROUP BY legacy_status",
		}},
		Functions: []*metadatapb.FunctionMetadata{{
			Name:       "audit_change",
			Definition: "CREATE FUNCTION audit_change() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN INSERT INTO change_log VALUES (NEW.id); RETURN NEW; END $$",
		}},
		Sequences: []*metadatapb.SequenceMetadata{{
			Name: "orders_id_seq", DataType: "bigint", Start: "1", Increment: "1", MinValue: "1", MaxValue: "9223372036854775807", CacheSize: "1",
			OwnerTable: "orders", OwnerColumn: "id",
		}},
		EnumTypes: []*metadatapb.EnumTypeMetadata{{Name: "payment_state", Values: []string{"pending", "paid"}}},
	}}
	if archiveName != "" {
		schemas = append(schemas, &metadatapb.SchemaMetadata{
			Name: archiveName,
			Tables: []*metadatapb.TableMetadata{{
				Name:    "orders",
				Columns: []*metadatapb.ColumnMetadata{{Name: "id", Type: "bigint"}},
			}},
		})
	}
	return &metadatapb.DatabaseSchemaMetadata{Name: "shop", Schemas: schemas}
}

func pgShop() *catalogTools {
	return &catalogTools{engine: storepb.Engine_POSTGRES, schema: shopSchema("public", "archive", &metadatapb.TriggerMetadata{
		Name: "orders_audit",
		Body: "CREATE TRIGGER orders_audit AFTER UPDATE ON public.orders FOR EACH ROW EXECUTE FUNCTION audit_change()",
	})}
}

func mysqlShop() Tools {
	return NewCatalogTools(storepb.Engine_MYSQL, shopSchema("", "", &metadatapb.TriggerMetadata{
		Name:   "orders_audit",
		Timing: "AFTER",
		Event:  "UPDATE",
		Body:   "INSERT INTO change_log (order_id) VALUES (NEW.id)",
	}))
}

func search(t *testing.T, tools Tools, arguments string) *searchResult {
	t.Helper()
	output, err := tools.Call(context.Background(), toolSearch, arguments)
	require.NoError(t, err)
	result := &searchResult{}
	require.NoError(t, jsonv2.Unmarshal([]byte(output), result), output)
	return result
}

func read(t *testing.T, tools Tools, arguments string) *readResult {
	t.Helper()
	output, err := tools.Call(context.Background(), toolRead, arguments)
	require.NoError(t, err)
	result := &readResult{}
	require.NoError(t, jsonv2.Unmarshal([]byte(output), result), output)
	return result
}

func TestCatalogDefinitions(t *testing.T) {
	t.Parallel()

	definitions := pgShop().Definitions()
	require.Len(t, definitions, 2)
	require.Equal(t, toolSearch, definitions[0].GetName())
	require.Equal(t, toolRead, definitions[1].GetName())
	for _, definition := range definitions {
		var parameters map[string]any
		require.NoError(t, jsonv2.Unmarshal([]byte(definition.GetParametersSchema()), &parameters), definition.GetName())
		require.Equal(t, "object", parameters["type"])
	}
}

func TestCatalogSearch(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		arguments string
		want      []searchMatch
	}{
		{
			name:      "a column is found in the definitions that use it",
			arguments: `{"text": "legacy_status"}`,
			want: []searchMatch{
				{Kind: "table", Schema: "public", Name: "orders", Matched: "definition"},
				{Kind: "view", Schema: "public", Name: "revenue_by_status", Matched: "definition"},
			},
		},
		{
			name:      "a function is found through the trigger that calls it",
			arguments: `{"text": "AUDIT_CHANGE"}`,
			want: []searchMatch{
				{Kind: "table", Schema: "public", Name: "orders", Matched: "definition"},
				{Kind: "function", Schema: "public", Name: "audit_change", Matched: "name"},
			},
		},
		{
			name:      "a table is found by the foreign key that references it",
			arguments: `{"text": "customers"}`,
			want: []searchMatch{
				{Kind: "table", Schema: "public", Name: "orders", Matched: "definition"},
				{Kind: "table", Schema: "public", Name: "customers", Matched: "name"},
			},
		},
		{
			name:      "the schema limits the search",
			arguments: `{"text": "orders", "schema": "archive"}`,
			want:      []searchMatch{{Kind: "table", Schema: "archive", Name: "orders", Matched: "name"}},
		},
		{
			name:      "an enum type is found by a value",
			arguments: `{"text": "pending"}`,
			want:      []searchMatch{{Kind: "enum type", Schema: "public", Name: "payment_state", Matched: "definition"}},
		},
		{
			name:      "nothing matches",
			arguments: `{"text": "refunds"}`,
			want:      []searchMatch{},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			result := search(t, pgShop(), test.arguments)
			require.Equal(t, test.want, result.Matches)
			require.Equal(t, len(test.want), result.Total)
			require.Nil(t, result.NextFrom)
		})
	}

	everything := search(t, pgShop(), `{"text": ""}`)
	require.Equal(t, 7, everything.Total, "an empty text lists every object")

	output, err := pgShop().Call(context.Background(), toolSearch, `{"text": "refunds"}`)
	require.NoError(t, err)
	require.JSONEq(t, `{"matches": [], "total": 0}`, output, "no match is an empty list, never null")
}

func TestCatalogReadPostgres(t *testing.T) {
	t.Parallel()

	result := read(t, pgShop(), `{"objects": [{"schema": "public", "name": "orders"}, {"schema": "public", "name": "customers"}, {"schema": "public", "name": "revenue_by_status"}, {"schema": "public", "name": "refunds"}]}`)
	require.Len(t, result.Objects, 3)
	require.Equal(t, []objectName{{Schema: "public", Name: "refunds"}}, result.NotFound)
	require.Nil(t, result.NextFrom)

	orders := result.Objects[0]
	require.Equal(t, "table", orders.Kind)
	require.Equal(t, statistics(52000000, 9<<30, 1<<30), orders.Statistics)
	for _, part := range []string{
		`CREATE TABLE "public"."orders"`,
		`"legacy_status" text`,
		`COMMENT ON COLUMN "public"."orders"."legacy_status" IS 'replaced by status'`,
		`ADD CONSTRAINT "orders_pkey" PRIMARY KEY (id)`,
		`CREATE INDEX "idx_orders_customer"`,
		`ADD CONSTRAINT "orders_customer_fk" FOREIGN KEY ("customer_id")`,
		`ALTER SEQUENCE "public"."orders_id_seq" OWNED BY "public"."orders"."id"`,
	} {
		require.Contains(t, orders.Definition, part)
	}
	require.Equal(t, 1, strings.Count(orders.Definition, "CREATE TRIGGER orders_audit"), "the renderer wrote the trigger, so it is not added again")

	customers := result.Objects[1]
	require.Equal(t, statistics(1200, 0, 0), customers.Statistics)
	archived := read(t, pgShop(), `{"objects": [{"schema": "archive", "name": "orders"}]}`).Objects[0]
	require.Equal(t, statistics(0, 0, 0), archived.Statistics, "PostgreSQL syncs every statistic, so the zeros it read are shown")
	require.NotContains(t, customers.Definition, "orders_id_seq", "a table shows only the sequences it owns")

	view := result.Objects[2]
	require.Equal(t, "view", view.Kind)
	require.Nil(t, view.Statistics)
	require.Contains(t, view.Definition, `CREATE VIEW "public"."revenue_by_status" AS`)
}

func TestCatalogReadLooksUpNames(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		arguments string
		want      []objectName
	}{
		{
			name:      "a name without a schema returns every object of that name",
			arguments: `{"objects": [{"name": "orders"}]}`,
			want:      []objectName{{Schema: "public", Name: "orders"}, {Schema: "archive", Name: "orders"}},
		},
		{
			name:      "a name that differs only in case is found",
			arguments: `{"objects": [{"schema": "PUBLIC", "name": "ORDERS"}]}`,
			want:      []objectName{{Schema: "public", Name: "orders"}},
		},
		{
			name:      "an object named twice is returned once",
			arguments: `{"objects": [{"schema": "public", "name": "orders"}, {"name": "orders"}]}`,
			want:      []objectName{{Schema: "public", Name: "orders"}, {Schema: "archive", Name: "orders"}},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			result := read(t, pgShop(), test.arguments)
			var got []objectName
			for _, object := range result.Objects {
				got = append(got, objectName{Schema: object.Schema, Name: object.Name})
			}
			require.Equal(t, test.want, got)
			require.Empty(t, result.NotFound)
		})
	}
}

func TestCatalogReadMySQL(t *testing.T) {
	t.Parallel()

	// MySQL has no schemas, and the model tends to pass the database name.
	result := read(t, mysqlShop(), `{"objects": [{"schema": "shop", "name": "orders"}]}`)
	require.Len(t, result.Objects, 1)
	orders := result.Objects[0]
	require.Empty(t, orders.Schema)
	require.Equal(t, statistics(52000000, 9<<30, 1<<30), orders.Statistics)
	for _, part := range []string{
		"CREATE TABLE `orders`",
		"`legacy_status` text COMMENT 'replaced by status'",
		"PRIMARY KEY (`id`)",
		"KEY `idx_orders_customer` (`customer_id`)",
		"CONSTRAINT `orders_customer_fk` FOREIGN KEY (`customer_id`) REFERENCES `customers` (`id`)",
		// The MySQL renderer leaves the triggers out.
		"TRIGGER orders_audit AFTER UPDATE ON orders\nINSERT INTO change_log (order_id) VALUES (NEW.id)",
	} {
		require.Contains(t, orders.Definition, part)
	}

	matches := search(t, mysqlShop(), `{"text": "change_log", "schema": "shop"}`)
	require.Equal(t, []searchMatch{
		{Kind: "table", Name: "orders", Matched: "definition"},
		{Kind: "function", Name: "audit_change", Matched: "definition"},
	}, matches.Matches)
}

func TestCatalogSearchPages(t *testing.T) {
	t.Parallel()

	const tableCount = 2000
	schema := &metadatapb.SchemaMetadata{Name: "public"}
	for i := range tableCount {
		schema.Tables = append(schema.Tables, &metadatapb.TableMetadata{
			Name:    fmt.Sprintf("event_partition_with_a_long_name_%04d", i),
			Columns: []*metadatapb.ColumnMetadata{{Name: "id", Type: "bigint"}},
		})
	}
	tools := unbounded(NewCatalogTools(storepb.Engine_POSTGRES, &metadatapb.DatabaseSchemaMetadata{Schemas: []*metadatapb.SchemaMetadata{schema}}))

	var names []string
	from, pages := 0, 0
	for {
		output, err := tools.Call(context.Background(), toolSearch, fmt.Sprintf(`{"text": "event_partition", "from": %d}`, from))
		require.NoError(t, err)
		require.Less(t, len(output), maxToolResultBytes+1024)
		result := &searchResult{}
		require.NoError(t, jsonv2.Unmarshal([]byte(output), result))
		require.Equal(t, tableCount, result.Total)
		require.NotEmpty(t, result.Matches)
		for _, match := range result.Matches {
			names = append(names, match.Name)
		}
		pages++
		if result.NextFrom == nil {
			require.Empty(t, result.Note)
			break
		}
		require.Equal(t, from+len(result.Matches), *result.NextFrom)
		require.Contains(t, result.Note, fmt.Sprintf("from set to %d", *result.NextFrom))
		from = *result.NextFrom
	}
	require.Greater(t, pages, 1)
	require.Len(t, names, tableCount)
	for i, name := range names {
		require.Equal(t, fmt.Sprintf("event_partition_with_a_long_name_%04d", i), name)
	}

	past := search(t, tools, fmt.Sprintf(`{"text": "event_partition", "from": %d}`, tableCount))
	require.Empty(t, past.Matches)
	require.Equal(t, tableCount, past.Total)
}

// readAll follows next_from until the result is whole and returns the text of
// every object read, in order, keyed by signature or name.
func readAll(t *testing.T, tools Tools, objects string) ([]string, map[string]string) {
	t.Helper()
	var order []string
	text := make(map[string]string)
	from := 0
	for calls := 1; ; calls++ {
		require.Less(t, calls, 500, "the pages must end")
		output, err := tools.Call(context.Background(), toolRead, fmt.Sprintf(`{"objects": %s, "from": %d}`, objects, from))
		require.NoError(t, err)
		require.Less(t, len(output), maxToolResultBytes+1024)
		result := &readResult{}
		require.NoError(t, jsonv2.Unmarshal([]byte(output), result), output)
		require.NotEmpty(t, result.Objects, "every call makes progress")
		for _, object := range result.Objects {
			require.True(t, utf8.ValidString(object.Definition), "a definition is never cut inside a character")
			key := object.Schema + "." + object.Name + object.Signature
			if _, ok := text[key]; !ok {
				order = append(order, key)
			}
			text[key] += object.Definition
		}
		if result.NextFrom == nil {
			require.Empty(t, result.Note)
			return order, text
		}
		require.Greater(t, *result.NextFrom, from)
		require.Equal(t, fmt.Sprintf("the result was cut; call read again with the same objects and from set to %d", *result.NextFrom), result.Note)
		from = *result.NextFrom
	}
}

func TestCatalogReadCutsABatch(t *testing.T) {
	t.Parallel()

	const viewCount = 20
	schema := &metadatapb.SchemaMetadata{Name: "PUBLIC"}
	var names []objectName
	var want []string
	for i := range viewCount {
		name := fmt.Sprintf("report_%02d", i)
		schema.Views = append(schema.Views, &metadatapb.ViewMetadata{
			Name:       name,
			Definition: "SELECT " + strings.Repeat("amount, ", 500) + "id FROM orders",
		})
		names = append(names, objectName{Schema: "PUBLIC", Name: name})
		want = append(want, "PUBLIC."+name)
	}
	tools := NewCatalogTools(storepb.Engine_SNOWFLAKE, &metadatapb.DatabaseSchemaMetadata{Schemas: []*metadatapb.SchemaMetadata{schema}})
	objects, err := jsonv2.Marshal(names)
	require.NoError(t, err)

	first := read(t, tools, fmt.Sprintf(`{"objects": %s}`, objects))
	require.Greater(t, len(first.Objects), 1)
	require.Less(t, len(first.Objects), viewCount)
	for _, object := range first.Objects {
		require.Empty(t, object.Part, "a definition that fits a result of its own is never cut to fill one")
	}

	order, text := readAll(t, tools, string(objects))
	require.Equal(t, want, order)
	for _, name := range want {
		require.Equal(t, "VIEW "+name+" AS\nSELECT "+strings.Repeat("amount, ", 500)+"id FROM orders", text[name])
	}
}

func TestCatalogReadPagesOneDefinition(t *testing.T) {
	t.Parallel()

	lines := []string{"CREATE FUNCTION settle() RETURNS void LANGUAGE plpgsql AS $$", "BEGIN"}
	for i := range 3000 {
		lines = append(lines, fmt.Sprintf("  UPDATE orders SET total = total + %d WHERE id = %d;", i, i))
	}
	lines = append(lines, "END $$")
	definition := strings.Join(lines, "\n")
	tools := unbounded(NewCatalogTools(storepb.Engine_SNOWFLAKE, &metadatapb.DatabaseSchemaMetadata{Schemas: []*metadatapb.SchemaMetadata{{
		Name:      "PUBLIC",
		Functions: []*metadatapb.FunctionMetadata{{Name: "settle", Definition: definition}},
		Views:     []*metadatapb.ViewMetadata{{Name: "settled", Definition: "SELECT 1"}},
	}}}))

	first := read(t, tools, `{"objects": [{"name": "settle"}, {"name": "settled"}]}`)
	require.Len(t, first.Objects, 1, "the large definition takes the whole first result")
	piece := first.Objects[0]
	require.True(t, strings.HasSuffix(piece.Definition, ";\n"), "the cut falls behind a line break")
	require.Equal(t, fmt.Sprintf("bytes 0 to %d of %d", len(piece.Definition), len(definition)), piece.Part)
	require.Equal(t, len(piece.Definition), *first.NextFrom)

	order, text := readAll(t, tools, `[{"name": "settle"}, {"name": "settled"}]`)
	require.Equal(t, []string{"PUBLIC.settle", "PUBLIC.settled"}, order)
	require.Equal(t, definition, text["PUBLIC.settle"])
	require.Equal(t, "VIEW PUBLIC.settled AS\nSELECT 1", text["PUBLIC.settled"])

	// Every definition takes one position more than its bytes.
	total := len(definition) + 1 + len(text["PUBLIC.settled"]) + 1
	past := read(t, tools, fmt.Sprintf(`{"objects": [{"name": "settle"}, {"name": "settled"}], "from": %d}`, total))
	require.Empty(t, past.Objects)
	require.Equal(t, fmt.Sprintf("the result ends at %d, so nothing starts at %d", total, total), past.Note)
}

func TestCatalogReadMovesPastAnEmptyDefinition(t *testing.T) {
	t.Parallel()

	large := "SELECT '" + strings.Repeat("x", 2*maxToolResultBytes) + "'"
	tools := NewCatalogTools(storepb.Engine_SNOWFLAKE, &metadatapb.DatabaseSchemaMetadata{Schemas: []*metadatapb.SchemaMetadata{{
		Name: "PUBLIC",
		Functions: []*metadatapb.FunctionMetadata{
			{Name: "empty_first"},
			{Name: "large", Definition: large},
			{Name: "empty_last"},
		},
	}}})

	// The empty definition fits and the large one does not, so the cursor
	// stops between the two. It has to stand behind the empty one.
	first := read(t, tools, `{"objects": [{"name": "empty_first"}, {"name": "large"}, {"name": "empty_last"}]}`)
	require.Len(t, first.Objects, 1)
	require.Equal(t, "empty_first", first.Objects[0].Name)
	require.Equal(t, 1, *first.NextFrom)

	order, text := readAll(t, tools, `[{"name": "empty_first"}, {"name": "large"}, {"name": "empty_last"}]`)
	require.Equal(t, []string{"PUBLIC.empty_first", "PUBLIC.large", "PUBLIC.empty_last"}, order)
	require.Equal(t, map[string]string{"PUBLIC.empty_first": "", "PUBLIC.large": large, "PUBLIC.empty_last": ""}, text)
}

func TestCatalogSearchKeepsTheMatchesForTheNextPage(t *testing.T) {
	t.Parallel()

	tools := pgShop()
	first := search(t, tools, `{"text": "orders"}`)
	kept := tools.matches
	require.Len(t, kept, first.Total)

	// The next page of the same search reads the matches kept. Clearing the
	// index shows that it does not scan again.
	tools.objects = []*describe.Object{}
	require.Equal(t, first.Matches[1:], search(t, tools, `{"text": "orders", "from": 1}`).Matches)
	require.Empty(t, search(t, tools, `{"text": "customers"}`).Matches, "another search scans again")
}

func TestCatalogReadPagesALineOverTheLimit(t *testing.T) {
	t.Parallel()

	// A character of three bytes puts the limit inside a character.
	definition := "SELECT '" + strings.Repeat("数", 100000) + "'"
	tools := unbounded(NewCatalogTools(storepb.Engine_SNOWFLAKE, &metadatapb.DatabaseSchemaMetadata{Schemas: []*metadatapb.SchemaMetadata{{
		Name:      "PUBLIC",
		Functions: []*metadatapb.FunctionMetadata{{Name: "minified", Definition: definition}},
	}}}))

	order, text := readAll(t, tools, `[{"name": "minified"}]`)
	require.Equal(t, []string{"PUBLIC.minified"}, order)
	require.Equal(t, definition, text["PUBLIC.minified"])

	// A from of the model's own making can point inside a character, here the
	// last one before the closing quote. The result starts at the next one.
	inside := read(t, tools, fmt.Sprintf(`{"objects": [{"name": "minified"}], "from": %d}`, len(definition)-3))
	require.Equal(t, "'", inside.Objects[0].Definition)
	require.Equal(t, fmt.Sprintf("bytes %d to %d of %d", len(definition)-1, len(definition), len(definition)), inside.Objects[0].Part)
}

func TestCatalogReadsEveryOverload(t *testing.T) {
	t.Parallel()

	body := strings.Repeat("  PERFORM pg_sleep(0);\n", 1000)
	overloads := map[string]string{
		"public.ff(integer)": "CREATE FUNCTION f(a integer) RETURNS void AS $$\n" + body + "$$",
		"public.ff(text)":    "CREATE FUNCTION f(a text) RETURNS void AS $$\n" + body + "$$",
	}
	tools := NewCatalogTools(storepb.Engine_SNOWFLAKE, &metadatapb.DatabaseSchemaMetadata{Schemas: []*metadatapb.SchemaMetadata{{
		Name: "public",
		Functions: []*metadatapb.FunctionMetadata{
			{Name: "f", Signature: "f(integer)", Definition: overloads["public.ff(integer)"]},
			{Name: "f", Signature: "f(text)", Definition: overloads["public.ff(text)"]},
		},
		// A table can share the name of a function.
		Tables: []*metadatapb.TableMetadata{{Name: "f", Columns: []*metadatapb.ColumnMetadata{{Name: "id", Type: "bigint"}}}},
	}}})

	first := read(t, tools, `{"objects": [{"schema": "public", "name": "f"}]}`)
	require.Len(t, first.Objects, 2, "the two overloads do not fit one result")
	require.NotNil(t, first.NextFrom)

	order, text := readAll(t, tools, `[{"schema": "public", "name": "f"}]`)
	require.Equal(t, []string{"public.f", "public.ff(integer)", "public.ff(text)"}, order)
	require.Equal(t, "TABLE public.f (\n  id bigint NOT NULL\n)", text["public.f"])
	require.Equal(t, overloads["public.ff(integer)"], text["public.ff(integer)"])
	require.Equal(t, overloads["public.ff(text)"], text["public.ff(text)"])

	matches := search(t, tools, `{"text": "a text"}`)
	require.Equal(t, []searchMatch{{Kind: "function", Schema: "public", Name: "f", Signature: "f(text)", Matched: "definition"}}, matches.Matches)
}

func TestCatalogReadOfANameInManySchemas(t *testing.T) {
	t.Parallel()

	const schemaCount = 2000
	database := &metadatapb.DatabaseSchemaMetadata{}
	for i := range schemaCount {
		database.Schemas = append(database.Schemas, &metadatapb.SchemaMetadata{
			Name:   fmt.Sprintf("tenant_%04d", i),
			Tables: []*metadatapb.TableMetadata{{Name: "orders", Columns: []*metadatapb.ColumnMetadata{{Name: "id", Type: "bigint"}}}},
		})
	}
	tools := unbounded(NewCatalogTools(storepb.Engine_SNOWFLAKE, database))

	order, text := readAll(t, tools, `[{"name": "orders"}]`)
	require.Len(t, order, schemaCount)
	require.Equal(t, "TABLE tenant_1999.orders (\n  id bigint NOT NULL\n)", text["tenant_1999.orders"])
}

func TestCatalogTellsSchemasApartByCase(t *testing.T) {
	t.Parallel()

	table := func() []*metadatapb.TableMetadata {
		return []*metadatapb.TableMetadata{{Name: "orders", Columns: []*metadatapb.ColumnMetadata{{Name: "id", Type: "bigint"}}}}
	}
	tools := NewCatalogTools(storepb.Engine_POSTGRES, &metadatapb.DatabaseSchemaMetadata{Schemas: []*metadatapb.SchemaMetadata{
		{Name: "Foo", Tables: table()},
		{Name: "foo", Tables: table()},
	}})

	// The schema is settled before the name, so a name that differs in case
	// does not reach into the other schema.
	reached := read(t, tools, `{"objects": [{"schema": "Foo", "name": "ORDERS"}]}`)
	require.Len(t, reached.Objects, 1)
	require.Equal(t, "Foo", reached.Objects[0].Schema)

	tests := []struct {
		schema string
		want   []string
	}{
		{schema: "Foo", want: []string{"Foo"}},
		{schema: "foo", want: []string{"foo"}},
		{schema: "FOO", want: []string{"Foo", "foo"}},
	}
	for _, test := range tests {
		var readSchemas, searchSchemas []string
		for _, object := range read(t, tools, fmt.Sprintf(`{"objects": [{"schema": %q, "name": "orders"}]}`, test.schema)).Objects {
			readSchemas = append(readSchemas, object.Schema)
		}
		require.Equal(t, test.want, readSchemas, test.schema)
		for _, match := range search(t, tools, fmt.Sprintf(`{"text": "orders", "schema": %q}`, test.schema)).Matches {
			searchSchemas = append(searchSchemas, match.Schema)
		}
		require.Equal(t, test.want, searchSchemas, test.schema)
	}
}

func TestCatalogSearchFoldsCase(t *testing.T) {
	t.Parallel()

	// The name ends in a capital sigma. Its lower case is σ, and the search
	// text ends in ς, the lower case sigma of a word's end.
	tools := NewCatalogTools(storepb.Engine_SNOWFLAKE, &metadatapb.DatabaseSchemaMetadata{Schemas: []*metadatapb.SchemaMetadata{{
		Name:  "PUBLIC",
		Views: []*metadatapb.ViewMetadata{{Name: "ΟΣ", Definition: "SELECT ΤΙΜΉ FROM ORDERS"}},
	}}})
	for text, matched := range map[string]string{"ος": "name", "τιμή": "definition", "from orders": "definition"} {
		require.Equal(t, []searchMatch{{Kind: "view", Schema: "PUBLIC", Name: "ΟΣ", Matched: matched}}, search(t, tools, fmt.Sprintf(`{"text": %q}`, text)).Matches, text)
	}
}

func TestCatalogRendersOnlyWhatItReads(t *testing.T) {
	t.Parallel()

	tools := pgShop()
	var rendered []string
	for _, object := range tools.index() {
		definition := object.Definition
		object.Definition = func() string {
			rendered = append(rendered, object.Schema+"."+object.Name)
			return definition()
		}
	}
	read(t, tools, `{"objects": [{"schema": "public", "name": "customers"}]}`)
	require.Equal(t, []string{"public.customers"}, rendered)

	// A match on the name needs no definition.
	search(t, tools, `{"text": "", "schema": "archive"}`)
	require.Equal(t, []string{"public.customers"}, rendered)

	rendered = nil
	search(t, tools, `{"text": "legacy_status"}`)
	require.Len(t, rendered, 7)
}

func TestCutText(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		text   string
		begin  int
		budget int
		want   string
	}{
		{name: "the rest fits", text: "a\nbb\nccc", begin: 5, budget: 5, want: "ccc"},
		{name: "behind the last line break", text: "a\nbb\nccc", begin: 0, budget: 6, want: "a\nbb\n"},
		{name: "inside a line without a break", text: "aaaaaaaa", begin: 2, budget: 3, want: "aaa"},
		{name: "never inside a character", text: "数数数", begin: 0, budget: 4, want: "数"},
		{name: "a budget under one character takes it whole", text: "数数数", begin: 3, budget: 2, want: "数"},
		{name: "bytes that are not text are cut at the budget", text: strings.Repeat("\x80", 20), begin: 0, budget: 10, want: strings.Repeat("\x80", 6)},
	}
	for _, test := range tests {
		stop := cutText(test.text, test.begin, test.budget)
		require.Equal(t, test.want, test.text[test.begin:stop], test.name)
	}
}

func TestCatalogExplainsBadArguments(t *testing.T) {
	t.Parallel()

	var tooMany readArguments
	for i := range maxReadObjects + 1 {
		tooMany.Objects = append(tooMany.Objects, objectName{Name: fmt.Sprintf("table_%d", i)})
	}
	tooManyArguments, err := jsonv2.Marshal(tooMany)
	require.NoError(t, err)

	tests := []struct {
		name      string
		tool      string
		arguments string
		want      string
	}{
		{name: "search arguments that are not JSON", tool: toolSearch, arguments: `orders`, want: "invalid arguments"},
		{name: "search from a string", tool: toolSearch, arguments: `{"text": "orders", "from": "ten"}`, want: "invalid arguments"},
		{name: "search from below zero", tool: toolSearch, arguments: `{"text": "orders", "from": -1}`, want: "from must be 0 or greater"},
		{name: "read arguments that are not JSON", tool: toolRead, arguments: `orders`, want: "invalid arguments"},
		{name: "read objects as names", tool: toolRead, arguments: `{"objects": ["orders"]}`, want: "invalid arguments"},
		{name: "read nothing", tool: toolRead, arguments: `{"objects": []}`, want: "pass at least one object"},
		{name: "read too many", tool: toolRead, arguments: string(tooManyArguments), want: "read takes at most 20 names in one call and you passed 21"},
		{name: "read from below zero", tool: toolRead, arguments: `{"objects": [{"name": "orders"}], "from": -1}`, want: "from must be 0 or greater"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			// The model can correct its arguments, so they are not a failure of the review.
			output, err := pgShop().Call(context.Background(), test.tool, test.arguments)
			require.NoError(t, err)
			require.Contains(t, output, test.want)
		})
	}

	_, err = pgShop().Call(context.Background(), "drop", `{}`)
	require.ErrorContains(t, err, `tool "drop" does not exist`)
}

func TestCatalogOfAnEmptyDatabase(t *testing.T) {
	t.Parallel()

	for _, schema := range []*metadatapb.DatabaseSchemaMetadata{nil, {}} {
		tools := NewCatalogTools(storepb.Engine_POSTGRES, schema)
		require.Empty(t, search(t, tools, `{"text": ""}`).Matches)
		result := read(t, tools, `{"objects": [{"name": "orders"}]}`)
		require.Empty(t, result.Objects)
		require.Equal(t, []objectName{{Name: "orders"}}, result.NotFound)
	}
}

func TestCatalogStopsWhenTheReviewEnds(t *testing.T) {
	t.Parallel()

	tools := ordersCatalog()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := tools.Call(ctx, toolSearch, `{"text": "legacy_status"}`)
	require.ErrorIs(t, err, context.Canceled)
	_, err = tools.Call(ctx, toolRead, `{"objects": [{"name": "orders"}]}`)
	require.ErrorIs(t, err, context.Canceled)

	// The canceled search kept nothing, so the next one is whole.
	result := search(t, tools, `{"text": "legacy_status"}`)
	require.Equal(t, 2, result.Total)
	// A search answered from the cache stops too.
	_, err = tools.Call(ctx, toolSearch, `{"text": "legacy_status"}`)
	require.ErrorIs(t, err, context.Canceled)
}

func statistics(rows int64, data int64, index int64) *tableStatistics {
	return &tableStatistics{Rows: &rows, DataBytes: &data, IndexBytes: &index}
}

// unbounded lifts the tool output budget of a review, for a test of paging
// that reads more than one review may.
func unbounded(tools Tools) Tools {
	catalog, ok := tools.(*catalogTools)
	if !ok {
		panic("not the catalog tools")
	}
	catalog.budget = math.MaxInt
	return catalog
}

func TestCatalogBoundsTheOutputOfAWholeReview(t *testing.T) {
	t.Parallel()

	// Definitions with nothing to escape, so the output measures exactly.
	large := strings.Repeat("x", maxToolResultBytes)
	var functions []*metadatapb.FunctionMetadata
	for i := range 8 {
		functions = append(functions, &metadatapb.FunctionMetadata{Name: fmt.Sprintf("f%d", i), Definition: large})
	}
	tools := NewCatalogTools(storepb.Engine_SNOWFLAKE, &metadatapb.DatabaseSchemaMetadata{Schemas: []*metadatapb.SchemaMetadata{{Name: "PUBLIC", Functions: functions}}})

	total, notes := 0, 0
	for i := range 8 {
		output, err := tools.Call(context.Background(), toolRead, fmt.Sprintf(`{"objects": [{"name": "f%d"}]}`, i))
		require.NoError(t, err)
		total += len(output)
		if output == "budget spent" || strings.HasPrefix(output, "the catalog budget of this review is spent") {
			notes += len(output)
		}
	}
	require.Positive(t, notes, "the budget runs out before the eighth read")
	// Each call past the budget gets one short line, which is not catalog text.
	require.LessOrEqual(t, total-notes, maxReviewToolBytes, "the catalog text stays within the budget")
}

func TestCatalogSizesTheBudgetToThePrompt(t *testing.T) {
	t.Parallel()

	budget := func(option CatalogOption) int {
		tools, ok := NewCatalogTools(storepb.Engine_POSTGRES, &metadatapb.DatabaseSchemaMetadata{}, option).(*catalogTools)
		require.True(t, ok)
		return tools.budget
	}
	require.Equal(t, maxReviewToolBytes, budget(withPromptBytes(1<<10)), "a small prompt leaves the most")
	require.Equal(t, reviewTextBytes-(300<<10), budget(withPromptBytes(300<<10)))
	require.Equal(t, -1, budget(withPromptBytes(400<<10)), "a prompt that takes the whole share leaves no catalog text")
	require.Equal(t, -1, budget(withPromptBytes(reviewTextBytes)), "a budget of exactly zero is none, not the default")

	// The whole prompt counts, the statement as numbered and the target facts included.
	promptOf := func(request *Request) int {
		numbered, _ := numberLines(request.Statement)
		total := 0
		for _, message := range buildMessages(request, numbered, rand.Text(), true) {
			total += len(message.GetContent())
		}
		return total
	}
	// Short lines, so the numbered statement is several times the raw one and
	// the budget lands under its cap.
	shortLines := &Request{Statement: strings.Repeat("x\n", 40<<10), WorkspacePolicy: "policy"}
	numbered, _ := numberLines(shortLines.Statement)
	require.Greater(t, len(numbered), 3*len(shortLines.Statement))
	require.Greater(t, promptOf(shortLines), len(numbered))
	require.Less(t, reviewTextBytes-promptOf(shortLines), maxReviewToolBytes)
	require.Equal(t, reviewTextBytes-promptOf(shortLines), budget(WithPromptOf(shortLines)))

	var schemas []SchemaSummary
	for i := range 10000 {
		schemas = append(schemas, SchemaSummary{Name: fmt.Sprintf("tenant_%04d", i), ObjectCount: 12})
	}
	manySchemas := &Request{Statement: "SELECT 1;", Target: Target{Engine: "POSTGRES", Schemas: schemas}}
	require.Less(t, budget(WithPromptOf(manySchemas)), maxReviewToolBytes, "a long schema list leaves less")
	require.Equal(t, reviewTextBytes-promptOf(manySchemas), budget(WithPromptOf(manySchemas)))
}

func TestCatalogFitsAnEscapedDefinitionInItsLimit(t *testing.T) {
	t.Parallel()

	// Every quote and backslash doubles when encoded.
	escaped := strings.Repeat(`"\`, maxToolResultBytes)
	tools := NewCatalogTools(storepb.Engine_SNOWFLAKE, &metadatapb.DatabaseSchemaMetadata{Schemas: []*metadatapb.SchemaMetadata{{
		Name: "PUBLIC", Functions: []*metadatapb.FunctionMetadata{{Name: "f", Definition: escaped}},
	}}})
	output, err := tools.Call(context.Background(), toolRead, `{"objects": [{"name": "f"}]}`)
	require.NoError(t, err)
	require.LessOrEqual(t, len(output), maxToolResultBytes+resultEnvelopeBytes)
	require.Contains(t, output, "next_from")

	spent := NewCatalogTools(storepb.Engine_SNOWFLAKE, &metadatapb.DatabaseSchemaMetadata{}, withPromptBytes(reviewTextBytes))
	first, err := spent.Call(context.Background(), toolRead, `{"objects": [{"name": "f"}]}`)
	require.NoError(t, err)
	require.Contains(t, first, "list in notes")
	later, err := spent.Call(context.Background(), toolSearch, `{}`)
	require.NoError(t, err)
	require.Less(t, len(later), len(`{"name": "read", "arguments": "{}"}`), "a later note is shorter than any call that asks for it")
}

func TestCatalogReadPagesThroughInvalidUTF8(t *testing.T) {
	t.Parallel()

	definition := "a" + strings.Repeat("\x80", 2*maxToolResultBytes) + "z"
	tools := unbounded(NewCatalogTools(storepb.Engine_SNOWFLAKE, &metadatapb.DatabaseSchemaMetadata{Schemas: []*metadatapb.SchemaMetadata{{
		Name: "PUBLIC", Functions: []*metadatapb.FunctionMetadata{{Name: "f", Definition: definition}},
	}}}))

	covered, from := 0, 0
	for pages := 0; ; pages++ {
		require.Less(t, pages, 50, "the pages must end")
		result := read(t, tools, fmt.Sprintf(`{"objects": [{"name": "f"}], "from": %d}`, from))
		require.Len(t, result.Objects, 1)
		var begin, stop, size int
		_, err := fmt.Sscanf(result.Objects[0].Part, "bytes %d to %d of %d", &begin, &stop, &size)
		require.NoError(t, err, result.Objects[0].Part)
		require.Equal(t, covered, begin, "each page starts where the last one stopped")
		covered = stop
		if result.NextFrom == nil {
			break
		}
		from = *result.NextFrom
	}
	require.Equal(t, len(definition), covered, "every byte is read")
}

func TestRuneStartKeepsEveryByteThatIsNoCharacter(t *testing.T) {
	t.Parallel()

	invalid := strings.Repeat("\x80", 100)
	require.Equal(t, 98, runeStart(invalid, 98), "a stray byte near the end is not skipped")
	require.Equal(t, 100, runeStart(invalid, 100))

	text := "a世b" // 世 is three bytes, at offsets 1 to 3.
	require.Equal(t, 1, runeStart(text, 1))
	require.Equal(t, 4, runeStart(text, 2), "inside a character, skip to its end")
	require.Equal(t, 4, runeStart(text, 3))
	require.Equal(t, 4, runeStart(text, 4))
}

func TestCatalogReadsOnlyTheSyncedDatabaseOfASchemalessEngine(t *testing.T) {
	t.Parallel()

	tools := mysqlShop()
	require.Len(t, read(t, tools, `{"objects": [{"name": "orders"}]}`).Objects, 1)
	require.Len(t, read(t, tools, `{"objects": [{"schema": "SHOP", "name": "orders"}]}`).Objects, 1, "the synced database's own name")
	other := read(t, tools, `{"objects": [{"schema": "other_db", "name": "orders"}]}`)
	require.Empty(t, other.Objects, "another database's table is not this one")
	require.Equal(t, []objectName{{Schema: "other_db", Name: "orders"}}, other.NotFound)
	require.Zero(t, search(t, tools, `{"text": "orders", "schema": "other_db"}`).Total)
}
