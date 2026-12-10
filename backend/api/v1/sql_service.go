package v1

import (
	"context"
	"io"
	"math"
	"slices"
	"strings"
	"time"

	"log/slog"

	"connectrpc.com/connect"
	omnianalysis "github.com/bytebase/omni/analysis"
	odriver "github.com/bytebase/omni/driver"
	"github.com/bytebase/omni/v1review/code"
	"github.com/pkg/errors"
	"google.golang.org/protobuf/types/known/durationpb"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/engines"
	"github.com/bytebase/bytebase/backend/common/log"
	"github.com/bytebase/bytebase/backend/component/dbfactory"
	"github.com/bytebase/bytebase/backend/component/iam"
	"github.com/bytebase/bytebase/backend/component/query"
	"github.com/bytebase/bytebase/backend/enterprise"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/generated-go/v1/v1connect"
	"github.com/bytebase/bytebase/backend/plugin/db"
	"github.com/bytebase/bytebase/backend/plugin/db/drivers"
	"github.com/bytebase/bytebase/backend/plugin/parser"
	"github.com/bytebase/bytebase/backend/plugin/sharepoint"
	"github.com/bytebase/bytebase/backend/runner/schemasync"
	"github.com/bytebase/bytebase/backend/store"
	"github.com/bytebase/bytebase/backend/utils"
)

// SQLService is the service for SQL.
type SQLService struct {
	v1connect.UnimplementedSQLServiceHandler
	store          *store.Store
	schemaSyncer   *schemasync.Syncer
	dbFactory      *dbfactory.DBFactory
	licenseService *enterprise.LicenseService
	iamManager     *iam.Manager
	// queryHistoryService backs the deprecated query history aliases until
	// they are removed.
	queryHistoryService *QueryHistoryService
	// newSharePointClient defaults to sharepoint.NewClient when nil.
	newSharePointClient func(sharepoint.Config) (sharepoint.Client, error)
}

// NewSQLService creates a SQLService.
func NewSQLService(
	store *store.Store,
	schemaSyncer *schemasync.Syncer,
	dbFactory *dbfactory.DBFactory,
	licenseService *enterprise.LicenseService,
	iamManager *iam.Manager,
	queryHistoryService *QueryHistoryService,
) *SQLService {
	return &SQLService{
		store:               store,
		schemaSyncer:        schemaSyncer,
		dbFactory:           dbFactory,
		licenseService:      licenseService,
		iamManager:          iamManager,
		queryHistoryService: queryHistoryService,
	}
}

func (s *SQLService) queryEnv() query.Env {
	return query.Env{Store: s.store, License: s.licenseService, Syncer: s.schemaSyncer}
}

// AdminExecute executes the SQL statement.
func (s *SQLService) AdminExecute(ctx context.Context, stream *connect.BidiStream[v1pb.AdminExecuteRequest, v1pb.AdminExecuteResponse]) error {
	if err := s.licenseService.IsFeatureEnabled(ctx, common.GetWorkspaceIDFromContext(ctx), v1pb.PlanFeature_FEATURE_SQL_EDITOR_ADMIN_MODE); err != nil {
		return connect.NewError(connect.CodePermissionDenied, err)
	}
	var driver db.Driver
	var connectionName string

	clean := func() {
		if driver != nil {
			driver.Close(ctx)
		}
	}
	defer clean()
	for {
		request, err := stream.Receive()
		if err != nil {
			if err == io.EOF {
				return nil
			}
			return connect.NewError(connect.CodeInternal, errors.Errorf("failed to receive request: %v", err))
		}

		user, instance, database, err := s.prepareRelatedMessage(ctx, request.Name)
		if err != nil {
			return err
		}
		if err := checkRequestSchema(instance, request.Schema); err != nil {
			return err
		}

		// We only need to get the driver and connection once.
		if driver == nil || connectionName != request.Name {
			clean()
			connectionName = request.Name
			driver, err = s.dbFactory.GetAdminDatabaseDriver(ctx, instance, database, db.ConnectionContext{})
			if err != nil {
				return connect.NewError(connect.CodeInternal, errors.Errorf("failed to get database driver: %v", err))
			}
		}

		policy := s.queryDataPolicy(ctx, request.Limit, database.ProjectID)
		queryContext := buildQueryContext(policy, request.Schema, request.GetContainer(), false)
		results, duration, queryErr := query.ExecuteWithTimeout(ctx, driver, request.Statement, queryContext)
		s.createQueryHistory(instance, database, store.QueryHistoryTypeQuery, request.Statement, user.Email, duration, queryErr)
		if queryErr != nil {
			results = []*v1pb.QueryResult{{Error: queryErr.Error(), Statement: request.Statement}}
		}
		if err := stream.Send(&v1pb.AdminExecuteResponse{Results: results}); err != nil {
			return connect.NewError(connect.CodeInternal, errors.Errorf("failed to send response: %v", err))
		}
	}
}

