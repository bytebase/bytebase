package review

import (
	"context"
	"log/slog"
	"maps"
	"math"
	"strings"
	"sync"
	"time"

	omnianalysis "github.com/bytebase/omni/analysis"
	"github.com/google/cel-go/cel"
	celtypes "github.com/google/cel-go/common/types"
	"github.com/pkg/errors"
	"google.golang.org/protobuf/proto"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/log"
	"github.com/bytebase/bytebase/backend/component/bus"
	"github.com/bytebase/bytebase/backend/component/export"
	"github.com/bytebase/bytebase/backend/component/webhook"
	"github.com/bytebase/bytebase/backend/enterprise"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/plugin/parser"
	"github.com/bytebase/bytebase/backend/runner/plancheck"
	"github.com/bytebase/bytebase/backend/store"
	"github.com/bytebase/bytebase/backend/utils"
)

const (
	approvalSweepInterval = 5 * time.Minute
	// approvalSweepWindow bounds the sweep to recently active issues, so that it
	// stops retrying a finding that always fails and never starts the rollout of
	// a long-abandoned issue.
	approvalSweepWindow = 24 * time.Hour
	// approvalSweepGrace leaves a just changed issue to the request or event
	// that is still handling it: acting first could create the rollout before
	// the request starts the AI review, which would then be skipped.
	approvalSweepGrace = time.Minute
)

// Runner is the runner for finding approval templates for issues.
type Runner struct {
	store          *store.Store
	bus            *bus.Bus
	webhookManager *webhook.Manager
	licenseService *enterprise.LicenseService
	sweepInterval  time.Duration
}

// NewRunner creates a new runner.
func NewRunner(store *store.Store, bus *bus.Bus, webhookManager *webhook.Manager, licenseService *enterprise.LicenseService) *Runner {
	return &Runner{
		store:          store,
		bus:            bus,
		webhookManager: webhookManager,
		licenseService: licenseService,
		sweepInterval:  approvalSweepInterval,
	}
}

// Run finds approval templates as events arrive. Events live in memory, so a
// periodic sweep picks up the issues whose event was dropped or lost.
func (r *Runner) Run(ctx context.Context, wg *sync.WaitGroup) {
	defer wg.Done()
	ticker := time.NewTicker(r.sweepInterval)
	defer ticker.Stop()
	slog.Debug("Approval runner started", slog.Duration("sweepInterval", r.sweepInterval))

	for {
		select {
		case ref := <-r.bus.ApprovalCheckChan:
			if err := r.licenseService.CheckReplicaLimit(ctx); err != nil {
				slog.Warn("Approval runner skipped due to HA license restriction", log.BBError(err))
				continue
			}
			r.processIssue(ctx, ref)
		case <-ticker.C:
			if err := r.licenseService.CheckReplicaLimit(ctx); err != nil {
				slog.Debug("Approval sweep skipped due to HA license restriction", log.BBError(err))
				continue
			}
			r.sweep(ctx)
		case <-ctx.Done():
			return
		}
	}
}

// sweep is safe to run on several replicas at once: only the one that commits
// the approval finding notifies the approvers.
func (r *Runner) sweep(ctx context.Context) {
	now := time.Now()
	refs, err := r.store.ListIssuesAwaitingApprovalFinding(ctx, now.Add(-approvalSweepWindow), now.Add(-approvalSweepGrace))
	if err != nil {
		slog.Error("failed to list issues awaiting approval finding", log.BBError(err))
		return
	}
	for _, ref := range refs {
		r.processIssue(ctx, bus.IssueRef{ProjectID: ref.ProjectID, UID: ref.UID})
	}
}

// FindAndApplyApprovalTemplate finds and applies the approval template for an issue.
// This is a utility function that can be called synchronously (from issue creation)
// or asynchronously (from the event handler). The caller dispatches returned
// events after the approval finding commits.
func FindAndApplyApprovalTemplate(ctx context.Context, stores *store.Store, licenseService *enterprise.LicenseService, issue *store.IssueMessage) (*ApplyApprovalTemplateResult, error) {
	if issue.Payload.GetDraft() {
		return &ApplyApprovalTemplateResult{Issue: issue}, nil
	}
	// Find approval template - errors are logged, not persisted
	result, err := findApprovalTemplateForIssue(ctx, stores, licenseService, issue)
	if err != nil {
		return nil, errors.Wrap(err, "failed to find approval template")
	}
	return result, nil
}

func (r *Runner) processIssue(ctx context.Context, ref bus.IssueRef) {
	// Get fresh issue from database
	uid := ref.UID
	issue, err := r.store.GetIssue(ctx, &store.FindIssueMessage{ProjectIDs: []string{ref.ProjectID}, UID: &uid})
	if err != nil {
		slog.Error("failed to get issue for approval check",
			slog.String("project", ref.ProjectID), slog.Int64("issue_uid", ref.UID), log.BBError(err))
		return
	}
	if issue == nil {
		return // Issue deleted, nothing to do
	}
	if issue.Payload.GetDraft() {
		return
	}

	project, err := r.store.GetProjectByResourceID(ctx, ref.ProjectID)
	if err != nil {
		slog.Error("failed to get project", log.BBError(err))
		return
	}
	if project == nil {
		slog.Error("project not found", slog.String("project", ref.ProjectID))
		return
	}
	result, err := findApprovalTemplateForIssue(ctx, r.store, r.licenseService, issue)
	if err != nil {
		slog.Error("failed to find approval template",
			slog.String("project", ref.ProjectID), slog.Int64("issue_uid", ref.UID),
			slog.String("issue_title", issue.Title),
			log.BBError(err))
		// Don't persist error - user can rerun plan check to retry
		return
	}
	DispatchApprovalEvents(ctx, r.store, r.webhookManager, result)

	// After approval finding is done, check if the issue is now approved
	// (e.g., skip approval case where no template is required).
	// If approved, trigger rollout creation.
	if issue.PlanUID != nil {
		// Re-fetch issue to get updated approval state
		issue, err = r.store.GetIssue(ctx, &store.FindIssueMessage{ProjectIDs: []string{ref.ProjectID}, UID: &uid})
		if err != nil {
			slog.Error("failed to re-fetch issue after approval finding",
				slog.String("project", ref.ProjectID), slog.Int64("issue_uid", ref.UID), log.BBError(err))
			return
		}
		if issue == nil {
			return
		}

		planID := *issue.PlanUID
		plan, err := r.store.GetPlan(ctx, &store.FindPlanMessage{ProjectID: issue.ProjectID, UID: &planID})
		if err != nil {
			slog.Error("failed to get plan for approval check",
				slog.String("project", ref.ProjectID), slog.Int64("issue_uid", ref.UID), log.BBError(err))
			return
		}
		if plan == nil {
			return
		}

		approved, err := utils.CheckIssueApprovedForPlan(issue, plan)
		if err != nil {
			slog.Error("failed to check if issue is approved",
				slog.String("project", ref.ProjectID), slog.Int64("issue_uid", ref.UID), log.BBError(err))
			return
		}
		if approved {
			// Give up on shutdown rather than blocking on a stopped consumer.
			select {
			case r.bus.RolloutCreationChan <- bus.PlanRef{ProjectID: issue.ProjectID, PlanID: *issue.PlanUID}:
			case <-ctx.Done():
			}
		}
	}
}

