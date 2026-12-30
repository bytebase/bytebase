package v1

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"connectrpc.com/connect/v2"
	"github.com/google/uuid"
	"github.com/pkg/errors"

	omnianalysis "github.com/bytebase/omni/analysis"
	odriver "github.com/bytebase/omni/driver"
	"github.com/bytebase/omni/v1review"
	"github.com/bytebase/omni/v1review/code"

	"google.golang.org/protobuf/proto"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/engines"
	"github.com/bytebase/bytebase/backend/common/log"
	"github.com/bytebase/bytebase/backend/component/review"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/plugin/ai"
	"github.com/bytebase/bytebase/backend/plugin/db"
	"github.com/bytebase/bytebase/backend/plugin/parser"
	"github.com/bytebase/bytebase/backend/runner/plancheck"
	"github.com/bytebase/bytebase/backend/store"
	"github.com/bytebase/bytebase/backend/utils"
)

// CheckRelease checks the release files against every target database.
func (s *ReleaseService) CheckRelease(ctx context.Context, req *v1pb.CheckReleaseRequest) (*v1pb.CheckReleaseResponse, error) {
	request := req
	workspaceID := common.GetWorkspaceIDFromContext(ctx)
	projectID, err := common.GetProjectID(request.Parent)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}
	project, err := s.store.GetProject(ctx, &store.FindProjectMessage{
		Workspace:   workspaceID,
		ResourceID:  &projectID,
		ShowDeleted: true,
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err.Error()).WithCause(err)
	}
	if project == nil {
		return nil, connect.Errorf(connect.CodeNotFound, "project %q not found", projectID)
	}
	if project.Deleted {
		return nil, connect.Errorf(connect.CodeFailedPrecondition, "project %q is archived", projectID)
	}

	release := request.Release
	if release == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, "release is required")
	}
	if release.Type != v1pb.Release_DECLARATIVE && release.Type != v1pb.Release_VERSIONED {
		return nil, connect.Errorf(connect.CodeInvalidArgument, "unexpected release type %q", release.Type)
	}
	if err := validateVCSProviderUser(request.VcsUser); err != nil {
		return nil, err
	}
	if len(request.Targets) == 0 {
		return nil, connect.NewError(connect.CodeInvalidArgument, "targets cannot be empty")
	}

	databases, err := s.listReleaseTargets(ctx, projectID, request.Targets)
	if err != nil {
		return nil, err
	}
	if size := int(project.Setting.GetCiSamplingSize()); size > 0 && len(databases) > size {
		databases = databases[:size]
	}

	files, err := validateAndSanitizeReleaseFiles(release.Files, release.Type)
	if err != nil {
		return nil, connect.Errorf(connect.CodeInvalidArgument, "invalid release files: %v", err).WithCause(err)
	}
	if err := loadReleaseFileStatements(ctx, s.store, projectID, files); err != nil {
		return nil, err
	}

	if err := s.touchVCSProviderUser(ctx, workspaceID, request.VcsUser); err != nil {
		return nil, err
	}

	instances, err := listDatabaseInstances(ctx, s.store, databases)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err.Error()).WithCause(err)
	}
	usage := ai.Usage{
		Recorder:  s.usageRecorder,
		Workspace: workspaceID,
		Actor:     aiUsageActor(ctx),
		ProjectID: projectID,
		Feature:   storepb.AIUsage_RELEASE_CHECK,
		Session:   uuid.NewString(),
	}
	results := &releaseCheckResults{response: &v1pb.CheckReleaseResponse{}}
	for _, database := range databases {
		instance := instances[database.InstanceID]
		if release.Type == v1pb.Release_DECLARATIVE {
			err = s.checkDeclarativeFiles(ctx, instance, database, files, request.CustomRules, usage, results)
		} else {
			err = s.checkVersionedFiles(ctx, project, instance, database, files, request.CustomRules, usage, results)
		}
		if err != nil {
			return nil, connect.Errorf(connect.CodeInternal, "failed to check release on %s: %v", database.ResourceName(), err).WithCause(err)
		}
		if results.full() {
			break
		}
	}
	return results.response, nil
}