// buildQueryContext assembles the db.QueryContext fields Query, Export and
// AdminExecute share from the effective query policy.
func buildQueryContext(restriction *store.EffectiveQueryDataPolicy, schema *string, container string, skipMasking bool) db.QueryContext {
	qc := db.QueryContext{
		Limit:                int(restriction.MaximumResultRows),
		MaximumSQLResultSize: restriction.MaximumResultSize,
		Container:            container,
		SkipMasking:          skipMasking,
	}
	if restriction.MaxQueryTimeoutInSeconds > 0 {
		qc.Timeout = &durationpb.Duration{Seconds: restriction.MaxQueryTimeoutInSeconds}
	}
	if schema != nil {
		qc.Schema = *schema
	}
	return qc
}

// checkRequestSchema refuses a schema on an engine whose databases hold none,
// where it would name another database than the request's.
func checkRequestSchema(instance *store.InstanceMessage, schema *string) error {
	if schema == nil || *schema == "" || engines.Supports(instance.Metadata.GetEngine(), engines.Schemas) {
		return nil
	}
	return connect.NewError(connect.CodeInvalidArgument, errors.Errorf("%s databases have no schemas, so the request cannot set schema %q; query database %q instead", instance.Metadata.GetEngine(), *schema, *schema))
}

// preCheckAccess returns the user's most capable active access grant matching
// the query, or nil. requireExport narrows the lookup to grants that include
// export, so an unmask-only grant on the same statement cannot shadow an
// export grant. The returned grant has a non-nil Payload.
func (s *SQLService) preCheckAccess(ctx context.Context, statement string, instance *store.InstanceMessage, database *store.DatabaseMessage, schema *string, container string, requireExport bool) *store.AccessGrantMessage {
	workspace := common.GetWorkspaceIDFromContext(ctx)
	project, err := s.store.GetProject(ctx, &store.FindProjectMessage{Workspace: workspace, ResourceID: &database.ProjectID})
	if err != nil || project == nil {
		slog.Warn("failed to find project", slog.String("project_id", database.ProjectID), log.BBError(err))
		return nil
	}
	user, ok := GetUserFromContext(ctx)
	if !project.Setting.AllowJustInTimeAccess || !ok || user == nil {
		return nil
	}

	find := &store.FindActiveAccessGrantMessage{
		Workspace:     workspace,
		ProjectID:     database.ProjectID,
		Creator:       user.Email,
		Target:        formatDatabaseResourceName(instance, database),
		Statement:     statement,
		Container:     container,
		RequireExport: requireExport,
		ExpireTime:    time.Now().UTC(),
	}
	if schema != nil {
		find.Schema = *schema
	}
	grants, err := s.store.ListActiveAccessGrants(ctx, find)
	if err != nil {
		slog.Warn("failed to find active access grant", log.BBError(err))
		return nil
	}
	grant := selectBestAccessGrant(grants)
	if grant == nil {
		return nil
	}
	if readOnly, err := isReadOnlyStatementForAccessGrant(ctx, instance.Metadata.GetEngine(), statement); err != nil || !readOnly {
		slog.Warn("skip access grant for a query not shown to be read-only", slog.String("instance", instance.ResourceID), slog.String("database", database.DatabaseName), log.BBError(err))
		return nil
	}
	return grant
}

// selectBestAccessGrant picks the first grant that confers Unmask, falling back
// to the first grant, among those with a payload.
func selectBestAccessGrant(grants []*store.AccessGrantMessage) *store.AccessGrantMessage {
	var best *store.AccessGrantMessage
	for _, grant := range grants {
		if grant.Payload == nil {
			continue
		}
		if grant.Payload.Unmask {
			return grant
		}
		if best == nil {
			best = grant
		}
	}
	return best
}