func getIssuePlanApprovalInputVersion(ctx context.Context, stores *store.Store, issue *store.IssueMessage) (int64, error) {
	if issue.Type != storepb.Issue_DATABASE_CHANGE {
		return 0, nil
	}
	if issue.PlanUID == nil {
		return 0, errors.Errorf("expected plan UID in issue %v", issue.UID)
	}
	plan, err := stores.GetPlan(ctx, &store.FindPlanMessage{ProjectID: issue.ProjectID, UID: issue.PlanUID})
	if err != nil {
		return 0, errors.Wrapf(err, "failed to get plan %v", *issue.PlanUID)
	}
	if plan == nil {
		return 0, errors.Errorf("plan %v not found", *issue.PlanUID)
	}
	return plan.Config.GetApprovalInputVersion(), nil
}

// calculateRiskLevelFromCELVars calculates the risk level from CEL variables.
// This is separated from approval flow generation to allow independent evolution.
func calculateRiskLevelFromCELVars(celVarsList []map[string]any) storepb.RiskLevel {
	if celVarsList == nil {
		return storepb.RiskLevel_LOW
	}
	statementTypes := collectStatementTypes(celVarsList)
	return GetRiskLevelFromStatementTypes(statementTypes)
}

// injectRiskLevelIntoCELVars adds the risk level to all CEL variable maps.
// This allows approval rules to use conditions like: risk_level == "HIGH"
func injectRiskLevelIntoCELVars(celVarsList []map[string]any, riskLevel storepb.RiskLevel) {
	riskLevelStr := riskLevelToString(riskLevel)
	for _, celVars := range celVarsList {
		celVars[common.CELAttributeRiskLevel] = riskLevelStr
	}
}

func injectIssueLabelsIntoCELVars(celVarsList []map[string]any, labels []string) {
	canonicalLabels := store.CanonicalizeIssueLabels(labels)
	if canonicalLabels == nil {
		canonicalLabels = []string{}
	}
	for _, celVars := range celVarsList {
		celVars[common.CELAttributeIssueLabels] = canonicalLabels
	}
}

// riskLevelToString converts a RiskLevel enum to its string representation for CEL.
func riskLevelToString(level storepb.RiskLevel) string {
	switch level {
	case storepb.RiskLevel_LOW:
		return "LOW"
	case storepb.RiskLevel_MODERATE:
		return "MODERATE"
	case storepb.RiskLevel_HIGH:
		return "HIGH"
	default:
		return "LOW"
	}
}

// getApprovalTemplate finds the first matching approval template for the given source and CEL variables.
// Uses two-phase matching:
// Phase 1: Try source-specific rules (filtered by riskSource)
// Phase 2: Try SOURCE_UNSPECIFIED fallback rules (with limited CEL variables)
//
// Parameters:
// - approvalSetting: workspace approval setting containing rules
// - riskSource: the approval source enum (DDL, DML, CREATE_DATABASE, EXPORT_DATA, REQUEST_ROLE)
// - celVarsList: list of CEL variable maps (one per task/component in the issue)
//
// For each rule, we check if ANY of the celVars maps matches the condition.
// First matching rule wins within each phase.
func getApprovalTemplate(approvalSetting *storepb.WorkspaceApprovalSetting, riskSource storepb.WorkspaceApprovalSetting_Rule_Source, celVarsList []map[string]any) (*storepb.ApprovalTemplate, error) {
	if len(approvalSetting.Rules) == 0 {
		return nil, nil
	}
	if len(celVarsList) == 0 {
		return nil, nil
	}

	// Phase 1: Try source-specific rules
	template, err := matchRulesForSource(approvalSetting.Rules, riskSource, celVarsList, common.ApprovalFactors)
	if err != nil {
		return nil, err
	}
	if template != nil {
		return template, nil
	}

	// Phase 2: Try SOURCE_UNSPECIFIED fallback rules with limited CEL variables
	fallbackVars := buildFallbackCELVars(celVarsList)
	template, err = matchRulesForSource(approvalSetting.Rules, storepb.WorkspaceApprovalSetting_Rule_SOURCE_UNSPECIFIED, fallbackVars, common.FallbackApprovalFactors)
	if err != nil {
		return nil, err
	}
	return template, nil
}

// RuleError is a stored rule that does not compile. Its text can quote the rule.
type RuleError struct {
	Err error
}

func (e *RuleError) Error() string { return e.Err.Error() }

// Unwrap returns the compiler's error.
func (e *RuleError) Unwrap() error { return e.Err }

// matchRulesForSource evaluates rules for a specific source type.
func matchRulesForSource(rules []*storepb.WorkspaceApprovalSetting_Rule, source storepb.WorkspaceApprovalSetting_Rule_Source, celVarsList []map[string]any, celFactors []cel.EnvOption) (*storepb.ApprovalTemplate, error) {
	e, err := cel.NewEnv(celFactors...)
	if err != nil {
		return nil, err
	}

	for _, rule := range rules {
		// Filter by source
		if rule.Source != source {
			continue
		}

		// Empty condition means skip (not a catch-all)
		if rule.Condition == nil || rule.Condition.Expression == "" {
			continue
		}

		// Special case: "true" expression always matches
		if rule.Condition.Expression == "true" {
			return rule.Template, nil
		}

		ast, issues := e.Compile(rule.Condition.Expression)
		if issues != nil && issues.Err() != nil {
			return nil, &RuleError{Err: issues.Err()}
		}

		prg, err := e.Program(ast, cel.EvalOptions(cel.OptPartialEval))
		if err != nil {
			return nil, &RuleError{Err: errors.Wrap(err, "failed to compile expression")}
		}

		// Check if ANY of the CEL variable maps matches this rule's condition
		for _, celVars := range celVarsList {
			vars, err := e.PartialVars(celVars)
			if err != nil {
				return nil, errors.Wrap(err, "failed to create partial vars")
			}
			out, _, err := prg.Eval(vars)
			if err != nil {
				// Evaluation error - continue to next celVars map
				continue
			}
			if res, ok := out.Equal(celtypes.True).Value().(bool); ok && res {
				return rule.Template, nil
			}
		}
	}
	return nil, nil
}

// buildFallbackCELVars extracts only the project_id from the first CEL vars map.
// Fallback rules can only use resource.project_id.
func buildFallbackCELVars(celVarsList []map[string]any) []map[string]any {
	if len(celVarsList) == 0 {
		return nil
	}

	// Extract project_id from the first vars map
	firstVars := celVarsList[0]
	projectID, ok := firstVars[common.CELAttributeResourceProjectID]
	if !ok {
		return nil
	}

	return []map[string]any{
		{common.CELAttributeResourceProjectID: projectID},
	}
}

// buildCELVariablesForIssue builds the CEL variable maps for evaluating approval rules.
// Returns a list of CEL variable maps (one per task/component), done flag, and error.
// done=false means the caller should retry later (e.g., waiting for plan check runs).
func buildCELVariablesForIssue(ctx context.Context, stores *store.Store, issue *store.IssueMessage) ([]map[string]any, int64, bool, error) {
	switch issue.Type {
	case storepb.Issue_ROLE_GRANT:
		celVarsList, done, err := buildCELVariablesForRoleGrant(ctx, stores, issue)
		return celVarsList, 0, done, err
	case storepb.Issue_DATABASE_CHANGE:
		return buildCELVariablesForDatabaseChange(ctx, stores, issue)
	case storepb.Issue_ACCESS_GRANT:
		celVarsList, done, err := buildCELVariablesForAccessGrant(ctx, stores, issue)
		return celVarsList, 0, done, err
	default:
		return nil, 0, false, errors.Errorf("unknown issue type %v", issue.Type)
	}
}

// specTarget represents a database target extracted from a spec.
type specTarget struct {
	database    *store.DatabaseMessage
	sheetSha256 string
}

type instanceTarget struct {
	projectID  *string
	instanceID string
}

