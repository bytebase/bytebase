package reviewrun

import (
	"context"
	"fmt"
	"strings"

	omnianalysis "github.com/bytebase/omni/analysis"
	metadatapb "github.com/bytebase/omni/metadata"
	"github.com/bytebase/omni/review"
	"github.com/pkg/errors"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/engines"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/parser"
	"github.com/bytebase/bytebase/backend/runner/plancheck"
	"github.com/bytebase/bytebase/backend/store"
)

// maxBackupSize is the largest SQL text prior backup can handle, the same
// bound the task executor enforces.
const maxBackupSize = common.MaxSheetCheckSize

// RuleExecutor evaluates the standard rules against the (spec, target) units
// of the issue's plan in the project's CI sample through omni's SQL Review V2
// contract: one Review call per (spec, engine), the caller resolving every
// input that needs the store and the engine deriving the findings.
type RuleExecutor struct {
	store *store.Store
	// reviewer finds an engine's omni review.
	reviewer func(storepb.Engine) (review.Reviewer, bool)
}

// NewRuleExecutor creates the standard-rule review executor.
func NewRuleExecutor(s *store.Store) *RuleExecutor {
	return &RuleExecutor{store: s, reviewer: parser.Capability[review.Reviewer]}
}

// ReviewsEngine reports whether the standard rule review covers the engine.
// An engine it does not cover has no standard rule review: a run skips its
// targets, and the plan checks keep V1's statement advice for it.
func ReviewsEngine(engine storepb.Engine) bool {
	_, ok := parser.Capability[review.Reviewer](engine)
	return ok
}

// review returns the rules' results before they become comments, so that the
// AI review's findings can join them. Collect-all, no fail-fast: every unit is
// attempted, failures aggregate into one message, and the results are
// returned only when every unit was evaluated.
func (e *RuleExecutor) review(ctx context.Context, projectID string, issueUID int64) ([]*ruleResult, error) {
	plan, project, err := loadReviewPlan(ctx, e.store, projectID, issueUID)
	if err != nil {
		return nil, err
	}
	policy, err := e.store.GetEffectiveReviewRulePolicy(ctx, project.Workspace, projectID)
	if err != nil {
		return nil, errors.Wrapf(err, "failed to get review rule policy")
	}
	// An empty policy is the standard rules switched off: they report no
	// finding, so the run resolves the ones they left. omni evaluates SYNTAX
	// whether or not it is listed, so it is not asked at all.
	if len(policy.GetRules()) == 0 {
		return nil, nil
	}

	databaseGroup, err := plancheck.GetDatabaseGroupForPlan(ctx, e.store, plan, nil)
	if err != nil {
		return nil, errors.Wrapf(err, "failed to get database group for plan")
	}
	checkTargets, err := plancheck.DeriveCheckTargets(ctx, e.store, project, plan, databaseGroup)
	if err != nil {
		return nil, errors.Wrapf(err, "failed to derive review targets")
	}

	resolver, err := e.newTargetResolver(ctx, project, checkTargets)
	if err != nil {
		return nil, err
	}
	var unitErrs []error
	var targets []*reviewTarget
	for _, checkTarget := range checkTargets {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		target, err := e.resolveReviewTarget(ctx, resolver, checkTarget)
		if errors.Is(err, errNoRuleReviewer) {
			continue
		}
		if err != nil {
			unitErrs = append(unitErrs, errors.Wrapf(err, "%s", checkTarget.Target))
			continue
		}
		targets = append(targets, target)
	}
	markOtherSpecs(targets)

	var results []*ruleResult
	sheets := make(map[string]string)
	for _, unit := range groupReviewUnits(reviewRules(policy), targets) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		sql, ok := sheets[unit.SheetSha256]
		if !ok {
			sheet, err := e.store.GetSheetFull(ctx, unit.SheetSha256)
			if err != nil {
				unitErrs = append(unitErrs, unit.failures(errors.Wrapf(err, "failed to get sheet"))...)
				continue
			}
			if sheet == nil {
				unitErrs = append(unitErrs, unit.failures(errors.Errorf("sheet %s not found", unit.SheetSha256))...)
				continue
			}
			sql = sheet.Statement
			sheets[unit.SheetSha256] = sql
		}
		inputs := make([]review.Target, 0, len(unit.Targets))
		for _, target := range unit.Targets {
			inputs = append(inputs, target.Input)
		}
		reviewer, _ := e.reviewer(unit.Engine)
		result, err := reviewer.Review(ctx, sql, unit.Options, inputs)
		if err != nil {
			unitErrs = append(unitErrs, unit.failures(err)...)
			continue
		}
		for _, failure := range result.Failures {
			if failure.Target < 0 || failure.Target >= len(unit.Targets) {
				unitErrs = append(unitErrs, errors.Wrapf(failure.Err, "target %d of spec %s", failure.Target, unit.SpecID))
				continue
			}
			unitErrs = append(unitErrs, errors.Wrapf(failure.Err, "%s", unit.Targets[failure.Target].Check.Target))
		}
		results = append(results, reviewResults(unit, sql, result)...)
	}
	if err := aggregateUnitErrors(len(checkTargets), unitErrs); err != nil {
		return nil, err
	}
	return results, nil
}