// listReleaseTargets returns the databases the targets name, with each database
// group replaced by its databases.
func (s *ReleaseService) listReleaseTargets(ctx context.Context, projectID string, targets []string) ([]*store.DatabaseMessage, error) {
	databaseByKey, err := listDatabasesByName(ctx, s.store, targets, false /* showDeleted */)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err.Error()).WithCause(err)
	}

	var databases []*store.DatabaseMessage
	for _, target := range targets {
		if targetProjectID, instanceID, databaseName, err := common.GetDatabaseResourceName(target); err == nil {
			if targetProjectID != nil && *targetProjectID != projectID {
				return nil, connect.Errorf(connect.CodeInvalidArgument, "database target %q does not belong to project %q", target, projectID)
			}
			database := databaseByKey[store.DatabaseKey{InstanceID: instanceID, DatabaseName: databaseName}]
			// One error for a database that is missing, in another project, or not under its
			// canonical name: a distinct one would reveal what another project holds.
			if database == nil || database.ProjectID != projectID || database.ResourceName() != target {
				return nil, connect.Errorf(connect.CodeNotFound, "database %v not found", target)
			}
			databases = append(databases, database)
			continue
		}

		if targetProjectID, groupID, err := common.GetProjectIDDatabaseGroupID(target); err == nil {
			if targetProjectID != projectID {
				return nil, connect.Errorf(connect.CodeInvalidArgument, "database group target %q does not belong to project %q", target, projectID)
			}
			groupDatabases, err := s.listGroupDatabases(ctx, projectID, groupID)
			if err != nil {
				return nil, err
			}
			databases = append(databases, groupDatabases...)
			continue
		}

		return nil, connect.Errorf(connect.CodeInvalidArgument, "unsupported target %q", target)
	}
	return databases, nil
}

func (s *ReleaseService) listGroupDatabases(ctx context.Context, projectID, groupID string) ([]*store.DatabaseMessage, error) {
	group, err := s.store.GetDatabaseGroup(ctx, &store.FindDatabaseGroupMessage{
		ProjectIDs: []string{projectID},
		ResourceID: &groupID,
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err.Error()).WithCause(err)
	}
	if group == nil {
		return nil, connect.Errorf(connect.CodeNotFound, "database group %q not found", groupID)
	}
	databases, err := s.store.ListDatabases(ctx, &store.FindDatabaseMessage{
		Workspace: common.GetWorkspaceIDFromContext(ctx),
		ProjectID: &projectID,
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err.Error()).WithCause(err)
	}
	return utils.GetMatchedDatabasesInDatabaseGroup(ctx, group, databases)
}

// loadReleaseFileStatements sets the Statement of the files that reference a
// sheet. The read is scoped to the project, so a sheet the project does not
// reference is not found.
func loadReleaseFileStatements(ctx context.Context, s *store.Store, projectID string, files []*v1pb.Release_File) error {
	var sha256s []string
	for _, file := range files {
		if file.Sheet != "" {
			sha256s = append(sha256s, file.SheetSha256)
		}
	}
	if len(sha256s) == 0 {
		return nil
	}
	sheets, err := s.GetSheetsForProject(ctx, projectID, sha256s, true /* raw */)
	if err != nil {
		return connect.Errorf(connect.CodeInternal, "failed to get sheets: %v", err).WithCause(err)
	}
	for _, file := range files {
		if file.Sheet == "" {
			continue
		}
		sheet, ok := sheets[file.SheetSha256]
		if !ok {
			return connect.Errorf(connect.CodeNotFound, "sheet %q not found", file.Sheet)
		}
		file.Statement = []byte(sheet.Statement)
	}
	return nil
}

// releaseCheckResults collects the results of a release check, which stops once they are full.
type releaseCheckResults struct {
	response              *v1pb.CheckReleaseResponse
	errorCount, warnCount int
}

func (r *releaseCheckResults) add(result *v1pb.CheckReleaseResponse_CheckResult) {
	r.response.Results = append(r.response.Results, result)
	r.response.AffectedRows = common.AddRows(r.response.AffectedRows, result.AffectedRows)
	r.response.RiskLevel = max(r.response.RiskLevel, result.RiskLevel)
	for _, advice := range result.Advices {
		switch advice.Status {
		case v1pb.Advice_ERROR:
			r.errorCount++
		case v1pb.Advice_WARNING:
			r.warnCount++
		default:
		}
	}
}