func (s *SQLService) Query(ctx context.Context, req *connect.Request[v1pb.QueryRequest]) (*connect.Response[v1pb.QueryResponse], error) {
	request := req.Msg
	statement := request.Statement
	user, instance, database, err := s.prepareRelatedMessage(ctx, request.Name)
	if err != nil {
		return nil, err
	}
	if err := checkRequestSchema(instance, request.Schema); err != nil {
		return nil, err
	}
	engine := instance.Metadata.GetEngine()
	accessGrant := s.preCheckAccess(ctx, statement, instance, database, request.Schema, request.GetContainer(), false /* requireExport */)

	if request.Explain {
		// EXPLAIN ANALYZE of a write executes it, so refuse an explain whose
		// wrapped form is not read-only.
		explainFormat := request.GetQueryOption().GetExplainFormat()
		if err := validateExplainStatements(ctx, instance, statement, explainFormat); err != nil {
			return nil, err
		}
		if err := validateExplainFormat(engine, explainFormat); err != nil {
			return nil, err
		}
	} else if !engines.Supports(engine, engines.QueryNewACL) {
		// The access check of an engine without the per-statement ACL does not
		// classify DML and DDL, so this gate refuses its writes.
		if err := validateQueryRequest(ctx, instance, statement); err != nil {
			return nil, err
		}
	}

	// The MCP read-only clamp covers an explain request too: it carries the bare
	// statement and the driver prepends EXPLAIN, so skipping it would hand a
	// read-only session an unclassified write to send.
	clamped, err := mcpReadOnlyClampApplies(ctx)
	if err != nil {
		return nil, err
	}
	if clamped {
		if err := refuseNonReadOnlyStatement(ctx, engine, statement); err != nil {
			// Query is audited, and the mark stamps this refusal WARNING as the
			// ceiling gate's are.
			common.SetPermissionDenied(ctx)
			return nil, err
		}
	}
	mcpWrite := !clamped && mcpSession(ctx) && !mcpStatementIsRead(ctx, engine, statement)
	// query_database takes no explain, so an explain of a possible write cannot
	// be confirmed.
	if mcpWrite && request.Explain {
		return nil, permissionDeniedError(ctx, errors.Errorf("an MCP session explains only statements Bytebase can show are reads. %s", mcpConsoleWayOut))
	}

	policy := s.queryDataPolicy(ctx, request.Limit, database.ProjectID)
	var dataSourceID string
	if mcpWrite {
		dataSourceID, err = mcpWriteDataSourceID(instance, request.DataSourceId, policy.AllowAdminDataSource)
	} else {
		dataSourceID, err = resolveDataSourceID(ctx, instance, request.DataSourceId, statement, policy.AllowAdminDataSource)
	}
	if err != nil {
		return nil, err
	}
	dataSource, err := s.checkAndGetDataSourceQueriable(ctx, instance, database, dataSourceID)
	if err != nil {
		return nil, err
	}
	// After the data source checks, so a request they refuse is refused before
	// the user is asked.
	if mcpWrite && !mcpWriteConfirmed(ctx, request) {
		return nil, mcpConfirmationRequired(database, request.GetSchema())
	}
	// A clamped request takes the read-only session whatever data source it
	// landed on, so the depth does not depend on a read-only data source being
	// configured.
	driver, err := s.openDriver(ctx, instance, database, dataSource, clamped || dataSource.GetType() == storepb.DataSourceType_READ_ONLY)
	if err != nil {
		return nil, err
	}
	defer driver.Close(ctx)

	queryContext := buildQueryContext(policy, request.Schema, request.GetContainer(), accessGrant != nil && accessGrant.Payload.Unmask)
	queryContext.Explain = request.Explain
	queryContext.DataSourceType = dataSource.GetType()
	queryContext.Option = request.QueryOption
	results, duration, queryErr := s.queryEnv().Run(ctx, query.Request{
		User: user, Instance: instance, Database: database, Driver: driver, Context: queryContext,
		AccessCheck: (&accessChecker{s: s, user: user, instance: instance, database: database, grant: accessGrant, explain: request.Explain, schema: queryContext.Schema}).check,
	}, statement)
	slog.Debug("query finished",
		log.BBError(queryErr),
		slog.Duration("duration", duration),
		slog.String("instance", instance.ResourceID),
		slog.String("database", database.DatabaseName),
	)
	s.createQueryHistory(instance, database, store.QueryHistoryTypeQuery, statement, user.Email, duration, queryErr)

	if queryErr != nil {
		if len(results) == 0 {
			if _, ok := queryErr.(*connect.Error); ok {
				return nil, queryErr
			}
			return nil, connect.NewError(connect.CodeInternal, errors.New(queryErr.Error()))
		}
		setDetailedError(results[len(results)-1], queryErr)
	}
	response := &v1pb.QueryResponse{Results: results}
	if accessGrant != nil {
		response.AppliedAccessGrant = common.FormatAccessGrant(accessGrant.ProjectID, accessGrant.ID)
	}
	return connect.NewResponse(response), nil
}

