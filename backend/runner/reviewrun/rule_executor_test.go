package reviewrun

import (
	"context"
	"testing"
	"time"

	metadatapb "github.com/bytebase/omni/metadata"
	"github.com/bytebase/omni/review"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/encoding/protojson"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/testcontainer"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/parser"
	"github.com/bytebase/bytebase/backend/store"

	_ "github.com/bytebase/bytebase/backend/plugin/db/drivers"
)

// TestRuleExecutorSkipsAnEmptyPolicy pins that review switched off is no
// review: the executor returns no findings without resolving a target, where
// the same issue fails once a rule is on because its target does not exist.
func TestRuleExecutorSkipsAnEmptyPolicy(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db, stores, _ := testcontainer.NewMetadataDB(t)
	_, err := db.ExecContext(ctx, `
		INSERT INTO workspace (resource_id) VALUES ('ws');
		INSERT INTO principal (name, email, password_hash) VALUES ('creator', 'creator@example.com', 'unused');
		INSERT INTO project (resource_id, workspace, name) VALUES ('p', 'ws', 'P');
	`)
	require.NoError(t, err)

	plan, err := stores.CreatePlan(ctx, &store.PlanMessage{
		ProjectID: "p",
		Name:      "plan",
		Config: &storepb.PlanConfig{
			Specs: []*storepb.PlanConfig_Spec{{
				Id: "spec-1",
				Config: &storepb.PlanConfig_Spec_ChangeDatabaseConfig{
					ChangeDatabaseConfig: &storepb.PlanConfig_ChangeDatabaseConfig{
						Targets: []string{"instances/missing/databases/app"},
					},
				},
			}},
		},
	}, "creator@example.com")
	require.NoError(t, err)
	issue, err := stores.CreateIssue(ctx, &store.IssueMessage{
		ProjectID:    "p",
		CreatorEmail: "creator@example.com",
		Title:        "issue",
		Type:         storepb.Issue_DATABASE_CHANGE,
		Payload:      &storepb.Issue{},
		PlanUID:      &plan.UID,
	})
	require.NoError(t, err)

	setRules := func(rules ...storepb.ReviewRuleType) {
		t.Helper()
		payload, err := protojson.Marshal(&storepb.ReviewRulePolicy{Rules: rules})
		require.NoError(t, err)
		_, err = stores.CreatePolicy(ctx, &store.PolicyMessage{
			Workspace:    "ws",
			ResourceType: storepb.Policy_PROJECT,
			Resource:     common.FormatProject("p"),
			Type:         storepb.Policy_REVIEW_RULE,
			Payload:      string(payload),
			Enforce:      true,
		})
		require.NoError(t, err)
	}
	executor := NewRuleExecutor(stores)

	setRules()
	results, err := executor.review(ctx, "p", issue.UID)
	require.NoError(t, err)
	require.Empty(t, results)

	setRules(storepb.ReviewRuleType_SYNTAX)
	_, err = executor.review(ctx, "p", issue.UID)
	require.Error(t, err)
}

