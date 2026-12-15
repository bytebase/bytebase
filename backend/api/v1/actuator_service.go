package v1

import (
	"context"
	"log/slog"
	"time"

	"connectrpc.com/connect"
	"github.com/hashicorp/golang-lru/v2/expirable"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/pkg/errors"

	"github.com/bytebase/bytebase/backend/api/auth"
	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/log"
	"github.com/bytebase/bytebase/backend/component/config"
	"github.com/bytebase/bytebase/backend/component/sample"
	"github.com/bytebase/bytebase/backend/enterprise"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/generated-go/v1/v1connect"
	"github.com/bytebase/bytebase/backend/store"
)

// ActuatorService implements the Connect RPC interface for ActuatorService.
type ActuatorService struct {
	v1connect.UnimplementedActuatorServiceHandler
	store          *store.Store
	profile        *config.Profile
	licenseService *enterprise.LicenseService
	sampleManager  sample.Manager

	activeVCSUserCountSnapshot *expirable.LRU[string, int]
}

const activeVCSUserCountSnapshotTTL = time.Minute

// NewActuatorService creates a new ActuatorService.
func NewActuatorService(
	store *store.Store,
	profile *config.Profile,
	licenseService *enterprise.LicenseService,
	sampleManager sample.Manager,
) *ActuatorService {
	return &ActuatorService{
		store:                      store,
		profile:                    profile,
		licenseService:             licenseService,
		sampleManager:              sampleManager,
		activeVCSUserCountSnapshot: expirable.NewLRU[string, int](1024, nil, activeVCSUserCountSnapshotTTL),
	}
}