// full reports whether there are enough errors and enough warnings to stop the check.
func (r *releaseCheckResults) full() bool {
	return r.errorCount >= common.MaximumAdvicePerStatus && r.warnCount >= common.MaximumAdvicePerStatus
}

// checkVersionedFiles checks the files that are not applied to the database
// yet, and warns about the applied files whose content has changed since.
func (s *ReleaseService) checkVersionedFiles(ctx context.Context, project *store.ProjectMessage, instance *store.InstanceMessage, database *store.DatabaseMessage, files []*v1pb.Release_File, customRules string, usage ai.Usage, results *releaseCheckResults) error {
	workspaceID := common.GetWorkspaceIDFromContext(ctx)
	schema, err := s.store.GetDBSchema(ctx, &store.FindDBSchemaMessage{
		Workspace:    workspaceID,
		InstanceID:   database.InstanceID,
		DatabaseName: database.DatabaseName,
	})
	if err != nil {
		return errors.Wrap(err, "failed to get database schema")
	}
	if schema == nil {
		return errors.New("database schema not found")
	}

	var versions []string
	for _, file := range files {
		versions = append(versions, file.Version)
	}
	revisions, err := s.store.ListRevisions(ctx, &store.FindRevisionMessage{
		InstanceID:   database.InstanceID,
		DatabaseName: &database.DatabaseName,
		Type:         new(storepb.SchemaChangeType_VERSIONED),
		Versions:     &versions,
	})
	if err != nil {
		return errors.Wrap(err, "failed to list revisions")
	}
	appliedSha256 := map[string]string{}
	for _, revision := range revisions {
		appliedSha256[revision.Version] = revision.Payload.SheetSha256
	}
	var unappliedFiles []*v1pb.Release_File
	for _, file := range files {
		if _, ok := appliedSha256[file.Version]; !ok {
			unappliedFiles = append(unappliedFiles, file)
		}
	}

	// Without a review config, the review still runs the builtin rules.
	reviewConfig, err := s.store.GetReviewConfigForDatabase(ctx, workspaceID, database)
	if err != nil && common.ErrorCode(err) != common.NotFound {
		return errors.Wrap(err, "failed to get SQL review config")
	}
	checker := &versionedFileChecker{
		instance:    instance,
		database:    database,
		schema:      schema,
		reviewRules: reviewConfig.GetSqlReviewRules(),
		aiAdvices:   s.lintReleaseFiles(ctx, database, unappliedFiles, customRules, usage),
	}
	engine := instance.Metadata.GetEngine()
	_, hasReviewer := parser.Capability[v1review.Reviewer](engine)
	needsDriver := hasReviewer || engines.Supports(engine, engines.StatementReport)
	if needsDriver && len(unappliedFiles) > 0 {
		checker.driver, checker.driverErr = s.dbFactory.GetAdminDatabaseDriver(ctx, instance, database, db.ConnectionContext{
			// A live rule's probe switches to the database owner inside the driver, so the
			// driver, not only the review context, must know the project is in tenant mode.
			TenantMode: project.Setting.GetPostgresDatabaseTenantMode(),
		})
		if checker.driverErr == nil {
			defer checker.driver.Close(ctx)
		}
	}
	prober, _ := db.As[odriver.Prober](checker.driver)
	// The review applies each file to the final schema, so that one is a copy.
	finalSchema := store.NewDatabaseMetadata(proto.CloneOf(schema.GetProto()), nil, nil, engine, store.IsObjectCaseSensitive(instance))
	checker.reviewContext = plancheck.ReviewContext(s.store, project, instance, database, schema, finalSchema, prober)

	for _, file := range files {
		result := &v1pb.CheckReleaseResponse_CheckResult{File: file.Path, Target: database.ResourceName()}
		if sha256, ok := appliedSha256[file.Version]; ok {
			if sha256 == file.SheetSha256 {
				continue
			}
			result.Advices = []*v1pb.Advice{{
				Status:  v1pb.Advice_WARNING,
				Code:    int32(code.Internal),
				Title:   "Applied file has been modified",
				Content: fmt.Sprintf("The file %q with version %q has already been applied to the database, but its content has been modified. Applied SHA256: %s, Release SHA256: %s", file.Path, file.Version, sha256, file.SheetSha256),
			}}
		} else if err := checker.check(ctx, file, result); err != nil {
			result.Advices = []*v1pb.Advice{{
				Status:  v1pb.Advice_ERROR,
				Code:    int32(code.Internal),
				Title:   "Failed to check",
				Content: err.Error(),
			}}
		}
		results.add(result)
		if results.full() {
			return nil
		}
	}
	return nil
}