func validateInstanceTarget(ctx context.Context, stores *store.Store, projectID *string, instanceID string) error {
	_, err := getActiveTargetInstances(ctx, stores, []instanceTarget{{projectID: projectID, instanceID: instanceID}})
	return err
}

func getActiveTargetInstances(ctx context.Context, stores *store.Store, targets []instanceTarget) (map[string]*store.InstanceMessage, error) {
	workspaceID := common.GetWorkspaceIDFromContext(ctx)
	if workspaceID == "" {
		workspaceID = "default"
	}
	instanceIDs := make([]string, 0, len(targets))
	seen := make(map[string]bool, len(targets))
	for _, target := range targets {
		if !seen[target.instanceID] {
			seen[target.instanceID] = true
			instanceIDs = append(instanceIDs, target.instanceID)
		}
	}
	instanceByID := make(map[string]*store.InstanceMessage, len(instanceIDs))
	if len(instanceIDs) == 0 {
		return instanceByID, nil
	}
	instances, err := stores.ListInstances(ctx, &store.FindInstanceMessage{
		Workspace:   workspaceID,
		ResourceIDs: &instanceIDs,
		ShowDeleted: true,
	})
	if err != nil {
		return nil, errors.Wrap(err, "failed to list target instances")
	}
	for _, instance := range instances {
		instanceByID[instance.ResourceID] = instance
	}
	for _, target := range targets {
		instance := instanceByID[target.instanceID]
		matchesScope := instance != nil && ((target.projectID == nil && instance.ProjectID == nil) ||
			(target.projectID != nil && instance.ProjectID != nil && *target.projectID == *instance.ProjectID))
		if !matchesScope {
			return nil, errors.Errorf("instance %q not found in requested scope", target.instanceID)
		}
		if instance.Deleted {
			return nil, errors.Errorf("instance %q has been deleted", target.instanceID)
		}
	}
	return instanceByID, nil
}

// unfoldDatabaseTargets unfolds database groups and returns all database targets.
// If the targets list contains a single database group reference, it unfolds it to individual databases.
// Otherwise, it returns the targets as-is.
func unfoldDatabaseTargets(ctx context.Context, stores *store.Store, dbTargets []string, projectID string, allDatabases []*store.DatabaseMessage, databaseGroup *v1pb.DatabaseGroup) ([]string, error) {
	// Check if this is a database group (single target)
	if len(dbTargets) == 1 {
		target := dbTargets[0]
		if databaseGroup != nil && databaseGroup.Name == target {
			var unfolded []string
			for _, db := range databaseGroup.MatchedDatabases {
				unfolded = append(unfolded, db.Name)
			}
			return unfolded, nil
		}

		if _, databaseGroupID, err := common.GetProjectIDDatabaseGroupID(target); err == nil {
			// This is a database group - unfold it
			databaseGroup, err := stores.GetDatabaseGroup(ctx, &store.FindDatabaseGroupMessage{
				ResourceID: &databaseGroupID,
				ProjectIDs: []string{projectID},
			})
			if err != nil {
				return nil, errors.Wrapf(err, "failed to get database group")
			}
			if databaseGroup == nil {
				return nil, errors.Errorf("database group %q not found", dbTargets[0])
			}

			matchedDatabases, err := utils.GetMatchedDatabasesInDatabaseGroup(ctx, databaseGroup, allDatabases)
			if err != nil {
				return nil, errors.Wrapf(err, "failed to get matched databases in database group %q", databaseGroupID)
			}

			// Replace dbTargets with unfolded databases
			var unfolded []string
			for _, db := range matchedDatabases {
				unfolded = append(unfolded, db.ResourceName())
			}
			return unfolded, nil
		}
	}
	return dbTargets, nil
}

// unfoldSpecTargets unfolds database groups in specs and returns all database targets.
// allDatabases must be nil or the full unfiltered project database list; callers pass it
// through to keep database-group matching and direct database lookup on the same snapshot.
func unfoldSpecTargets(ctx context.Context, stores *store.Store, specs []*storepb.PlanConfig_Spec, projectID string, allDatabases []*store.DatabaseMessage, databaseGroup *v1pb.DatabaseGroup) ([]specTarget, error) {
	getAllDatabases := func() error {
		if allDatabases == nil {
			var err error
			allDatabases, err = stores.ListDatabases(ctx, &store.FindDatabaseMessage{ProjectID: &projectID})
			if err != nil {
				return errors.Wrapf(err, "failed to list databases for project %q", projectID)
			}
		}
		return nil
	}

	var targets []specTarget
	appendTargets := func(dbTargets []string, sheetSha256 string) error {
		if len(dbTargets) == 1 {
			if _, _, err := common.GetProjectIDDatabaseGroupID(dbTargets[0]); err == nil {
				if err := getAllDatabases(); err != nil {
					return err
				}
			}
		}

		unfolded, err := unfoldDatabaseTargets(ctx, stores, dbTargets, projectID, allDatabases, databaseGroup)
		if err != nil {
			return err
		}
		keys := make([]store.DatabaseKey, 0, len(unfolded))
		for _, target := range unfolded {
			targetProjectID, instanceID, databaseName, err := common.GetDatabaseResourceName(target)
			if err != nil {
				return errors.Wrapf(err, "failed to parse database target %q", target)
			}
			if targetProjectID != nil && *targetProjectID != projectID {
				return errors.Errorf("database target %q does not belong to project %q", target, projectID)
			}
			keys = append(keys, store.DatabaseKey{InstanceID: instanceID, DatabaseName: databaseName})
		}
		databases, err := stores.ListDatabases(ctx, &store.FindDatabaseMessage{ProjectID: &projectID, Keys: &keys})
		if err != nil {
			return errors.Wrap(err, "failed to list target databases")
		}
		databaseByKey := make(map[store.DatabaseKey]*store.DatabaseMessage, len(databases))
		for _, database := range databases {
			databaseByKey[store.DatabaseKey{InstanceID: database.InstanceID, DatabaseName: database.DatabaseName}] = database
		}
		for i, target := range unfolded {
			db := databaseByKey[keys[i]]
			if db == nil {
				return errors.Errorf("database %q not found", target)
			}
			if db.ResourceName() != target {
				return errors.Errorf("database target %q is not canonical for its instance", target)
			}
			targets = append(targets, specTarget{
				database:    db,
				sheetSha256: sheetSha256,
			})
		}
		return nil
	}

	for _, spec := range specs {
		switch config := spec.Config.(type) {
		case *storepb.PlanConfig_Spec_CreateDatabaseConfig:
			targetProjectID, instanceID, err := common.GetInstanceResourceName(config.CreateDatabaseConfig.Target)
			if err != nil {
				return nil, errors.Wrapf(err, "failed to parse instance from target %q", config.CreateDatabaseConfig.Target)
			}
			if targetProjectID != nil && *targetProjectID != projectID {
				return nil, errors.Errorf("instance target %q does not belong to project %q", config.CreateDatabaseConfig.Target, projectID)
			}
			if err := validateInstanceTarget(ctx, stores, targetProjectID, instanceID); err != nil {
				return nil, err
			}
			// For CREATE_DATABASE, create a synthetic database message
			// since the database doesn't exist yet
			targets = append(targets, specTarget{
				database: &store.DatabaseMessage{
					InstanceID:             instanceID,
					DatabaseName:           config.CreateDatabaseConfig.Database,
					EffectiveEnvironmentID: new(config.CreateDatabaseConfig.Environment),
				},
				sheetSha256: "",
			})

		case *storepb.PlanConfig_Spec_ChangeDatabaseConfig:
			if err := appendTargets(config.ChangeDatabaseConfig.Targets, config.ChangeDatabaseConfig.SheetSha256); err != nil {
				return nil, err
			}
		default:
		}
	}

	return targets, nil
}

