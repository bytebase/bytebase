package tests

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/require"
	"google.golang.org/genproto/googleapis/type/expr"
	"google.golang.org/protobuf/testing/protocmp"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/emptypb"
	"google.golang.org/protobuf/types/known/fieldmaskpb"

	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
)

var (
	maskedData = &v1pb.QueryResult{
		ColumnNames:     []string{"id", "name", "author"},
		ColumnTypeNames: []string{"INT4", "VARCHAR", "VARCHAR"},
		Masked: []*v1pb.MaskingReason{
			{SemanticTypeId: "default", Algorithm: "Full mask"},
			nil,
			{SemanticTypeId: "default", Algorithm: "Full mask"},
		},
		Rows: []*v1pb.QueryRow{
			{
				Values: []*v1pb.RowValue{
					{Kind: &v1pb.RowValue_StringValue{StringValue: "******"}},
					{Kind: &v1pb.RowValue_StringValue{StringValue: "bytebase"}},
					{Kind: &v1pb.RowValue_StringValue{StringValue: "******"}},
				},
			},
			{
				Values: []*v1pb.RowValue{
					{Kind: &v1pb.RowValue_StringValue{StringValue: "******"}},
					{Kind: &v1pb.RowValue_StringValue{StringValue: "PostgreSQL 14 Internals"}},
					{Kind: &v1pb.RowValue_StringValue{StringValue: "******"}},
				},
			},
			{
				Values: []*v1pb.RowValue{
					{Kind: &v1pb.RowValue_StringValue{StringValue: "******"}},
					{Kind: &v1pb.RowValue_StringValue{StringValue: "Designing Data-Intensive Applications"}},
					{Kind: &v1pb.RowValue_StringValue{StringValue: "******"}},
				},
			},
		},
		Statement: "SELECT * FROM tech_book",
		RowsCount: 3,
	}
	originData = &v1pb.QueryResult{
		ColumnNames:     []string{"id", "name", "author"},
		ColumnTypeNames: []string{"INT4", "VARCHAR", "VARCHAR"},
		Rows: []*v1pb.QueryRow{
			{
				Values: []*v1pb.RowValue{
					{Kind: &v1pb.RowValue_Int64Value{Int64Value: 1}},
					{Kind: &v1pb.RowValue_StringValue{StringValue: "bytebase"}},
					{Kind: &v1pb.RowValue_StringValue{StringValue: "bber"}},
				},
			},
			{
				Values: []*v1pb.RowValue{
					{Kind: &v1pb.RowValue_Int64Value{Int64Value: 2}},
					{Kind: &v1pb.RowValue_StringValue{StringValue: "PostgreSQL 14 Internals"}},
					{Kind: &v1pb.RowValue_StringValue{StringValue: "Egor Rogov"}},
				},
			},
			{
				Values: []*v1pb.RowValue{
					{Kind: &v1pb.RowValue_Int64Value{Int64Value: 3}},
					{Kind: &v1pb.RowValue_StringValue{StringValue: "Designing Data-Intensive Applications"}},
					{Kind: &v1pb.RowValue_StringValue{StringValue: "Martin Kleppmann"}},
				},
			},
		},
		Statement: "SELECT * FROM tech_book",
		RowsCount: 3,
	}
)