// GetActuatorInfo gets the actuator info.
// The workspace is resolved from the authenticated token.
func (s *ActuatorService) GetActuatorInfo(
	ctx context.Context,
	_ *connect.Request[v1pb.GetActuatorInfoRequest],
) (*connect.Response[v1pb.ActuatorInfo], error) {
	user, authenticated := GetUserFromContext(ctx)
	if !authenticated || user == nil {
		return nil, connect.NewError(connect.CodeUnauthenticated, errors.New("user not found"))
	}

	workspaceID := common.GetWorkspaceIDFromContext(ctx)
	if workspaceID == "" {
		return nil, connect.NewError(connect.CodeInternal, errors.New("authenticated workspace not found"))
	}

	info, err := s.getServerInfo(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(info), nil
}

// actuatorMCPSetting is the MCP policy actuator info discloses: the resolution
// the gate admitted this request under when there is one, else a fresh read.
// The consent page derives its states from this alone, so it is the backend
// receipt for what the page may show. A row this build cannot parse leaves the
// setting absent rather than refusing the whole bootstrap response — the policy
// page then withholds editing instead of showing a guessed ceiling. A ceiling
// nobody serves arrives as the stored number: a client that has no name for it
// is exactly the client that must not disclose it.
func actuatorMCPSetting(ctx context.Context, reader mcpSettingsReader, workspaceID string) *v1pb.MCPSetting {
	mcpSetting, err := mcpSettingsForCurrentWorkspace(ctx, reader, workspaceID)
	if err != nil {
		slog.Error("failed to read the MCP setting", slog.String("workspace", workspaceID), log.BBError(err))
		return nil
	}
	return convertToMCPSetting(mcpSetting)
}

func actuatorAIEnabled(setting *storepb.AISetting, err error) bool {
	return err == nil && setting != nil && setting.Enabled
}

func actuatorAISQLReviewEnabled(setting *storepb.AISetting, err error) bool {
	return err == nil && setting != nil && setting.SqlReviewEnabled
}

func (s *ActuatorService) getServerInfo(ctx context.Context, workspaceID string) (*v1pb.ActuatorInfo, error) {
	serverInfo := v1pb.ActuatorInfo{
		Version:             s.profile.Version,
		GitCommit:           s.profile.GitCommit,
		Saas:                s.profile.SaaS,
		LastActiveTime:      timestamppb.New(time.Unix(s.profile.LastActiveTS.Load(), 0)),
		ExternalUrlFromFlag: s.profile.ExternalURL != "",
		ReplicaCount:        int32(s.licenseService.CountActiveReplicas(ctx)),
		ExternalUrl:         s.profile.ExternalURL,
		Sample:              &v1pb.SampleInfo{},
	}

	if workspaceID != "" {
		serverInfo.Workspace = common.FormatWorkspace(workspaceID)
		serverInfo.McpSetting = actuatorMCPSetting(ctx, s.store, workspaceID)
		// Read past the setting cache like the review gates, so the switch shown
		// to users without bb.settings.get matches what the review enforces.
		aiSetting, err := s.store.GetAISettingUncached(ctx, workspaceID)
		if err != nil {
			slog.Error("failed to read the AI setting", slog.String("workspace", workspaceID), log.BBError(err))
		}
		serverInfo.AiEnabled = actuatorAIEnabled(aiSetting, err)
		serverInfo.AiSqlReviewEnabled = actuatorAISQLReviewEnabled(aiSetting, err)
		if s.sampleManager != nil {
			serverInfo.Sample.Available = s.sampleManager.CheckAvailable(ctx) == nil
			instances, err := s.sampleManager.ListInstances(ctx, workspaceID)
			if err != nil {
				slog.Error("failed to list sample instances", log.BBError(err), slog.String("workspace", workspaceID))
				instances = nil
			}
			for _, instance := range instances {
				item := &v1pb.SampleInfo_Instance{Instance: instance.Name}
				if instance.ExpireTime != nil {
					item.ExpireTime = timestamppb.New(*instance.ExpireTime)
				}
				serverInfo.Sample.Instances = append(serverInfo.Sample.Instances, item)
			}
		}

		defaultProjectID, err := s.store.GetDefaultProjectID(ctx, workspaceID)
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, errors.Wrapf(err, "failed to get default project"))
		}
		serverInfo.DefaultProject = common.FormatProject(defaultProjectID)

		usedFeatures, err := s.getUsedFeatures(ctx, workspaceID)
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, errors.Wrapf(err, "failed to get used features"))
		}
		// A different replica may have just accepted a license upload. HA already
		// bypasses the setting cache; refresh the local license before counting.
		if s.profile.HA && !s.profile.SaaS {
			s.licenseService.InvalidateCache(workspaceID)
		}
		unlicensedFeatures := s.getUnlicensedFeatures(ctx, workspaceID, usedFeatures)
		var unlicensedFeaturesString []string
		for _, f := range unlicensedFeatures {
			unlicensedFeaturesString = append(unlicensedFeaturesString, f.String())
		}
		serverInfo.UnlicensedFeatures = unlicensedFeaturesString

		iamPolicy, err := s.store.GetWorkspaceIamPolicy(ctx, workspaceID)
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, err)
		}
		userCountInIam, err := countUsersInIamPolicy(ctx, s.store, workspaceID, iamPolicy.Policy, s.profile.SaaS)
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to count users in IAM policy"))
		}
		serverInfo.UserCountInIam = int32(userCountInIam)

		activeVCSUserCount, err := s.getActiveVCSUserCount(ctx, workspaceID)
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to count active VCS users"))
		}
		serverInfo.ActiveVcsUserCount = int32(activeVCSUserCount)

		setting, err := s.store.GetWorkspaceProfileSetting(ctx, workspaceID)
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, errors.Wrapf(err, "failed to find workspace setting"))
		}
		// Prefer command-line flag over database value for external URL
		externalURL := setting.ExternalUrl
		if s.profile.ExternalURL != "" {
			externalURL = s.profile.ExternalURL
		}
		serverInfo.ExternalUrl = externalURL

		activeInstanceCount, err := s.store.CountActiveInstances(ctx, workspaceID)
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, errors.Wrapf(err, "failed to count total instance"))
		}
		serverInfo.TotalInstanceCount = int32(activeInstanceCount)

		if s.licenseService.IsUnifiedInstanceLicense(ctx, workspaceID) {
			serverInfo.ActivatedInstanceCount = int32(activeInstanceCount)
		} else {
			activatedInstanceCount, err := s.store.GetActivatedInstanceCount(ctx, workspaceID)
			if err != nil {
				return nil, connect.NewError(connect.CodeInternal, errors.Wrapf(err, "failed to count activated instance"))
			}
			serverInfo.ActivatedInstanceCount = int32(activatedInstanceCount)
		}
	}

	return &serverInfo, nil
}

func (s *ActuatorService) getActiveVCSUserCount(ctx context.Context, workspaceID string) (int, error) {
	if count, ok := s.activeVCSUserCountSnapshot.Get(workspaceID); ok {
		return count, nil
	}

	count, err := s.store.CountActiveVCSProviderUsers(ctx, workspaceID, vcsProviderUserActiveWindow)
	if err != nil {
		return 0, err
	}
	s.activeVCSUserCountSnapshot.Add(workspaceID, count)
	return count, nil
}

