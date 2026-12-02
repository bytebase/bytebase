package migrator_test

import (
	"context"
	"database/sql"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/testcontainer"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/migrator"
)

func TestMigration3_25_4_DataMaskingV1(t *testing.T) {
	ctx := context.Background()
	db, _, _ := testcontainer.NewMetadataDB(t)
	_, err := db.ExecContext(ctx, `
		INSERT INTO workspace (resource_id) VALUES ('ws1'), ('ws2');

		INSERT INTO setting (workspace, name, value) VALUES
			('ws1', 'SEMANTIC_TYPES', '{"types":[
				{"id":"bb.default","title":"Default","algorithm":{"md5Mask":{"salt":"ignored"}}},
				{"id":"email-type","title":"Email","description":"Work email","icon":"e","algorithm":{"innerOuterMask":{"prefixLen":1,"suffixLen":2,"type":"INNER","substitution":"*"}}},
				{"id":"label-only","title":"Label","algorithm":{}},
				{"id":"empty-range","title":"Range","algorithm":{"rangeMask":{}}},
				{"id":"hash","title":"Hash","algorithm":{"md5Mask":{"salt":"s"}}},
				{"id":"bad-inner","title":"Bad","algorithm":{"innerOuterMask":{"prefixLen":1}}}
			]}'),
			('ws1', 'DATA_CLASSIFICATION', '{"configs":[
				{"id":"c1","title":"Bound","levels":[{"title":"Public","level":1},{"title":"Secret","level":3}],
				 "classification":{
					"1":{"id":"1","title":"Personal"},
					"1-1":{"id":"1-1","title":"Contact","level":2},
					"2":{"id":"2","title":"Business"},
					"2-1":{"id":"2-1","title":"Contact","level":3},
					"2-2":{"id":"2-2","title":"Finance","level":4}
				 }},
				{"id":"c2","title":"Unbound","levels":[{"title":"Other","level":1}],
				 "classification":{"1":{"id":"1","title":"Unused","level":1}}}
			]}'),
			('ws2', 'DATA_CLASSIFICATION', '{}');

		INSERT INTO project (resource_id, workspace, name, setting) VALUES
			('p-bound', 'ws1', 'Bound', '{"dataClassificationConfigId":"c1","allowModifyStatement":true}'),
			('p-unbound', 'ws1', 'Unbound', '{}'),
			('p-missing', 'ws1', 'Missing', '{"dataClassificationConfigId":"missing"}'),
			('p-ws2', 'ws2', 'Other', '{}');
		INSERT INTO instance (resource_id, workspace) VALUES ('i1', 'ws1'), ('i2', 'ws2');
		INSERT INTO db (instance, name, project) VALUES
			('i1', 'bound', 'p-bound'),
			('i1', 'unbound', 'p-unbound'),
			('i1', 'missing', 'p-missing'),
			('i1', 'untouched', 'p-unbound'),
			('i2', 'other', 'p-ws2');
		INSERT INTO db_schema (instance, db_name, config) VALUES
			('i1', 'bound', '{"name":"bound","schemas":[{"name":"public","tables":[
				{"name":"t","classification":"2-1","columns":[
					{"name":"a","semanticType":"email-type","classification":"1-1","labels":{"k":"v"}},
					{"name":"b","semanticType":"bb.default"},
					{"name":"c","semanticType":"bb.default-partial","classification":"1"},
					{"name":"d","semanticType":"deleted-type"},
					{"name":"e","classification":"9-9"}
				]},
				{"name":"docs","objectSchema":{"type":"OBJECT","structKind":{"properties":{
					"x":{"type":"STRING","semanticType":"bb.default"},
					"y":{"type":"ARRAY","arrayKind":{"kind":{"type":"STRING","semanticType":"bb.default-partial"}}},
					"z":{"type":"STRING","semanticType":"hash"}
				}}}}
			]}]}'),
			('i1', 'unbound', '{"name":"unbound","schemas":[{"name":"public","tables":[{"name":"t","classification":"1-1","columns":[{"name":"a","semanticType":"hash","classification":"1-1"}]}]}]}'),
			('i1', 'missing', '{"name":"missing","schemas":[{"name":"public","tables":[{"name":"t","columns":[{"name":"a","classification":"1-1"}]}]}]}'),
			('i1', 'untouched', '{"name":"untouched","schemas":[{"name":"public","tables":[{"name":"t","columns":[{"name":"a","labels":{"k":"v"}}]}]}]}'),
			('i2', 'other', '{"name":"other","schemas":[{"name":"","tables":[{"name":"t","columns":[{"name":"a","semanticType":"bb.default"}]}]}]}');

		INSERT INTO policy (workspace, resource_type, resource, type, payload, inherit_from_parent, enforce) VALUES
			('ws1', 'WORKSPACE', 'workspaces/ws1', 'MASKING_RULE', '{"rules":[
				{"id":"r1","condition":{"expression":"resource.environment_id == \"dev\"","title":"Dev"},"semanticType":""},
				{"id":"r2","condition":{"expression":"resource.classification_level >= 3"},"semanticType":"bb.default"},
				{"id":"r3","condition":{"expression":"resource.table_name == \"t\""},"semanticType":"gone"},
				{"id":"r4","condition":{"expression":"resource.column_name == \"p\""},"semanticType":"bb.default-partial"},
				{"id":"r5","condition":{"expression":"resource.column_name == \"mail\""},"semanticType":"email-type"},
				{"id":"r6","condition":{"expression":"resource.column_name == \"label\""},"semanticType":"label-only"}
			]}', FALSE, FALSE),
			('ws1', 'PROJECT', 'projects/p-bound', 'MASKING_EXEMPTION', '{"exemptions":[
				{"members":["users/a@example.com"],"condition":{"expression":"resource.classification_level <= 2 && resource.instance_id == \"i1\""}},
				{"members":["users/b@example.com"]}
			]}', TRUE, TRUE);
	`)
	require.NoError(t, err)

	// Pages of two split the workspace's three candidate catalogs.
	t.Cleanup(migrator.SetMigration3_25_4BatchSize(2))
	runMigration3_25_4(ctx, t, db)

	wantCatalogTags := map[string]string{
		"ws1": `{
			"semanticTypes":[
				{"id":"email-type","title":"Email","description":"Work email","icon":"e"},
				{"id":"label-only","title":"Label"},
				{"id":"empty-range","title":"Range"},
				{"id":"hash","title":"Hash"},
				{"id":"bad-inner","title":"Bad"},
				{"id":"custom.default-partial","title":"Default Partial"}
			],
			"levels":[
				{"level":1,"title":"Public"},
				{"level":2,"title":"Level 2"},
				{"level":3,"title":"Secret"},
				{"level":4,"title":"Level 4"}
			],
			"customTags":[{"key":"classification","title":"Classification","allowedValues":[
				"Personal","Personal / Contact","Business","Business / Contact","Finance"
			]}]
		}`,
		"ws2": `{"levels":[
			{"level":1,"title":"Level 1"},
			{"level":2,"title":"Level 2"},
			{"level":3,"title":"Level 3"},
			{"level":4,"title":"Level 4"}
		]}`,
	}
	for workspace, want := range wantCatalogTags {
		var got string
		require.NoError(t, db.QueryRowContext(ctx,
			`SELECT value::text FROM setting WHERE workspace = $1 AND name = 'CATALOG_TAGS'`, workspace).Scan(&got))
		require.JSONEq(t, want, got, workspace)
	}
	var legacySettings int
	require.NoError(t, db.QueryRowContext(ctx,
		`SELECT count(*) FROM setting WHERE name IN ('SEMANTIC_TYPES', 'DATA_CLASSIFICATION')`).Scan(&legacySettings))
	require.Zero(t, legacySettings)

	var boundProjectSetting string
	require.NoError(t, db.QueryRowContext(ctx,
		`SELECT setting::text FROM project WHERE resource_id = 'p-bound'`).Scan(&boundProjectSetting))
	require.JSONEq(t, `{"allowModifyStatement":true}`, boundProjectSetting)
	var boundProjects int
	require.NoError(t, db.QueryRowContext(ctx,
		`SELECT count(*) FROM project WHERE setting ? 'dataClassificationConfigId'`).Scan(&boundProjects))
	require.Zero(t, boundProjects)

	for _, tc := range []struct {
		instance, database, want string
	}{
		{
			instance: "i1", database: "bound",
			want: `{"name":"bound","schemas":[{"name":"public","tables":[
				{"name":"t","tags":{"classification":{"stringValue":"Business / Contact"},"bb.level":{"intValue":3}},"columns":[
					{"name":"a","labels":{"k":"v"},"tags":{
						"bb.semantic_type":{"stringValue":"email-type"},
						"classification":{"stringValue":"Personal / Contact"},
						"bb.level":{"intValue":2}
					}},
					{"name":"b","tags":{"bb.semantic_type":{"stringValue":"bb.sensitive"}}},
					{"name":"c","tags":{"bb.semantic_type":{"stringValue":"custom.default-partial"},"classification":{"stringValue":"Personal"}}},
					{"name":"d"},
					{"name":"e"}
				]},
				{"name":"docs","objectSchema":{"type":"OBJECT","structKind":{"properties":{
					"x":{"type":"STRING","semanticType":"bb.sensitive"},
					"y":{"type":"ARRAY","arrayKind":{"kind":{"type":"STRING","semanticType":"custom.default-partial"}}},
					"z":{"type":"STRING","semanticType":"hash"}
				}}}}
			]}]}`,
		},
		{
			instance: "i1", database: "unbound",
			want: `{"name":"unbound","schemas":[{"name":"public","tables":[{"name":"t","columns":[{"name":"a","tags":{"bb.semantic_type":{"stringValue":"hash"}}}]}]}]}`,
		},
		{
			instance: "i1", database: "missing",
			want: `{"name":"missing","schemas":[{"name":"public","tables":[{"name":"t","columns":[{"name":"a"}]}]}]}`,
		},
		{
			instance: "i1", database: "untouched",
			want: `{"name":"untouched","schemas":[{"name":"public","tables":[{"name":"t","columns":[{"name":"a","labels":{"k":"v"}}]}]}]}`,
		},
		{
			instance: "i2", database: "other",
			want: `{"name":"other","schemas":[{"tables":[{"name":"t","columns":[{"name":"a","tags":{"bb.semantic_type":{"stringValue":"bb.sensitive"}}}]}]}]}`,
		},
	} {
		var got string
		require.NoError(t, db.QueryRowContext(ctx,
			`SELECT config::text FROM db_schema WHERE instance = $1 AND db_name = $2`, tc.instance, tc.database).Scan(&got))
		require.JSONEq(t, tc.want, got, "%s/%s", tc.instance, tc.database)
	}

	const dev = `(resource.environment_id == "dev") && `
	defaultRules := []string{
		`resource.tags.bb.semantic_type == "bb.email" -> innerOuter(INNER,1,4,*)`,
		`resource.tags.bb.semantic_type == "bb.phone" -> innerOuter(INNER,0,4,*)`,
		`resource.tags.bb.semantic_type == "bb.credit_card" -> innerOuter(INNER,0,4,*)`,
		`resource.tags.bb.semantic_type != "" -> full()`,
	}
	ws1Rules := []string{
		// The rule without a semantic type expands to the catalog's masks.
		dev + `resource.tags.bb.semantic_type == "email-type" -> innerOuter(INNER,1,2,*)`,
		dev + `resource.tags.bb.semantic_type == "hash" -> sha256(s)`,
		dev + `resource.tags.bb.semantic_type == "bad-inner" -> full()`,
		dev + `resource.tags.bb.semantic_type == "bb.sensitive" -> full()`,
		dev + `resource.tags.bb.semantic_type == "custom.default-partial" -> partial`,
		`resource.environment_id == "dev" -> reveal`,
		`resource.tags.bb.level >= 3 -> full()`,
		`resource.table_name == "t" -> reveal`,
		`resource.column_name == "p" -> partial`,
		`resource.column_name == "mail" -> innerOuter(INNER,1,2,*)`,
		`resource.column_name == "label" -> reveal`,
		`resource.tags.bb.semantic_type == "email-type" -> innerOuter(INNER,1,2,*)`,
		// Types that masked nothing in v0 stay unmasked ahead of the catch-all.
		`resource.tags.bb.semantic_type == "label-only" -> reveal`,
		`resource.tags.bb.semantic_type == "empty-range" -> reveal`,
		`resource.tags.bb.semantic_type == "hash" -> sha256(s)`,
		`resource.tags.bb.semantic_type == "bad-inner" -> full()`,
		`resource.tags.bb.semantic_type == "bb.sensitive" -> full()`,
		`resource.tags.bb.semantic_type == "custom.default-partial" -> partial`,
	}
	ws1Rules = append(ws1Rules, defaultRules...)
	ws2Rules := append([]string{`resource.tags.bb.semantic_type == "bb.sensitive" -> full()`}, defaultRules...)

	for workspace, want := range map[string][]string{"ws1": ws1Rules, "ws2": ws2Rules} {
		var payload string
		var enforce, inherit bool
		require.NoError(t, db.QueryRowContext(ctx, `
			SELECT payload::text, enforce, inherit_from_parent FROM policy
			WHERE workspace = $1 AND resource_type = 'WORKSPACE' AND resource = $2 AND type = 'MASKING_RULE'`,
			workspace, "workspaces/"+workspace).Scan(&payload, &enforce, &inherit))
		require.True(t, enforce, workspace)
		require.False(t, inherit, workspace)
		policy := &storepb.MaskingRulePolicy{}
		require.NoError(t, common.ProtojsonUnmarshaler.Unmarshal([]byte(payload), policy))
		var got []string
		ids := make(map[string]bool)
		for _, rule := range policy.Rules {
			got = append(got, rule.GetCondition().GetExpression()+" -> "+describeMaskingAlgorithm(rule.GetAlgorithm()))
			require.NotEmpty(t, rule.GetId())
			require.False(t, ids[rule.GetId()], "duplicate rule ID %s", rule.GetId())
			ids[rule.GetId()] = true
		}
		require.Equal(t, want, got, workspace)
		if workspace == "ws1" {
			for i, id := range []string{"r2", "r3", "r4", "r5", "r6"} {
				require.Equal(t, id, policy.Rules[6+i].GetId(), "a rewritten rule keeps its ID")
			}
		}
	}

	var exemption string
	require.NoError(t, db.QueryRowContext(ctx,
		`SELECT payload::text FROM policy WHERE workspace = 'ws1' AND type = 'MASKING_EXEMPTION'`).Scan(&exemption))
	require.JSONEq(t, `{"exemptions":[
		{"members":["users/a@example.com"],"condition":{"expression":"resource.tags.bb.level <= 2 && resource.instance_id == \"i1\""}},
		{"members":["users/b@example.com"]}
	]}`, exemption)

	before := snapshotMigration3_25_4(ctx, t, db)
	runMigration3_25_4(ctx, t, db)
	require.Equal(t, before, snapshotMigration3_25_4(ctx, t, db), "a second run changes nothing")
}

