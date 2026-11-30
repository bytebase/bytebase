package plancheck

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/pkg/errors"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/log"
	"github.com/bytebase/bytebase/backend/component/dbfactory"
	"github.com/bytebase/bytebase/backend/component/sheet"
	"github.com/bytebase/bytebase/backend/plugin/advisor/code"
	"github.com/bytebase/bytebase/backend/plugin/db"
	parserbase "github.com/bytebase/bytebase/backend/plugin/parser/base"

	// The report engines' classifiers live in the parser registry, and the
	// driver type assertions that used to pull them in are gone. Keep these
	// imports even though nothing names them.
	_ "github.com/bytebase/bytebase/backend/plugin/parser/cockroachdb"
	_ "github.com/bytebase/bytebase/backend/plugin/parser/pg"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/store"
)

// StatementReportExecutor is the statement report executor.
type StatementReportExecutor struct {
	store        *store.Store
	sheetManager *sheet.Manager
	dbFactory    *dbfactory.DBFactory
}

// RunForTarget runs the statement report check for a single target.
func (e *StatementReportExecutor) RunForTarget(ctx context.Context, target *CheckTarget) ([]*storepb.PlanCheckRunResult_Result, error) {
	fullSheet, err := e.store.GetSheetFull(ctx, target.SheetSha256)
	if err != nil {
		return nil, err
	}
	if fullSheet == nil {
		return nil, errors.Errorf("sheet full %s not found", target.SheetSha256)
	}
	if fullSheet.Size > common.MaxSheetCheckSize {
		return []*storepb.PlanCheckRunResult_Result{
			{
				Status:  storepb.Advice_WARNING,
				Code:    common.SizeExceeded.Int32(),
				Title:   "Report for large SQL is not supported",
				Content: "",
			},
		}, nil
	}

	instance, database, err := ResolveDatabaseTarget(ctx, e.store, target.Target)
	if err != nil {
		return nil, err
	}
	if !common.EngineSupportStatementReport(instance.Metadata.GetEngine()) {
		return []*storepb.PlanCheckRunResult_Result{
			{
				Status:  storepb.Advice_SUCCESS,
				Code:    common.Ok.Int32(),
				Title:   fmt.Sprintf("Statement report is not supported for %s", instance.Metadata.GetEngine()),
				Content: "",
			},
		}, nil
	}

	// Check statement syntax error.
	_, syntaxAdvices := e.sheetManager.GetStatementsForChecks(instance.Metadata.GetEngine(), fullSheet.Statement)
	if len(syntaxAdvices) > 0 {
		advice := syntaxAdvices[0]
		return []*storepb.PlanCheckRunResult_Result{
			{
				Status:  storepb.Advice_ERROR,
				Title:   advice.Title,
				Content: advice.Content,
				Code:    advice.Code,
				Report: &storepb.PlanCheckRunResult_Result_SqlReviewReport_{
					SqlReviewReport: &storepb.PlanCheckRunResult_Result_SqlReviewReport{
						StartPosition: advice.StartPosition,
						EndPosition:   advice.EndPosition,
					},
				},
			},
		}, nil
	}

	planCheckRunResult := &storepb.PlanCheckRunResult_Result{
		Status: storepb.Advice_SUCCESS,
		Code:   common.Ok.Int32(),
		Title:  "OK",
	}
	summaryReport, estimateWarning, err := GetSQLSummaryReport(ctx, e.store, e.sheetManager, e.dbFactory, database, fullSheet.Statement)
	if err != nil {
		return nil, err
	}
	if summaryReport != nil {
		planCheckRunResult.Report = &storepb.PlanCheckRunResult_Result_SqlSummaryReport_{
			SqlSummaryReport: summaryReport,
		}
	}
	if estimateWarning != "" {
		planCheckRunResult.Status = storepb.Advice_WARNING
		planCheckRunResult.Code = code.StatementExplainQueryFailed.Int32()
		planCheckRunResult.Title = AffectedRowsEstimateIncompleteTitle
		planCheckRunResult.Content = estimateWarning
	}
	return []*storepb.PlanCheckRunResult_Result{planCheckRunResult}, nil
}

// AffectedRowsEstimateIncompleteTitle titles the warning for DML statements whose affected
// rows could not be estimated.
const AffectedRowsEstimateIncompleteTitle = "Affected rows estimate is incomplete"