// setDetailedError fills result's detailed_error from the refusal or syntax
// error in err.
func setDetailedError(result *v1pb.QueryResult, err error) {
	var qe *queryError
	var syntaxErr *omnianalysis.SyntaxError
	switch {
	case errors.As(err, &qe) && len(qe.resources) > 0:
		result.DetailedError = &v1pb.QueryResult_PermissionDenied{
			PermissionDenied: &v1pb.PermissionDeniedDetail{Resources: qe.resources, RequiredPermissions: []string{qe.permission}},
		}
	case qe != nil:
		if qe.commandType != v1pb.QueryResult_CommandError_TYPE_UNSPECIFIED {
			result.DetailedError = &v1pb.QueryResult_CommandError_{
				CommandError: &v1pb.QueryResult_CommandError{CommandType: qe.commandType},
			}
		}
	case errors.As(err, &syntaxErr):
		result.DetailedError = &v1pb.QueryResult_SyntaxError_{
			SyntaxError: &v1pb.QueryResult_SyntaxError{StartPosition: convertToPosition(parser.StorePosition(syntaxErr.Position))},
		}
	default:
	}
}

// queryDataPolicy returns the project's effective query data policy, with its
// row limit capped by the request's.
func (s *SQLService) queryDataPolicy(ctx context.Context, limit int32, projectID string) *store.EffectiveQueryDataPolicy {
	workspace := common.GetWorkspaceIDFromContext(ctx)
	value := &store.EffectiveQueryDataPolicy{
		MaximumResultSize: common.DefaultMaximumSQLResultSize,
		MaximumResultRows: math.MaxInt32,
	}
	if err := s.licenseService.IsFeatureEnabled(ctx, workspace, v1pb.PlanFeature_FEATURE_QUERY_POLICY); err == nil {
		policy, err := s.store.GetEffectiveQueryDataPolicy(ctx, workspace, common.FormatProject(projectID))
		if err != nil {
			slog.Error("failed to get the query data policy", log.BBError(err))
			return value
		}
		value = policy
	}
	if limit > 0 {
		value.MaximumResultRows = min(limit, value.MaximumResultRows)
	}
	if value.MaximumResultRows == math.MaxInt32 {
		value.MaximumResultRows = 0
	}
	return value
}

func (s *SQLService) openDriver(ctx context.Context, instance *store.InstanceMessage, database *store.DatabaseMessage, dataSource *storepb.DataSource, readOnly bool) (db.Driver, error) {
	driver, err := s.dbFactory.GetDataSourceDriver(ctx, instance, dataSource, db.ConnectionContext{
		DatabaseName: database.DatabaseName,
		DataShare:    database.Metadata.GetDatashare(),
		ReadOnly:     readOnly,
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Errorf("failed to get database driver: %v", err))
	}
	return driver, nil
}