func TestMigration3_25_4_ResumesAfterAMigratedWorkspace(t *testing.T) {
	ctx := context.Background()
	db, _, _ := testcontainer.NewMetadataDB(t)
	_, err := db.ExecContext(ctx, `
		INSERT INTO workspace (resource_id) VALUES ('done'), ('pending');
		INSERT INTO setting (workspace, name, value) VALUES
			('done', 'CATALOG_TAGS', '{"levels":[{"level":1,"title":"Low"}]}'),
			('pending', 'SEMANTIC_TYPES', '{"types":[{"id":"t","title":"T","algorithm":{"fullMask":{"substitution":"#"}}}]}');
		INSERT INTO policy (workspace, resource_type, resource, type, payload, inherit_from_parent) VALUES
			('done', 'WORKSPACE', 'workspaces/done', 'MASKING_RULE', '{"rules":[{"id":"kept","condition":{"expression":"true"},"algorithm":{"reveal":{}}}]}', FALSE);
	`)
	require.NoError(t, err)

	runMigration3_25_4(ctx, t, db)

	var done string
	require.NoError(t, db.QueryRowContext(ctx,
		`SELECT payload::text FROM policy WHERE workspace = 'done' AND type = 'MASKING_RULE'`).Scan(&done))
	require.JSONEq(t, `{"rules":[{"id":"kept","condition":{"expression":"true"},"algorithm":{"reveal":{}}}]}`, done)

	var pending string
	require.NoError(t, db.QueryRowContext(ctx,
		`SELECT value::text FROM setting WHERE workspace = 'pending' AND name = 'CATALOG_TAGS'`).Scan(&pending))
	require.JSONEq(t, `{"semanticTypes":[{"id":"t","title":"T"}],"levels":[
		{"level":1,"title":"Level 1"},{"level":2,"title":"Level 2"},{"level":3,"title":"Level 3"},{"level":4,"title":"Level 4"}
	]}`, pending)
}