// GetSQLSummaryReport gets the SQL summary report for the given statement and database. The
// returned warning is non-empty when some DML statements' affected rows could not be estimated.
func GetSQLSummaryReport(ctx context.Context, stores *store.Store, sheetManager *sheet.Manager, dbFactory *dbfactory.DBFactory, database *store.DatabaseMessage, statement string) (*storepb.PlanCheckRunResult_Result_SqlSummaryReport, string, error) {
	instance, err := stores.GetInstanceByResourceID(ctx, database.InstanceID)
	if err != nil {
		return nil, "", err
	}
	if instance == nil {
		return nil, "", errors.Errorf("instance not found: %s", database.InstanceID)
	}
	databaseSchema, err := stores.GetDBSchema(ctx, &store.FindDBSchemaMessage{
		Workspace:    instance.Workspace,
		InstanceID:   database.InstanceID,
		DatabaseName: database.DatabaseName,
	})
	if err != nil {
		return nil, "", err
	}
	if databaseSchema == nil {
		return nil, "", errors.Errorf("database schema %s not found", database.String())
	}
	if databaseSchema.GetProto() == nil {
		return nil, "", errors.Errorf("database schema metadata %s not found", database.String())
	}

	stmts, syntaxAdvices := sheetManager.GetStatementsForChecks(instance.Metadata.GetEngine(), statement)
	if len(syntaxAdvices) > 0 {
		// Return nil as it should already be checked before running this function.
		return nil, "", nil
	}
	asts := parserbase.ExtractASTs(stmts)

	project, err := stores.GetProject(ctx, &store.FindProjectMessage{Workspace: instance.Workspace, ResourceID: &database.ProjectID})
	if err != nil {
		return nil, "", err
	}
	driver, err := dbFactory.GetAdminDatabaseDriver(ctx, instance, database, db.ConnectionContext{
		TenantMode: project.Setting.GetPostgresDatabaseTenantMode(),
	})
	if err != nil {
		return nil, "", err
	}
	defer driver.Close(ctx)

	// The release check calls this for every engine.
	if !common.EngineSupportStatementReport(instance.Metadata.GetEngine()) {
		return nil, "", nil
	}
	estimator, ok := db.As[db.RowEstimator](driver)
	if !ok {
		return nil, "", errors.Errorf("the %s driver cannot estimate affected rows", instance.Metadata.GetEngine())
	}
	explainCalculator := getAffectedRowsFromExplain(estimator.CountAffectedRows)

	sqlTypes, err := SummaryStatementTypes(instance.Metadata.GetEngine(), asts)
	if err != nil {
		return nil, "", err
	}

	// Database secrets feature has been removed
	// To avoid leaking the rendered statement, the error message should use the original statement and not the rendered statement.
	// Database secrets feature removed - using original statement directly
	changeSummary, err := parserbase.ExtractChangedResources(instance.Metadata.GetEngine(), database.DatabaseName, "" /* currentSchema */, databaseSchema, asts, statement)
	if err != nil {
		return nil, "", errors.Wrapf(err, "failed to extract changed resources")
	}
	report, warning := buildSQLSummaryReport(ctx, sqlTypes, changeSummary, explainCalculator)
	return report, warning, nil
}

// buildSQLSummaryReport returns the report of changeSummary and a warning about what it could not
// estimate. It returns no report when the extractor skipped a statement: that statement's rows and
// resources are unknown, and approval rules would read the undercount as statement.affected_rows.
func buildSQLSummaryReport(ctx context.Context, sqlTypes []storepb.StatementType, changeSummary *parserbase.ChangeSummary, explainCalculator getAffectedRowsFromExplain) (*storepb.PlanCheckRunResult_Result_SqlSummaryReport, string) {
	if changeSummary.SkippedStatements > 0 {
		return nil, fmt.Sprintf("Affected rows and changed resources are not reported because %d of the statements could not be read.", changeSummary.SkippedStatements)
	}
	totalAffectedRows, estimateWarning := calculateAffectedRows(ctx, changeSummary, explainCalculator)
	return &storepb.PlanCheckRunResult_Result_SqlSummaryReport{
		StatementTypes:   sqlTypes,
		AffectedRows:     totalAffectedRows,
		ChangedResources: changeSummary.ChangedResources.Build(),
	}, estimateWarning
}