type statementSummaryKey struct {
	InstanceID   string
	DatabaseName string
	SheetSHA256  string
}

func buildStatementSummaryResultMap(results []*storepb.PlanCheckRunResult_Result) map[statementSummaryKey]*storepb.PlanCheckRunResult_Result {
	m := map[statementSummaryKey]*storepb.PlanCheckRunResult_Result{}
	for _, result := range results {
		if result.Type != storepb.PlanCheckType_PLAN_CHECK_TYPE_STATEMENT_SUMMARY_REPORT {
			continue
		}
		_, instanceID, databaseName, err := common.GetDatabaseResourceName(result.Target)
		if err != nil {
			continue
		}
		m[statementSummaryKey{
			InstanceID:   instanceID,
			DatabaseName: databaseName,
			SheetSHA256:  result.SheetSha256,
		}] = result
	}
	return m
}

func isPlanCheckRunCurrentForApprovalInputVersion(planCheckRun *store.PlanCheckRunMessage, planApprovalInputVersion int64) (current bool, pending bool) {
	if planCheckRun == nil {
		return false, true
	}
	if planCheckRun.Status == store.PlanCheckRunStatusAvailable || planCheckRun.Status == store.PlanCheckRunStatusRunning {
		return false, true
	}
	return planCheckRun.Result.GetApprovalInputVersion() == planApprovalInputVersion, false
}

// buildCELVariablesForDatabaseChange builds CEL variables for DATABASE_CHANGE issues.
// This includes DDL and DML operations.
func buildCELVariablesForDatabaseChange(ctx context.Context, stores *store.Store, issue *store.IssueMessage) ([]map[string]any, int64, bool, error) {
	if issue.PlanUID == nil {
		return nil, 0, false, errors.Errorf("expected plan UID in issue %v", issue.UID)
	}
	plan, err := stores.GetPlan(ctx, &store.FindPlanMessage{ProjectID: issue.ProjectID, UID: issue.PlanUID})
	if err != nil {
		return nil, 0, false, errors.Wrapf(err, "failed to get plan %v", *issue.PlanUID)
	}
	if plan == nil {
		return nil, 0, false, errors.Errorf("plan %v not found", *issue.PlanUID)
	}
	approvalInputVersion := plan.Config.GetApprovalInputVersion()

	project, err := stores.GetProjectByResourceID(ctx, plan.ProjectID)
	if err != nil {
		return nil, approvalInputVersion, false, errors.Wrap(err, "failed to get project")
	}
	if project == nil {
		return nil, approvalInputVersion, false, errors.Errorf("project %s not found", plan.ProjectID)
	}

	var allDatabases []*store.DatabaseMessage
	var databaseGroup *v1pb.DatabaseGroup
	if plancheck.HasDatabaseGroupTarget(plan.Config.GetSpecs()) {
		allDatabases, err = stores.ListDatabases(ctx, &store.FindDatabaseMessage{ProjectID: &plan.ProjectID})
		if err != nil {
			return nil, approvalInputVersion, false, errors.Wrapf(err, "failed to list databases for project %q", plan.ProjectID)
		}
		databaseGroup, err = plancheck.GetDatabaseGroupForPlan(ctx, stores, plan, allDatabases)
		if err != nil {
			return nil, approvalInputVersion, false, err
		}
	}
	checkTargets, err := plancheck.DeriveCheckTargets(ctx, stores, project, plan, databaseGroup)
	if err != nil {
		return nil, approvalInputVersion, false, errors.Wrap(err, "failed to derive plan check targets")
	}
	checksExpected := len(checkTargets) > 0

	planCheckRun, err := stores.GetPlanCheckRun(ctx, issue.ProjectID, plan.UID)
	if err != nil {
		return nil, approvalInputVersion, false, errors.Wrapf(err, "failed to get plan check run for plan %v", plan.UID)
	}

	if checksExpected {
		if planCheckRun == nil {
			// Some plans can reach approval without a durable check row, for example after
			// legacy data import or a previous row creation failure. Waiting without a row
			// leaves no work for the scheduler to claim.
			_, err := stores.CreatePlanCheckRun(ctx, &store.PlanCheckRunMessage{
				ProjectID: issue.ProjectID,
				PlanUID:   plan.UID,
				Result: &storepb.PlanCheckRunResult{
					ApprovalInputVersion: approvalInputVersion,
				},
			})
			if err != nil {
				slog.Error("failed to create missing plan check run for approval input version",
					slog.String("project", issue.ProjectID),
					slog.Int64("issue_uid", issue.UID),
					slog.Int64("plan_uid", plan.UID),
					slog.Int64("approval_input_version", approvalInputVersion),
					log.BBError(err))
				return nil, approvalInputVersion, false, errors.Wrap(err, "failed to create missing plan check run for approval input version")
			}
			return nil, approvalInputVersion, false, nil
		}
		if planCheckRun.Status == store.PlanCheckRunStatusAvailable || planCheckRun.Status == store.PlanCheckRunStatusRunning {
			if planCheckRun.Result.GetApprovalInputVersion() == approvalInputVersion {
				return nil, approvalInputVersion, false, nil
			}
			refreshed, err := stores.CreatePlanCheckRun(ctx, &store.PlanCheckRunMessage{
				ProjectID: issue.ProjectID,
				PlanUID:   plan.UID,
				Result: &storepb.PlanCheckRunResult{
					ApprovalInputVersion: approvalInputVersion,
				},
			})
			if err != nil {
				slog.Error("failed to refresh active stale plan check run for approval input version",
					slog.String("project", issue.ProjectID),
					slog.Int64("issue_uid", issue.UID),
					slog.Int64("plan_uid", plan.UID),
					slog.Int64("approval_input_version", approvalInputVersion),
					log.BBError(err))
				return nil, approvalInputVersion, false, errors.Wrap(err, "failed to refresh active stale plan check run for approval input version")
			}
			_ = refreshed
			return nil, approvalInputVersion, false, nil
		}
		current, pending := isPlanCheckRunCurrentForApprovalInputVersion(planCheckRun, approvalInputVersion)
		if pending {
			return nil, approvalInputVersion, false, nil
		}
		if !current {
			refreshed, err := stores.RefreshPlanCheckRunIfStaleApprovalInputVersion(ctx, issue.ProjectID, plan.UID, approvalInputVersion)
			if err != nil {
				slog.Error("failed to refresh stale plan check run for approval input version",
					slog.String("project", issue.ProjectID),
					slog.Int64("issue_uid", issue.UID),
					slog.Int64("plan_uid", plan.UID),
					slog.Int64("approval_input_version", approvalInputVersion),
					log.BBError(err))
				return nil, approvalInputVersion, false, errors.Wrap(err, "failed to refresh stale plan check run for approval input version")
			}
			_ = refreshed
			return nil, approvalInputVersion, false, nil
		}
	} else {
		planCheckRun = nil
	}

	// Unfold database groups and get all targets
	targets, err := unfoldSpecTargets(ctx, stores, plan.Config.GetSpecs(), issue.ProjectID, allDatabases, databaseGroup)
	if err != nil {
		return nil, approvalInputVersion, false, errors.Wrap(err, "failed to unfold spec targets")
	}

	statementSummaryResults := map[statementSummaryKey]*storepb.PlanCheckRunResult_Result{}
	if planCheckRun != nil {
		statementSummaryResults = buildStatementSummaryResultMap(planCheckRun.Result.GetResults())
	}

	// A database group expands one sheet across every target, so classify each
	// (engine, sheet) once. Sheets run to common.MaxSheetCheckSize and this
	// path is synchronous on issue submission.
	statementTypeCache := map[statementTypeKey][]storepb.StatementType{}

	var celVarsList []map[string]any
	statements := map[string]string{"": ""}
	for _, target := range targets {
		taskStatement, ok := statements[target.sheetSha256]
		if !ok {
			sheet, err := stores.GetSheetFull(ctx, target.sheetSha256)
			if err != nil {
				return nil, approvalInputVersion, true, errors.Wrapf(err, "failed to get statement in sheet %v", target.sheetSha256)
			}
			if sheet == nil {
				return nil, approvalInputVersion, true, errors.Errorf("sheet %v not found", target.sheetSha256)
			}
			taskStatement = sheet.Statement
			statements[target.sheetSha256] = taskStatement
		}

		environmentID := ""
		if target.database.EffectiveEnvironmentID != nil {
			environmentID = *target.database.EffectiveEnvironmentID
		}

		// Base CEL variables
		celVars := map[string]any{
			common.CELAttributeResourceEnvironmentID: environmentID,
			common.CELAttributeResourceProjectID:     issue.ProjectID,
			common.CELAttributeResourceInstanceID:    target.database.InstanceID,
			common.CELAttributeResourceDatabaseName:  target.database.DatabaseName,
			common.CELAttributeResourceDBEngine:      target.database.Engine.String(),
			common.CELAttributeStatementText:         taskStatement,
		}

		// Add summary report data if available
		result, ok := statementSummaryResults[statementSummaryKey{
			InstanceID:   target.database.InstanceID,
			DatabaseName: target.database.DatabaseName,
			SheetSHA256:  target.sheetSha256,
		}]
		if !ok || result.GetSqlSummaryReport() == nil {
			// Set statement.sql_type wherever the engine can classify:
			// cel-go resolves a declared-but-absent variable to an unknown,
			// which matchRulesForSource drops as a non-match.
			cacheKey := statementTypeKey{engine: target.database.Engine, sheetSHA256: target.sheetSha256}
			statementTypes, cached := statementTypeCache[cacheKey]
			if !cached {
				statementTypes = statementTypesFromParser(target.database.Engine, taskStatement)
				statementTypeCache[cacheKey] = statementTypes
			}
			celVarsList = append(celVarsList, expandCELVars(celVars, statementTypes, nil)...)
			continue
		}

		report := result.GetSqlSummaryReport()
		tableNames, tableRows := changedTables(report)

		celVars[common.CELAttributeStatementAffectedRows] = report.AffectedRows
		celVars[common.CELAttributeStatementTableRows] = tableRows

		celVarsList = append(celVarsList, expandCELVars(celVars, report.StatementTypes, tableNames)...)
	}

	// If no tasks, return empty list (no approval needed)
	if len(celVarsList) == 0 {
		celVarsList = append(celVarsList, map[string]any{})
	}

	return celVarsList, approvalInputVersion, true, nil
}