func TestSensitiveData(t *testing.T) {
	databaseName := uniqueDB("sensitive_data")
	const (
		tableName   = "tech_book"
		createTable = `
			CREATE TABLE tech_book(
				id int primary key,
				name varchar(220),
				author varchar(220)
			);
			CREATE TABLE ghost();
		`
		insertData = `
			INSERT INTO tech_book VALUES
				(1, 'bytebase', 'bber'),
				(2, 'PostgreSQL 14 Internals', 'Egor Rogov'),
				(3, 'Designing Data-Intensive Applications', 'Martin Kleppmann');
		`
		queryTable = `SELECT * FROM tech_book`
	)
	t.Parallel()
	a := require.New(t)
	ctx := context.Background()
	ctl, ctx := startWorkspace(ctx, t)

	_, err := ctl.settingServiceClient.UpdateSetting(ctx, &v1pb.UpdateSettingRequest{
		Setting: &v1pb.Setting{
			Name: "settings/" + v1pb.Setting_SEMANTIC_TYPES.String(),
			Value: &v1pb.SettingValue{
				Value: &v1pb.SettingValue_SemanticType{
					SemanticType: &v1pb.SemanticTypeSetting{
						Types: []*v1pb.SemanticTypeSetting_SemanticType{
							{
								Id:    "default",
								Title: "Default",
								Algorithm: &v1pb.Algorithm{
									Mask: &v1pb.Algorithm_FullMask_{FullMask: &v1pb.Algorithm_FullMask{Substitution: "******"}},
								},
							},
						},
					},
				},
			},
		},
		AllowMissing: true,
	})
	a.NoError(err)

	pgContainer := sharedPgTarget(t)

	instance := createPgInstance(ctx, t, ctl, "instance")

	database := createPgDatabaseOn(ctx, t, ctl, ctl.project, instance, databaseName)

	// Validate query syntax error - with new ACL system, syntax errors are returned in query results
	syntaxErrorResp, err := ctl.sqlServiceClient.Query(ctx, &v1pb.QueryRequest{
		Name:      database.Name,
		Statement: "SELECT hello TO world;",
	})
	a.NoError(err)
	a.Equal(1, len(syntaxErrorResp.Results))
	a.NotEmpty(syntaxErrorResp.Results[0].Error)
	a.Contains(strings.ToLower(syntaxErrorResp.Results[0].Error), "syntax error")
	// Check the detailed_error field for syntax_error with position
	syntaxErr := syntaxErrorResp.Results[0].GetSyntaxError()
	a.NotNil(syntaxErr)
	a.NotNil(syntaxErr.StartPosition)
	a.Equal(int32(1), syntaxErr.StartPosition.Line)
	// "TO" is the 14th character of "SELECT hello TO world;".
	a.Equal(int32(14), syntaxErr.StartPosition.Column)

	// Create an issue that updates database schema.
	ctl.changeDatabase(ctx, t, ctl.project, database, createTable)

	// Create sensitive data in the database config.
	_, err = ctl.databaseCatalogServiceClient.UpdateDatabaseCatalog(ctx, &v1pb.UpdateDatabaseCatalogRequest{
		Catalog: &v1pb.DatabaseCatalog{
			Name: fmt.Sprintf("%s/catalog", database.Name),
			Schemas: []*v1pb.SchemaCatalog{
				{
					// Postgres has schemas; the MySQL arm of this test left it empty.
					Name: "public",
					Tables: []*v1pb.TableCatalog{
						{
							Name: tableName,
							Kind: &v1pb.TableCatalog_Columns_{
								Columns: &v1pb.TableCatalog_Columns{
									Columns: []*v1pb.ColumnCatalog{
										{
											Name:         "id",
											SemanticType: "default",
										},
										{
											Name:         "author",
											SemanticType: "default",
										},
									},
								},
							},
						},
					},
				},
			},
		},
	})
	a.NoError(err)

	// Insert data into table tech_book.
	ctl.changeDatabase(ctx, t, ctl.project, database, insertData)

	// Query masked data.
	queryResp, err := ctl.sqlServiceClient.Query(ctx, &v1pb.QueryRequest{
		Name:      database.Name,
		Statement: queryTable,
	})
	a.NoError(err)
	a.Equal(1, len(queryResp.Results))

	// Build expected masked data dynamically with the correct instance name.
	// New workspaces seed default masking rules (bb-default-semantic-type catch-all),
	// which mask tagged columns with FullMask while preserving the column's semantic type metadata.
	expectedMaskedData := &v1pb.QueryResult{
		ColumnNames:     []string{"id", "name", "author"},
		ColumnTypeNames: []string{"INT4", "VARCHAR", "VARCHAR"},
		Masked: []*v1pb.MaskingReason{
			{
				SemanticTypeId:    "default",
				MaskingRuleId:     "bb-default-semantic-type",
				Algorithm:         "Full mask",
				Context:           "Global masking rule: Mask All Tagged Columns",
				SemanticTypeTitle: "Default",
			},
			nil,
			{
				SemanticTypeId:    "default",
				MaskingRuleId:     "bb-default-semantic-type",
				Algorithm:         "Full mask",
				Context:           "Global masking rule: Mask All Tagged Columns",
				SemanticTypeTitle: "Default",
			},
		},
		Rows:      maskedData.Rows,
		Statement: "SELECT * FROM tech_book",
		RowsCount: 3,
	}

	diff := cmp.Diff(expectedMaskedData, queryResp.Results[0], protocmp.Transform(), protocmp.IgnoreMessages(&durationpb.Duration{}))
	a.Empty(diff)

	// Query origin data.
	singleSQLResults, err := ctl.adminQuery(ctx, database, queryTable)
	a.NoError(err)
	a.Len(singleSQLResults, 1)
	result := singleSQLResults[0]
	a.Equal("", result.Error)
	diff = cmp.Diff(originData, result, protocmp.Transform(), protocmp.IgnoreMessages(&durationpb.Duration{}))
	a.Empty(diff)

	// Query with a type-incompatible cast on a masked column.
	// The database error message would normally contain the actual column value,
	// but the masking pipeline should redact it.
	errorLeakResp, err := ctl.sqlServiceClient.Query(ctx, &v1pb.QueryRequest{
		Name:      database.Name,
		Statement: "SELECT author::uuid FROM tech_book WHERE name = 'bytebase'",
	})
	a.NoError(err)
	a.Equal(1, len(errorLeakResp.Results))
	a.NotEmpty(errorLeakResp.Results[0].Error)
	// The error should be redacted — must not contain the actual column value.
	a.NotContains(errorLeakResp.Results[0].Error, "bber")
	a.Contains(errorLeakResp.Results[0].Error, "data masking policies")

	// Same query on a non-masked column should preserve the original error.
	nonMaskedErrorResp, err := ctl.sqlServiceClient.Query(ctx, &v1pb.QueryRequest{
		Name:      database.Name,
		Statement: "SELECT name::uuid FROM tech_book WHERE name = 'bytebase'",
	})
	a.NoError(err)
	a.Equal(1, len(nonMaskedErrorResp.Results))
	a.NotEmpty(nonMaskedErrorResp.Results[0].Error)
	// The error should NOT be redacted — name is not masked.
	a.NotContains(nonMaskedErrorResp.Results[0].Error, "data masking policies")

	const refusedPredicate = "Using sensitive columns in query conditions is not allowed"
	for _, statement := range []string{
		"SELECT name FROM tech_book WHERE author = 'bber'",
		"SELECT b.name FROM tech_book b JOIN tech_book a ON a.id = b.id AND ascii(substr(a.author, 1, 1)) > 70",
		"SELECT name FROM tech_book WHERE EXISTS (SELECT 1 FROM tech_book t WHERE t.author LIKE 'E%')",
		"EXPLAIN ANALYZE SELECT name FROM tech_book WHERE author LIKE 'E%'",
		"SELECT count(*) FILTER (WHERE author LIKE 'E%') FROM tech_book",
		"SELECT count(*) FROM tech_book NATURAL JOIN (SELECT 'bber'::varchar AS author) x",
		// Running this would fail on the cast, so the refusal proves it never ran.
		"SELECT name FROM tech_book WHERE author::int = 1",
	} {
		resp, err := ctl.sqlServiceClient.Query(ctx, &v1pb.QueryRequest{
			Name:      database.Name,
			Statement: statement,
		})
		a.NoError(err, statement)
		a.Len(resp.Results, 1, statement)
		a.True(strings.HasPrefix(resp.Results[0].Error, refusedPredicate), "%s: %s", statement, resp.Results[0].Error)
		a.Empty(resp.Results[0].Rows, statement)
	}

	// The refusal carries what an access grant that lifts it needs.
	const refusedStatement = "SELECT name FROM tech_book WHERE author = 'bber'; -- by author"
	refusedResp, err := ctl.sqlServiceClient.Query(ctx, &v1pb.QueryRequest{Name: database.Name, Statement: refusedStatement, Limit: 100})
	a.NoError(err)
	refusal := refusedResp.Results[0].GetMaskingRefusal()
	a.Equal(v1pb.QueryResult_MaskingRefusal_MASKED_CONDITION, refusal.GetReason())
	a.Equal([]string{fmt.Sprintf("%s.public.%s.author", databaseName, tableName)}, refusal.GetObjects())
	a.Equal([]string{database.Name}, refusal.GetDatabases())
	a.Equal(refusedStatement, refusedResp.Results[0].Statement, "a grant applies to the text the request sent, without the row limit a driver adds")
	scriptResp, err := ctl.sqlServiceClient.Query(ctx, &v1pb.QueryRequest{Name: database.Name, Statement: refusedStatement + "\nDELETE FROM tech_book"})
	a.NoError(err)
	a.Len(scriptResp.Results, 1)
	a.Equal("SELECT name FROM tech_book WHERE author = 'bber';", scriptResp.Results[0].Statement)
	a.Equal([]string{database.Name}, scriptResp.Results[0].GetMaskingRefusal().GetDatabases(), "a grant can cover the refused statement alone")
	scriptResp, err = ctl.sqlServiceClient.Query(ctx, &v1pb.QueryRequest{Name: database.Name, Statement: "SET search_path TO public; " + refusedStatement})
	a.NoError(err)
	a.Len(scriptResp.Results, 2)
	a.Equal(v1pb.QueryResult_MaskingRefusal_MASKED_CONDITION, scriptResp.Results[1].GetMaskingRefusal().GetReason())
	a.Empty(scriptResp.Results[1].GetMaskingRefusal().GetDatabases(), "by itself it may read another table")
	_, err = ctl.projectServiceClient.UpdateProject(ctx, &v1pb.UpdateProjectRequest{
		Project:    &v1pb.Project{Name: ctl.project.Name, AllowJustInTimeAccess: true, AllowSelfApproval: true},
		UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"allow_just_in_time_access", "allow_self_approval"}},
	})
	a.NoError(err)
	grant, err := ctl.accessGrantServiceClient.CreateAccessGrant(ctx, &v1pb.CreateAccessGrantRequest{
		Parent: ctl.project.Name,
		AccessGrant: &v1pb.AccessGrant{
			Targets: refusal.GetDatabases(), Query: refusedResp.Results[0].Statement, Reason: "the condition is on a masked column", Unmask: true,
			Expiration: &v1pb.AccessGrant_Ttl{Ttl: durationpb.New(time.Hour)},
		},
	})
	a.NoError(err)
	_, err = ctl.issueServiceClient.ApproveIssue(ctx, &v1pb.ApproveIssueRequest{Name: grant.Issue})
	a.NoError(err)
	grantedResp, err := ctl.sqlServiceClient.Query(ctx, &v1pb.QueryRequest{Name: database.Name, Statement: refusedStatement, Limit: 100})
	a.NoError(err)
	a.Equal(grant.Name, grantedResp.AppliedAccessGrant)
	a.Empty(grantedResp.Results[0].Error)
	a.Len(grantedResp.Results[0].Rows, 1)

	unmaskedPredicateResp, err := ctl.sqlServiceClient.Query(ctx, &v1pb.QueryRequest{
		Name:      database.Name,
		Statement: "SELECT name FROM tech_book WHERE name = 'bytebase'",
	})
	a.NoError(err)
	a.Len(unmaskedPredicateResp.Results, 1)
	a.Empty(unmaskedPredicateResp.Results[0].Error)
	a.Len(unmaskedPredicateResp.Results[0].Rows, 1)

	for _, statement := range []string{
		"SELECT a FROM (SELECT author AS a FROM tech_book UNION ALL SELECT name FROM tech_book) s",
		"WITH c AS (SELECT author FROM tech_book UNION SELECT name FROM tech_book) SELECT author FROM c",
		"SELECT s.x FROM (SELECT row_number() OVER (ORDER BY name) AS rn, author AS x FROM tech_book) s",
	} {
		resp, err := ctl.sqlServiceClient.Query(ctx, &v1pb.QueryRequest{
			Name:      database.Name,
			Statement: statement,
		})
		a.NoError(err, statement)
		a.Len(resp.Results, 1, statement)
		a.Empty(resp.Results[0].Error, statement)
		a.NotEmpty(resp.Results[0].Rows, statement)
		for _, row := range resp.Results[0].Rows {
			a.NotContains([]string{"bber", "Egor Rogov", "Martin Kleppmann"}, row.Values[0].GetStringValue(), statement)
		}
	}

	batchResp, err := ctl.sqlServiceClient.Query(ctx, &v1pb.QueryRequest{
		Name:      database.Name,
		Statement: "SELECT name FROM tech_book; SELECT name FROM tech_book WHERE author = 'bber';",
	})
	a.NoError(err)
	a.Len(batchResp.Results, 2)
	a.Empty(batchResp.Results[0].Error)
	a.Len(batchResp.Results[0].Rows, 3)
	a.Equal(fmt.Sprintf("%s: %s.public.%s.author", refusedPredicate, databaseName, tableName), batchResp.Results[1].Error)

	// Created directly on the target, after the last schema sync, so the synced
	// schema does not know the function or how many columns it returns.
	targetDB, err := sql.Open("pgx", fmt.Sprintf("postgresql://postgres:root-password@%s:%s/%s?sslmode=disable", pgContainer.GetHost(), pgContainer.GetPort(), databaseName))
	a.NoError(err)
	defer targetDB.Close()
	_, err = targetDB.ExecContext(ctx, `CREATE FUNCTION unsynced_rows() RETURNS TABLE(a int, b int) LANGUAGE sql AS 'SELECT 1, 2'`)
	a.NoError(err)

	// Before a sync the span lists one placeholder column for the function, so
	// tech_book's columns would shift onto the wrong maskers. The result names a
	// and b, which the span lacks, so the query syncs and masks id and author
	// where the database returns them.
	functionResp, err := ctl.sqlServiceClient.Query(ctx, &v1pb.QueryRequest{
		Name:      database.Name,
		Statement: "SELECT * FROM unsynced_rows() f CROSS JOIN tech_book",
	})
	a.NoError(err)
	a.Len(functionResp.Results, 1)
	function := functionResp.Results[0]
	a.Empty(function.Error)
	a.Equal([]string{"a", "b", "id", "name", "author"}, function.ColumnNames)
	a.Len(function.Rows, 3)
	for _, row := range function.Rows {
		a.Equal("******", row.Values[2].GetStringValue())
		a.Equal("******", row.Values[4].GetStringValue())
	}

	unmaskedResp, err := ctl.sqlServiceClient.Query(ctx, &v1pb.QueryRequest{
		Name:      database.Name,
		Statement: "SELECT * FROM unsynced_rows()",
	})
	a.NoError(err)
	a.Len(unmaskedResp.Results, 1)
	a.Equal([]string{"a", "b"}, unmaskedResp.Results[0].ColumnNames)
	a.Len(unmaskedResp.Results[0].Rows, 1)

	// A column added outside Bytebase is named in the result the same way.
	_, err = targetDB.ExecContext(ctx, "ALTER TABLE tech_book ADD COLUMN isbn text DEFAULT 'unsynced'")
	a.NoError(err)
	addedColumnResp, err := ctl.sqlServiceClient.Query(ctx, &v1pb.QueryRequest{
		Name:      database.Name,
		Statement: queryTable,
	})
	a.NoError(err)
	a.Len(addedColumnResp.Results, 1)
	addedColumn := addedColumnResp.Results[0]
	a.Empty(addedColumn.Error)
	a.Equal([]string{"id", "name", "author", "isbn"}, addedColumn.ColumnNames)
	a.Len(addedColumn.Rows, 3)
	for _, row := range addedColumn.Rows {
		a.Equal("******", row.Values[0].GetStringValue())
		a.Equal("******", row.Values[2].GetStringValue())
		a.Equal("unsynced", row.Values[3].GetStringValue())
	}

	// A dropped column leaves every returned name known to the span, as a hidden
	// column does, so the shifted result is refused without a sync.
	_, err = targetDB.ExecContext(ctx, "ALTER TABLE tech_book DROP COLUMN isbn")
	a.NoError(err)
	droppedColumnResp, err := ctl.sqlServiceClient.Query(ctx, &v1pb.QueryRequest{
		Name:      database.Name,
		Statement: queryTable,
	})
	a.NoError(err)
	a.Len(droppedColumnResp.Results, 1)
	a.Contains(droppedColumnResp.Results[0].Error, "masking cannot be applied: the query returned 3 columns but Bytebase resolved 4")
	a.Empty(droppedColumnResp.Results[0].Rows)

	// ghost synced with no columns. A column added outside Bytebase is masked by
	// name once it syncs, so the condition on it must be refused before the
	// query runs: a run would take the 30 seconds pg_sleep asks for. The query
	// syncs the database, so it comes after the unsynced_rows checks.
	_, err = targetDB.ExecContext(ctx, "ALTER TABLE ghost ADD COLUMN ghost_secret text; INSERT INTO ghost VALUES ('x')")
	a.NoError(err)
	workspace, err := ctl.workspaceServiceClient.GetWorkspace(ctx, &v1pb.GetWorkspaceRequest{Name: "workspaces/-"})
	a.NoError(err)
	_, err = ctl.orgPolicyServiceClient.UpdatePolicy(ctx, &v1pb.UpdatePolicyRequest{
		Policy: &v1pb.Policy{
			Name: workspace.Name + "/policies/masking_rule",
			Type: v1pb.PolicyType_MASKING_RULE,
			Policy: &v1pb.Policy_MaskingRulePolicy{
				MaskingRulePolicy: &v1pb.MaskingRulePolicy{
					Rules: []*v1pb.MaskingRulePolicy_MaskingRule{{
						Id:           "6b1e7c2a-3f4d-4e5a-9b8c-0d1e2f3a4b5c",
						Condition:    &expr.Expr{Expression: `resource.column_name == "ghost_secret"`},
						SemanticType: "default",
					}},
				},
			},
		},
		AllowMissing: true,
		UpdateMask:   &fieldmaskpb.FieldMask{Paths: []string{"masking_rule_policy"}},
	})
	a.NoError(err)
	start := time.Now()
	ghostResp, err := ctl.sqlServiceClient.Query(ctx, &v1pb.QueryRequest{
		Name:      database.Name,
		Statement: "SELECT 1 FROM ghost WHERE ghost_secret = 'x' AND pg_sleep(30) IS NOT NULL",
	})
	a.NoError(err)
	a.Less(time.Since(start), 20*time.Second)
	a.Len(ghostResp.Results, 1)
	a.True(strings.HasPrefix(ghostResp.Results[0].Error, refusedPredicate), ghostResp.Results[0].Error)
}