// failures reports one error per target of the unit, so the aggregate counts
// every database the failure kept from being reviewed.
func (u *reviewUnit) failures(err error) []error {
	errs := make([]error, 0, len(u.Targets))
	for _, target := range u.Targets {
		errs = append(errs, errors.Wrapf(err, "%s", target.Check.Target))
	}
	return errs
}

// errNoRuleReviewer marks a target whose engine has no standard rule review.
var errNoRuleReviewer = errors.New("the engine has no standard rule reviewer")

// errMetadataNotSynced marks a database whose schema Bytebase has not synced,
// so no reviewer can read it.
var errMetadataNotSynced = errors.New("metadata not synced")

// targetResolver holds the instances and databases of a run's targets.
type targetResolver struct {
	project *store.ProjectMessage
	resolve func(target string) (*store.InstanceMessage, *store.DatabaseMessage, error)
	// backupDatabases holds the backup databases of the instances that have one.
	backupDatabases map[store.DatabaseKey]bool
}

func (e *RuleExecutor) newTargetResolver(ctx context.Context, project *store.ProjectMessage, checkTargets []*plancheck.CheckTarget) (*targetResolver, error) {
	names := make([]string, 0, len(checkTargets))
	for _, checkTarget := range checkTargets {
		names = append(names, checkTarget.Target)
	}
	resolve, err := plancheck.NewDatabaseTargetResolver(ctx, e.store, project, names)
	if err != nil {
		return nil, err
	}

	resolver := &targetResolver{project: project, resolve: resolve, backupDatabases: map[store.DatabaseKey]bool{}}
	keys := []store.DatabaseKey{}
	for _, name := range names {
		instance, _, err := resolve(name)
		if err != nil {
			// The review of the target reports it.
			continue
		}
		keys = append(keys, store.DatabaseKey{InstanceID: instance.ResourceID, DatabaseName: engines.BackupDatabaseName(instance.Metadata.GetEngine())})
	}
	backupDatabases, err := e.store.ListDatabases(ctx, &store.FindDatabaseMessage{Workspace: project.Workspace, Keys: &keys})
	if err != nil {
		return nil, errors.Wrap(err, "failed to look up backup databases")
	}
	for _, database := range backupDatabases {
		resolver.backupDatabases[store.DatabaseKey{InstanceID: database.InstanceID, DatabaseName: database.DatabaseName}] = true
	}
	return resolver, nil
}