// buildCELVariablesForRoleGrant builds CEL variables for ROLE_GRANT issues.
func buildCELVariablesForRoleGrant(ctx context.Context, stores *store.Store, issue *store.IssueMessage) ([]map[string]any, bool, error) {
	payload := issue.Payload
	if payload.RoleGrant == nil {
		return nil, false, errors.New("role grant payload not found")
	}

	factors, err := getQueryExportFactors(payload.GetRoleGrant().GetCondition().GetExpression())
	if err != nil {
		return nil, false, errors.Wrap(err, "failed to get query export factors")
	}

	// Default to max int if expiration is not set (no expiration)
	expirationDays := int64(math.MaxInt32)
	if payload.RoleGrant.Expiration != nil {
		expirationDays = int64(payload.RoleGrant.Expiration.AsDuration().Hours() / 24)
	}

	baseVars := map[string]any{
		common.CELAttributeResourceProjectID:     issue.ProjectID,
		common.CELAttributeRequestExpirationDays: expirationDays,
		common.CELAttributeRequestRole:           payload.RoleGrant.Role,
	}

	// If no specific databases, create one entry per environment
	if len(factors.Databases) == 0 {
		issueProject, err := stores.GetProjectByResourceID(ctx, issue.ProjectID)
		if err != nil {
			return nil, false, err
		}
		if issueProject == nil {
			return nil, false, errors.Errorf("project %s not found", issue.ProjectID)
		}
		environments, err := stores.GetEnvironment(ctx, issueProject.Workspace)
		if err != nil {
			return nil, false, err
		}
		var celVarsList []map[string]any
		for _, environment := range environments.GetEnvironments() {
			celVars := maps.Clone(baseVars)
			celVars[common.CELAttributeResourceEnvironmentID] = environment.Id
			celVarsList = append(celVarsList, celVars)
		}
		if len(celVarsList) == 0 {
			celVarsList = append(celVarsList, baseVars)
		}
		return celVarsList, true, nil
	}

	// Build one entry per database
	databases, err := getDatabasesForRoleGrant(ctx, stores, issue.ProjectID, factors.Databases)
	if err != nil {
		return nil, false, errors.Wrap(err, "failed to retrieve databases for role grant")
	}

	var celVarsList []map[string]any
	for _, database := range databases {
		celVars := maps.Clone(baseVars)
		if database.EffectiveEnvironmentID != nil {
			celVars[common.CELAttributeResourceEnvironmentID] = *database.EffectiveEnvironmentID
		} else {
			celVars[common.CELAttributeResourceEnvironmentID] = ""
		}
		celVarsList = append(celVarsList, celVars)
	}

	if len(celVarsList) == 0 {
		celVarsList = append(celVarsList, baseVars)
	}

	return celVarsList, true, nil
}

// buildCELVariablesForAccessGrant builds CEL variables for ACCESS_GRANT issues.
func buildCELVariablesForAccessGrant(ctx context.Context, stores *store.Store, issue *store.IssueMessage) ([]map[string]any, bool, error) {
	payload := issue.Payload
	if payload.AccessGrantId == "" {
		return nil, false, errors.New("access grant id not found in issue payload")
	}

	accessGrantID := payload.AccessGrantId
	accessGrant, err := stores.GetAccessGrant(ctx, &store.FindAccessGrantMessage{ID: &accessGrantID})
	if err != nil {
		return nil, false, errors.Wrapf(err, "failed to get access grant %s", accessGrantID)
	}
	if accessGrant == nil {
		return nil, false, errors.Errorf("access grant %s not found", accessGrantID)
	}
	celVarsList, err := buildCELVariablesForAccessGrantPayload(ctx, stores, issue.ProjectID, accessGrant.Payload)
	if err != nil {
		return nil, false, err
	}
	return celVarsList, true, nil
}

// EvaluateAccessGrantApproval returns the approval finding an access grant
// request gets, from the request itself, so the caller can decide before any row
// is written. Unlike the workflow, it skips the FEATURE_APPROVAL_WORKFLOW check:
// its caller requires FEATURE_JIT, which plan.yaml grants only with that feature.
func EvaluateAccessGrantApproval(ctx context.Context, stores *store.Store, project *store.ProjectMessage, grant *storepb.AccessGrantPayload) (*storepb.IssuePayloadApproval, storepb.RiskLevel, error) {
	finding := &storepb.IssuePayloadApproval{ApprovalFindingDone: true}
	approvalSetting, err := stores.GetWorkspaceApprovalSetting(ctx, project.Workspace)
	if err != nil {
		return nil, storepb.RiskLevel_RISK_LEVEL_UNSPECIFIED, errors.Wrap(err, "failed to get workspace approval setting")
	}
	celVarsList, err := buildCELVariablesForAccessGrantPayload(ctx, stores, project.ResourceID, grant)
	if err != nil {
		return nil, storepb.RiskLevel_RISK_LEVEL_UNSPECIFIED, errors.Wrap(err, "failed to build CEL variables for access grant")
	}
	finding.ApprovalTemplate, err = getApprovalTemplate(approvalSetting, storepb.WorkspaceApprovalSetting_Rule_REQUEST_ACCESS, celVarsList)
	if err != nil {
		return nil, storepb.RiskLevel_RISK_LEVEL_UNSPECIFIED, errors.Wrapf(err, "failed to get approval template for source: %v", storepb.WorkspaceApprovalSetting_Rule_REQUEST_ACCESS)
	}
	return finding, calculateRiskLevelFromCELVars(celVarsList), nil
}