// TestMigration3_25_4_DefaultPartialRuleWithoutCatalog keeps a rule on the v0
// default-partial type from adding the migrated type no catalog attaches.
func TestMigration3_25_4_DefaultPartialRuleWithoutCatalog(t *testing.T) {
	ctx := context.Background()
	db, _, _ := testcontainer.NewMetadataDB(t)
	_, err := db.ExecContext(ctx, `
		INSERT INTO workspace (resource_id) VALUES ('ws');
		INSERT INTO policy (workspace, resource_type, resource, type, payload, inherit_from_parent, enforce) VALUES
			('ws', 'WORKSPACE', 'workspaces/ws', 'MASKING_RULE', '{"rules":[
				{"id":"r1","condition":{"expression":"resource.column_name == \"p\""},"semanticType":"bb.default-partial"}
			]}', FALSE, FALSE);
	`)
	require.NoError(t, err)

	runMigration3_25_4(ctx, t, db)

	var catalogTags string
	require.NoError(t, db.QueryRowContext(ctx,
		`SELECT value::text FROM setting WHERE workspace = 'ws' AND name = 'CATALOG_TAGS'`).Scan(&catalogTags))
	require.JSONEq(t, `{"levels":[
		{"level":1,"title":"Level 1"},{"level":2,"title":"Level 2"},{"level":3,"title":"Level 3"},{"level":4,"title":"Level 4"}
	]}`, catalogTags)

	var payload string
	require.NoError(t, db.QueryRowContext(ctx,
		`SELECT payload::text FROM policy WHERE workspace = 'ws' AND type = 'MASKING_RULE'`).Scan(&payload))
	policy := &storepb.MaskingRulePolicy{}
	require.NoError(t, common.ProtojsonUnmarshaler.Unmarshal([]byte(payload), policy))
	var got []string
	for _, rule := range policy.Rules {
		got = append(got, rule.GetCondition().GetExpression()+" -> "+describeMaskingAlgorithm(rule.GetAlgorithm()))
	}
	require.Equal(t, []string{
		`resource.column_name == "p" -> partial`,
		`resource.tags.bb.semantic_type == "bb.sensitive" -> full()`,
		`resource.tags.bb.semantic_type == "bb.email" -> innerOuter(INNER,1,4,*)`,
		`resource.tags.bb.semantic_type == "bb.phone" -> innerOuter(INNER,0,4,*)`,
		`resource.tags.bb.semantic_type == "bb.credit_card" -> innerOuter(INNER,0,4,*)`,
		`resource.tags.bb.semantic_type != "" -> full()`,
	}, got)
}

