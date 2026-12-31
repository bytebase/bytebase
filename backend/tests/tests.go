// Package tests provides integration tests for backend services.
package tests

import (
	"context"
	"database/sql"
	_ "embed"
	"fmt"
	"net/http"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	"github.com/pkg/errors"
	"github.com/stretchr/testify/require"
	"go.uber.org/multierr"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/fieldmaskpb"

	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/generated-go/v1/v1connect"

	// Import pg driver.
	// init() in pgx/v5/stdlib will register it's pgx driver.
	_ "github.com/jackc/pgx/v5/stdlib"

	"github.com/bytebase/bytebase/backend/common"
	component "github.com/bytebase/bytebase/backend/component/config"
	"github.com/bytebase/bytebase/backend/server"
)

// authInterceptor adds the authentication header to every call.
type authInterceptor struct {
	token string
}

func (a *authInterceptor) Intercept(next connect.ClientFunc) connect.ClientFunc {
	return func(ctx context.Context, spec connect.Spec) (connect.ClientStream, error) {
		if info, ok := connect.CallInfoForClientContext(ctx); ok && a.token != "" {
			info.RequestHeader().Set("Authorization", fmt.Sprintf("Bearer %s", a.token))
		}
		return next(ctx, spec)
	}
}

var (
	migrationStatement1 = `
	CREATE TABLE book (
		id SERIAL PRIMARY KEY,
		name TEXT
	);`

	//go:embed test-data/book_schema.result
	wantBookSchema string

	dataUpdateStatement = `
	INSERT INTO book(name) VALUES
		('byte'),
		(NULL);
	`
)

type controller struct {
	server                        *server.Server
	profile                       *component.Profile
	client                        *http.Client
	authInterceptor               *authInterceptor
	issueServiceClient            v1connect.IssueServiceClient
	rolloutServiceClient          v1connect.RolloutServiceClient
	planServiceClient             v1connect.PlanServiceClient
	roleServiceClient             v1connect.RoleServiceClient
	orgPolicyServiceClient        v1connect.OrgPolicyServiceClient
	reviewConfigServiceClient     v1connect.ReviewConfigServiceClient
	projectServiceClient          v1connect.ProjectServiceClient
	databaseGroupServiceClient    v1connect.DatabaseGroupServiceClient
	authServiceClient             v1connect.AuthServiceClient
	userServiceClient             v1connect.UserServiceClient
	settingServiceClient          v1connect.SettingServiceClient
	instanceServiceClient         v1connect.InstanceServiceClient
	changelogServiceClient        v1connect.ChangelogServiceClient
	databaseServiceClient         v1connect.DatabaseServiceClient
	databaseCatalogServiceClient  v1connect.DatabaseCatalogServiceClient
	sheetServiceClient            v1connect.SheetServiceClient
	savedQueryServiceClient       v1connect.SavedQueryServiceClient
	sqlServiceClient              v1connect.SQLServiceClient
	queryHistoryServiceClient     v1connect.QueryHistoryServiceClient
	subscriptionServiceClient     v1connect.SubscriptionServiceClient
	actuatorServiceClient         v1connect.ActuatorServiceClient
	workspaceServiceClient        v1connect.WorkspaceServiceClient
	releaseServiceClient          v1connect.ReleaseServiceClient
	revisionServiceClient         v1connect.RevisionServiceClient
	groupServiceClient            v1connect.GroupServiceClient
	auditLogServiceClient         v1connect.AuditLogServiceClient
	serviceAccountServiceClient   v1connect.ServiceAccountServiceClient
	workloadIdentityServiceClient v1connect.WorkloadIdentityServiceClient
	accessGrantServiceClient      v1connect.AccessGrantServiceClient
	identityProviderServiceClient v1connect.IdentityProviderServiceClient
	instanceRoleServiceClient     v1connect.InstanceRoleServiceClient

	project *v1pb.Project

	rootURL       string
	apiURL        string
	v1APIURL      string
	principalName string
}

var (
	mu       sync.Mutex
	nextPort = time.Now().Second()*200 + 5010

	externalPgHost string
	externalPgPort string

	nextDatabaseNumber = 20210113
)

func getTestPort() int {
	mu.Lock()
	defer mu.Unlock()
	p := nextPort
	nextPort += 2
	return p
}

// getTestDatabaseString returns a unique database name in external pg database server.
func getTestDatabaseString() string {
	mu.Lock()
	defer mu.Unlock()
	p := nextDatabaseNumber
	nextDatabaseNumber++
	return fmt.Sprintf("bbtest%d", p)
}

var (
	sharedServerOnce sync.Once
	sharedServerCtl  *controller
	sharedServerErr  error
)

