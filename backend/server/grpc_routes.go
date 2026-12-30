package server

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/protobuf/encoding/protojson"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	"connectrpc.com/grpcreflect/v2"
	"connectrpc.com/validate"
	grpcruntime "github.com/grpc-ecosystem/grpc-gateway/v2/runtime"
	"github.com/labstack/echo/v5"
	"github.com/tmc/grpc-websocket-proxy/wsproxy"

	"github.com/bytebase/bytebase/backend/api/auth"
	apiv1 "github.com/bytebase/bytebase/backend/api/v1"
	"github.com/bytebase/bytebase/backend/component/bus"
	"github.com/bytebase/bytebase/backend/component/config"
	"github.com/bytebase/bytebase/backend/component/dbfactory"
	"github.com/bytebase/bytebase/backend/component/iam"
	"github.com/bytebase/bytebase/backend/component/sample"
	"github.com/bytebase/bytebase/backend/component/webhook"
	"github.com/bytebase/bytebase/backend/enterprise"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/generated-go/v1/v1connect"
	"github.com/bytebase/bytebase/backend/plugin/ai"
	"github.com/bytebase/bytebase/backend/runner/schemasync"
	"github.com/bytebase/bytebase/backend/store"
)

// unlimitedRead lifts Connect's 4 MiB limit on a request message, which a sheet
// or a release can exceed.
var unlimitedRead = connecthttp.WithReadMaxBytes(0)