// Export exports the SQL query result.
func (s *SQLService) Export(ctx context.Context, req *connect.Request[v1pb.ExportRequest]) (*connect.Response[v1pb.ExportResponse], error) {
	request := req.Msg
	statement := request.Statement
	exportTime := time.Now()
	user, instance, database, err := s.prepareRelatedMessage(ctx, request.Name)
	if err != nil {
		return nil, err
	}
	if err := checkRequestSchema(instance, request.Schema); err != nil {
		return nil, err
	}
	engine := instance.Metadata.GetEngine()
	accessGrant := s.preCheckAccess(ctx, statement, instance, database, request.Schema, request.GetContainer(), true /* requireExport */)

	// The validation below admits a write on an ExportUnvalidated engine, and
	// the driver runs it.
	if mcpSession(ctx) && !mcpStatementIsRead(ctx, engine, statement) {
		return nil, permissionDeniedError(ctx, errors.Errorf("an MCP session exports only statements Bytebase can show are reads. %s", mcpConsoleWayOut))
	}
	if !engines.Supports(engine, engines.ExportUnvalidated) {
		if err := validateQueryRequest(ctx, instance, statement); err != nil {
			return nil, exportConnectError(err)
		}
	}
	dataSourceID, err := resolveDataSourceID(ctx, instance, request.DataSourceId, statement, false)
	if err != nil {
		return nil, err
	}
	dataSource, err := s.checkAndGetDataSourceQueriable(ctx, instance, database, dataSourceID)
	if err != nil {
		return nil, err
	}
	sharePointTarget, err := s.prepareExportDestination(ctx, request, database)
	if err != nil {
		return nil, err
	}

	files, duration, exportErr := s.runExport(ctx, request, user, instance, database, dataSource, accessGrant)
	var response *v1pb.ExportResponse
	if exportErr == nil {
		response, exportErr = sendExport(ctx, sharePointTarget, user, database, files, request, exportTime)
	}
	s.createQueryHistory(instance, database, store.QueryHistoryTypeExport, statement, user.Email, duration, exportErr)
	if exportErr != nil {
		return nil, exportConnectError(exportErr)
	}
	if accessGrant != nil {
		response.AppliedAccessGrant = common.FormatAccessGrant(accessGrant.ProjectID, accessGrant.ID)
	}
	return connect.NewResponse(response), nil
}

// exportConnectError returns the connect error Export answers with. A refusal
// from the read-only or access check arrives as a queryError, which errors.As
// cannot see through, so its own connect error (such as PERMISSION_DENIED) is
// returned.
func exportConnectError(err error) *connect.Error {
	var connectErr *connect.Error
	var qe *queryError
	if errors.As(err, &qe) && errors.As(qe.err, &connectErr) {
		return connectErr
	}
	if errors.As(err, &connectErr) {
		return connectErr
	}
	return connect.NewError(connect.CodeInternal, err)
}

// runExport runs the export's statement on a read-only session, with masking
// applied, and returns its statement and result files.
func (s *SQLService) runExport(ctx context.Context, request *v1pb.ExportRequest, user *store.UserMessage, instance *store.InstanceMessage, database *store.DatabaseMessage, dataSource *storepb.DataSource, accessGrant *store.AccessGrantMessage) ([]sharepoint.File, time.Duration, error) {
	driver, err := s.openDriver(ctx, instance, database, dataSource, true)
	if err != nil {
		return nil, 0, err
	}
	defer driver.Close(ctx)

	policy := s.queryDataPolicy(ctx, request.Limit, database.ProjectID)
	queryContext := buildQueryContext(policy, request.Schema, request.GetContainer(), accessGrant != nil && accessGrant.Payload.Unmask)
	queryContext.DataSourceType = dataSource.GetType()
	// A grant satisfies bb.sql.export only on its target databases.
	results, duration, err := s.queryEnv().RunScript(ctx, query.Request{
		User: user, Instance: instance, Database: database, Driver: driver, Context: queryContext,
		AccessCheck: (&accessChecker{s: s, user: user, instance: instance, database: database, grant: accessGrant, export: true, schema: queryContext.Schema}).check,
	}, request.Statement)
	if err != nil {
		return nil, duration, err
	}
	files, err := buildExportFiles(ctx, s.store, instance, database, results, request)
	return files, duration, err
}

func (s *SQLService) createQueryHistory(instance *store.InstanceMessage, database *store.DatabaseMessage, queryType store.QueryHistoryType, statement string, userEmail string, duration time.Duration, queryErr error) {
	qh := &store.QueryHistoryMessage{
		Creator:   userEmail,
		Project:   database.ProjectID,
		Database:  formatDatabaseResourceName(instance, database),
		Statement: statement,
		Type:      queryType,
		Payload:   &storepb.QueryHistoryPayload{Duration: durationpb.New(duration)},
	}
	if queryErr != nil {
		qh.Payload.Error = new(queryErr.Error())
	}

	// The history is recorded even when the request was canceled.
	historyCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := s.store.CreateQueryHistory(historyCtx, qh); err != nil {
		slog.Error(
			"failed to create query history",
			log.BBError(err),
			slog.String("instance", database.InstanceID),
			slog.String("database", database.DatabaseName),
			slog.String("project", database.ProjectID),
			slog.String("query_error", qh.Payload.GetError()),
		)
	}
}