// versionedFileChecker checks versioned files, in order, against one database.
type versionedFileChecker struct {
	instance *store.InstanceMessage
	database *store.DatabaseMessage
	schema   *store.DatabaseMetadata
	// driver is shared by the files, and nil for an engine whose checks need none.
	// If it failed to open, driverErr fails each file that needs it.
	driver        db.Driver
	driverErr     error
	reviewContext parser.Context
	reviewRules   []*storepb.SQLReviewRule
	// aiAdvices is keyed by file path.
	aiAdvices map[string][]*v1pb.Advice
}

// check fills result with the file's risk level, affected rows and advices.
func (c *versionedFileChecker) check(ctx context.Context, file *v1pb.Release_File, result *v1pb.CheckReleaseResponse_CheckResult) error {
	engine := c.instance.Metadata.GetEngine()
	statement := string(file.Statement)
	if engines.Supports(engine, engines.SyntaxCheck) {
		if _, advices := parser.StatementsForChecks(engine, statement); len(advices) > 0 {
			result.Advices = convertParserAdvices(advices)
			return nil
		}
	}

	if c.driverErr != nil {
		return errors.Wrap(c.driverErr, "failed to get SQL summary report")
	}
	report, estimateWarning, err := plancheck.GetSQLSummaryReport(ctx, c.instance, c.database, c.schema, c.driver, statement)
	if err != nil {
		return errors.Wrap(err, "failed to get SQL summary report")
	}
	if report != nil {
		result.AffectedRows = report.AffectedRows
		var types []string
		for _, statementType := range report.StatementTypes {
			types = append(types, statementType.String())
		}
		result.RiskLevel = convertToIssueRiskLevel(review.GetRiskLevelFromStatementTypes(types))
	}
	if estimateWarning != "" {
		result.Advices = append(result.Advices, &v1pb.Advice{
			Status:  v1pb.Advice_WARNING,
			Code:    int32(code.StatementExplainQueryFailed),
			Title:   plancheck.AffectedRowsEstimateIncompleteTitle,
			Content: estimateWarning,
		})
	}

	if !plancheck.SQLReviewed(engine) {
		notReviewed := plancheck.NotReviewedResult(engine)
		result.Advices = append(result.Advices, &v1pb.Advice{
			Status: v1pb.Advice_SUCCESS,
			Code:   notReviewed.Code,
			Title:  notReviewed.Title,
		})
	} else {
		advices, err := parser.SQLReviewCheck(ctx, statement, c.reviewRules, c.reviewContext)
		if err != nil {
			return errors.Wrap(err, "failed to check SQL review")
		}
		result.Advices = append(result.Advices, convertParserAdvices(advices)...)
	}
	result.Advices = append(result.Advices, c.aiAdvices[file.Path]...)
	return nil
}