// sharedServer boots the package's one server, on the first test that asks for
// it; startMain shuts it down.
func sharedServer(t *testing.T) *controller {
	t.Helper()
	sharedServerOnce.Do(func() {
		ctl := &controller{}
		if _, err := ctl.StartServerWithExternalPg(context.Background()); err != nil {
			sharedServerErr = err
			return
		}
		sharedServerCtl = ctl
	})
	require.NoError(t, sharedServerErr)
	return sharedServerCtl
}

// startWorkspace gives the test a server, and so a workspace, of its own. Use it
// when the test writes what the workspace shares — a setting, a workspace or
// environment policy, the license, the IAM policy, a workspace-scoped ID, the
// demo principal's credentials — or asserts on a workspace-wide list.
func startWorkspace(ctx context.Context, t *testing.T, configure ...func(*component.Profile)) (*controller, context.Context) {
	t.Helper()
	ctl := &controller{}
	ctx, err := ctl.StartServerWithExternalPg(ctx, configure...)
	require.NoError(t, err)
	t.Cleanup(func() { _ = ctl.Close(ctx) })
	return ctl, ctx
}

// startProject gives the test a project of its own on that server. Project is
// Bytebase's tenancy boundary, so it is the test boundary here too: the server,
// workspace, license and environments are built once, not once per test.
func startProject(ctx context.Context, t *testing.T) (*controller, context.Context) {
	t.Helper()
	base := sharedServer(t)

	ctl := &controller{
		server:   base.server,
		profile:  base.profile,
		client:   base.client,
		rootURL:  base.rootURL,
		apiURL:   base.apiURL,
		v1APIURL: base.v1APIURL,
	}
	ctl.newClients()
	ctl.authInterceptor.token = base.authInterceptor.token
	ctl.principalName = base.principalName

	projectID := generateRandomString("project")
	resp, err := ctl.projectServiceClient.CreateProject(ctx, &v1pb.CreateProjectRequest{
		Project: &v1pb.Project{
			Title:             projectID,
			AllowSelfApproval: true,
		},
		ProjectId: projectID,
	})
	require.NoError(t, err)
	ctl.project = resp
	return ctl, ctx
}

// StartServerWithExternalPg starts the main server with external Postgres.
// configure adjusts the server profile before the server starts.
func (ctl *controller) StartServerWithExternalPg(ctx context.Context, configure ...func(*component.Profile)) (context.Context, error) {
	pgMainURL := fmt.Sprintf("postgresql://postgres:root-password@%s:%s/postgres", externalPgHost, externalPgPort)
	db, err := sql.Open("pgx", pgMainURL)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	databaseName := getTestDatabaseString()
	if _, err := db.Exec(fmt.Sprintf("CREATE DATABASE %s", databaseName)); err != nil {
		return nil, err
	}

	pgURL := fmt.Sprintf("postgresql://postgres:root-password@%s:%s/%s", externalPgHost, externalPgPort, databaseName)
	serverPort := getTestPort()
	profile := getTestProfileWithExternalPg(serverPort, pgURL)
	for _, c := range configure {
		c(profile)
	}
	server, err := server.NewServer(ctx, profile)
	if err != nil {
		return nil, err
	}
	ctl.server = server
	ctl.profile = profile

	metaCtx, err := ctl.start(ctx, serverPort)
	if err != nil {
		return nil, err
	}
	if err := ctl.setLicense(metaCtx); err != nil {
		return nil, err
	}
	if err := ctl.initWorkspaceProfile(metaCtx); err != nil {
		return nil, err
	}
	for _, environment := range []string{"test", "prod"} {
		if _, err := ctl.orgPolicyServiceClient.CreatePolicy(metaCtx, &v1pb.CreatePolicyRequest{
			Parent: fmt.Sprintf("environments/%s", environment),
			Policy: &v1pb.Policy{
				Type: v1pb.PolicyType_ROLLOUT_POLICY,
				Policy: &v1pb.Policy_RolloutPolicy{
					RolloutPolicy: &v1pb.RolloutPolicy{
						Automatic: false,
					},
				},
			},
		}); err != nil {
			return nil, err
		}
	}

	projectID := "test-project"
	resp, err := ctl.projectServiceClient.CreateProject(metaCtx, &v1pb.CreateProjectRequest{
		Project: &v1pb.Project{
			Title:             projectID,
			AllowSelfApproval: true,
		},
		ProjectId: projectID,
	})
	if err != nil {
		return nil, err
	}
	ctl.project = resp

	return metaCtx, nil
}

