package plancheck

import (
	"context"
	"fmt"

	odriver "github.com/bytebase/omni/driver"
	"github.com/pkg/errors"
	"google.golang.org/protobuf/proto"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/engines"
	"github.com/bytebase/bytebase/backend/component/dbfactory"
	"github.com/bytebase/bytebase/backend/plugin/parser"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/db"
	"github.com/bytebase/bytebase/backend/store"
	"github.com/bytebase/bytebase/backend/store/model"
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

	instance, database, err := ResolveDatabaseTarget(ctx, e.store, target.Target)
	if err != nil {
		return nil, err
	}
	if !engines.Supports(instance.Metadata.GetEngine(), engines.StatementAdvise) {
		return []*storepb.PlanCheckRunResult_Result{
			{
				Status:  storepb.Advice_SUCCESS,
				Code:    common.Ok.Int32(),
				Title:   fmt.Sprintf("Statement advise is not supported for %s", instance.Metadata.GetEngine()),
				Content: "",
			},
		}, nil
	}

	results, err := e.runReview(ctx, instance, database, fullSheet.Statement, enablePriorBackup, enableGhost)
	if err != nil {
		return nil, err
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
	finalMetadata := model.NewDatabaseMetadata(proto.CloneOf(dbMetadata.GetProto()), nil, nil, instance.Metadata.GetEngine(), store.IsObjectCaseSensitive(instance))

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

	adviceList, err := parser.SQLReviewCheck(ctx, statement, reviewConfig.SqlReviewRules, parser.Context{
		DBSchema:              dbMetadata.GetProto(),
		DBType:                instance.Metadata.GetEngine(),
		OriginalMetadata:      dbMetadata,
		FinalMetadata:         finalMetadata,
		Prober:                prober,
		EnablePriorBackup:     enablePriorBackup,
		EnableGhost:           enableGhost,
		TenantMode:            project.Setting.GetPostgresDatabaseTenantMode(),
		ListDatabaseNamesFunc: parser.BuildListDatabaseNamesFunc(e.store, instance.ResourceID),
		IsObjectCaseSensitive: dbMetadata.GetIsObjectCaseSensitive(),
	})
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