// checkDeclarativeFiles checks the files, which together declare the whole
// schema of the database. Only files with advices get a result.
func (s *ReleaseService) checkDeclarativeFiles(ctx context.Context, instance *store.InstanceMessage, database *store.DatabaseMessage, files []*v1pb.Release_File, customRules string, usage ai.Usage, results *releaseCheckResults) error {
	revisions, err := s.store.ListRevisions(ctx, &store.FindRevisionMessage{
		InstanceID:   database.InstanceID,
		DatabaseName: &database.DatabaseName,
		Type:         new(storepb.SchemaChangeType_DECLARATIVE),
		Limit:        new(1),
	})
	if err != nil {
		return errors.Wrap(err, "failed to list revisions")
	}
	if len(revisions) > 0 {
		applied := revisions[0].Version
		appliedVersion, err := parseVersion(applied)
		if err != nil {
			return err
		}
		for _, file := range files {
			version, err := parseVersion(file.Version)
			if err != nil {
				return err
			}
			if slices.Compare(version, appliedVersion) <= 0 {
				results.add(&v1pb.CheckReleaseResponse_CheckResult{
					File:   file.Path,
					Target: database.ResourceName(),
					Advices: []*v1pb.Advice{{
						Status:  v1pb.Advice_WARNING,
						Code:    int32(code.Internal),
						Title:   "Applied file has been modified",
						Content: fmt.Sprintf("The file %q has version %q, but there is an equal or higher version %q applied", file.Path, file.Version, applied),
					}},
				})
				if results.full() {
					return nil
				}
			}
		}
	}

	engine := instance.Metadata.GetEngine()
	var targetSDL strings.Builder
	var sdlFiles []omnianalysis.SDLFile
	for _, file := range files {
		targetSDL.Write(file.Statement)
		targetSDL.WriteString("\n\n")
		sdlFiles = append(sdlFiles, omnianalysis.SDLFile{Path: file.Path, Text: string(file.Statement)})
	}
	syntaxAdvices := releaseSyntaxAdvices(engine, files)
	sdlAdvices := parser.CheckSDL(engine, sdlFiles)
	if sdlAdvices == nil {
		sdlAdvices = make([][]*storepb.Advice, len(files))
	} else if !slices.ContainsFunc(sdlAdvices[0], func(advice *storepb.Advice) bool { return advice.Code == int32(code.StatementDisallowedInSDL) }) {
		schema, err := s.store.GetDBSchema(ctx, &store.FindDBSchemaMessage{
			Workspace:    common.GetWorkspaceIDFromContext(ctx),
			InstanceID:   database.InstanceID,
			DatabaseName: database.DatabaseName,
		})
		if err != nil {
			return errors.Wrap(err, "failed to get database schema")
		}
		// The DROP warnings are about the whole migration, so they go to the first file.
		sdlAdvices[0] = append(sdlAdvices[0], releaseSDLDropAdvices(engine, targetSDL.String(), syntaxAdvices, schema, instance.Metadata.GetVersion())...)
	}
	aiAdvices := s.lintReleaseFiles(ctx, database, files, customRules, usage)

	for i, file := range files {
		advices := syntaxAdvices[i]
		if len(advices) == 0 {
			advices = sdlAdvices[i]
		}
		result := &v1pb.CheckReleaseResponse_CheckResult{
			File:    file.Path,
			Target:  database.ResourceName(),
			Advices: append(convertParserAdvices(advices), aiAdvices[file.Path]...),
		}
		if len(result.Advices) == 0 {
			continue
		}
		results.add(result)
		if results.full() {
			return nil
		}
	}
	return nil
}

// releaseSyntaxAdvices returns each file's syntax errors, none for an engine
// without a syntax check.
func releaseSyntaxAdvices(engine storepb.Engine, files []*v1pb.Release_File) [][]*storepb.Advice {
	advices := make([][]*storepb.Advice, len(files))
	if !engines.Supports(engine, engines.SyntaxCheck) {
		return advices
	}
	texter, hasTexter := parser.Capability[omnianalysis.SDLParseTexter](engine)
	for i, file := range files {
		statement := string(file.Statement)
		if hasTexter {
			statement = texter.SDLParseText(statement)
		}
		_, advices[i] = parser.StatementsForChecks(engine, statement)
	}
	return advices
}

// releaseSDLDropAdvices warns about the data a declarative release would drop
// from current. It adds nothing when a file has a syntax error, since that
// error is already reported, and reports a schema change it cannot compute as
// an error because rollout computes the same migration and would fail.
func releaseSDLDropAdvices(engine storepb.Engine, targetSDL string, syntaxAdvices [][]*storepb.Advice, current *store.DatabaseMetadata, engineVersion string) []*storepb.Advice {
	if slices.ContainsFunc(syntaxAdvices, func(advices []*storepb.Advice) bool { return len(advices) > 0 }) {
		return nil
	}
	if current == nil {
		return []*storepb.Advice{{
			Status:  storepb.Advice_WARNING,
			Code:    int32(code.Internal),
			Title:   "DROP check skipped",
			Content: "Bytebase has not synced this database yet. Sync it, then run the check again.",
		}}
	}
	advices, err := parser.SDLDropAdvices(engine, targetSDL, current, engineVersion)
	if err != nil {
		return []*storepb.Advice{{
			Status:  storepb.Advice_ERROR,
			Code:    int32(code.Internal),
			Title:   "Schema change cannot be computed",
			Content: "Bytebase cannot compute the schema change for this release, so its rollout would fail: " + err.Error(),
		}}
	}
	return advices
}