func (ctl *controller) initWorkspaceProfile(ctx context.Context) error {
	// Don't set external_url in the database if it's set via profile (command-line flag),
	// as our validation will reject it. The profile value takes precedence at runtime.
	_, err := ctl.settingServiceClient.UpdateSetting(ctx, &v1pb.UpdateSettingRequest{
		AllowMissing: true,
		Setting: &v1pb.Setting{
			Name: "settings/" + v1pb.Setting_WORKSPACE_PROFILE.String(),
			Value: &v1pb.SettingValue{
				Value: &v1pb.SettingValue_WorkspaceProfile{
					WorkspaceProfile: &v1pb.WorkspaceProfileSetting{
						DisallowSignup: false,
					},
				},
			},
		},
		UpdateMask: &fieldmaskpb.FieldMask{
			Paths: []string{
				"value.workspace_profile.disallow_signup",
			},
		},
	})
	return err
}

// GetTestProfileWithExternalPg will return a profile for testing with external Postgres.
// We require port as an argument of GetTestProfile so that test can run in parallel in different ports,
// pgURL for connect to Postgres.
func getTestProfileWithExternalPg(port int, pgURL string) *component.Profile {
	return &component.Profile{
		Mode:        common.ReleaseModeDev,
		ExternalURL: fmt.Sprintf("http://localhost:%d", port),
		Port:        port,
		PgURL:       pgURL,
	}
}

// start only called by StartServer() and StartServerWithExternalPg().
func (ctl *controller) start(ctx context.Context, port int) (context.Context, error) {
	ctl.rootURL = fmt.Sprintf("http://localhost:%d", port)
	ctl.apiURL = fmt.Sprintf("http://localhost:%d/api", port)
	ctl.v1APIURL = fmt.Sprintf("http://localhost:%d/v1", port)

	errChan := make(chan error, 1)

	go func() {
		if err := ctl.server.Run(ctx, port); err != nil {
			errChan <- errors.Wrap(err, "failed to run main server")
		}
	}()

	// initialize controller clients. The server serves HTTP/2 without TLS, so
	// the transport carries UnencryptedHTTP2 and not HTTP1: with both set it
	// picks HTTP/1.1 for an http:// URL, which the streaming RPCs cannot use.
	protocols := new(http.Protocols)
	protocols.SetUnencryptedHTTP2(true)
	ctl.client = &http.Client{
		Transport: &http.Transport{Protocols: protocols},
	}

	ctl.newClients()

	if err := ctl.waitForHealthz(ctx); err != nil {
		return nil, errors.Wrap(err, "failed to wait for healthz")
	}
	authToken, err := ctl.signupAndLogin(ctx)
	if err != nil {
		return nil, err
	}
	ctl.authInterceptor.token = authToken

	return ctx, nil
}

// newClients builds the controller's service clients over an auth interceptor
// of its own. A test that logs in as another principal moves only its own
// token, which is what lets several controllers share one server.
func (ctl *controller) newClients() {
	ctl.authInterceptor = &authInterceptor{}
	client := connect.NewClient(connecthttp.NewTransport(ctl.client, ctl.rootURL, connecthttp.WithReadMaxBytes(0)), ctl.authInterceptor.Intercept)

	ctl.issueServiceClient = v1connect.NewIssueServiceClient(client)
	ctl.rolloutServiceClient = v1connect.NewRolloutServiceClient(client)
	ctl.planServiceClient = v1connect.NewPlanServiceClient(client)
	ctl.roleServiceClient = v1connect.NewRoleServiceClient(client)
	ctl.orgPolicyServiceClient = v1connect.NewOrgPolicyServiceClient(client)
	ctl.reviewConfigServiceClient = v1connect.NewReviewConfigServiceClient(client)
	ctl.projectServiceClient = v1connect.NewProjectServiceClient(client)
	ctl.databaseGroupServiceClient = v1connect.NewDatabaseGroupServiceClient(client)
	ctl.authServiceClient = v1connect.NewAuthServiceClient(client)
	ctl.identityProviderServiceClient = v1connect.NewIdentityProviderServiceClient(client)
	ctl.instanceRoleServiceClient = v1connect.NewInstanceRoleServiceClient(client)
	ctl.userServiceClient = v1connect.NewUserServiceClient(client)
	ctl.settingServiceClient = v1connect.NewSettingServiceClient(client)
	ctl.instanceServiceClient = v1connect.NewInstanceServiceClient(client)
	ctl.changelogServiceClient = v1connect.NewChangelogServiceClient(client)
	ctl.databaseServiceClient = v1connect.NewDatabaseServiceClient(client)
	ctl.databaseCatalogServiceClient = v1connect.NewDatabaseCatalogServiceClient(client)
	ctl.sheetServiceClient = v1connect.NewSheetServiceClient(client)
	ctl.savedQueryServiceClient = v1connect.NewSavedQueryServiceClient(client)
	ctl.sqlServiceClient = v1connect.NewSQLServiceClient(client)
	ctl.queryHistoryServiceClient = v1connect.NewQueryHistoryServiceClient(client)
	ctl.subscriptionServiceClient = v1connect.NewSubscriptionServiceClient(client)
	ctl.actuatorServiceClient = v1connect.NewActuatorServiceClient(client)
	ctl.workspaceServiceClient = v1connect.NewWorkspaceServiceClient(client)
	ctl.releaseServiceClient = v1connect.NewReleaseServiceClient(client)
	ctl.revisionServiceClient = v1connect.NewRevisionServiceClient(client)
	ctl.groupServiceClient = v1connect.NewGroupServiceClient(client)
	ctl.auditLogServiceClient = v1connect.NewAuditLogServiceClient(client)
	ctl.serviceAccountServiceClient = v1connect.NewServiceAccountServiceClient(client)
	ctl.workloadIdentityServiceClient = v1connect.NewWorkloadIdentityServiceClient(client)
	ctl.accessGrantServiceClient = v1connect.NewAccessGrantServiceClient(client)
}