// TestRuleExecutorSkipsAnEngineWithoutAReviewer pins that the rule review
// leaves an engine it has no reviewer for to V1's statement advice: the run
// skips its target and completes with no findings.
func TestRuleExecutorSkipsAnEngineWithoutAReviewer(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db, stores, _ := testcontainer.NewMetadataDB(t)
	_, err := db.ExecContext(ctx, `
		INSERT INTO workspace (resource_id) VALUES ('ws');
		INSERT INTO principal (name, email, password_hash) VALUES ('creator', 'creator@example.com', 'unused');
		INSERT INTO project (resource_id, workspace, name) VALUES ('p', 'ws', 'P');
	`)
	require.NoError(t, err)
	payload, err := protojson.Marshal(&storepb.ReviewRulePolicy{Rules: []storepb.ReviewRuleType{storepb.ReviewRuleType_SYNTAX}})
	require.NoError(t, err)
	_, err = stores.CreatePolicy(ctx, &store.PolicyMessage{
		Workspace:    "ws",
		ResourceType: storepb.Policy_PROJECT,
		Resource:     common.FormatProject("p"),
		Type:         storepb.Policy_REVIEW_RULE,
		Payload:      string(payload),
		Enforce:      true,
	})
	require.NoError(t, err)
	sheets, err := stores.CreateSheets(ctx, "p", &store.SheetMessage{Statement: "DELETE FROM t;"})
	require.NoError(t, err)

	runOn := func(instanceID string, engine storepb.Engine) error {
		t.Helper()
		require.False(t, ReviewsEngine(engine))
		_, err := stores.CreateInstance(ctx, &store.InstanceMessage{
			ResourceID: instanceID,
			Workspace:  "ws",
			Metadata: &storepb.Instance{
				Engine:      engine,
				DataSources: []*storepb.DataSource{{Id: "admin", Type: storepb.DataSourceType_ADMIN}},
			},
		})
		require.NoError(t, err)
		_, err = stores.UpsertDatabase(ctx, &store.DatabaseMessage{
			ProjectID:    "p",
			InstanceID:   instanceID,
			DatabaseName: "app",
			Metadata:     &storepb.DatabaseMetadata{},
		})
		require.NoError(t, err)
		plan, err := stores.CreatePlan(ctx, &store.PlanMessage{
			ProjectID: "p",
			Name:      "plan",
			Config: &storepb.PlanConfig{
				Specs: []*storepb.PlanConfig_Spec{{
					Id: "spec-1",
					Config: &storepb.PlanConfig_Spec_ChangeDatabaseConfig{
						ChangeDatabaseConfig: &storepb.PlanConfig_ChangeDatabaseConfig{
							Targets:     []string{"instances/" + instanceID + "/databases/app"},
							SheetSha256: sheets[0].Sha256,
						},
					},
				}},
			},
		}, "creator@example.com")
		require.NoError(t, err)
		issue, err := stores.CreateIssue(ctx, &store.IssueMessage{
			ProjectID:    "p",
			CreatorEmail: "creator@example.com",
			Title:        "issue",
			Type:         storepb.Issue_DATABASE_CHANGE,
			Payload:      &storepb.Issue{},
			PlanUID:      &plan.UID,
		})
		require.NoError(t, err)
		results, err := NewRuleExecutor(stores).review(ctx, "p", issue.UID)
		require.Empty(t, results)
		return err
	}

	require.NoError(t, runOn("dynamo", storepb.Engine_DYNAMODB))
	require.NoError(t, runOn("clickhouse", storepb.Engine_CLICKHOUSE))
}

// TestRuleExecutorPassesTheSyncedDefaultSchema pins that SQL Server's walk
// judges an unqualified name in the default schema the sync read: with it,
// CREATE TABLE of a name the schema holds is a finding; without it, the walk
// cannot place the name.
func TestRuleExecutorPassesTheSyncedDefaultSchema(t *testing.T) {
	t.Parallel()
	stores := newWalkThroughProject(t)
	review := func(instanceID, defaultSchema string) []string {
		return reviewChange(t, stores, instanceID, &storepb.Instance{Engine: storepb.Engine_MSSQL}, &metadatapb.DatabaseSchemaMetadata{
			Name:          "app",
			DefaultSchema: defaultSchema,
			Schemas: []*metadatapb.SchemaMetadata{{
				Name:   "dbo",
				Tables: []*metadatapb.TableMetadata{{Name: "t", Columns: []*metadatapb.ColumnMetadata{{Name: "a"}}}},
			}},
		}, "CREATE TABLE t (a int);")
	}

	require.Equal(t, []string{"Table `t` already exists."}, review("synced", "dbo"))
	require.Empty(t, review("unsynced", ""))
}