// lintReleaseFiles returns the AI-powered lint's advices by file path. A
// failed lint is only logged.
func (s *ReleaseService) lintReleaseFiles(ctx context.Context, database *store.DatabaseMessage, files []*v1pb.Release_File, customRules string, usage ai.Usage) map[string][]*v1pb.Advice {
	var schemas []fileSchema
	for _, file := range files {
		schemas = append(schemas, fileSchema{Path: file.Path, Content: string(file.Statement)})
	}
	advices, err := s.runAIPoweredLintBatch(ctx, schemas, customRules, usage)
	if err != nil {
		slog.Error("failed to run AI lint on release files", slog.String("database", database.ResourceName()), log.BBError(err))
	}
	return advices
}

func convertParserAdvices(advices []*storepb.Advice) []*v1pb.Advice {
	var converted []*v1pb.Advice
	for _, advice := range advices {
		v1Advice := convertToV1Advice(advice)
		v1Advice.RuleType = v1pb.Advice_PARSER_BASED
		converted = append(converted, v1Advice)
	}
	return converted
}

const maxVCSProviderUserFieldLength = 256

func validateVCSProviderUser(vcsUser *v1pb.VCSUser) error {
	if vcsUser == nil {
		return nil
	}
	if vcsUser.VcsType == v1pb.VCSType_VCS_TYPE_UNSPECIFIED {
		return connect.NewError(connect.CodeInvalidArgument, "vcs_user.vcs_type is required")
	}
	if _, ok := v1pb.VCSType_name[int32(vcsUser.VcsType)]; !ok {
		return connect.Errorf(connect.CodeInvalidArgument, "vcs_user.vcs_type %d is invalid", vcsUser.VcsType)
	}
	if vcsUser.UserId == "" {
		return connect.NewError(connect.CodeInvalidArgument, "vcs_user.user_id is required")
	}
	if utf8.RuneCountInString(vcsUser.UserId) > maxVCSProviderUserFieldLength {
		return connect.Errorf(connect.CodeInvalidArgument, "vcs_user.user_id exceeds maximum length %d", maxVCSProviderUserFieldLength)
	}
	for _, field := range []struct{ name, value string }{
		{"user_id", vcsUser.UserId},
		{"user_name", vcsUser.UserName},
		{"display_name", vcsUser.DisplayName},
	} {
		if strings.ContainsFunc(field.value, unicode.IsControl) {
			return connect.Errorf(connect.CodeInvalidArgument, "vcs_user.%s contains control characters", field.name)
		}
	}
	return nil
}

// touchVCSProviderUser records the VCS user as active. It fails when a new
// user would exceed the license's user limit.
func (s *ReleaseService) touchVCSProviderUser(ctx context.Context, workspaceID string, vcsUser *v1pb.VCSUser) error {
	if vcsUser == nil {
		return nil
	}
	userName, _ := common.TruncateString(vcsUser.UserName, maxVCSProviderUserFieldLength)
	displayName, _ := common.TruncateString(vcsUser.DisplayName, maxVCSProviderUserFieldLength)
	ok, err := s.store.TouchVCSProviderUser(ctx, workspaceID, &store.VCSProviderUserMessage{
		VCSType: vcsUser.VcsType,
		UserID:  vcsUser.UserId,
		Payload: &storepb.VCSProviderUserPayload{UserName: userName, DisplayName: displayName},
	}, vcsProviderUserActiveWindow)
	if err != nil {
		if mapped := capacityError(err); mapped != nil {
			return mapped
		}
		return connect.Errorf(connect.CodeInternal, "failed to touch VCS provider user: %v", err).WithCause(err)
	}
	if !ok {
		return connect.Errorf(connect.CodeResourceExhausted, "new VCS user would exceed the license user limit; increase the license user limit or wait for inactive VCS users to age out of the %d-day window", vcsProviderUserActiveWindowDays)
	}
	return nil
}