// EvaluateRoleGrantApproval decides what a role request needs, before or after
// the issue that carries it is saved. It changes neither the issue nor the store.
func EvaluateRoleGrantApproval(ctx context.Context, stores *store.Store, licenseService *enterprise.LicenseService, project *store.ProjectMessage, issue *store.IssueMessage) (*storepb.IssuePayloadApproval, storepb.RiskLevel, error) {
	approvalSetting, err := stores.GetWorkspaceApprovalSetting(ctx, project.Workspace)
	if err != nil {
		return nil, storepb.RiskLevel_RISK_LEVEL_UNSPECIFIED, errors.Wrap(err, "failed to get workspace approval setting")
	}
	evaluated := *issue
	evaluated.Payload = proto.CloneOf(issue.Payload)
	evaluated.Payload.Approval = nil
	if err := evaluateApprovalTemplateForIssue(ctx, stores, licenseService, &evaluated, project, approvalSetting); err != nil {
		return nil, storepb.RiskLevel_RISK_LEVEL_UNSPECIFIED, err
	}
	if !evaluated.Payload.GetApproval().GetApprovalFindingDone() {
		return nil, storepb.RiskLevel_RISK_LEVEL_UNSPECIFIED, errors.New("the approval rules did not settle this role request")
	}
	return evaluated.Payload.Approval, evaluated.Payload.RiskLevel, nil
}

// buildCELVariablesForAccessGrantPayload emits one CEL variable map per target
// database, schema and table the query reads. A statement that does not parse
// yields one map per target, so rules on its engine, database or environment
// still evaluate.
func buildCELVariablesForAccessGrantPayload(ctx context.Context, stores *store.Store, projectID string, grant *storepb.AccessGrantPayload) ([]map[string]any, error) {
	baseVars := map[string]any{
		common.CELAttributeResourceProjectID: projectID,
		common.CELAttributeRequestUnmask:     grant.Unmask,
		common.CELAttributeRequestExport:     grant.Export,
	}

	targets := grant.Targets
	if len(targets) == 0 {
		return []map[string]any{baseVars}, nil
	}

	type databaseKey struct {
		instanceID   string
		databaseName string
	}
	type parsedTarget struct {
		name string
		key  databaseKey
	}
	parsedTargets := make([]parsedTarget, 0, len(targets))
	instanceTargets := make([]instanceTarget, 0, len(targets))
	requestedDatabases := make(map[databaseKey]bool, len(targets))
	for _, target := range targets {
		targetProjectID, instanceID, databaseName, err := common.GetDatabaseResourceName(target)
		if err != nil {
			return nil, errors.Wrapf(err, "failed to parse target %q", target)
		}
		if targetProjectID != nil && *targetProjectID != projectID {
			return nil, errors.Errorf("target %q does not belong to project %q", target, projectID)
		}
		key := databaseKey{instanceID: instanceID, databaseName: databaseName}
		parsedTargets = append(parsedTargets, parsedTarget{name: target, key: key})
		instanceTargets = append(instanceTargets, instanceTarget{projectID: targetProjectID, instanceID: instanceID})
		requestedDatabases[key] = true
	}

	instanceByID, err := getActiveTargetInstances(ctx, stores, instanceTargets)
	if err != nil {
		return nil, err
	}

	workspaceID := common.GetWorkspaceIDFromContext(ctx)
	databases, err := stores.ListDatabases(ctx, &store.FindDatabaseMessage{
		Workspace: workspaceID,
		ProjectID: &projectID,
	})
	if err != nil {
		return nil, errors.Wrapf(err, "failed to list databases for project %q", projectID)
	}
	databaseByKey := make(map[databaseKey]*store.DatabaseMessage, len(requestedDatabases))
	for _, database := range databases {
		key := databaseKey{instanceID: database.InstanceID, databaseName: database.DatabaseName}
		if requestedDatabases[key] {
			databaseByKey[key] = database
		}
	}

	resolvedTargets := make([]struct {
		name     string
		database *store.DatabaseMessage
	}, 0, len(parsedTargets))
	for _, target := range parsedTargets {
		database := databaseByKey[target.key]
		if database == nil {
			continue
		}
		if database.ResourceName() != target.name {
			return nil, errors.Errorf("database target %q is not canonical for its instance", target.name)
		}
		resolvedTargets = append(resolvedTargets, struct {
			name     string
			database *store.DatabaseMessage
		}{name: target.name, database: database})
	}

	statement := grant.Query
	var celVarsList []map[string]any

	for _, target := range resolvedTargets {
		database := target.database
		instance := instanceByID[database.InstanceID]
		engine := instance.Metadata.GetEngine()

		targetVars := maps.Clone(baseVars)
		targetVars[common.CELAttributeResourceInstanceID] = database.InstanceID
		targetVars[common.CELAttributeResourceDatabaseName] = database.DatabaseName
		targetVars[common.CELAttributeResourceDBEngine] = engine.String()
		if database.EffectiveEnvironmentID != nil {
			targetVars[common.CELAttributeResourceEnvironmentID] = *database.EffectiveEnvironmentID
		} else {
			targetVars[common.CELAttributeResourceEnvironmentID] = ""
		}

		// Extract referenced schemas/tables from the grant's query. On
		// failure (parser error, unsupported engine, empty query) we
		// emit one vars map without schema/table — rules keyed on
		// db_engine / database_name / env still get to evaluate.
		var resources []omnianalysis.ColumnResource
		if statement != "" {
			resources, err = export.GetResources(ctx, stores, instance, database.DatabaseName, statement)
			if err != nil {
				slog.Debug("failed to extract resources from access grant query; emitting target vars without schema/table",
					slog.String("target", target.name), slog.String("instance", database.InstanceID),
					log.BBError(err))
				resources = nil
			}
		}

		if len(resources) == 0 {
			celVarsList = append(celVarsList, targetVars)
			continue
		}

		for _, r := range resources {
			v := maps.Clone(targetVars)
			if r.Schema != "" {
				v[common.CELAttributeResourceSchemaName] = r.Schema
			}
			if r.Table != "" {
				v[common.CELAttributeResourceTableName] = r.Table
			}
			celVarsList = append(celVarsList, v)
		}
	}

	if len(celVarsList) == 0 {
		celVarsList = append(celVarsList, baseVars)
	}

	return celVarsList, nil
}