// SearchQueryHistories is a deprecated delegating alias for
// QueryHistoryService.SearchQueryHistories, kept so gRPC/Connect callers of
// the old method name keep working during upgrade. It will be removed in a
// future release.
func (s *SQLService) SearchQueryHistories(ctx context.Context, req *connect.Request[v1pb.SearchQueryHistoriesRequest]) (*connect.Response[v1pb.SearchQueryHistoriesResponse], error) {
	return s.queryHistoryService.SearchQueryHistories(ctx, req)
}

// ListQueryHistories is a deprecated alias like SearchQueryHistories.
func (s *SQLService) ListQueryHistories(ctx context.Context, req *connect.Request[v1pb.ListQueryHistoriesRequest]) (*connect.Response[v1pb.ListQueryHistoriesResponse], error) {
	return s.queryHistoryService.ListQueryHistories(ctx, req)
}

// GetQueryHistory is a deprecated alias like SearchQueryHistories.
func (s *SQLService) GetQueryHistory(ctx context.Context, req *connect.Request[v1pb.GetQueryHistoryRequest]) (*connect.Response[v1pb.QueryHistory], error) {
	return s.queryHistoryService.GetQueryHistory(ctx, req)
}

// prepareRelatedMessage resolves the caller and the database a request names.
func (s *SQLService) prepareRelatedMessage(ctx context.Context, requestName string) (*store.UserMessage, *store.InstanceMessage, *store.DatabaseMessage, error) {
	fail := func(code connect.Code, err error) (*store.UserMessage, *store.InstanceMessage, *store.DatabaseMessage, error) {
		return nil, nil, nil, connect.NewError(code, err)
	}
	user, err := s.getUser(ctx)
	if err != nil {
		return fail(connect.CodeInternal, errors.New(err.Error()))
	}
	targetProjectID, instanceID, databaseName, err := common.GetDatabaseResourceName(requestName)
	if err != nil {
		return fail(connect.CodeInvalidArgument, errors.Wrapf(err, "failed to parse %q", requestName))
	}
	workspace := common.GetWorkspaceIDFromContext(ctx)
	database, err := s.store.GetDatabase(ctx, &store.FindDatabaseMessage{Workspace: workspace, InstanceID: &instanceID, DatabaseName: &databaseName})
	if err != nil {
		return fail(connect.CodeInternal, errors.Wrapf(err, "failed to get database"))
	}
	if database == nil {
		return fail(connect.CodeNotFound, errors.Errorf("database %q not found", requestName))
	}
	if targetProjectID != nil && database.ProjectID != *targetProjectID {
		return fail(connect.CodeNotFound, errors.Errorf("database %q not found in project %q", requestName, *targetProjectID))
	}
	project, err := s.store.GetProject(ctx, &store.FindProjectMessage{Workspace: workspace, ResourceID: &database.ProjectID})
	if err != nil {
		return fail(connect.CodeInternal, errors.Wrapf(err, "failed to get project %q", database.ProjectID))
	}
	if project == nil || project.Deleted {
		return fail(connect.CodeNotFound, errors.Errorf("project %q not found", database.ProjectID))
	}
	instance, err := s.store.GetInstance(ctx, &store.FindInstanceMessage{Workspace: workspace, ResourceID: &database.InstanceID})
	if err != nil {
		return fail(connect.CodeInternal, errors.New(err.Error()))
	}
	if instance == nil || instance.Deleted {
		return fail(connect.CodeNotFound, errors.Errorf("instance %q not found", database.InstanceID))
	}
	if (targetProjectID == nil) != (instance.ProjectID == nil) ||
		targetProjectID != nil && *targetProjectID != *instance.ProjectID {
		return fail(connect.CodeInvalidArgument, errors.Errorf("database name %q is not canonical for its instance", requestName))
	}
	return user, instance, database, nil
}

