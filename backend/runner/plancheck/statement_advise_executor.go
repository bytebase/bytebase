package plancheck

import (
	"context"
	"fmt"

	odriver "github.com/bytebase/omni/driver"
	"github.com/bytebase/omni/v1review"
	"github.com/bytebase/omni/v1review/code"
	"github.com/pkg/errors"
	"google.golang.org/protobuf/proto"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/engines"
	"github.com/bytebase/bytebase/backend/component/dbfactory"
	"github.com/bytebase/bytebase/backend/plugin/parser"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/db"
	"github.com/bytebase/bytebase/backend/store"
	"github.com/bytebase/bytebase/backend/utils"
)

// StatementAdviseExecutor is the plan check statement advise executor.
type StatementAdviseExecutor struct {
	store     *store.Store
	dbFactory *dbfactory.DBFactory
}

// RunForTarget runs the statement advise check for a single target.
func (e *StatementAdviseExecutor) RunForTarget(ctx context.Context, target *CheckTarget) ([]*storepb.PlanCheckRunResult_Result, error) {
	fullSheet, err := e.store.GetSheetFull(ctx, target.SheetSha256)
	if err != nil {
		return nil, err
	}
	if fullSheet == nil {
		return nil, errors.Errorf("sheet full %s not found", target.SheetSha256)
	}
	enablePriorBackup := target.EnablePriorBackup
	enableGhost := target.EnableGhost

	instance, database, err := ResolveDatabaseTarget(ctx, e.store, target.ProjectID, target.Target)
	if err != nil {
		return nil, err
	}
	if !engines.Supports(instance.Metadata.GetEngine(), engines.StatementAdvise) {
		return []*storepb.PlanCheckRunResult_Result{NotReviewedResult(instance.Metadata.GetEngine())}, nil
	}

	results, err := e.runReview(ctx, instance, database, fullSheet.Statement, enablePriorBackup, enableGhost)
	if err != nil {
		return nil, err
	}

	if len(results) == 0 {
		return []*storepb.PlanCheckRunResult_Result{noAdviceResult(instance.Metadata.GetEngine())}, nil
	}
	return results, nil
}

// SQLReviewed reports whether the engine has a rule-based SQL reviewer. The
// plan check and CheckRelease both skip the SQL review where it has none.
func SQLReviewed(engine storepb.Engine) bool {
	_, ok := parser.Capability[v1review.Reviewer](engine)
	return ok
}

// noAdviceResult is the advise result for a database no rule fired on. Its
// code tells a clean review from one that never ran.
func noAdviceResult(engine storepb.Engine) *storepb.PlanCheckRunResult_Result {
	if !SQLReviewed(engine) {
		return NotReviewedResult(engine)
	}
	return &storepb.PlanCheckRunResult_Result{
		Status: storepb.Advice_SUCCESS,
		Title:  "OK",
		Code:   common.Ok.Int32(),
	}
}

// NotReviewedResult is the advise result for a database whose engine has no
// rule-based SQL review. CheckRelease reports it as an advice too.
func NotReviewedResult(engine storepb.Engine) *storepb.PlanCheckRunResult_Result {
	return &storepb.PlanCheckRunResult_Result{
		Status: storepb.Advice_SUCCESS,
		Title:  fmt.Sprintf("SQL review is not supported for %s", engine),
		Code:   int32(code.Unsupported),
	}
}