// SummaryStatementTypes classifies a summary report's statements through the
// parser registry, the single classifier per engine that the approval
// evaluator's parser fallback also uses. An engine without a registered
// classifier is an error rather than an empty list, because an empty list
// silently drops every statement.sql_type approval rule; classifier errors
// propagate for the same reason.
func SummaryStatementTypes(engine storepb.Engine, asts []parserbase.AST) ([]storepb.StatementType, error) {
	sqlTypes, err := parserbase.GetStatementTypes(engine, asts)
	if err != nil {
		return nil, errors.Wrapf(err, "failed to get statement types for %s", engine)
	}
	return sqlTypes, nil
}

type getAffectedRowsFromExplain func(context.Context, string) (int64, error)

// calculateAffectedRows adds the estimated rows of the DML statements, the inserted VALUES rows,
// and the rows of tables changed by DDL. The returned warning describes DML statements whose rows
// could not be estimated.
func calculateAffectedRows(ctx context.Context, changeSummary *parserbase.ChangeSummary, explainCalculator getAffectedRowsFromExplain) (int64, string) {
	shapes := groupStatementsByShape(changeSummary.DMLStatements, changeSummary.DMLShapes)
	sampled := 0
	var failures []error
	if explainCalculator != nil {
		// Each round estimates the next statement of every shape, so the samples cover as many
		// shapes as they can before sampling a shape twice.
		for round := 0; sampled < common.MaximumLintExplainSize; round++ {
			sampledInRound := false
			for _, shape := range shapes {
				if round >= len(shape.statements) || sampled >= common.MaximumLintExplainSize {
					continue
				}
				sampledInRound = true
				sampled++
				count, err := explainCalculator(ctx, shape.statements[round])
				if err != nil {
					slog.Error("failed to calculate affected rows", log.BBError(err))
					failures = append(failures, err)
					shape.failed++
					continue
				}
				shape.rows = common.AddRows(shape.rows, count)
				shape.estimated++
			}
			if !sampledInRound {
				break
			}
		}
	}

	var dmlRows, estimatedRows int64
	estimated := 0
	// The unestimated statements of a sampled shape count as that shape's average estimate; the
	// statements of other shapes, and DML statements without text, count as the overall average and
	// are reported as not estimated.
	unestimated := max(changeSummary.DMLCount-len(changeSummary.DMLStatements), 0)
	for _, shape := range shapes {
		estimatedRows = common.AddRows(estimatedRows, shape.rows)
		estimated += shape.estimated
		switch {
		case shape.estimated == len(shape.statements):
			dmlRows = common.AddRows(dmlRows, shape.rows)
		case shape.estimated > 0:
			dmlRows = common.AddRows(dmlRows, common.RoundRows(float64(shape.rows)/float64(shape.estimated)*float64(len(shape.statements))))
		default:
			unestimated += len(shape.statements)
		}
	}
	if estimated > 0 && unestimated > 0 {
		dmlRows = common.AddRows(dmlRows, common.RoundRows(float64(estimatedRows)/float64(estimated)*float64(unestimated)))
	}
	totalAffectedRows := common.AddRows(dmlRows, int64(changeSummary.InsertCount))
	totalAffectedRows = common.AddRows(totalAffectedRows, changeSummary.ChangedResources.CountAffectedTableRows())

	// A failed sample of a shape with other estimates counts as that shape's average, but is still
	// not estimated.
	notEstimated := unestimated
	for _, shape := range shapes {
		if shape.estimated > 0 {
			notEstimated += shape.failed
		}
	}
	var warning string
	switch {
	case len(failures) > 0:
		warning = fmt.Sprintf("Affected rows could not be estimated for %d of %d DML statements: %v", notEstimated, changeSummary.DMLCount, failures[0])
	case notEstimated > 0:
		warning = fmt.Sprintf("Affected rows could not be estimated for %d of %d DML statements.", notEstimated, changeSummary.DMLCount)
	default:
	}
	return totalAffectedRows, warning
}

// statementShape is the DML statements that share a shape, with the estimates of those sampled.
type statementShape struct {
	statements []string
	estimated  int
	failed     int
	rows       int64
}

// groupStatementsByShape groups statements by their shapes, in the order each shape first appears.
func groupStatementsByShape(statements, shapes []string) []*statementShape {
	var groups []*statementShape
	byShape := map[string]*statementShape{}
	for i, statement := range statements {
		group, ok := byShape[shapes[i]]
		if !ok {
			group = &statementShape{}
			byShape[shapes[i]] = group
			groups = append(groups, group)
		}
		group.statements = append(group.statements, statement)
	}
	return groups
}