func TestRuleExecutorPassesTheSyncedEngineVersion(t *testing.T) {
	t.Parallel()
	stores := newWalkThroughProject(t)
	review := func(instanceID, version string) []string {
		return reviewChange(t, stores, instanceID, &storepb.Instance{Engine: storepb.Engine_POSTGRES, Version: version}, &metadatapb.DatabaseSchemaMetadata{
			Name:       "app",
			SearchPath: `"$user", public`,
			Schemas: []*metadatapb.SchemaMetadata{{
				Name:   "public",
				Tables: []*metadatapb.TableMetadata{{Name: "t", Columns: []*metadatapb.ColumnMetadata{{Name: "n", Type: "integer", Nullable: true}}}},
			}},
		}, "CREATE FUNCTION bump() RETURNS SETOF integer LANGUAGE sql BEGIN ATOMIC UPDATE t SET n = n + 1 RETURNING WITH (OLD AS o) o.n; END;")
	}

	// RETURNING WITH is PostgreSQL 18's.
	require.Equal(t, []string{`PostgreSQL refuses this statement: syntax error at or near "WITH" (SQLSTATE 42601).`}, review("pg17", "17.0.12"))
	require.Empty(t, review("pg18", "18.0.7"))
}

func TestRuleExecutorPassesTheSyncedForeignKeyChecks(t *testing.T) {
	t.Parallel()
	stores := newWalkThroughProject(t)
	review := func(instanceID string, foreignKeyChecks *bool) []string {
		return reviewChange(t, stores, instanceID, &storepb.Instance{Engine: storepb.Engine_MYSQL, MysqlForeignKeyChecks: foreignKeyChecks}, &metadatapb.DatabaseSchemaMetadata{
			Name:    "app",
			Schemas: []*metadatapb.SchemaMetadata{{}},
		}, "CREATE TABLE c (a int, FOREIGN KEY (a) REFERENCES missing (id));")
	}

	require.Len(t, review("on", new(true)), 1)
	require.Empty(t, review("off", new(false)))
	require.Empty(t, review("unsynced", nil))
}

// newWalkThroughProject is a metadata store with project p, whose policy
// enforces the syntax and walk-through rules.
func newWalkThroughProject(t *testing.T) *store.Store {
	t.Helper()
	ctx := context.Background()
	db, stores, _ := testcontainer.NewMetadataDB(t)
	_, err := db.ExecContext(ctx, `
		INSERT INTO workspace (resource_id) VALUES ('ws');
		INSERT INTO principal (name, email, password_hash) VALUES ('creator', 'creator@example.com', 'unused');
		INSERT INTO project (resource_id, workspace, name) VALUES ('p', 'ws', 'P');
	`)
	require.NoError(t, err)
	payload, err := protojson.Marshal(&storepb.ReviewRulePolicy{Rules: []storepb.ReviewRuleType{storepb.ReviewRuleType_SYNTAX, storepb.ReviewRuleType_WALK_THROUGH}})
	require.NoError(t, err)
	_, err = stores.CreatePolicy(ctx, &store.PolicyMessage{
		Workspace:    "ws",
		ResourceType: storepb.Policy_PROJECT,
		Resource:     common.FormatProject("p"),
		Type:         storepb.Policy_REVIEW_RULE,
		Payload:      string(payload),
		Enforce:      true,
	})
	require.NoError(t, err)
	return stores
}