func (e *StatementAdviseExecutor) runReview(
	ctx context.Context,
	instance *store.InstanceMessage,
	database *store.DatabaseMessage,
	statement string,
	enablePriorBackup bool,
	enableGhost bool,
) ([]*storepb.PlanCheckRunResult_Result, error) {
	dbMetadata, err := e.store.GetDBSchema(ctx, &store.FindDBSchemaMessage{
		Workspace:    instance.Workspace,
		InstanceID:   database.InstanceID,
		DatabaseName: database.DatabaseName,
	})
	if err != nil {
		return nil, err
	}
	if dbMetadata == nil {
		return nil, errors.Errorf("database schema %s not found", database.String())
	}
	if dbMetadata.GetProto() == nil {
		return nil, errors.Errorf("database schema metadata %s not found", database.String())
	}

	reviewConfig, err := e.store.GetReviewConfigForDatabase(ctx, instance.Workspace, database)
	if err != nil {
		if e, ok := err.(*common.Error); ok && e.Code == common.NotFound {
			// Continue to check the builtin rules.
			reviewConfig = &storepb.ReviewConfigPayload{}
		} else {
			return nil, common.Wrapf(err, common.Internal, "failed to get SQL review config")
		}
	}

	// The review walks the statements through the final metadata, so it gets a copy.
	finalMetadata := store.NewDatabaseMetadata(proto.CloneOf(dbMetadata.GetProto()), nil, nil, instance.Metadata.GetEngine(), store.IsObjectCaseSensitive(instance))

	project, err := e.store.GetProject(ctx, &store.FindProjectMessage{Workspace: instance.Workspace, ResourceID: &database.ProjectID})
	if err != nil {
		return nil, common.Wrapf(err, common.Internal, "failed to get project")
	}
	driver, err := e.dbFactory.GetAdminDatabaseDriver(ctx, instance, database, db.ConnectionContext{TenantMode: project.Setting.GetPostgresDatabaseTenantMode()})
	if err != nil {
		return nil, err
	}
	defer driver.Close(ctx)
	prober, _ := db.As[odriver.Prober](driver)

	checkContext := ReviewContext(e.store, project, instance, database, dbMetadata, finalMetadata, prober)
	checkContext.EnablePriorBackup = enablePriorBackup
	checkContext.EnableGhost = enableGhost
	adviceList, err := parser.SQLReviewCheck(ctx, statement, reviewConfig.SqlReviewRules, checkContext)
	if err != nil {
		return nil, err
	}

	var results []*storepb.PlanCheckRunResult_Result
	for _, advice := range adviceList {
		status := storepb.Advice_SUCCESS
		switch advice.Status {
		case storepb.Advice_SUCCESS:
			continue
		case storepb.Advice_WARNING:
			status = storepb.Advice_WARNING
		case storepb.Advice_ERROR:
			status = storepb.Advice_ERROR
		default:
			// Other status types
		}

		results = append(results, &storepb.PlanCheckRunResult_Result{
			Status:  status,
			Title:   advice.Title,
			Content: advice.Content,
			Code:    advice.Code,
			Report: &storepb.PlanCheckRunResult_Result_SqlReviewReport_{
				SqlReviewReport: &storepb.PlanCheckRunResult_Result_SqlReviewReport{
					StartPosition: advice.StartPosition,
					EndPosition:   advice.EndPosition,
				},
			},
		})
	}

	if len(results) == 0 {
		return []*storepb.PlanCheckRunResult_Result{
			{
				Status:  storepb.Advice_SUCCESS,
				Title:   "OK",
				Content: "",
				Code:    common.Ok.Int32(),
				Report:  nil,
			},
		}, nil
	}

	return results, nil
}

// ReviewContext is the SQL review context of a change to database: its synced
// schema before and after the change, and the database and user the change
// runs as.
func ReviewContext(
	s *store.Store,
	project *store.ProjectMessage,
	instance *store.InstanceMessage,
	database *store.DatabaseMessage,
	original, final *store.DatabaseMetadata,
	prober odriver.Prober,
) parser.Context {
	return parser.Context{
		DBSchema:              original.GetProto(),
		DBType:                instance.Metadata.GetEngine(),
		OriginalMetadata:      original,
		FinalMetadata:         final,
		Prober:                prober,
		CurrentDatabase:       database.DatabaseName,
		SessionUser:           SessionUser(project, instance, original.GetProto().GetOwner()),
		EngineVersion:         instance.Metadata.GetVersion(),
		TenantMode:            project.Setting.GetPostgresDatabaseTenantMode(),
		ListDatabaseNamesFunc: parser.BuildListDatabaseNamesFunc(s, instance.ResourceID),
		IsObjectCaseSensitive: original.GetIsObjectCaseSensitive(),
	}
}

// SessionUser is the role the change runs as: the database owner when the
// project's PostgreSQL tenant mode switches to it, else the admin data
// source's login user. Empty opts out of the engine's ownership checks.
func SessionUser(project *store.ProjectMessage, instance *store.InstanceMessage, owner string) string {
	if !engines.Supports(instance.Metadata.GetEngine(), engines.OwnershipChecks) {
		return ""
	}
	if project.Setting.GetPostgresDatabaseTenantMode() {
		return owner
	}
	return utils.DataSourceFromInstanceWithType(instance, storepb.DataSourceType_ADMIN).GetUsername()
}