func (*SQLService) getUser(ctx context.Context) (*store.UserMessage, error) {
	user, ok := GetUserFromContext(ctx)
	if !ok {
		return nil, connect.NewError(connect.CodeInternal, errors.Errorf("user not found"))
	}
	if user.MemberDeleted {
		return nil, connect.NewError(connect.CodePermissionDenied, errors.Errorf("the user has been deactivated"))
	}
	return user, nil
}

// validateExplainFormat refuses a format the driver cannot produce, which
// would come back in a format the caller cannot parse. An engine with no
// explain is refused whatever the format: its driver would run the statement
// as an ordinary query, and an explain request skips the read-only gate.
func validateExplainFormat(engine storepb.Engine, format v1pb.QueryOption_ExplainFormat) error {
	var supported []omnianalysis.ExplainFormat
	if e, ok := drivers.Capability[odriver.Engine](engine); ok {
		supported = e.ExplainFormats()
	}
	if len(supported) == 0 {
		return connect.NewError(connect.CodeInvalidArgument, errors.Errorf("%s does not support EXPLAIN", engine))
	}
	if format == v1pb.QueryOption_EXPLAIN_FORMAT_UNSPECIFIED || slices.Contains(supported, db.ExplainFormat(format)) {
		return nil
	}
	names := make([]string, 0, len(supported))
	for _, f := range supported {
		names = append(names, f.String())
	}
	return connect.NewError(connect.CodeInvalidArgument, errors.Errorf("%s does not support explain format %s, supported formats: %s", engine, format, strings.Join(names, ", ")))
}

// validateExplainStatements refuses an explain request whose planned form would
// execute a write. It validates the EXPLAIN of each statement as the driver
// builds it, so a smuggled "ANALYZE DELETE FROM t" is not a statement the
// parser can plan, and an EXPLAIN ANALYZE DELETE the caller wrote is rebuilt
// as a plain EXPLAIN or refused.
//
// An engine whose EXPLAIN is not a statement prefix (Oracle EXPLAIN PLAN, SQL
// Server SHOWPLAN, Spanner/BigQuery plan APIs) runs a plan API that does not
// execute the statement, so it has nothing to validate here.
func validateExplainStatements(ctx context.Context, instance *store.InstanceMessage, statement string, format v1pb.QueryOption_ExplainFormat) error {
	engine := instance.Metadata.GetEngine()
	explainer, ok := parser.Capability[omnianalysis.Explainer](engine)
	if !ok {
		return nil
	}
	// Execution goes through the same splitter, so a request that fails to split
	// here fails there too rather than executing.
	for _, stmt := range splitStatements(engine, statement) {
		planned, err := explainer.Explain(stmt.Text, db.ExplainFormat(format))
		if err != nil {
			return connect.NewError(connect.CodeInvalidArgument, err)
		}
		if err := validateQueryRequest(ctx, instance, planned); err != nil {
			return err
		}
	}
	return nil
}

// validateQueryRequest refuses a statement that is not shown to be a read.
func validateQueryRequest(ctx context.Context, instance *store.InstanceMessage, statement string) error {
	verdict, _, err := classifyRead(ctx, instance.Metadata.GetEngine(), statement)
	if syntaxErr, ok := err.(*omnianalysis.SyntaxError); ok {
		connectErr := connect.NewError(connect.CodeInvalidArgument, syntaxErr)
		if detail, detailErr := connect.NewErrorDetail(&v1pb.PlanCheckRun_Result{
			Code:    int32(code.StatementSyntaxError),
			Content: syntaxErr.Message,
			Title:   "Syntax error",
			Status:  v1pb.Advice_ERROR,
			Report: &v1pb.PlanCheckRun_Result_SqlReviewReport_{
				SqlReviewReport: &v1pb.PlanCheckRun_Result_SqlReviewReport{
					StartPosition: convertToPosition(parser.StorePosition(syntaxErr.Position)),
				},
			},
		}); detailErr == nil {
			connectErr.AddDetail(detail)
		}
		return connectErr
	}
	if err != nil {
		return err
	}
	if verdict != verdictRead {
		return &queryError{
			err:         connect.NewError(connect.CodeInvalidArgument, errReadOnlyStatementsOnly),
			commandType: v1pb.QueryResult_CommandError_NON_READ_ONLY,
		}
	}
	return nil
}