// reviewChange runs the rule review of statement on database app, synced as
// schema, of a new instance, and returns the review's comments.
func reviewChange(t *testing.T, stores *store.Store, instanceID string, instance *storepb.Instance, schema *metadatapb.DatabaseSchemaMetadata, statement string) []string {
	t.Helper()
	ctx := context.Background()
	instance.DataSources = []*storepb.DataSource{{Id: "admin", Type: storepb.DataSourceType_ADMIN, Username: "admin"}}
	_, err := stores.CreateInstance(ctx, &store.InstanceMessage{ResourceID: instanceID, Workspace: "ws", Metadata: instance})
	require.NoError(t, err)
	_, err = stores.UpsertDatabase(ctx, &store.DatabaseMessage{
		ProjectID:    "p",
		InstanceID:   instanceID,
		DatabaseName: "app",
		Metadata:     &storepb.DatabaseMetadata{},
	})
	require.NoError(t, err)
	_, err = stores.UpsertDBSchema(ctx, instanceID, "app", schema, nil, time.Now())
	require.NoError(t, err)
	sheets, err := stores.CreateSheets(ctx, "p", &store.SheetMessage{Statement: statement})
	require.NoError(t, err)
	plan, err := stores.CreatePlan(ctx, &store.PlanMessage{
		ProjectID: "p",
		Name:      "plan",
		Config: &storepb.PlanConfig{
			Specs: []*storepb.PlanConfig_Spec{{
				Id: "spec-1",
				Config: &storepb.PlanConfig_Spec_ChangeDatabaseConfig{
					ChangeDatabaseConfig: &storepb.PlanConfig_ChangeDatabaseConfig{
						Targets:     []string{"instances/" + instanceID + "/databases/app"},
						SheetSha256: sheets[0].Sha256,
					},
				},
			}},
		},
	}, "creator@example.com")
	require.NoError(t, err)
	issue, err := stores.CreateIssue(ctx, &store.IssueMessage{
		ProjectID:    "p",
		CreatorEmail: "creator@example.com",
		Title:        "issue",
		Type:         storepb.Issue_DATABASE_CHANGE,
		Payload:      &storepb.Issue{},
		PlanUID:      &plan.UID,
	})
	require.NoError(t, err)
	results, err := NewRuleExecutor(stores).review(ctx, "p", issue.UID)
	require.NoError(t, err)
	var messages []string
	for _, comment := range ruleResultComments("p", issue.UID, results) {
		messages = append(messages, comment.Payload.GetComment())
	}
	return messages
}

func TestReviewExecutorSortsTheRulesResults(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db, stores, _ := testcontainer.NewMetadataDB(t)
	_, err := db.ExecContext(ctx, `
		INSERT INTO workspace (resource_id) VALUES ('ws');
		INSERT INTO principal (name, email, password_hash) VALUES ('creator', 'creator@example.com', 'unused');
		INSERT INTO project (resource_id, workspace, name) VALUES ('p', 'ws', 'P');
	`)
	require.NoError(t, err)
	payload, err := protojson.Marshal(&storepb.ReviewRulePolicy{Rules: []storepb.ReviewRuleType{storepb.ReviewRuleType_SYNTAX, storepb.ReviewRuleType_REQUIRE_WHERE}})
	require.NoError(t, err)
	_, err = stores.CreatePolicy(ctx, &store.PolicyMessage{
		Workspace:    "ws",
		ResourceType: storepb.Policy_PROJECT,
		Resource:     common.FormatProject("p"),
		Type:         storepb.Policy_REVIEW_RULE,
		Payload:      string(payload),
		Enforce:      true,
	})
	require.NoError(t, err)
	_, err = stores.CreateInstance(ctx, &store.InstanceMessage{
		ResourceID: "pg",
		Workspace:  "ws",
		Metadata: &storepb.Instance{
			Engine:      storepb.Engine_POSTGRES,
			DataSources: []*storepb.DataSource{{Id: "admin", Type: storepb.DataSourceType_ADMIN}},
		},
	})
	require.NoError(t, err)
	_, err = stores.UpsertDatabase(ctx, &store.DatabaseMessage{
		ProjectID:    "p",
		InstanceID:   "pg",
		DatabaseName: "app",
		Metadata:     &storepb.DatabaseMetadata{},
	})
	require.NoError(t, err)
	_, err = stores.UpsertDBSchema(ctx, "pg", "app", &metadatapb.DatabaseSchemaMetadata{
		Name:    "app",
		Schemas: []*metadatapb.SchemaMetadata{{Name: "public"}},
	}, nil, time.Now())
	require.NoError(t, err)
	sheets, err := stores.CreateSheets(ctx, "p", &store.SheetMessage{Statement: "UPDATE t SET a = 1;\nDROP TABLE u;"})
	require.NoError(t, err)
	plan, err := stores.CreatePlan(ctx, &store.PlanMessage{
		ProjectID: "p",
		Name:      "plan",
		Config: &storepb.PlanConfig{
			Specs: []*storepb.PlanConfig_Spec{{
				Id: "spec-1",
				Config: &storepb.PlanConfig_Spec_ChangeDatabaseConfig{
					ChangeDatabaseConfig: &storepb.PlanConfig_ChangeDatabaseConfig{
						Targets:     []string{"instances/pg/databases/app"},
						SheetSha256: sheets[0].Sha256,
					},
				},
			}},
		},
	}, "creator@example.com")
	require.NoError(t, err)
	issue, err := stores.CreateIssue(ctx, &store.IssueMessage{
		ProjectID:    "p",
		CreatorEmail: "creator@example.com",
		Title:        "issue",
		Type:         storepb.Issue_DATABASE_CHANGE,
		Payload:      &storepb.Issue{},
		PlanUID:      &plan.UID,
	})
	require.NoError(t, err)

	// The engine reports the second statement first, and with the higher
	// priority, so only the line can put the first statement first.
	secondFirst := func(context.Context, string, review.Options, []review.Target) (*review.Result, error) {
		return &review.Result{
			Statements: []review.Range{{Start: 0, End: 19}, {Start: 20, End: 33}},
			Findings: []review.Finding{
				{Rule: review.Syntax, Statement: 1, Message: "line 2", Targets: []int{0}},
				{Rule: review.RequireWhere, Statement: 0, Message: "line 1", Targets: []int{0}},
			},
		}, nil
	}
	// No AI setting is stored, so the review is the rules alone.
	executor := NewReviewExecutor(stores, &RuleExecutor{store: stores, reviewer: postgresReview(secondFirst)}, nil)
	comments, err := executor.RunOnce(ctx, &store.ClaimedReviewRun{ProjectID: "p", IssueUID: issue.UID})
	require.NoError(t, err)
	var messages []string
	for _, comment := range comments {
		messages = append(messages, comment.Payload.GetComment())
	}
	require.Equal(t, []string{"line 1", "line 2"}, messages)
}