func (ctl *controller) waitForHealthz(ctx context.Context) error {
	begin := time.Now()
	ticker := time.NewTicker(100 * time.Millisecond)
	timer := time.NewTimer(10 * time.Second)
	defer ticker.Stop()
	defer timer.Stop()
	for {
		select {
		case <-ticker.C:
			_, err := ctl.authServiceClient.GetAuthenticationInfo(ctx, &v1pb.GetAuthenticationInfoRequest{})
			if err != nil && status.Code(err) == codes.Unavailable {
				continue
			}
			if err != nil {
				return err
			}
			return nil
		case end := <-timer.C:
			return errors.Errorf("cannot wait for healthz in duration: %v", end.Sub(begin).Seconds())
		}
	}
}

// Close closes long running resources.
func (ctl *controller) Close(ctx context.Context) error {
	var e error
	// Drop the client's idle HTTP/2 connection before shutting the server down.
	// Otherwise httpServer.Shutdown waits out the idle connection, ~1s per test.
	if ctl.client != nil {
		ctl.client.CloseIdleConnections()
	}
	if ctl.server != nil {
		if err := ctl.server.Shutdown(ctx); err != nil {
			e = multierr.Append(e, err)
		}
	}
	return e
}

// signupAndLogin will signup and login as user demo@example.com.
// addMemberToWorkspaceIAM adds a member as workspace role to the current
// workspace. The policy is a single row behind an etag, so two tests granting
// at once make one of them lose; re-read and re-apply, rather than making every
// test that grants take a workspace of its own.
func (ctl *controller) addMemberToWorkspaceIAM(ctx context.Context, workspace, member, role string) (*v1pb.IamPolicy, error) {
	var conflict error
	for range 20 {
		policyResp, err := ctl.workspaceServiceClient.GetIamPolicy(ctx, &v1pb.GetIamPolicyRequest{
			Resource: workspace,
		})
		if err != nil {
			return nil, err
		}

		policy := policyResp
		found := false
		for _, binding := range policy.Bindings {
			if binding.Role == role {
				binding.Members = append(binding.Members, member)
				found = true
				break
			}
		}
		if !found {
			policy.Bindings = append(policy.Bindings, &v1pb.Binding{
				Role:    role,
				Members: []string{member},
			})
		}

		updated, err := ctl.workspaceServiceClient.SetIamPolicy(ctx, &v1pb.SetIamPolicyRequest{
			Etag:     policy.Etag,
			Policy:   policy,
			Resource: workspace,
		})
		if err != nil {
			if connect.CodeOf(err) != connect.CodeAborted {
				return nil, err
			}
			conflict = err
			time.Sleep(50 * time.Millisecond)
			continue
		}
		return updated, nil
	}
	return nil, conflict
}

func (ctl *controller) signupAndLogin(ctx context.Context) (string, error) {
	// Use Signup API (creates principal + workspace) then Login to get a token.
	if _, err := ctl.authServiceClient.Signup(ctx, &v1pb.SignupRequest{
		Email:    "demo@example.com",
		Password: "1024bytebase",
		Title:    "demo",
	}); err != nil && connect.CodeOf(err) != connect.CodeAlreadyExists {
		return "", err
	}
	loginResp, err := ctl.authServiceClient.Login(ctx, &v1pb.LoginRequest{
		Email:    "demo@example.com",
		Password: "1024bytebase",
	})
	if err != nil {
		return "", err
	}
	ctl.principalName = common.FormatUserEmail("demo@example.com")
	return loginResp.Token, nil
}