// getDatabasesForRoleGrant fetches database messages for the given database identifiers.
// Used exclusively by role grant approval flow to retrieve database information.
// Returns a deduplicated list of databases.
func getDatabasesForRoleGrant(ctx context.Context, stores *store.Store, projectID string, databaseIdentifiers []string) ([]*store.DatabaseMessage, error) {
	// Parse and deduplicate database identifiers
	type dbKey struct {
		instanceID   string
		databaseName string
	}
	requestedDBs := make(map[dbKey][]string)
	instanceTargets := make([]instanceTarget, 0, len(databaseIdentifiers))
	for _, identifier := range databaseIdentifiers {
		targetProjectID, instanceID, databaseName, err := common.GetDatabaseResourceName(identifier)
		if err != nil {
			return nil, err
		}
		if targetProjectID != nil && *targetProjectID != projectID {
			return nil, errors.Errorf("database target %q does not belong to project %q", identifier, projectID)
		}
		key := dbKey{instanceID: instanceID, databaseName: databaseName}
		requestedDBs[key] = append(requestedDBs[key], identifier)
		instanceTargets = append(instanceTargets, instanceTarget{projectID: targetProjectID, instanceID: instanceID})
	}
	if _, err := getActiveTargetInstances(ctx, stores, instanceTargets); err != nil {
		return nil, err
	}

	// Batch fetch all databases in the project
	allDatabases, err := stores.ListDatabases(ctx, &store.FindDatabaseMessage{
		Workspace: common.GetWorkspaceIDFromContext(ctx),
		ProjectID: &projectID,
	})
	if err != nil {
		return nil, errors.Wrapf(err, "failed to list databases for project %q", projectID)
	}

	// Filter to only requested databases
	var result []*store.DatabaseMessage
	for _, db := range allDatabases {
		key := dbKey{instanceID: db.InstanceID, databaseName: db.DatabaseName}
		if identifiers, ok := requestedDBs[key]; ok {
			for _, identifier := range identifiers {
				if db.ResourceName() != identifier {
					return nil, errors.Errorf("database target %q is not canonical for its instance", identifier)
				}
			}
			result = append(result, db)
		}
	}

	return result, nil
}

// getApprovalSourceFromPlan determines the approval rule source enum from the plan config.
// This is used after the risk layer removal to directly filter approval rules by source.
func getApprovalSourceFromPlan(config *storepb.PlanConfig) storepb.WorkspaceApprovalSetting_Rule_Source {
	for _, spec := range config.GetSpecs() {
		switch spec.Config.(type) {
		case *storepb.PlanConfig_Spec_CreateDatabaseConfig:
			return storepb.WorkspaceApprovalSetting_Rule_CREATE_DATABASE
		case *storepb.PlanConfig_Spec_ChangeDatabaseConfig:
			return storepb.WorkspaceApprovalSetting_Rule_CHANGE_DATABASE
		}
	}
	return storepb.WorkspaceApprovalSetting_Rule_SOURCE_UNSPECIFIED
}

// getApprovalSourceFromIssue determines the approval rule source enum from the issue type.
func getApprovalSourceFromIssue(ctx context.Context, stores *store.Store, issue *store.IssueMessage) (storepb.WorkspaceApprovalSetting_Rule_Source, error) {
	switch issue.Type {
	case storepb.Issue_ROLE_GRANT:
		return storepb.WorkspaceApprovalSetting_Rule_REQUEST_ROLE, nil
	case storepb.Issue_DATABASE_CHANGE:
		if issue.PlanUID == nil {
			return storepb.WorkspaceApprovalSetting_Rule_SOURCE_UNSPECIFIED, errors.Errorf("expected plan UID in issue %v", issue.UID)
		}
		plan, err := stores.GetPlan(ctx, &store.FindPlanMessage{ProjectID: issue.ProjectID, UID: issue.PlanUID})
		if err != nil {
			return storepb.WorkspaceApprovalSetting_Rule_SOURCE_UNSPECIFIED, errors.Wrapf(err, "failed to get plan %v", *issue.PlanUID)
		}
		if plan == nil {
			return storepb.WorkspaceApprovalSetting_Rule_SOURCE_UNSPECIFIED, errors.Errorf("plan %v not found", *issue.PlanUID)
		}
		return getApprovalSourceFromPlan(plan.Config), nil
	case storepb.Issue_ACCESS_GRANT:
		return storepb.WorkspaceApprovalSetting_Rule_REQUEST_ACCESS, nil
	default:
		return storepb.WorkspaceApprovalSetting_Rule_SOURCE_UNSPECIFIED, errors.Errorf("unknown issue type %v", issue.Type)
	}
}

// statementTypeKey covers both inputs statementTypesFromParser reads: the
// engine, because an issue's targets can span instances of different engines,
// and the sheet digest, which determines the statement text the caller loaded
// from it.
type statementTypeKey struct {
	engine      storepb.Engine
	sheetSHA256 string
}

// statementTypesFromParser classifies a sheet directly, for engines that never
// produce a SQL summary report. Returns nil when the engine has no statement-type
// handler, when the sheet does not parse, or when it is over the size guard,
// which leaves statement.sql_type absent for those engines exactly as before.
//
// The size guard mirrors the statement report check, which skips sheets over
// common.MaxSheetCheckSize; parsing runs on the approval path, so a sheet the
// report check declined to read must not be parsed here either.
func statementTypesFromParser(engine storepb.Engine, statement string) []storepb.StatementType {
	if statement == "" || len(statement) > common.MaxSheetCheckSize {
		return nil
	}
	statementTypes, err := parser.StatementTypes(engine, statement)
	if err != nil {
		return nil
	}
	return statementTypes
}

// changedTables returns the names of the tables a summary report changes and their
// total row count.
func changedTables(report *storepb.PlanCheckRunResult_Result_SqlSummaryReport) ([]string, int64) {
	var names []string
	var rows int64
	for _, db := range report.GetChangedResources().GetDatabases() {
		for _, sc := range db.GetSchemas() {
			for _, tb := range sc.GetTables() {
				rows += tb.GetTableRows()
				names = append(names, tb.Name)
			}
		}
	}
	return names, rows
}

// expandCELVars creates CEL variable maps for each combination of statement types and table names.
func expandCELVars(base map[string]any, statementTypes []storepb.StatementType, tableNames []string) []map[string]any {
	if len(statementTypes) == 0 {
		return []map[string]any{base}
	}

	// Use empty string as sentinel when no table names
	if len(tableNames) == 0 {
		tableNames = []string{""}
	}

	// A summary report stored by an earlier version holds one entry per
	// statement, so a sheet of N statements yields N identical activations for
	// the same type. Rule matching asks
	// whether ANY activation matches, so duplicates cannot change the answer,
	// and every rule is evaluated against every activation: a 2 MiB sheet of
	// short statements is tens of thousands of pointless evaluations per target.
	type activation struct {
		statementType storepb.StatementType
		tableName     string
	}
	seen := make(map[activation]bool, len(statementTypes))

	var result []map[string]any
	for _, statementType := range statementTypes {
		for _, tableName := range tableNames {
			key := activation{statementType: statementType, tableName: tableName}
			if seen[key] {
				continue
			}
			seen[key] = true

			vars := maps.Clone(base)
			vars[common.CELAttributeStatementSQLType] = statementType.String()
			if tableName != "" {
				vars[common.CELAttributeResourceTableName] = tableName
			}
			result = append(result, vars)
		}
	}
	return result
}

// collectStatementTypes extracts all statement types from CEL variables list.
func collectStatementTypes(celVarsList []map[string]any) []string {
	seen := make(map[string]bool)
	var result []string
	for _, vars := range celVarsList {
		if sqlType, ok := vars[common.CELAttributeStatementSQLType].(string); ok && sqlType != "" {
			if !seen[sqlType] {
				seen[sqlType] = true
				result = append(result, sqlType)
			}
		}
	}
	return result
}

// getApproversForRole returns the people who hold the role, for a notification
// to mention. On an error it still returns the people who resolved.
func getApproversForRole(ctx context.Context, stores *store.Store, projectID string, role string) ([]webhook.User, error) {
	people, err := activeRoleHolders(ctx, stores, projectID, role)
	approvers := make([]webhook.User, 0, len(people))
	for _, person := range people {
		approvers = append(approvers, webhook.User{
			Name:  person.Name,
			Email: person.Email,
			Phone: person.Phone,
		})
	}
	return approvers, err
}