func runMigration3_25_4(ctx context.Context, t *testing.T, db *sql.DB) {
	t.Helper()
	conn, err := db.Conn(ctx)
	require.NoError(t, err)
	defer conn.Close()
	require.NoError(t, migrator.Migrate3_25_4(ctx, conn))
}

func snapshotMigration3_25_4(ctx context.Context, t *testing.T, db *sql.DB) []string {
	t.Helper()
	rows, err := db.QueryContext(ctx, `
		SELECT 'setting ' || workspace || ' ' || name || ' ' || value::text FROM setting
		UNION ALL SELECT 'policy ' || workspace || ' ' || resource || ' ' || type || ' ' || enforce || ' ' || payload::text FROM policy
		UNION ALL SELECT 'project ' || resource_id || ' ' || setting::text FROM project
		UNION ALL SELECT 'db_schema ' || instance || ' ' || db_name || ' ' || config::text FROM db_schema
		ORDER BY 1`)
	require.NoError(t, err)
	defer rows.Close()
	var snapshot []string
	for rows.Next() {
		var row string
		require.NoError(t, rows.Scan(&row))
		snapshot = append(snapshot, row)
	}
	require.NoError(t, rows.Err())
	return snapshot
}

func describeMaskingAlgorithm(algorithm *storepb.MaskingAlgorithm) string {
	switch m := algorithm.GetMask().(type) {
	case *storepb.MaskingAlgorithm_FullMask_:
		return fmt.Sprintf("full(%s)", m.FullMask.GetSubstitution())
	case *storepb.MaskingAlgorithm_RangeMask_:
		return fmt.Sprintf("range(%d)", len(m.RangeMask.GetSlices()))
	case *storepb.MaskingAlgorithm_Sha256Mask:
		return fmt.Sprintf("sha256(%s)", m.Sha256Mask.GetSalt())
	case *storepb.MaskingAlgorithm_InnerOuterMask_:
		o := m.InnerOuterMask
		return fmt.Sprintf("innerOuter(%s,%d,%d,%s)", o.GetType(), o.GetPrefixLen(), o.GetSuffixLen(), o.GetSubstitution())
	case *storepb.MaskingAlgorithm_DefaultPartialMask_:
		return "partial"
	case *storepb.MaskingAlgorithm_Reveal_:
		return "reveal"
	default:
		return "unset"
	}
}