// reviewers returns the review of every engine the standard rule review covers.
func reviewers() map[storepb.Engine]review.Reviewer {
	byEngine := make(map[storepb.Engine]review.Reviewer)
	for value := range storepb.Engine_name {
		if reviewer, ok := parser.Capability[review.Reviewer](storepb.Engine(value)); ok {
			byEngine[storepb.Engine(value)] = reviewer
		}
	}
	return byEngine
}

// postgresReview finds f as PostgreSQL's review and no review for another engine.
func postgresReview(f reviewFunc) func(storepb.Engine) (review.Reviewer, bool) {
	return func(engine storepb.Engine) (review.Reviewer, bool) {
		return f, engine == storepb.Engine_POSTGRES
	}
}

type reviewFunc func(ctx context.Context, sql string, opts review.Options, targets []review.Target) (*review.Result, error)

func (f reviewFunc) Review(ctx context.Context, sql string, opts review.Options, targets []review.Target) (*review.Result, error) {
	return f(ctx, sql, opts, targets)
}

func (reviewFunc) Rules() []review.Rule { return nil }

func TestReviewersEvaluateRules(t *testing.T) {
	t.Parallel()
	byEngine := reviewers()
	require.Len(t, byEngine, 8)
	for engine, reviewer := range byEngine {
		require.True(t, ReviewsEngine(engine))
		result, err := reviewer.Review(context.Background(), "DELETE FROM t;", review.Options{Rules: []review.Rule{review.RequireWhere}}, []review.Target{{}})
		require.NoError(t, err, engine)
		require.Len(t, result.Findings, 1, engine)
		require.Equal(t, review.RequireWhere, result.Findings[0].Rule, engine)
		require.Equal(t, []int{0}, result.Findings[0].Targets, engine)
	}
}