func TestDataMaskingV11(t *testing.T) {
	t.Parallel()
	a := require.New(t)
	ctx := context.Background()
	ctl, ctx := startWorkspace(ctx, t)

	// Configure data classification with level 1 (Public) and level 3 (Confidential).
	_, err := ctl.settingServiceClient.UpdateSetting(ctx, &v1pb.UpdateSettingRequest{
		AllowMissing: true,
		Setting: &v1pb.Setting{
			Name: "settings/" + v1pb.Setting_DATA_CLASSIFICATION.String(),
			Value: &v1pb.SettingValue{
				Value: &v1pb.SettingValue_DataClassification{
					DataClassification: &v1pb.DataClassificationSetting{
						Configs: []*v1pb.DataClassificationSetting_DataClassificationConfig{{
							Id:    "v11-cfg",
							Title: "v1.1 Config",
							Levels: []*v1pb.DataClassificationSetting_DataClassificationConfig_Level{
								{Level: 1, Title: "Public"},
								{Level: 2, Title: "Internal"},
								{Level: 3, Title: "Confidential"},
							},
							Classification: map[string]*v1pb.DataClassificationSetting_DataClassificationConfig_DataClassification{
								"1":   {Id: "1", Title: "Parent"},
								"1-1": {Id: "1-1", Title: "Public ID", Level: new(int32(1))},
								"1-3": {Id: "1-3", Title: "Confidential", Level: new(int32(3))},
							},
						}},
					},
				},
			},
		},
	})
	a.NoError(err)

	database := ctl.createTestDatabase(ctx, t)
	ctl.changeDatabase(ctx, t, ctl.project, database, `
		CREATE TABLE customers (
			id int PRIMARY KEY,
			email text,
			phone text,
			ssn text,
			note text,
			tier text
		);
		INSERT INTO customers VALUES
			(1, 'alice@example.com', '555-123-4567', '123-45-6789', 'vip', 'internal-tier'),
			(2, 'alice@example.com', '555-987-6543', '987-65-4321', 'vip2', 'internal-tier-2');
		CREATE TABLE events (
			id int NOT NULL,
			created_year int NOT NULL,
			payload text
		) PARTITION BY RANGE (created_year);
		CREATE TABLE events_2025 PARTITION OF events FOR VALUES FROM (2025) TO (2026);
		INSERT INTO events VALUES (10, 2025, 'partition-secret');
	`)

	// Tag customers.tier and events.payload with column-level L3 classification, id with L1,
	// note with a level-less parent, and email/phone/ssn with built-in entity types.
	_, err = ctl.databaseCatalogServiceClient.UpdateDatabaseCatalog(ctx, &v1pb.UpdateDatabaseCatalogRequest{
		Catalog: &v1pb.DatabaseCatalog{
			Name: database.Name + "/catalog",
			Schemas: []*v1pb.SchemaCatalog{{
				Name: "public",
				Tables: []*v1pb.TableCatalog{
					{
						Name: "customers",
						Kind: &v1pb.TableCatalog_Columns_{Columns: &v1pb.TableCatalog_Columns{
							Columns: []*v1pb.ColumnCatalog{
								{Name: "id", Classification: "1-1"},
								{Name: "email", SemanticType: "bb.email"},
								{Name: "phone", SemanticType: "bb.phone"},
								{Name: "ssn", SemanticType: "bb.national_id"},
								{Name: "note", Classification: "1"},
								{Name: "tier", Classification: "1-3"},
							},
						}},
					},
					{
						Name: "events",
						Kind: &v1pb.TableCatalog_Columns_{Columns: &v1pb.TableCatalog_Columns{
							Columns: []*v1pb.ColumnCatalog{
								{Name: "payload", Classification: "1-3"},
							},
						}},
					},
				},
			}},
		},
	})
	a.NoError(err)

	// 1. Seeded default rules work immediately on a new workspace:
	//    email -> InnerOuter, phone -> InnerOuter, ssn -> FullMask.
	resp, err := ctl.sqlServiceClient.Query(ctx, &v1pb.QueryRequest{
		Name:      database.Name,
		Statement: "SELECT id, email, phone, ssn, note, tier FROM customers ORDER BY id",
	})
	a.NoError(err)
	a.Len(resp.Results, 1)
	a.Empty(resp.Results[0].Error)
	row0 := resp.Results[0].Rows[0].Values
	a.Equal(int64(1), row0[0].GetInt64Value())
	a.Equal("al***********.com", row0[1].GetStringValue())
	a.Equal("********4567", row0[2].GetStringValue())
	a.Equal("******", row0[3].GetStringValue())
	a.Equal("vip", row0[4].GetStringValue())
	a.Equal("internal-tier", row0[5].GetStringValue())

	// 2. Add SHA256Mask rule for bb.email and classification_level >= 3 -> FullMask.
	workspace, err := ctl.workspaceServiceClient.GetWorkspace(ctx, &v1pb.GetWorkspaceRequest{Name: "workspaces/-"})
	a.NoError(err)
	_, err = ctl.orgPolicyServiceClient.UpdatePolicy(ctx, &v1pb.UpdatePolicyRequest{
		Policy: &v1pb.Policy{
			Name: workspace.Name + "/policies/masking_rule",
			Type: v1pb.PolicyType_MASKING_RULE,
			Policy: &v1pb.Policy_MaskingRulePolicy{
				MaskingRulePolicy: &v1pb.MaskingRulePolicy{
					Rules: []*v1pb.MaskingRulePolicy_MaskingRule{
						{
							Id:        "rule-email-sha256",
							Condition: &expr.Expr{Title: "Hash Email", Expression: `resource.semantic_type == "bb.email"`},
							Algorithm: &v1pb.Algorithm{Mask: &v1pb.Algorithm_Sha256Mask{Sha256Mask: &v1pb.Algorithm_SHA256Mask{}}},
						},
						{
							Id:        "rule-l3",
							Condition: &expr.Expr{Title: "Mask L3", Expression: `resource.classification_level >= 3`},
							Algorithm: &v1pb.Algorithm{Mask: &v1pb.Algorithm_FullMask_{FullMask: &v1pb.Algorithm_FullMask{}}},
						},
					},
				},
			},
		},
		UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"masking_rule_policy"}},
	})
	a.NoError(err)

	// Query with WHERE id = 1 and WHERE note = 'vip' succeeds (level-less parent note resolves to 0),
	// tier (ColumnCatalog L3) is masked, and SHA256Mask hashes identical emails identically within one
	// query but differently across queries.
	q1, err := ctl.sqlServiceClient.Query(ctx, &v1pb.QueryRequest{
		Name:      database.Name,
		Statement: "SELECT id, email, note, tier FROM customers WHERE id IN (1, 2) ORDER BY id",
	})
	a.NoError(err)
	a.Empty(q1.Results[0].Error)
	a.Len(q1.Results[0].Rows, 2)
	hashRow0 := q1.Results[0].Rows[0].Values[1].GetStringValue()
	hashRow1 := q1.Results[0].Rows[1].Values[1].GetStringValue()
	a.Len(hashRow0, 64)
	a.Equal(hashRow0, hashRow1, "intra-query SHA-256 equality preserved")
	a.Equal("vip", q1.Results[0].Rows[0].Values[2].GetStringValue(), "level-less parent resolves to 0 and stays unmasked")
	a.Equal("******", q1.Results[0].Rows[0].Values[3].GetStringValue(), "column-level L3 classification masks tier")

	q2, err := ctl.sqlServiceClient.Query(ctx, &v1pb.QueryRequest{
		Name:      database.Name,
		Statement: "SELECT email FROM customers WHERE note = 'vip'",
	})
	a.NoError(err)
	a.Empty(q2.Results[0].Error, "WHERE on note must succeed when classification level is 0")
	a.NotEqual(hashRow0, q2.Results[0].Rows[0].Values[0].GetStringValue(), "cross-query SHA-256 salt differs")

	// WHERE on column-classified L3 tier is refused.
	refusedTier, err := ctl.sqlServiceClient.Query(ctx, &v1pb.QueryRequest{
		Name:      database.Name,
		Statement: "SELECT id FROM customers WHERE tier = 'internal-tier'",
	})
	a.NoError(err)
	a.Contains(refusedTier.Results[0].Error, "Using sensitive columns in query conditions is not allowed")

	// 3. Querying PostgreSQL partition directly inherits root table's column-level L3 classification!
	partResp, err := ctl.sqlServiceClient.Query(ctx, &v1pb.QueryRequest{
		Name:      database.Name,
		Statement: "SELECT payload FROM events_2025",
	})
	a.NoError(err)
	a.Empty(partResp.Results[0].Error)
	a.Equal("******", partResp.Results[0].Rows[0].Values[0].GetStringValue())

	// 4. MaskingExemptionPolicy with resource.semantic_type unmasks bb.email.
	meResp, err := ctl.userServiceClient.GetCurrentUser(ctx, &emptypb.Empty{})
	a.NoError(err)
	exempt := func(member string) {
		_, err := ctl.orgPolicyServiceClient.UpdatePolicy(ctx, &v1pb.UpdatePolicyRequest{
			AllowMissing: true,
			Policy: &v1pb.Policy{
				Name: ctl.project.Name + "/policies/masking_exemption",
				Type: v1pb.PolicyType_MASKING_EXEMPTION,
				Policy: &v1pb.Policy_MaskingExemptionPolicy{
					MaskingExemptionPolicy: &v1pb.MaskingExemptionPolicy{
						Exemptions: []*v1pb.MaskingExemptionPolicy_Exemption{{
							Members:   []string{member},
							Condition: &expr.Expr{Expression: `resource.semantic_type == "bb.email"`},
						}},
					},
				},
			},
			UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"masking_exemption_policy"}},
		})
		a.NoError(err)
	}
	exempt("user:" + meResp.Email)

	exemptResp, err := ctl.sqlServiceClient.Query(ctx, &v1pb.QueryRequest{
		Name:      database.Name,
		Statement: "SELECT email, tier FROM customers WHERE email = 'alice@example.com' ORDER BY id",
	})
	a.NoError(err)
	a.Empty(exemptResp.Results[0].Error)
	a.Equal("alice@example.com", exemptResp.Results[0].Rows[0].Values[0].GetStringValue())
	a.Equal("******", exemptResp.Results[0].Rows[0].Values[1].GetStringValue())

	// 5. An exemption for a group lasts only while the user is in the group.
	setGroup := func(members ...string) {
		group := &v1pb.Group{Name: "groups/exempt@example.com", Title: "Exempt"}
		for _, member := range members {
			group.Members = append(group.Members, &v1pb.GroupMember{Member: member, Role: v1pb.GroupMember_OWNER})
		}
		_, err := ctl.groupServiceClient.UpdateGroup(ctx, &v1pb.UpdateGroupRequest{
			Group: group, AllowMissing: true, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"members"}},
		})
		a.NoError(err)
	}
	queryEmail := func() string {
		resp, err := ctl.sqlServiceClient.Query(ctx, &v1pb.QueryRequest{
			Name:      database.Name,
			Statement: "SELECT email FROM customers ORDER BY id",
		})
		a.NoError(err)
		a.Empty(resp.Results[0].Error)
		return resp.Results[0].Rows[0].Values[0].GetStringValue()
	}
	setGroup("users/" + meResp.Email)
	exempt("group:exempt@example.com")
	a.Equal("alice@example.com", queryEmail())
	setGroup()
	a.NotEqual("alice@example.com", queryEmail())
}