func configureGrpcRouters(
	ctx context.Context,
	e *echo.Echo,
	stores *store.Store,
	dbFactory *dbfactory.DBFactory,
	licenseService *enterprise.LicenseService,
	profile *config.Profile,
	bus *bus.Bus,
	schemaSyncer *schemasync.Syncer,
	webhookManager *webhook.Manager,
	iamManager *iam.Manager,
	secret string,
	sampleManager sample.Manager,
	aiUsageRecorder ai.UsageRecorder,
) (http.Handler, error) {
	// Note: the gateway response modifier takes the token duration on server startup. If the value is changed,
	// the user has to restart the server to take the latest value.
	gatewayMarshaler := &grpcruntime.HTTPBodyMarshaler{
		Marshaler: newSuggestingMarshaler(&grpcruntime.JSONPb{
			MarshalOptions: protojson.MarshalOptions{},
			//lint:ignore forbidigo gRPC gateway keeps strict request unmarshaling.
			UnmarshalOptions: protojson.UnmarshalOptions{},
		}),
	}
	mux := grpcruntime.NewServeMux(
		grpcruntime.WithMarshalerOption(grpcruntime.MIMEWildcard, gatewayMarshaler),
		// pass through request headers that need to be used by connect rpc handlers.
		grpcruntime.WithIncomingHeaderMatcher(func(key string) (string, bool) {
			switch strings.ToLower(key) {
			// grpc-gateway hard codes authorization pass-through already, we do it again anyways.
			// https://github.com/grpc-ecosystem/grpc-gateway/blob/2cca0efe61de30f05068b9e3b4eb4801b1b2c1aa/runtime/context.go#L160
			case "authorization", "cookie", "origin":
				return key, true
			default:
				return "", false
			}
		}),
		grpcruntime.WithOutgoingHeaderMatcher(func(key string) (string, bool) {
			switch strings.ToLower(key) {
			case "set-cookie":
				return key, true
			default:
				return "", false
			}
		}),
		grpcruntime.WithRoutingErrorHandler(func(ctx context.Context, sm *grpcruntime.ServeMux, m grpcruntime.Marshaler, w http.ResponseWriter, r *http.Request, httpStatus int) {
			err := &grpcruntime.HTTPStatusError{
				HTTPStatus: httpStatus,
				Err:        connect.Errorf(connect.CodeNotFound, "gateway routing error %d: request method %v, URI %v", httpStatus, r.Method, r.RequestURI),
			}
			grpcruntime.DefaultHTTPErrorHandler(ctx, sm, m, w, r, err)
		}),
	)
	aiService := apiv1.NewAIService(stores, aiUsageRecorder)
	accessGrantService := apiv1.NewAccessGrantService(stores, licenseService, webhookManager, bus)
	actuatorService := apiv1.NewActuatorService(stores, profile, licenseService, sampleManager)
	auditLogService := apiv1.NewAuditLogService(stores, licenseService)
	authService := apiv1.NewAuthService(stores, secret, licenseService, profile)
	celService := apiv1.NewCelService()
	changelogService := apiv1.NewChangelogService(stores)
	databaseCatalogService := apiv1.NewDatabaseCatalogService(stores)
	databaseGroupService := apiv1.NewDatabaseGroupService(stores, licenseService)
	databaseService := apiv1.NewDatabaseService(stores, schemaSyncer, profile, iamManager)
	groupService := apiv1.NewGroupService(stores, iamManager, licenseService)
	identityProviderService := apiv1.NewIdentityProviderService(stores, licenseService, profile)
	instanceRoleService := apiv1.NewInstanceRoleService(stores)
	instanceService := apiv1.NewInstanceService(stores, secret, profile, licenseService, dbFactory, schemaSyncer, sampleManager)
	issueService := apiv1.NewIssueService(stores, webhookManager, bus, licenseService, iamManager, profile)
	orgPolicyService := apiv1.NewOrgPolicyService(stores, licenseService, iamManager)
	planService := apiv1.NewPlanService(stores, bus, iamManager, licenseService, profile)
	projectService := apiv1.NewProjectService(stores, profile, iamManager, sampleManager, licenseService)
	queryHistoryService := apiv1.NewQueryHistoryService(stores)
	releaseService := apiv1.NewReleaseService(stores, dbFactory, aiUsageRecorder)
	reviewConfigService := apiv1.NewReviewConfigService(stores)
	revisionService := apiv1.NewRevisionService(stores)
	roleService := apiv1.NewRoleService(stores, licenseService)
	rolloutService := apiv1.NewRolloutService(stores, dbFactory, bus, webhookManager, iamManager)
	settingService := apiv1.NewSettingService(stores, profile, licenseService, iamManager)
	sheetService := apiv1.NewSheetService(stores)
	sqlService := apiv1.NewSQLService(stores, schemaSyncer, dbFactory, licenseService, iamManager, queryHistoryService, profile)
	subscriptionService := apiv1.NewSubscriptionService(profile, stores, licenseService)
	userService := apiv1.NewUserService(stores, secret, licenseService, profile, iamManager)
	serviceAccountService := apiv1.NewServiceAccountService(stores, profile)
	workloadIdentityService := apiv1.NewWorkloadIdentityService(stores, profile)
	savedQueryService := apiv1.NewSavedQueryService(stores, iamManager)
	workspaceService := apiv1.NewWorkspaceService(stores, iamManager, profile, licenseService, authService)

	// registerServices registers every v1 service on server. Called twice: once
	// for the public chain and once for the internal MCP chain — same service
	// instances, different interceptors.
	registerServices := func(server *connect.Server) {
		v1connect.RegisterAIServiceHandler(server, aiService)
		v1connect.RegisterAccessGrantServiceHandler(server, accessGrantService)
		v1connect.RegisterActuatorServiceHandler(server, actuatorService)
		v1connect.RegisterAuditLogServiceHandler(server, auditLogService)
		v1connect.RegisterAuthServiceHandler(server, authService)
		v1connect.RegisterCelServiceHandler(server, celService)
		v1connect.RegisterChangelogServiceHandler(server, changelogService)
		v1connect.RegisterDatabaseCatalogServiceHandler(server, databaseCatalogService)
		v1connect.RegisterDatabaseGroupServiceHandler(server, databaseGroupService)
		v1connect.RegisterDatabaseServiceHandler(server, databaseService)
		v1connect.RegisterGroupServiceHandler(server, groupService)
		v1connect.RegisterIdentityProviderServiceHandler(server, identityProviderService)
		v1connect.RegisterInstanceRoleServiceHandler(server, instanceRoleService)
		v1connect.RegisterInstanceServiceHandler(server, instanceService)
		v1connect.RegisterIssueServiceHandler(server, issueService)
		v1connect.RegisterOrgPolicyServiceHandler(server, orgPolicyService)
		v1connect.RegisterPlanServiceHandler(server, planService)
		v1connect.RegisterProjectServiceHandler(server, projectService)
		v1connect.RegisterQueryHistoryServiceHandler(server, queryHistoryService)
		v1connect.RegisterReleaseServiceHandler(server, releaseService)
		v1connect.RegisterReviewConfigServiceHandler(server, reviewConfigService)
		v1connect.RegisterRevisionServiceHandler(server, revisionService)
		v1connect.RegisterRoleServiceHandler(server, roleService)
		v1connect.RegisterRolloutServiceHandler(server, rolloutService)
		v1connect.RegisterSettingServiceHandler(server, settingService)
		v1connect.RegisterSheetServiceHandler(server, sheetService)
		v1connect.RegisterSQLServiceHandler(server, sqlService)
		v1connect.RegisterSubscriptionServiceHandler(server, subscriptionService)
		v1connect.RegisterUserServiceHandler(server, userService)
		v1connect.RegisterServiceAccountServiceHandler(server, serviceAccountService)
		v1connect.RegisterWorkloadIdentityServiceHandler(server, workloadIdentityService)
		v1connect.RegisterSavedQueryServiceHandler(server, savedQueryService)
		v1connect.RegisterWorkspaceServiceHandler(server, workspaceService)
	}

	validateInterceptor := validate.NewServerInterceptor()

	// The first-listed interceptor is outermost. Audit wraps ACL, so a call ACL
	// refuses is still streamed to the stdout audit log. Auth stays outside
	// audit: it populates the identity and workspace every row needs. Validation
	// stays inside audit, so the row of a refused call keeps a request that is
	// also invalid. ACL stays last on both chains, because its admission is what
	// the audit interceptor reads as the call reaching its handler.
	connectServer := connect.NewServer(
		apiv1.ErrorInterceptor,
		auth.New(stores, secret, licenseService, bus, profile).Intercept,
		apiv1.NewAuditInterceptor(stores, secret, profile).Intercept,
		validateInterceptor,
		apiv1.NewACLInterceptor(stores, secret, iamManager, profile).Intercept,
	)
	registerServices(connectServer)

	// The internal MCP handler chain: the same service handlers behind an auth
	// interceptor that accepts ONLY the delegated credential minted at the /mcp
	// boundary. It is reachable exclusively through the in-memory transport
	// handed to the MCP server — never bound to a listener, so the internal
	// credential never touches a socket. ACL runs exactly as on the public
	// chain: the credential carries identity + grant state, while authorization
	// is re-resolved live per request.
	//
	// The order is the public chain's plus the MCP ceiling gate and the project
	// limit, which sit inside audit, so their refusals are streamed like ACL's,
	// and outside ACL, because they refuse whatever the caller's RBAC would have
	// allowed. The limit reads the setting the gate stamps. The confirmation is
	// innermost: its form shows stored values, so only a caller who may make the
	// change gets one.
	internalMCPServer := connect.NewServer(
		apiv1.ErrorInterceptor,
		auth.NewInternalMCPAuthInterceptor(stores, secret, profile).Intercept,
		apiv1.NewAuditInterceptor(stores, secret, profile).Intercept,
		validateInterceptor,
		apiv1.NewInternalMCPGateInterceptor(stores),
		apiv1.NewMCPProjectLimitInterceptor(stores),
		apiv1.NewACLInterceptor(stores, secret, iamManager, profile).Intercept,
		apiv1.NewMCPConfirmInterceptor(stores, licenseService, iamManager, profile, sampleManager),
	)
	registerServices(internalMCPServer)
	internalMCPMux := http.NewServeMux()
	connecthttp.Mount(internalMCPMux, internalMCPServer, unlimitedRead)

	// Reflection describes the public services without authentication, so it runs
	// on a server of its own with no interceptors.
	services := serviceNames(connectServer)
	reflectionServer := connect.NewServer()
	grpcreflect.Register(reflectionServer, grpcreflect.WithNamer(grpcreflect.NamerFunc(func() []string { return services })))

	// REST gateway proxy.
	grpcEndpoint := fmt.Sprintf(":%d", profile.Port)
	grpcConn, err := grpc.NewClient(
		grpcEndpoint,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithDefaultCallOptions(
			grpc.MaxCallRecvMsgSize(100*1024*1024), // Set MaxCallRecvMsgSize to 100M so that users can receive up to 100M via REST calls.
		),
	)
	if err != nil {
		return nil, err
	}

	if err := v1pb.RegisterAIServiceHandler(ctx, mux, grpcConn); err != nil {
		return nil, err
	}
	if err := v1pb.RegisterAccessGrantServiceHandler(ctx, mux, grpcConn); err != nil {
		return nil, err
	}
	if err := v1pb.RegisterActuatorServiceHandler(ctx, mux, grpcConn); err != nil {
		return nil, err
	}
	if err := v1pb.RegisterAuditLogServiceHandler(ctx, mux, grpcConn); err != nil {
		return nil, err
	}
	if err := v1pb.RegisterAuthServiceHandler(ctx, mux, grpcConn); err != nil {
		return nil, err
	}
	if err := v1pb.RegisterCelServiceHandler(ctx, mux, grpcConn); err != nil {
		return nil, err
	}
	if err := v1pb.RegisterChangelogServiceHandler(ctx, mux, grpcConn); err != nil {
		return nil, err
	}
	if err := v1pb.RegisterDatabaseCatalogServiceHandler(ctx, mux, grpcConn); err != nil {
		return nil, err
	}
	if err := v1pb.RegisterDatabaseGroupServiceHandler(ctx, mux, grpcConn); err != nil {
		return nil, err
	}
	if err := v1pb.RegisterDatabaseServiceHandler(ctx, mux, grpcConn); err != nil {
		return nil, err
	}
	if err := v1pb.RegisterGroupServiceHandler(ctx, mux, grpcConn); err != nil {
		return nil, err
	}
	if err := v1pb.RegisterIdentityProviderServiceHandler(ctx, mux, grpcConn); err != nil {
		return nil, err
	}
	if err := v1pb.RegisterInstanceRoleServiceHandler(ctx, mux, grpcConn); err != nil {
		return nil, err
	}
	if err := v1pb.RegisterInstanceServiceHandler(ctx, mux, grpcConn); err != nil {
		return nil, err
	}
	if err := v1pb.RegisterIssueServiceHandler(ctx, mux, grpcConn); err != nil {
		return nil, err
	}
	if err := v1pb.RegisterOrgPolicyServiceHandler(ctx, mux, grpcConn); err != nil {
		return nil, err
	}
	if err := v1pb.RegisterPlanServiceHandler(ctx, mux, grpcConn); err != nil {
		return nil, err
	}
	if err := v1pb.RegisterProjectServiceHandler(ctx, mux, grpcConn); err != nil {
		return nil, err
	}
	if err := v1pb.RegisterQueryHistoryServiceHandler(ctx, mux, grpcConn); err != nil {
		return nil, err
	}
	if err := v1pb.RegisterReleaseServiceHandler(ctx, mux, grpcConn); err != nil {
		return nil, err
	}
	if err := v1pb.RegisterReviewConfigServiceHandler(ctx, mux, grpcConn); err != nil {
		return nil, err
	}
	if err := v1pb.RegisterRevisionServiceHandler(ctx, mux, grpcConn); err != nil {
		return nil, err
	}
	if err := v1pb.RegisterRoleServiceHandler(ctx, mux, grpcConn); err != nil {
		return nil, err
	}
	if err := v1pb.RegisterRolloutServiceHandler(ctx, mux, grpcConn); err != nil {
		return nil, err
	}
	if err := v1pb.RegisterSettingServiceHandler(ctx, mux, grpcConn); err != nil {
		return nil, err
	}
	if err := v1pb.RegisterSheetServiceHandler(ctx, mux, grpcConn); err != nil {
		return nil, err
	}
	if err := v1pb.RegisterSQLServiceHandler(ctx, mux, grpcConn); err != nil {
		return nil, err
	}
	if err := v1pb.RegisterSubscriptionServiceHandler(ctx, mux, grpcConn); err != nil {
		return nil, err
	}
	if err := v1pb.RegisterUserServiceHandler(ctx, mux, grpcConn); err != nil {
		return nil, err
	}
	if err := v1pb.RegisterServiceAccountServiceHandler(ctx, mux, grpcConn); err != nil {
		return nil, err
	}
	if err := v1pb.RegisterWorkloadIdentityServiceHandler(ctx, mux, grpcConn); err != nil {
		return nil, err
	}
	if err := v1pb.RegisterSavedQueryServiceHandler(ctx, mux, grpcConn); err != nil {
		return nil, err
	}
	if err := v1pb.RegisterWorkspaceServiceHandler(ctx, mux, grpcConn); err != nil {
		return nil, err
	}
	// Register echo routes for mux and connectHandlers
	e.GET("/v1:adminExecute", echo.WrapHandler(wsproxy.WebsocketProxy(
		mux,
		wsproxy.WithTokenCookieName("access-token"),
		// 100M.
		wsproxy.WithMaxRespBodyBufferSize(100*1024*1024),
	)), checkWebSocketOrigin(stores, profile))
	e.Any("/v1/*", echo.WrapHandler(mux))

	// Register Connect RPC handlers
	connectMux := http.NewServeMux()
	connecthttp.Mount(connectMux, connectServer, unlimitedRead)
	connecthttp.Mount(connectMux, reflectionServer)
	for _, server := range []*connect.Server{connectServer, reflectionServer} {
		for _, service := range serviceNames(server) {
			e.Any("/"+service+"/*", echo.WrapHandler(connectMux))
		}
	}

	return internalMCPMux, nil
}

// serviceNames returns the names of the services registered on server.
func serviceNames(server *connect.Server) []string {
	var names []string
	for spec := range server.Specs() {
		service, _, _ := strings.Cut(strings.TrimPrefix(spec.Procedure, "/"), "/")
		if !slices.Contains(names, service) {
			names = append(names, service)
		}
	}
	return names
}