func resolveDataSourceID(ctx context.Context, instance *store.InstanceMessage, dataSourceID string, statement string, allowAdminDataSource bool) (string, error) {
	if dataSourceID != "" {
		return dataSourceID, nil
	}
	return routeDataSource(instance, allowAdminDataSource, func() bool {
		return requiresAdminDataSource(ctx, instance.Metadata.GetEngine(), statement)
	})
}

var errMultipleReadOnlyDataSources = errors.New("instance has multiple read-only data sources, please specify data_source_id explicitly")

// routeDataSource picks the data source for a request that names none.
func routeDataSource(instance *store.InstanceMessage, allowAdminDataSource bool, needsAdmin func() bool) (string, error) {
	var adminDataSourceID, readOnlyDataSourceID string
	readOnlyCount := 0
	for _, dataSource := range instance.Metadata.GetDataSources() {
		switch dataSource.GetType() {
		case storepb.DataSourceType_ADMIN:
			adminDataSourceID = dataSource.GetId()
		case storepb.DataSourceType_READ_ONLY:
			readOnlyCount++
			readOnlyDataSourceID = dataSource.GetId()
		default:
		}
	}

	switch {
	case allowAdminDataSource && adminDataSourceID != "" && needsAdmin():
		return adminDataSourceID, nil
	case readOnlyCount == 1:
		return readOnlyDataSourceID, nil
	case readOnlyCount > 1:
		return "", connect.NewError(connect.CodeFailedPrecondition, errMultipleReadOnlyDataSources)
	case adminDataSourceID != "":
		return adminDataSourceID, nil
	default:
		return "", connect.NewError(connect.CodeFailedPrecondition, errors.New("instance has no admin data source"))
	}
}

// requiresAdminDataSource reports whether statement is a known write. Anything
// else, unknown included, goes to the read-only data source, which cannot write.
func requiresAdminDataSource(ctx context.Context, engine storepb.Engine, statement string) bool {
	verdict, _, _ := classifyRead(ctx, engine, statement)
	return verdict == verdictWrite
}

// checkAndGetDataSourceQueriable returns the instance's data source of that ID.
// The admin data source is refused when the query data policy disallows it and
// the instance has a read-only one to use instead.
func (s *SQLService) checkAndGetDataSourceQueriable(ctx context.Context, instance *store.InstanceMessage, database *store.DatabaseMessage, dataSourceID string) (*storepb.DataSource, error) {
	if dataSourceID == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.Errorf("data source id is required"))
	}
	index := slices.IndexFunc(instance.Metadata.GetDataSources(), func(ds *storepb.DataSource) bool { return ds.GetId() == dataSourceID })
	if index < 0 {
		return nil, connect.NewError(connect.CodeNotFound, errors.Errorf("data source %q not found", dataSourceID))
	}
	dataSource := instance.Metadata.GetDataSources()[index]
	workspace := common.GetWorkspaceIDFromContext(ctx)

	if dataSource.GetType() != storepb.DataSourceType_ADMIN {
		if err := s.licenseService.IsFeatureEnabledForInstance(ctx, workspace, v1pb.PlanFeature_FEATURE_INSTANCE_READ_ONLY_CONNECTION, instance); err != nil {
			return nil, connect.NewError(connect.CodePermissionDenied, errors.New(err.Error()))
		}
		return dataSource, nil
	}
	if s.licenseService.IsFeatureEnabled(ctx, workspace, v1pb.PlanFeature_FEATURE_QUERY_POLICY) != nil {
		//nolint:nilerr // Without the query policy feature no policy restricts the admin data source.
		return dataSource, nil
	}
	queryDataPolicy, err := s.store.GetEffectiveQueryDataPolicy(ctx, workspace, common.FormatProject(database.ProjectID))
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Errorf("failed to get query data policy with error: %v", err.Error()))
	}
	if !queryDataPolicy.AllowAdminDataSource && utils.DataSourceFromInstanceWithType(instance, storepb.DataSourceType_READ_ONLY) != nil {
		return nil, connect.NewError(connect.CodePermissionDenied, errors.Errorf("data source %q is not queryable", dataSourceID))
	}
	return dataSource, nil
}