// activeRoleHolders returns the people who hold the role in the project or
// workspace IAM policy. Service accounts and workload identities can approve but
// are not people; a deactivated account keeps its bindings but cannot sign in.
// After a failed member lookup it returns the people who resolved and the error.
func activeRoleHolders(ctx context.Context, stores *store.Store, projectID string, role string) ([]*store.UserMessage, error) {
	// Get project to determine workspace
	project, err := stores.GetProjectByResourceID(ctx, projectID)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get project")
	}
	if project == nil {
		return nil, errors.Errorf("project %s not found", projectID)
	}

	// Get project IAM policy
	projectIAM, err := stores.GetProjectIamPolicy(ctx, project.Workspace, projectID)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get project IAM policy")
	}

	// Get workspace IAM policy
	workspaceIAM, err := stores.GetWorkspaceIamPolicy(ctx, project.Workspace)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get workspace IAM policy")
	}

	// Get all users with the specified role
	users, lookupErr := utils.UsersByRoleInIAMPolicy(
		ctx,
		stores,
		project.Workspace,
		role,
		// TODO(ed): tmp hack
		// It's not allowed set AllUsers in the IAM, so will not break the new SaaS workflow.
		true,
		projectIAM.Policy,
		workspaceIAM.Policy,
	)

	people := make([]*store.UserMessage, 0, len(users))
	for _, user := range users {
		if user.Type != storepb.PrincipalType_END_USER || user.MemberDeleted {
			continue
		}
		people = append(people, user)
	}
	return people, lookupErr
}

// NotifyApprovalRequested sends the ISSUE_APPROVAL_REQUESTED webhook event for the next pending approval stage.
// It finds the next pending role, retrieves approvers for that role, and triggers the webhook.
// This should be called after:
// - Creating an issue with an approval template
// - Approving an issue stage (to notify next stage approvers)
// - Sending back an issue (to notify the current stage approvers again)
func NotifyApprovalRequested(ctx context.Context, stores *store.Store, webhookManager *webhook.Manager, issue *store.IssueMessage, project *store.ProjectMessage) {
	role := utils.FindNextPendingRole(issue.Payload.Approval)
	if role == "" {
		return
	}

	// Get issue creator as actor
	creatorAccount, err := stores.GetAccountByEmail(ctx, issue.CreatorEmail)
	if err != nil {
		slog.Warn("failed to get issue creator", log.BBError(err))
		return
	}

	// Get approvers for this role
	approvers, err := getApproversForRole(ctx, stores, issue.ProjectID, role)
	if err != nil {
		slog.Warn("failed to get every approver", log.BBError(err))
	}
	if !project.Setting.GetAllowLastPlanEditorApproval() && issue.Type == storepb.Issue_DATABASE_CHANGE && issue.PlanUID != nil {
		plan, err := stores.GetPlan(ctx, &store.FindPlanMessage{ProjectID: issue.ProjectID, UID: issue.PlanUID})
		if err != nil {
			slog.Warn("failed to get plan for approval notification", log.BBError(err))
		} else if plan == nil {
			slog.Warn("plan not found for approval notification", slog.Int64("plan_uid", *issue.PlanUID))
		} else {
			eligibleApprovers := approvers[:0]
			for _, approver := range approvers {
				if !strings.EqualFold(approver.Email, effectiveLastPlanEditor(plan)) {
					eligibleApprovers = append(eligibleApprovers, approver)
				}
			}
			approvers = eligibleApprovers
		}
	}

	// Trigger ISSUE_APPROVAL_REQUESTED webhook
	webhookManager.CreateEvent(ctx, &webhook.Event{
		Type:    storepb.Activity_ISSUE_APPROVAL_REQUESTED,
		Project: webhook.NewProject(project),
		ApprovalRequested: &webhook.EventIssueApprovalRequested{
			Creator: &webhook.User{
				Name:  creatorAccount.Name,
				Email: creatorAccount.Email,
				Phone: creatorAccount.Phone,
			},
			Issue:     webhook.NewIssue(issue),
			Approvers: approvers,
		},
	})
}

// UnapprovableStep is a remaining approval step that no person can approve.
type UnapprovableStep struct {
	// Position counts the steps of the approval flow from 1.
	Position int
	// Role is the role the step requires, e.g. "roles/projectOwner".
	Role string
	// CreatorHoldsRole is set when the issue's creator holds the role and the
	// project refuses self-approval.
	CreatorHoldsRole bool
}

// FindUnapprovableStep returns the first remaining step of the issue's approval
// flow that no active person can approve, or nil. People are found as approval
// notifications find them. One with no workspace binding still counts, since
// sign-in can add one (self-hosted login, workspace SSO).
func FindUnapprovableStep(ctx context.Context, stores *store.Store, workspace, issueName string) (*UnapprovableStep, error) {
	projectID, issueUID, err := common.GetProjectIDIssueUID(issueName)
	if err != nil {
		return nil, err
	}
	project, err := stores.GetProject(ctx, &store.FindProjectMessage{Workspace: workspace, ResourceID: &projectID})
	if err != nil {
		return nil, errors.Wrapf(err, "failed to get project %s", projectID)
	}
	if project == nil {
		return nil, errors.Errorf("project %s not found", projectID)
	}
	issue, err := stores.GetIssue(ctx, &store.FindIssueMessage{Workspace: workspace, ProjectIDs: []string{projectID}, UID: &issueUID})
	if err != nil {
		return nil, errors.Wrapf(err, "failed to get issue %s", issueName)
	}
	if issue == nil {
		return nil, errors.Errorf("issue %s not found", issueName)
	}
	approval := issue.Payload.GetApproval()
	roles := approval.GetApprovalTemplate().GetFlow().GetRoles()
	for i := len(approval.GetApprovers()); i < len(roles); i++ {
		people, err := activeRoleHolders(ctx, stores, projectID, roles[i])
		if err != nil {
			return nil, err
		}
		approvable, creatorHoldsRole := false, false
		for _, person := range people {
			if person.Email == issue.CreatorEmail {
				creatorHoldsRole = true
			}
			if !refusesSelfApproval(project, issue.CreatorEmail, person.Email) {
				approvable = true
			}
		}
		if approvable {
			continue
		}
		return &UnapprovableStep{Position: i + 1, Role: roles[i], CreatorHoldsRole: creatorHoldsRole}, nil
	}
	return nil, nil
}

// NotifyIssueApproved sends the ISSUE_APPROVED webhook event when all approval steps complete.
// It notifies the issue creator that their issue has been fully approved.
func NotifyIssueApproved(ctx context.Context, stores *store.Store, webhookManager *webhook.Manager, issue *store.IssueMessage, project *store.ProjectMessage, approver *store.UserMessage) {
	creatorAccount, err := stores.GetAccountByEmail(ctx, issue.CreatorEmail)
	if err != nil {
		slog.Warn("failed to get issue creator", log.BBError(err))
		return
	}
	if creatorAccount == nil {
		slog.Warn("issue creator account not found", slog.String("email", issue.CreatorEmail))
		return
	}

	webhookManager.CreateEvent(ctx, &webhook.Event{
		Type:    storepb.Activity_ISSUE_APPROVED,
		Project: webhook.NewProject(project),
		IssueApproved: &webhook.EventIssueApproved{
			Approver: &webhook.User{Name: approver.Name, Email: approver.Email, Phone: approver.Phone},
			Creator:  &webhook.User{Name: creatorAccount.Name, Email: creatorAccount.Email, Phone: creatorAccount.Phone},
			Issue:    webhook.NewIssue(issue),
		},
	})
}