// resolveReviewTarget gathers the inputs the engine cannot derive from the
// SQL: the synced schema, and the instance facts the review contract lists.
// A database whose schema is not synced cannot be reviewed. A target on an
// engine with no reviewer returns errNoRuleReviewer before its schema is read.
func (e *RuleExecutor) resolveReviewTarget(ctx context.Context, resolver *targetResolver, checkTarget *plancheck.CheckTarget) (*reviewTarget, error) {
	instance, database, err := resolver.resolve(checkTarget.Target)
	if err != nil {
		return nil, err
	}
	engine := instance.Metadata.GetEngine()
	if _, ok := e.reviewer(engine); !ok {
		return nil, errNoRuleReviewer
	}
	dbSchema, err := e.store.GetDBSchema(ctx, &store.FindDBSchemaMessage{
		Workspace:    instance.Workspace,
		InstanceID:   database.InstanceID,
		DatabaseName: database.DatabaseName,
	})
	if err != nil {
		return nil, errors.Wrapf(err, "failed to get database schema")
	}
	if dbSchema == nil || dbSchema.GetProto() == nil {
		return nil, errMetadataNotSynced
	}
	schema := dbSchema.GetProto()

	return &reviewTarget{
		Check:  checkTarget,
		Engine: engine,
		Input: review.Target{
			Schema:               schema,
			BackupDatabaseExists: backupDatabaseExists(instance, schema, resolver.backupDatabases),
			SessionUser:          plancheck.SessionUser(resolver.project, instance, schema.GetOwner()),
			LowerCaseTableNames:  int(instance.Metadata.GetMysqlLowerCaseTableNames()),
			ForeignKeyChecks:     foreignKeyChecks(instance.Metadata),
			DefaultSchema:        schema.GetDefaultSchema(),
			EngineVersion:        instance.Metadata.GetVersion(),
		},
	}, nil
}

// foreignKeyChecks is the instance's foreign_key_checks as its last sync read
// it, unknown when no sync has recorded it.
func foreignKeyChecks(instance *storepb.Instance) review.Switch {
	if instance.MysqlForeignKeyChecks == nil {
		return review.SwitchUnknown
	}
	if instance.GetMysqlForeignKeyChecks() {
		return review.SwitchOn
	}
	return review.SwitchOff
}

// backupDatabaseExists reports whether the engine's backup location is in
// place, as the schema syncer decides it.
func backupDatabaseExists(instance *store.InstanceMessage, schema *metadatapb.DatabaseSchemaMetadata, backupDatabases map[store.DatabaseKey]bool) bool {
	engine := instance.Metadata.GetEngine()
	if _, ok := parser.Capability[omnianalysis.BackupGenerator](engine); !ok {
		return false
	}
	name := engines.BackupDatabaseName(engine)
	if location, _ := engines.PriorBackup(engine); location == engines.BackupInSchema {
		for _, s := range schema.GetSchemas() {
			if s.GetName() == name {
				return true
			}
		}
		return false
	}
	return backupDatabases[store.DatabaseKey{InstanceID: instance.ResourceID, DatabaseName: name}]
}

// unitErrors is the failures of a run's units as one error. It unwraps to
// each of them, so the kind of failure stays readable through it.
type unitErrors struct {
	total int
	errs  []error
}

// Error folds the failures into one message, e.g. "2 of 5 review units
// failed: instances/prod/databases/db1: ...; instances/prod/databases/db2:
// ... (+1 more)".
func (e *unitErrors) Error() string {
	const maxDetailed = 3
	details := make([]string, 0, maxDetailed)
	for i, err := range e.errs {
		if i >= maxDetailed {
			break
		}
		details = append(details, err.Error())
	}
	suffix := ""
	if len(e.errs) > maxDetailed {
		suffix = fmt.Sprintf(" (+%d more)", len(e.errs)-maxDetailed)
	}
	return fmt.Sprintf("%d of %d review units failed: %s%s", len(e.errs), e.total, strings.Join(details, "; "), suffix)
}

func (e *unitErrors) Unwrap() []error {
	return e.errs
}

// aggregateUnitErrors folds per-unit failures into one error, or nil when
// there is none.
func aggregateUnitErrors(total int, unitErrs []error) error {
	if len(unitErrs) == 0 {
		return nil
	}
	return &unitErrors{total: total, errs: unitErrs}
}