func (s *ActuatorService) getUsedFeatures(ctx context.Context, workspaceID string) ([]v1pb.PlanFeature, error) {
	var features []v1pb.PlanFeature

	// idp
	idps, err := s.store.ListIdentityProviders(ctx, &store.FindIdentityProviderMessage{Workspace: &workspaceID})
	if err != nil {
		return nil, errors.Wrapf(err, "failed to list identity providers")
	}
	// TODO(d): use fine-grained feature control for SSO.
	if len(idps) > 0 {
		features = append(features, v1pb.PlanFeature_FEATURE_ENTERPRISE_SSO)
	}

	setting, err := s.store.GetWorkspaceProfileSetting(ctx, workspaceID)
	if err != nil {
		return nil, errors.Wrapf(err, "failed to get workspace general setting")
	}
	if setting.DisallowSignup {
		features = append(features, v1pb.PlanFeature_FEATURE_DISALLOW_SELF_SERVICE_SIGNUP)
	}
	if setting.Require_2Fa {
		features = append(features, v1pb.PlanFeature_FEATURE_TWO_FA)
	}
	if setting.GetRefreshTokenDuration().GetSeconds() > 0 && float64(setting.GetRefreshTokenDuration().GetSeconds()) != auth.DefaultRefreshTokenDuration.Seconds() {
		features = append(features, v1pb.PlanFeature_FEATURE_TOKEN_DURATION_CONTROL)
	}
	if setting.GetAnnouncement().GetText() != "" {
		features = append(features, v1pb.PlanFeature_FEATURE_DASHBOARD_ANNOUNCEMENT)
	}
	if setting.Watermark {
		features = append(features, v1pb.PlanFeature_FEATURE_WATERMARK)
	}
	ws, err := s.store.GetWorkspaceByID(ctx, workspaceID)
	if err == nil && ws != nil && ws.Payload.GetLogo() != "" {
		features = append(features, v1pb.PlanFeature_FEATURE_CUSTOM_LOGO)
	}

	// environment tier
	environments, err := s.store.GetEnvironment(ctx, workspaceID)
	if err != nil {
		return nil, errors.Wrapf(err, "failed to get environment setting")
	}
	for _, env := range environments.GetEnvironments() {
		if v, ok := env.Tags["protected"]; ok && v == "protected" {
			features = append(features, v1pb.PlanFeature_FEATURE_ENVIRONMENT_TIERS)
			break
		}
	}

	// database group
	projects, err := s.store.ListProjects(ctx, &store.FindProjectMessage{
		Workspace:   workspaceID,
		ShowDeleted: false,
	})
	if err != nil {
		return nil, errors.Wrapf(err, "failed to list projects")
	}
	projectIDs := make([]string, 0, len(projects))
	for _, project := range projects {
		projectIDs = append(projectIDs, project.ResourceID)
	}
	if len(projectIDs) == 0 {
		return features, nil
	}
	databaseGroups, err := s.store.ListDatabaseGroups(ctx, &store.FindDatabaseGroupMessage{
		ProjectIDs: projectIDs,
	})
	if err != nil {
		return nil, errors.Wrapf(err, "failed to list database groups")
	}
	if len(databaseGroups) > 0 {
		features = append(features, v1pb.PlanFeature_FEATURE_DATABASE_GROUPS)
	}
	return features, nil
}

func (s *ActuatorService) getUnlicensedFeatures(ctx context.Context, workspaceID string, features []v1pb.PlanFeature) []v1pb.PlanFeature {
	var unlicensedFeatures []v1pb.PlanFeature
	for _, feature := range features {
		if err := s.licenseService.IsFeatureEnabled(ctx, workspaceID, feature); err != nil {
			unlicensedFeatures = append(unlicensedFeatures, feature)
		}
	}
	return unlicensedFeatures
}

// convertToV1PasswordRestriction converts store PasswordRestriction to v1 PasswordRestriction.
func convertToV1PasswordRestriction(pr *storepb.WorkspaceProfileSetting_PasswordRestriction) *v1pb.WorkspaceProfileSetting_PasswordRestriction {
	if pr == nil {
		return nil
	}
	return &v1pb.WorkspaceProfileSetting_PasswordRestriction{
		MinLength:                         pr.MinLength,
		RequireNumber:                     pr.RequireNumber,
		RequireLetter:                     pr.RequireLetter,
		RequireUppercaseLetter:            pr.RequireUppercaseLetter,
		RequireSpecialCharacter:           pr.RequireSpecialCharacter,
		RequireResetPasswordForFirstLogin: pr.RequireResetPasswordForFirstLogin,
		PasswordRotation:                  pr.PasswordRotation,
	}
}
