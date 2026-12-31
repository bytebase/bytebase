package v1

import (
	"context"
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"time"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connectproto"
	"github.com/pkg/errors"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"

	"github.com/bytebase/bytebase/backend/api/auth"
	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/log"
	"github.com/bytebase/bytebase/backend/common/permission"
	"github.com/bytebase/bytebase/backend/component/config"
	"github.com/bytebase/bytebase/backend/component/iam"
	"github.com/bytebase/bytebase/backend/component/masker"

	"github.com/bytebase/bytebase/backend/enterprise"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/generated-go/v1/v1connect"
	"github.com/bytebase/bytebase/backend/plugin/mailer"
	"github.com/bytebase/bytebase/backend/plugin/webhook/dingtalk"
	"github.com/bytebase/bytebase/backend/plugin/webhook/feishu"
	"github.com/bytebase/bytebase/backend/plugin/webhook/slack"
	"github.com/bytebase/bytebase/backend/plugin/webhook/teams"
	"github.com/bytebase/bytebase/backend/plugin/webhook/wecom"
	"github.com/bytebase/bytebase/backend/store"
)

// SettingService implements the setting service.
type SettingService struct {
	v1connect.UnimplementedSettingServiceHandler
	store          *store.Store
	profile        *config.Profile
	licenseService *enterprise.LicenseService
	iamManager     *iam.Manager
}

// NewSettingService creates a new setting service.
func NewSettingService(
	store *store.Store,
	profile *config.Profile,
	licenseService *enterprise.LicenseService,
	iamManager *iam.Manager,
) *SettingService {
	return &SettingService{
		store:          store,
		profile:        profile,
		licenseService: licenseService,
		iamManager:     iamManager,
	}
}

// ListSettings lists all settings.
func (s *SettingService) ListSettings(ctx context.Context, _ *v1pb.ListSettingsRequest) (*v1pb.ListSettingsResponse, error) {
	settings, err := s.store.ListSettings(ctx, &store.FindSettingMessage{Workspace: common.GetWorkspaceIDFromContext(ctx)})
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to list settings: %v", err)
	}

	response := &v1pb.ListSettingsResponse{}
	for _, setting := range settings {
		if s.isSettingDisallowed(setting.Name) {
			continue
		}
		if mcpSession(ctx) && !auth.MCPCanReadSetting(convertStoreSettingNameToV1(setting.Name)) {
			continue
		}
		settingMessage, err := settingForCaller(ctx, setting)
		if err != nil {
			return nil, err
		}
		response.Settings = append(response.Settings, settingMessage)
	}
	return response, nil
}

// GetSetting gets the setting by name.
func (s *SettingService) GetSetting(ctx context.Context, request *v1pb.GetSettingRequest) (*v1pb.Setting, error) {
	settingName, err := common.GetSettingName(request.Name)
	if err != nil {
		return nil, connect.Errorf(connect.CodeInvalidArgument, "setting name is invalid: %v", err)
	}
	if settingName == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, "setting name is empty")
	}

	storeSettingName, err := convertStringToSettingName(settingName)
	if err != nil {
		return nil, connect.Errorf(connect.CodeInvalidArgument, "invalid setting name: %v", err)
	}
	if s.isSettingDisallowed(storeSettingName) {
		return nil, connect.NewError(connect.CodeInvalidArgument, "setting is not available")
	}

	var perm permission.Permission
	switch storeSettingName {
	case storepb.SettingName_ENVIRONMENT:
		perm = permission.EnvironmentSettingsGet
	case storepb.SettingName_WORKSPACE_PROFILE:
		perm = permission.WorkspaceProfileSettingsGet
	default:
		perm = permission.SettingsGet
	}
	if err := s.checkSettingPermission(ctx, perm); err != nil {
		return nil, err
	}

	setting, err := s.store.GetSetting(ctx, common.GetWorkspaceIDFromContext(ctx), storeSettingName)
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to get setting: %v", err)
	}
	if setting == nil {
		return nil, connect.Errorf(connect.CodeNotFound, "setting %s not found", settingName)
	}
	settingMessage, err := settingForCaller(ctx, setting)
	if err != nil {
		return nil, err
	}
	return settingMessage, nil
}

// settingForCaller returns setting as the API shows it to the caller.
func settingForCaller(ctx context.Context, setting *store.SettingMessage) (*v1pb.Setting, error) {
	message, err := convertToSettingMessage(setting)
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to convert setting message: %v", err).WithCause(err)
	}
	if mcpSession(ctx) {
		stripMaskingSalts(message)
	}
	return message, nil
}

// mergeSemanticTypes returns the semantic types sent as they are saved over
// stored. An algorithm that is stored as sent is not checked, so types from
// before v1.1 do not block an unrelated edit or a Terraform round trip.
func mergeSemanticTypes(stored *storepb.SemanticTypeSetting, sent *v1pb.SemanticTypeSetting, keepSalts bool) (*storepb.SemanticTypeSetting, error) {
	next := masker.SemanticTypeSettingFromV1(sent)
	if next == nil {
		next = &storepb.SemanticTypeSetting{}
	}
	if keepSalts {
		keepMaskingSalts(stored.GetTypes(), next.GetTypes())
	}
	storedAlgorithms := map[string]*storepb.Algorithm{}
	for _, tp := range stored.GetTypes() {
		storedAlgorithms[tp.GetId()] = tp.GetAlgorithm()
	}
	idMap := make(map[string]bool)
	for _, tp := range next.Types {
		// An empty id marks an untagged column, so no semantic type may claim it.
		if tp.Id == "" {
			return nil, connect.Errorf(connect.CodeInvalidArgument, "semantic type id cannot be empty: %s", tp.Title)
		}
		if tp.Title == "" {
			return nil, connect.Errorf(connect.CodeInvalidArgument, "category title cannot be empty: %s", tp.Id)
		}
		if masker.IsBuiltinSemanticTypeID(tp.Id) {
			return nil, connect.Errorf(connect.CodeInvalidArgument, "semantic type id %q is reserved for built-in semantic types", tp.Id)
		}
		if idMap[tp.Id] {
			return nil, connect.Errorf(connect.CodeInvalidArgument, "duplicate semantic type id: %s", tp.Id)
		}
		if tp.Algorithm != nil && tp.Algorithm.GetMask() == nil {
			tp.Algorithm = nil
		}
		if tp.GetAlgorithm() != nil {
			if prevAlg, existed := storedAlgorithms[tp.Id]; !existed || !proto.Equal(prevAlg, tp.Algorithm) {
				if err := masker.ValidateAlgorithm(tp.GetAlgorithm()); err != nil {
					return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
				}
			}
		}
		idMap[tp.Id] = true
	}
	return next, nil
}

// keepMaskingSalts gives each MD5 algorithm sent without a salt the stored one,
// since an MCP session reads the setting without salts.
func keepMaskingSalts(stored, sent []*storepb.SemanticTypeSetting_SemanticType) {
	salts := map[string]string{}
	for _, semanticType := range stored {
		salts[semanticType.GetId()] = semanticType.GetAlgorithm().GetMd5Mask().GetSalt()
	}
	for _, semanticType := range sent {
		if md5 := semanticType.GetAlgorithm().GetMd5Mask(); md5 != nil && md5.Salt == "" {
			md5.Salt = salts[semanticType.GetId()]
		}
	}
}

// settingAsConfirmed refuses a confirmed change once current is no longer the
// setting the user was shown, in the fields paths name, or whole without paths.
// The approval rules have a tool of their own, which
// identifies them without the setting around them.
func settingAsConfirmed(ctx context.Context, name storepb.SettingName, current proto.Message, existed bool, paths []string) error {
	shown := &v1pb.Setting{Name: common.SettingNamePrefix + convertStoreSettingNameToV1(name).String()}
	if existed {
		var err error
		if shown, err = settingForCaller(ctx, &store.SettingMessage{Name: name, Value: current}); err != nil {
			return err
		}
	}
	var value proto.Message = onlySettingFields(shown, paths)
	if name == storepb.SettingName_WORKSPACE_APPROVAL {
		value = shown.GetValue().GetWorkspaceApproval()
		if confirmed, ok := auth.MCPConfirmedDecisionFromContext(ctx); ok && confirmed.Digest == nil {
			return errStoredChangedSinceAsked()
		}
	}
	if !storedAsConfirmed(ctx, value) {
		return errStoredChangedSinceAsked()
	}
	return nil
}

// stripMaskingSalts blanks the MD5 salt of every semantic type in the setting.
// The salt keeps MD5-masked values from being enumerated offline, so an MCP
// session never receives it, and keepMaskingSalts restores it on a write. The
// console still does: its semantic-type editor writes the whole setting back
// (BOT-78).
func stripMaskingSalts(setting *v1pb.Setting) {
	for _, semanticType := range setting.GetValue().GetSemanticType().GetTypes() {
		if md5 := semanticType.GetAlgorithm().GetMd5Mask(); md5 != nil {
			md5.Salt = ""
		}
	}
}

// SetSetting set the setting by name.
func (s *SettingService) UpdateSetting(ctx context.Context, request *v1pb.UpdateSettingRequest) (*v1pb.Setting, error) {
	user, ok := GetUserFromContext(ctx)
	if !ok {
		return nil, connect.NewError(connect.CodeInternal, "user not found")
	}

	settingName, err := common.GetSettingName(request.Setting.Name)
	if err != nil {
		return nil, err
	}
	if settingName == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, "setting name is empty")
	}
	storeSettingName, err := convertStringToSettingName(settingName)
	if err != nil {
		return nil, connect.Errorf(connect.CodeInvalidArgument, "invalid setting name: %v", err)
	}
	if s.isSettingDisallowed(storeSettingName) {
		return nil, connect.NewError(connect.CodeInvalidArgument, "setting is not available")
	}
	if s.profile.IsFeatureUnavailable(settingName) {
		return nil, connect.Errorf(connect.CodeInvalidArgument, "feature %s is unavailable in current mode", settingName)
	}

	if err := s.checkSettingPermission(ctx, settingUpdatePermission(storeSettingName)); err != nil {
		return nil, err
	}

	workspaceID := common.GetWorkspaceIDFromContext(ctx)

	existedSetting, err := s.store.GetSetting(ctx, workspaceID, storeSettingName)
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to find setting %s with error: %v", settingName, err)
	}
	if existedSetting == nil && !request.AllowMissing {
		return nil, connect.Errorf(connect.CodeNotFound, "setting %s not found", settingName)
	}
	// audit log.
	if existedSetting != nil {
		auditSettingBefore(ctx, existedSetting)
	}

	var storeSettingValue proto.Message
	var mergeStored func(current proto.Message) (proto.Message, error)
	var resetClassification bool
	var classificationConfigID string

	switch storeSettingName {
	case storepb.SettingName_MCP:
		return s.updateMCPSetting(ctx, request, workspaceID)
	case storepb.SettingName_WORKSPACE_PROFILE:
		return s.updateWorkspaceProfileSetting(ctx, request, workspaceID)
	case storepb.SettingName_WORKSPACE_APPROVAL:
		if err := s.licenseService.IsFeatureEnabled(ctx, workspaceID, v1pb.PlanFeature_FEATURE_APPROVAL_WORKFLOW); err != nil {
			return nil, featureAccessError(err)
		}

		payload := &storepb.WorkspaceApprovalSetting{}
		for _, rule := range request.Setting.Value.GetWorkspaceApproval().Rules {
			if rule.Source == v1pb.WorkspaceApprovalSetting_Rule_Source(3) {
				return nil, connect.NewError(connect.CodeInvalidArgument, "EXPORT_DATA approval source is removed from the API")
			}

			if err := common.ValidateApprovalExprForSource(rule.GetCondition().GetExpression(), storepb.WorkspaceApprovalSetting_Rule_Source(rule.Source)); err != nil {
				return nil, err
			}

			if err := validateApprovalTemplate(rule.Template); err != nil {
				return nil, connect.Errorf(connect.CodeInvalidArgument, "invalid approval template: %v, err: %v", rule.Template, err)
			}

			flow := convertApprovalFlow(rule.Template.Flow)
			payload.Rules = append(payload.Rules, &storepb.WorkspaceApprovalSetting_Rule{
				Condition: rule.Condition,
				Source:    storepb.WorkspaceApprovalSetting_Rule_Source(rule.Source),
				Template: &storepb.ApprovalTemplate{
					Flow:        flow,
					Title:       rule.Template.Title,
					Description: rule.Template.Description,
				},
			})
		}
		storeSettingValue = payload
	case storepb.SettingName_APP_IM:
		return s.updateAppIMSetting(ctx, request, workspaceID, user)
	case storepb.SettingName_DATA_CLASSIFICATION:
		if err := s.licenseService.IsFeatureEnabled(ctx, workspaceID, v1pb.PlanFeature_FEATURE_DATA_CLASSIFICATION); err != nil {
			return nil, featureAccessError(err)
		}
		payload := convertDataClassificationSetting(request.Setting.Value.GetDataClassification())
		// it's a temporary solution to limit only 1 classification config before we support manage it in the UX.
		if len(payload.Configs) > 1 {
			return nil, connect.NewError(connect.CodeInvalidArgument, "only support define 1 classification config for now")
		}
		if len(payload.Configs) == 1 {
			config := payload.Configs[0]
			if len(config.Classification) == 0 {
				return nil, connect.NewError(connect.CodeInvalidArgument, "missing classification map")
			}
			if len(config.Levels) == 0 {
				return nil, connect.NewError(connect.CodeInvalidArgument, "levels must not be empty")
			}
			// Validate that level numbers are unique and consecutive starting from 1.
			seen := make(map[int32]bool, len(config.Levels))
			for _, level := range config.Levels {
				if seen[level.Level] {
					return nil, connect.Errorf(connect.CodeInvalidArgument, "duplicate level number: %d", level.Level)
				}
				seen[level.Level] = true
			}
			for i := 1; i <= len(config.Levels); i++ {
				if !seen[int32(i)] {
					return nil, connect.Errorf(connect.CodeInvalidArgument, "levels must be consecutive integers starting from 1, missing level %d", i)
				}
			}
			// Validate that classification level references are valid.
			for id, c := range config.Classification {
				if c.Level != nil && (*c.Level < 1 || *c.Level > int32(len(config.Levels))) {
					return nil, connect.Errorf(connect.CodeInvalidArgument, "classification %q references invalid level %d", id, *c.Level)
				}
			}
			classificationConfigID = config.Id
		}
		resetClassification = true
		storeSettingValue = payload
	case storepb.SettingName_SEMANTIC_TYPES:
		// A save merges again, onto the locked row.
		mergeStored = func(current proto.Message) (proto.Message, error) {
			return mergeSemanticTypes(messageAs[*storepb.SemanticTypeSetting](current), request.Setting.Value.GetSemanticType(), mcpSession(ctx))
		}
		stored := &storepb.SemanticTypeSetting{}
		if existedSetting != nil {
			stored = messageAs[*storepb.SemanticTypeSetting](existedSetting.Value)
		}
		if storeSettingValue, err = mergeStored(stored); err != nil {
			return nil, err
		}
	case storepb.SettingName_AI:
		return s.updateAISetting(ctx, request, workspaceID)
	case storepb.SettingName_EXPORT:
		return s.updateExportSetting(ctx, request, workspaceID)
	case storepb.SettingName_ENVIRONMENT:
		if serr := s.validateEnvironments(ctx, workspaceID, request.Setting.Value.GetEnvironment().GetEnvironments()); serr != nil {
			return nil, serr
		}

		storeSettingValue = convertEnvironmentSetting(request.Setting.Value.GetEnvironment())
	case storepb.SettingName_EMAIL:
		if s.profile.SaaS {
			return nil, connect.NewError(connect.CodeInvalidArgument, "email setting cannot be changed in SaaS mode")
		}
		if request.UpdateMask == nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, "update mask is required")
		}
		payload := convertEmailSetting(request.Setting.Value.GetEmail())
		if payload == nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, "email setting is required")
		}

		stored := &storepb.EmailSetting{}
		if existing, err := s.store.GetSetting(ctx, workspaceID, storepb.SettingName_EMAIL); err != nil {
			return nil, connect.Errorf(connect.CodeInternal, "failed to get email setting: %v", err)
		} else if existing != nil {
			stored = messageAs[*storepb.EmailSetting](existing.Value)
		}
		// A save merges again, onto the locked row.
		mergeStored = func(current proto.Message) (proto.Message, error) {
			return mergeEmailSetting(messageAs[*storepb.EmailSetting](current), payload, request.UpdateMask.Paths)
		}
		if storeSettingValue, err = mergeStored(stored); err != nil {
			return nil, err
		}
	default:
		return nil, connect.Errorf(connect.CodeInvalidArgument, "unsupported setting %v", storeSettingName)
	}

	if request.ValidateOnly {
		return &v1pb.Setting{
			Name:  request.Setting.Name,
			Value: request.Setting.Value,
		}, nil
	}

	// The other settings here are replaced whole.
	var confirmedPaths []string
	if storeSettingName == storepb.SettingName_EMAIL {
		confirmedPaths = request.GetUpdateMask().GetPaths()
	}
	next := func(current proto.Message, existed bool) (proto.Message, error) {
		if err := settingAsConfirmed(ctx, storeSettingName, current, existed, confirmedPaths); err != nil {
			return nil, err
		}
		if existed {
			auditSettingBefore(ctx, &store.SettingMessage{Name: storeSettingName, Workspace: workspaceID, Value: current})
		}
		if mergeStored != nil {
			return mergeStored(current)
		}
		return storeSettingValue, nil
	}
	var setting *store.SettingMessage
	if storeSettingName == storepb.SettingName_ENVIRONMENT {
		setting, err = s.store.UpsertEnvironmentSetting(ctx, workspaceID, next)
	} else {
		setting, err = s.store.UpsertSettingAtomic(ctx, workspaceID, storeSettingName, next, nil)
	}
	if err != nil {
		var connectErr *connect.Error
		if errors.As(err, &connectErr) {
			return nil, connectErr
		}
		return nil, connect.Errorf(connect.CodeInternal, "failed to set setting: %v", err)
	}

	// It's a temporary solution to map the classification to all projects before we support it in the UX.
	if resetClassification {
		projects, err := s.store.ListProjects(ctx, &store.FindProjectMessage{Workspace: workspaceID, ShowDeleted: false})
		if err != nil {
			return nil, connect.Errorf(connect.CodeInternal, "failed to list projects with error: %v", err)
		}

		batchUpdate := []*store.UpdateProjectMessage{}
		for _, project := range projects {
			setting := proto.CloneOf(project.Setting)
			setting.DataClassificationConfigId = classificationConfigID
			batchUpdate = append(batchUpdate, &store.UpdateProjectMessage{
				ResourceID: project.ResourceID,
				Workspace:  project.Workspace,
				Setting:    setting,
			})
		}
		if err = s.store.UpdateProjects(ctx, batchUpdate...); err != nil {
			return nil, connect.Errorf(connect.CodeInternal, "failed to patch project classification with error: %v", err)
		}
	}

	settingMessage, err := settingForCaller(ctx, setting)
	if err != nil {
		return nil, err
	}

	return settingMessage, nil
}

// auditSettingBefore gives the audit log the value a save replaces. The save
// calls it again with the row it locked.
func auditSettingBefore(ctx context.Context, before *store.SettingMessage) {
	setServiceData, ok := getSetServiceDataFromContext(ctx)
	if !ok {
		return
	}
	v1pbSetting, err := convertToSettingMessage(before)
	if err != nil {
		slog.Warn("audit: failed to convert to v1.Setting", log.BBError(err))
	}
	p, err := anypb.New(v1pbSetting)
	if err != nil {
		slog.Warn("audit: failed to convert to anypb.Any", log.BBError(err))
	}
	setServiceData(p)
}

// mergeEmailSetting applies the update mask to a copy of stored and validates
// the result.
func mergeEmailSetting(stored, payload *storepb.EmailSetting, paths []string) (*storepb.EmailSetting, error) {
	merged := proto.CloneOf(stored)
	for _, path := range paths {
		switch path {
		case "value.email.from":
			merged.From = payload.From
		case "value.email.from_name":
			merged.FromName = payload.FromName
		case "value.email.type":
			merged.Type = payload.Type
		case "value.email.smtp":
			smtp := proto.CloneOf(payload.GetSmtp())
			if smtp == nil {
				return nil, connect.NewError(connect.CodeInvalidArgument, "smtp config is required when updating smtp")
			}
			if err := fillStoredSMTPPassword(smtp, stored.GetSmtp()); err != nil {
				return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
			}
			merged.Config = &storepb.EmailSetting_Smtp{Smtp: smtp}
		default:
			return nil, connect.Errorf(connect.CodeInvalidArgument, "invalid update mask path %v", path)
		}
	}
	if err := validateEmailSetting(merged); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}
	return merged, nil
}

// updateAISetting merges the update mask onto the locked AI setting row, so a
// save cannot restore a field outside its mask from a stale read, such as
// turning AI or the AI SQL review back on after another admin turned it off.
// Workspace creation does not seed this row, so a missing row starts empty.
func (s *SettingService) updateAISetting(ctx context.Context, request *v1pb.UpdateSettingRequest, workspaceID string) (*v1pb.Setting, error) {
	if request.UpdateMask == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, "update mask is required")
	}
	payload := convertAISetting(request.Setting.Value.GetAi())
	paths := request.UpdateMask.Paths
	if s.profile.SaaS && !canUpdateAISettingInSaaS(paths) {
		return nil, connect.NewError(connect.CodeInvalidArgument, "only the AI SQL review can be changed in SaaS mode")
	}

	if request.ValidateOnly {
		stored, err := s.store.GetAISetting(ctx, workspaceID)
		if err != nil {
			return nil, connect.Errorf(connect.CodeInternal, "failed to find AI setting: %v", err)
		}
		if _, err := mergeAISetting(stored, payload, paths); err != nil {
			return nil, err
		}
		return &v1pb.Setting{
			Name:  request.Setting.Name,
			Value: request.Setting.Value,
		}, nil
	}

	var lockedBefore *storepb.AISetting
	setting, err := s.store.UpsertSettingAtomic(ctx, workspaceID, storepb.SettingName_AI, func(current proto.Message, existed bool) (proto.Message, error) {
		stored, ok := current.(*storepb.AISetting)
		if !ok {
			return nil, connect.Errorf(connect.CodeInternal, "invalid setting value type for %s", storepb.SettingName_AI)
		}
		// A setting that did not exist has no before-image.
		if existed {
			lockedBefore = stored
		}
		if err := settingAsConfirmed(ctx, storepb.SettingName_AI, stored, existed, paths); err != nil {
			return nil, err
		}
		return mergeAISetting(stored, payload, paths)
	}, nil)

	// Re-capture the audit before-image from the locked row the merge ran
	// against, overwriting UpdateSetting's earlier pre-lock snapshot. A save
	// that fails validation is audited too, so this runs before the error check.
	if setServiceData, ok := getSetServiceDataFromContext(ctx); ok && lockedBefore != nil {
		v1pbSetting, err := convertToSettingMessage(&store.SettingMessage{
			Name:      storepb.SettingName_AI,
			Workspace: workspaceID,
			Value:     lockedBefore,
		})
		if err != nil {
			slog.Warn("audit: failed to convert to v1.Setting", log.BBError(err))
		}
		p, err := anypb.New(v1pbSetting)
		if err != nil {
			slog.Warn("audit: failed to convert to anypb.Any", log.BBError(err))
		}
		setServiceData(p)
	}
	if err != nil {
		var connectErr *connect.Error
		if errors.As(err, &connectErr) {
			return nil, err
		}
		return nil, connect.Errorf(connect.CodeInternal, "failed to set setting: %v", err)
	}

	settingMessage, err := convertToSettingMessage(setting)
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to convert setting message: %v", err)
	}
	return settingMessage, nil
}

func canUpdateAISettingInSaaS(paths []string) bool {
	return len(paths) == 1 && paths[0] == "value.ai.sql_review_enabled"
}

// mergeAISetting applies the update mask to a copy of stored and validates
// the result.
func mergeAISetting(stored, payload *storepb.AISetting, paths []string) (*storepb.AISetting, error) {
	merged := proto.CloneOf(stored)
	for _, path := range paths {
		switch path {
		case "value.ai.enabled":
			merged.Enabled = payload.GetEnabled()
		case "value.ai.provider":
			merged.Provider = payload.GetProvider()
		case "value.ai.endpoint":
			merged.Endpoint = payload.GetEndpoint()
		case "value.ai.api_key":
			merged.ApiKey = payload.GetApiKey()
		case "value.ai.model":
			merged.Model = payload.GetModel()
		case "value.ai.sql_review_enabled":
			merged.SqlReviewEnabled = payload.GetSqlReviewEnabled()
		default:
			return nil, connect.Errorf(connect.CodeInvalidArgument, "invalid update mask path %v", path)
		}
	}
	if merged.Enabled {
		if merged.Endpoint == "" || merged.Model == "" {
			return nil, connect.NewError(connect.CodeInvalidArgument, "API endpoint and model are required")
		}
		if merged.ApiKey == "" {
			return nil, connect.NewError(connect.CodeInvalidArgument, "API key is required")
		}
	}
	return merged, nil
}

// updateExportSetting merges the update mask onto the locked EXPORT setting
// row, as updateAISetting does. Workspace creation does not seed this row, so a
// missing row starts empty.
func (s *SettingService) updateExportSetting(ctx context.Context, request *v1pb.UpdateSettingRequest, workspaceID string) (*v1pb.Setting, error) {
	if s.profile.SaaS {
		return nil, connect.NewError(connect.CodeInvalidArgument, "SharePoint export is not available in Bytebase Cloud")
	}
	if err := s.licenseService.IsFeatureEnabled(ctx, workspaceID, v1pb.PlanFeature_FEATURE_SHAREPOINT_EXPORT); err != nil {
		return nil, featureAccessError(err)
	}
	if request.UpdateMask == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, "update mask is required")
	}
	payload := convertExportSetting(request.Setting.Value.GetExport())
	paths := request.UpdateMask.Paths

	if request.ValidateOnly {
		stored := &storepb.ExportSetting{}
		existing, err := s.store.GetSetting(ctx, workspaceID, storepb.SettingName_EXPORT)
		if err != nil {
			return nil, connect.Errorf(connect.CodeInternal, "failed to find export setting: %v", err)
		}
		if existing != nil {
			value, ok := existing.Value.(*storepb.ExportSetting)
			if !ok {
				return nil, connect.Errorf(connect.CodeInternal, "invalid setting value type for %s", storepb.SettingName_EXPORT)
			}
			stored = value
		}
		merged, err := mergeExportSetting(stored, payload, paths)
		if err != nil {
			return nil, err
		}
		settingMessage, err := convertToSettingMessage(&store.SettingMessage{
			Name:      storepb.SettingName_EXPORT,
			Workspace: workspaceID,
			Value:     merged,
		})
		if err != nil {
			return nil, connect.Errorf(connect.CodeInternal, "failed to convert setting message: %v", err)
		}
		return settingMessage, nil
	}

	var lockedBefore *storepb.ExportSetting
	setting, err := s.store.UpsertSettingAtomic(ctx, workspaceID, storepb.SettingName_EXPORT, func(current proto.Message, existed bool) (proto.Message, error) {
		stored, ok := current.(*storepb.ExportSetting)
		if !ok {
			return nil, connect.Errorf(connect.CodeInternal, "invalid setting value type for %s", storepb.SettingName_EXPORT)
		}
		if existed {
			lockedBefore = stored
		}
		if err := settingAsConfirmed(ctx, storepb.SettingName_EXPORT, stored, existed, paths); err != nil {
			return nil, err
		}
		return mergeExportSetting(stored, payload, paths)
	}, nil)

	// The audit before-image is the locked row the merge ran against; a save
	// that fails validation is audited too.
	if setServiceData, ok := getSetServiceDataFromContext(ctx); ok && lockedBefore != nil {
		v1pbSetting, err := convertToSettingMessage(&store.SettingMessage{
			Name:      storepb.SettingName_EXPORT,
			Workspace: workspaceID,
			Value:     lockedBefore,
		})
		if err != nil {
			slog.Warn("audit: failed to convert to v1.Setting", log.BBError(err))
		}
		p, err := anypb.New(v1pbSetting)
		if err != nil {
			slog.Warn("audit: failed to convert to anypb.Any", log.BBError(err))
		}
		setServiceData(p)
	}
	if err != nil {
		var connectErr *connect.Error
		if errors.As(err, &connectErr) {
			return nil, err
		}
		return nil, connect.Errorf(connect.CodeInternal, "failed to set setting: %v", err)
	}

	settingMessage, err := convertToSettingMessage(setting)
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to convert setting message: %v", err)
	}
	return settingMessage, nil
}

// mergeExportSetting applies the update mask to a copy of stored and validates
// the result. An empty client secret keeps the stored one, because the secret
// is never returned for a client to send back. Clearing both SharePoint IDs
// removes the application, secret included.
func mergeExportSetting(stored, payload *storepb.ExportSetting, paths []string) (*storepb.ExportSetting, error) {
	merged := proto.CloneOf(stored)
	sharePoint := proto.CloneOf(stored.GetSharepoint())
	if sharePoint == nil {
		sharePoint = &storepb.SharePointSetting{}
	}
	for _, path := range paths {
		switch path {
		case "value.export.sharepoint.tenant_id":
			sharePoint.TenantId = strings.TrimSpace(payload.GetSharepoint().GetTenantId())
		case "value.export.sharepoint.client_id":
			sharePoint.ClientId = strings.TrimSpace(payload.GetSharepoint().GetClientId())
		case "value.export.sharepoint.client_secret":
			if secret := payload.GetSharepoint().GetClientSecret(); secret != "" {
				sharePoint.ClientSecret = secret
			}
		default:
			return nil, connect.Errorf(connect.CodeInvalidArgument, "invalid update mask path %v", path)
		}
	}
	if sharePoint.TenantId == "" && sharePoint.ClientId == "" {
		merged.Sharepoint = nil
		return merged, nil
	}
	if sharePoint.TenantId == "" || sharePoint.ClientId == "" || sharePoint.ClientSecret == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, "tenant ID, client ID, and client secret are all required")
	}
	merged.Sharepoint = sharePoint
	return merged, nil
}

// appIMSettingMaskPath maps each accepted APP_IM mask path to the provider it
// addresses. The paths do not name real proto fields — AppIMSetting holds one
// repeated `settings`, and AIP-161 does not let a mask address a repeated
// element — so they are matched as a fixed vocabulary rather than traversed.
var appIMSettingMaskPath = map[string]storepb.WebhookType{
	"value.app_im.slack":               storepb.WebhookType_SLACK,
	"value.app_im.feishu":              storepb.WebhookType_FEISHU,
	"value.app_im.wecom":               storepb.WebhookType_WECOM,
	"value.app_im.lark":                storepb.WebhookType_LARK,
	"value.app_im.dingtalk":            storepb.WebhookType_DINGTALK,
	"value.app_im_setting_value.teams": storepb.WebhookType_TEAMS,
}

// updateAppIMSetting handles the APP_IM branch of UpdateSetting through the
// store's row-locking read-modify-write primitive: the merge runs inside the
// transaction against the value of the locked row, so two admins configuring
// different providers at once cannot each merge onto the same stale snapshot
// and have the later write restore the other's provider from it. The row is
// seeded at workspace creation, so the primitive always finds it.
func (s *SettingService) updateAppIMSetting(ctx context.Context, request *v1pb.UpdateSettingRequest, workspaceID string, user *store.UserMessage) (*v1pb.Setting, error) {
	if request.UpdateMask == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, "update mask is required")
	}
	payload, err := convertAppIMSetting(request.Setting.Value.GetAppIm())
	if err != nil {
		return nil, err
	}
	if err := preflightAppIMPaths(ctx, payload, request.UpdateMask.Paths, user); err != nil {
		return nil, err
	}

	var lockedBefore *storepb.AppIMSetting
	apply := func(current proto.Message) (proto.Message, error) {
		stored, ok := current.(*storepb.AppIMSetting)
		if !ok {
			return nil, connect.Errorf(connect.CodeInternal, "invalid setting value type for %s", storepb.SettingName_APP_IM)
		}
		// The audit before-image is the row this merge actually ran against,
		// not the possibly stale pre-lock snapshot captured by UpdateSetting.
		lockedBefore = proto.CloneOf(stored)
		if err := settingAsConfirmed(ctx, storepb.SettingName_APP_IM, stored, true, nil); err != nil {
			return nil, err
		}
		return mergeAppIMSetting(stored, payload, request.UpdateMask.Paths)
	}

	if request.ValidateOnly {
		fresh, err := s.store.GetSetting(ctx, workspaceID, storepb.SettingName_APP_IM)
		if err != nil {
			return nil, connect.Errorf(connect.CodeInternal, "failed to find setting %s with error: %v", storepb.SettingName_APP_IM, err)
		}
		if fresh == nil {
			return nil, connect.Errorf(connect.CodeInternal, "cannot find setting %v", storepb.SettingName_APP_IM)
		}
		merged, err := apply(fresh.Value)
		if err != nil {
			return nil, err
		}
		// Return the merged value, not the request: the request carries only
		// the masked providers, so echoing it would show every provider this
		// update preserves as gone.
		return newAppIMSettingResponse(workspaceID, merged)
	}

	setting, err := s.store.UpdateSettingAtomic(ctx, workspaceID, storepb.SettingName_APP_IM, apply, nil)
	if err != nil {
		var connectErr *connect.Error
		if errors.As(err, &connectErr) {
			return nil, err
		}
		return nil, connect.Errorf(connect.CodeInternal, "failed to set setting: %v", err)
	}

	// Re-capture the audit before-image from the locked row the merge ran
	// against, overwriting UpdateSetting's earlier pre-lock snapshot.
	if setServiceData, ok := getSetServiceDataFromContext(ctx); ok && lockedBefore != nil {
		v1pbSetting, err := convertToSettingMessage(&store.SettingMessage{
			Name:      storepb.SettingName_APP_IM,
			Workspace: workspaceID,
			Value:     lockedBefore,
		})
		if err != nil {
			slog.Warn("audit: failed to convert to v1.Setting", log.BBError(err))
		}
		p, err := anypb.New(v1pbSetting)
		if err != nil {
			slog.Warn("audit: failed to convert to anypb.Any", log.BBError(err))
		}
		setServiceData(p)
	}

	settingMessage, err := convertToSettingMessage(setting)
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to convert setting message: %v", err)
	}
	return settingMessage, nil
}

func newAppIMSettingResponse(workspaceID string, value proto.Message) (*v1pb.Setting, error) {
	settingMessage, err := convertToSettingMessage(&store.SettingMessage{
		Name:      storepb.SettingName_APP_IM,
		Workspace: workspaceID,
		Value:     value,
	})
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to convert setting message: %v", err)
	}
	return settingMessage, nil
}

// preflightAppIMPaths validates the credentials of every provider the mask
// names and the payload carries. It runs BEFORE the row-locking transaction:
// each check is a round trip to the provider's own API, and holding the
// setting row lock across one would let a slow vendor block every other write
// to this row. None of it depends on the locked row.
func preflightAppIMPaths(ctx context.Context, payload *storepb.AppIMSetting, paths []string, user *store.UserMessage) error {
	for _, path := range paths {
		imType, ok := appIMSettingMaskPath[path]
		if !ok {
			return connect.Errorf(connect.CodeInvalidArgument, "invalid update mask path %v", path)
		}
		incoming := findIMSetting(payload.GetSettings(), imType)
		if incoming == nil || incoming.GetPayload() == nil {
			// A masked provider the payload omits is a removal.
			continue
		}
		if checkingOnly(ctx) {
			// Validating the credentials contacts the provider.
			continue
		}
		if err := validateIMSetting(ctx, incoming, user); err != nil {
			return err
		}
	}
	return nil
}

// mergeAppIMSetting splices only the masked providers of payload into stored.
// Assigning the request wholesale used to drop every provider it left out, so
// saving Slack wiped the stored Feishu, WeCom, Lark, DingTalk and Teams
// secrets. A masked provider the payload omits is removed, which is how one is
// deleted. stored is not modified.
func mergeAppIMSetting(stored, payload *storepb.AppIMSetting, paths []string) (*storepb.AppIMSetting, error) {
	merged := proto.CloneOf(stored)
	for _, path := range paths {
		imType, ok := appIMSettingMaskPath[path]
		if !ok {
			return nil, connect.Errorf(connect.CodeInvalidArgument, "invalid update mask path %v", path)
		}
		incoming := findIMSetting(payload.GetSettings(), imType)
		if incoming == nil || incoming.GetPayload() == nil {
			merged.Settings = slices.DeleteFunc(merged.Settings, func(s *storepb.AppIMSetting_IMSetting) bool {
				return s.GetType() == imType
			})
			continue
		}
		if existing := findIMSetting(merged.GetSettings(), imType); existing != nil {
			proto.Reset(existing)
			proto.Merge(existing, incoming)
		} else {
			merged.Settings = append(merged.Settings, incoming)
		}
	}
	return merged, nil
}

func findIMSetting(settings []*storepb.AppIMSetting_IMSetting, imType storepb.WebhookType) *storepb.AppIMSetting_IMSetting {
	for _, setting := range settings {
		if setting.GetType() == imType {
			return setting
		}
	}
	return nil
}

// validateIMSetting checks the provider's credentials against its own API.
func validateIMSetting(ctx context.Context, setting *storepb.AppIMSetting_IMSetting, user *store.UserMessage) error {
	var err error
	switch setting.GetType() {
	case storepb.WebhookType_SLACK:
		err = slack.ValidateToken(ctx, setting.GetSlack().GetToken())
	case storepb.WebhookType_FEISHU:
		err = feishu.Feishu.Validate(ctx, setting.GetFeishu().GetAppId(), setting.GetFeishu().GetAppSecret(), user.Email)
	case storepb.WebhookType_WECOM:
		err = wecom.Validate(ctx, setting.GetWecom().GetCorpId(), setting.GetWecom().GetAgentId(), setting.GetWecom().GetSecret())
	case storepb.WebhookType_LARK:
		err = feishu.Lark.Validate(ctx, setting.GetLark().GetAppId(), setting.GetLark().GetAppSecret(), user.Email)
	case storepb.WebhookType_DINGTALK:
		err = dingtalk.Validate(ctx, setting.GetDingtalk().GetClientId(), setting.GetDingtalk().GetClientSecret(), setting.GetDingtalk().GetRobotCode(), user.Phone)
	case storepb.WebhookType_TEAMS:
		err = teams.Validate(ctx, setting.GetTeams().GetTenantId(), setting.GetTeams().GetClientId(), setting.GetTeams().GetClientSecret(), user.Email)
	default:
		return connect.Errorf(connect.CodeInvalidArgument, "unsupported IM type %v", setting.GetType())
	}
	if err != nil {
		return connect.Errorf(connect.CodeInvalidArgument, "validation failed: %v", err).WithCause(err)
	}
	return nil
}

// updateWorkspaceProfileSetting handles the WORKSPACE_PROFILE branch of
// UpdateSetting through the store's row-locking read-modify-write primitive:
// the update-mask merge and its validations run inside the transaction against
// the value of the locked row, so validation sees the true final state and a
// concurrent write (another admin, emergency SQL) can never be silently
// reverted by a merge based on a stale read. Validate-only requests run the
// same merge and validations against a snapshot and write nothing.
func (s *SettingService) updateWorkspaceProfileSetting(ctx context.Context, request *v1pb.UpdateSettingRequest, workspaceID string) (*v1pb.Setting, error) {
	if request.UpdateMask == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, "update mask is required")
	}
	payload := convertWorkspaceProfileSetting(request.Setting.Value.GetWorkspaceProfile())
	// License, store, and profile checks run before the row-locking
	// transaction so apply stays free of database reads.
	if err := s.preflightWorkspaceProfilePaths(ctx, workspaceID, request, payload); err != nil {
		return nil, err
	}
	var lockedBefore *storepb.WorkspaceProfileSetting
	apply := func(current proto.Message) (proto.Message, error) {
		oldSetting, ok := current.(*storepb.WorkspaceProfileSetting)
		if !ok {
			return nil, connect.Errorf(connect.CodeInternal, "invalid setting value type for %s", storepb.SettingName_WORKSPACE_PROFILE)
		}
		// The audit before-image is the row this merge actually ran against,
		// not the possibly stale pre-lock snapshot captured by UpdateSetting.
		lockedBefore = proto.CloneOf(oldSetting)
		if err := settingAsConfirmed(ctx, storepb.SettingName_WORKSPACE_PROFILE, oldSetting, true, request.UpdateMask.Paths); err != nil {
			return nil, err
		}
		if err := mergeWorkspaceProfilePaths(request, payload, oldSetting); err != nil {
			return nil, err
		}
		if len(oldSetting.Domains) == 0 && oldSetting.EnforceIdentityDomain {
			return nil, connect.NewError(connect.CodeInvalidArgument, "identity domain can be enforced only when workspace domains are set")
		}
		return oldSetting, nil
	}

	if request.ValidateOnly {
		freshSetting, err := s.store.GetSetting(ctx, workspaceID, storepb.SettingName_WORKSPACE_PROFILE)
		if err != nil {
			return nil, connect.Errorf(connect.CodeInternal, "failed to find setting %s with error: %v", storepb.SettingName_WORKSPACE_PROFILE, err)
		}
		if freshSetting == nil {
			return nil, connect.Errorf(connect.CodeInternal, "cannot find setting %v", storepb.SettingName_WORKSPACE_PROFILE)
		}
		profileValue, ok := freshSetting.Value.(*storepb.WorkspaceProfileSetting)
		if !ok {
			return nil, connect.Errorf(connect.CodeInternal, "invalid setting value type for %s", storepb.SettingName_WORKSPACE_PROFILE)
		}
		if _, err := apply(profileValue); err != nil {
			return nil, err
		}
		return &v1pb.Setting{
			Name:  request.Setting.Name,
			Value: request.Setting.Value,
		}, nil
	}

	// Runtime derivatives (audit stdout flag, debug log level, pprof gate)
	// reconcile from the freshly re-read committed state on EVERY successful
	// profile publication — not only when this request touched those fields —
	// so a publication skipped by an earlier failure is repaired by the next
	// profile write, mirroring startup derivation (server.go). Skipped in
	// SaaS, where workspace-scoped stored values must not drive process-global
	// state on a shared replica (the corresponding mask paths are also
	// rejected in preflight).
	//
	// The audit-log entitlement is computed here, outside the publish mutex:
	// runtime audit stdout requires the stored flag AND a valid license, same
	// as startup — and postCommit must not call IsFeatureEnabled itself,
	// because it runs under settingPublishMu, which would then be held for
	// another database read.
	auditLogFeatureEnabled := s.licenseService.IsFeatureEnabled(ctx, workspaceID, v1pb.PlanFeature_FEATURE_AUDIT_LOG) == nil
	postCommit := func(current *store.SettingMessage) {
		if s.profile.SaaS {
			return
		}
		profile, ok := current.Value.(*storepb.WorkspaceProfileSetting)
		if !ok {
			return
		}
		s.profile.RuntimeEnableAuditLogStdout.Store(profile.EnableAuditLogStdout && auditLogFeatureEnabled)
		s.profile.RuntimeDebug.Store(profile.EnableDebug)
		level := slog.LevelInfo
		if profile.EnableDebug {
			level = slog.LevelDebug
		}
		log.LogLevel.Set(level)
	}
	setting, err := s.store.UpdateSettingAtomic(ctx, workspaceID, storepb.SettingName_WORKSPACE_PROFILE, apply, postCommit)
	if err != nil {
		var connectErr *connect.Error
		if errors.As(err, &connectErr) {
			return nil, err
		}
		return nil, connect.Errorf(connect.CodeInternal, "failed to set setting: %v", err)
	}

	// Re-capture the audit before-image from the locked row the merge ran
	// against, overwriting UpdateSetting's earlier pre-lock snapshot.
	if setServiceData, ok := getSetServiceDataFromContext(ctx); ok && lockedBefore != nil {
		v1pbSetting, err := convertToSettingMessage(&store.SettingMessage{
			Name:      storepb.SettingName_WORKSPACE_PROFILE,
			Workspace: workspaceID,
			Value:     lockedBefore,
		})
		if err != nil {
			slog.Warn("audit: failed to convert to v1.Setting", log.BBError(err))
		}
		p, err := anypb.New(v1pbSetting)
		if err != nil {
			slog.Warn("audit: failed to convert to anypb.Any", log.BBError(err))
		}
		setServiceData(p)
	}

	settingMessage, err := convertToSettingMessage(setting)
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to convert setting message: %v", err)
	}
	return settingMessage, nil
}

// preflightWorkspaceProfilePaths runs the update-mask validations that need
// license, store, or profile lookups. It runs BEFORE the row-locking
// transaction: apply must stay free of database reads, because it executes
// while holding the transaction's pooled connection and the row lock, and a
// nested read wanting a second connection is a bounded-pool starvation cycle.
// None of these checks depend on the locked row's state, so hoisting them is
// behavior-preserving. May normalize payload fields (e.g. external_url).
func (s *SettingService) preflightWorkspaceProfilePaths(ctx context.Context, workspaceID string, request *v1pb.UpdateSettingRequest, payload *storepb.WorkspaceProfileSetting) error {
	for _, path := range request.UpdateMask.Paths {
		switch path {
		case "value.workspace_profile.enable_debug":
			// Debug flips the process-global log level and pprof exposure; on
			// a shared SaaS replica that would affect other workspaces.
			if s.profile.SaaS {
				return connect.NewError(connect.CodeInvalidArgument, "the enable_debug cannot be changed in SaaS mode")
			}
		case "value.workspace_profile.disallow_signup":
			if s.profile.SaaS {
				return connect.NewError(connect.CodeInvalidArgument, "the disallow_signup cannot be changed in SaaS mode")
			}
			if payload.DisallowSignup {
				if err := s.licenseService.IsFeatureEnabled(ctx, workspaceID, v1pb.PlanFeature_FEATURE_DISALLOW_SELF_SERVICE_SIGNUP); err != nil {
					return featureAccessError(err)
				}
			}
		case "value.workspace_profile.external_url":
			if s.profile.SaaS {
				return connect.NewError(connect.CodeInvalidArgument, "the external_url cannot be changed in SaaS mode")
			}
			// Prevent changing external URL via UI when it's set via command-line flag
			if s.profile.ExternalURL != "" {
				return connect.NewError(connect.CodeInvalidArgument, "external URL is managed via --external-url command-line flag and cannot be changed through the UI")
			}
			if payload.ExternalUrl != "" {
				externalURL, err := config.NormalizeExternalURL(payload.ExternalUrl)
				if err != nil {
					return connect.Errorf(connect.CodeInvalidArgument, "invalid external url: %v", err)
				}
				payload.ExternalUrl = externalURL
			}
		case "value.workspace_profile.require_mfa":
			if err := s.licenseService.IsFeatureEnabled(ctx, workspaceID, v1pb.PlanFeature_FEATURE_TWO_FA); err != nil {
				return featureAccessError(err)
			}
		case "value.workspace_profile.refresh_token_duration":
			if payload.RefreshTokenDuration.AsDuration() < 0 {
				return connect.NewError(connect.CodeInvalidArgument, "refresh token duration cannot be negative")
			}
			if err := s.licenseService.IsFeatureEnabled(ctx, workspaceID, v1pb.PlanFeature_FEATURE_TOKEN_DURATION_CONTROL); err != nil {
				return featureAccessError(err)
			}
			if payload.RefreshTokenDuration != nil && payload.RefreshTokenDuration.Seconds > 0 && payload.RefreshTokenDuration.AsDuration() < time.Hour {
				return connect.NewError(connect.CodeInvalidArgument, "refresh token duration should be at least one hour")
			}
		case "value.workspace_profile.inactive_session_timeout":
			if payload.InactiveSessionTimeout.AsDuration() < 0 {
				return connect.NewError(connect.CodeInvalidArgument, "inactive session timeout cannot be negative")
			}
			if shorterThan(payload.InactiveSessionTimeout, minInactiveSessionTimeout) {
				return connect.NewError(connect.CodeInvalidArgument, "inactive session timeout should be at least 15 minutes, or 0 to turn it off")
			}
			// Turning the timeout off never needs the plan.
			if payload.InactiveSessionTimeout.AsDuration() > 0 {
				if err := s.licenseService.IsFeatureEnabled(ctx, workspaceID, v1pb.PlanFeature_FEATURE_TOKEN_DURATION_CONTROL); err != nil {
					return featureAccessError(err)
				}
			}
		case "value.workspace_profile.announcement":
			if err := s.licenseService.IsFeatureEnabled(ctx, workspaceID, v1pb.PlanFeature_FEATURE_DASHBOARD_ANNOUNCEMENT); err != nil {
				return featureAccessError(err)
			}
			if payload.Announcement != nil {
				if err := validateAnnouncementTheme(payload.Announcement.Theme); err != nil {
					return err
				}
			}
		case "value.workspace_profile.enforce_identity_domain":
			if payload.EnforceIdentityDomain {
				if err := s.licenseService.IsFeatureEnabled(ctx, workspaceID, v1pb.PlanFeature_FEATURE_USER_EMAIL_DOMAIN_RESTRICTION); err != nil {
					return featureAccessError(err)
				}
			}
		case "value.workspace_profile.allow_email_code_signin":
			if s.profile.SaaS {
				return connect.NewError(connect.CodeInvalidArgument, "allow_email_code_signin cannot be changed in SaaS mode")
			}
			if payload.AllowEmailCodeSignin {
				emailSetting, err := s.store.GetSetting(ctx, workspaceID, storepb.SettingName_EMAIL)
				if err != nil {
					return connect.Errorf(connect.CodeInternal, "failed to load email setting: %v", err).WithCause(err)
				}
				if emailSetting == nil {
					return connect.NewError(connect.CodeFailedPrecondition, "cannot enable email code signin without an EMAIL setting")
				}
			}
		case "value.workspace_profile.disallow_password_signin":
			if s.profile.SaaS {
				return connect.NewError(connect.CodeInvalidArgument, "the disallow_password_signin cannot be changed in SaaS mode")
			}
			if payload.DisallowPasswordSignin {
				// We should still allow users to turn it off.
				if err := s.licenseService.IsFeatureEnabled(ctx, workspaceID, v1pb.PlanFeature_FEATURE_DISALLOW_PASSWORD_SIGNIN); err != nil {
					return featureAccessError(err)
				}

				settingWsID := common.GetWorkspaceIDFromContext(ctx)
				identityProviders, err := s.store.ListIdentityProviders(ctx, &store.FindIdentityProviderMessage{Workspace: &settingWsID})
				if err != nil {
					return connect.Errorf(connect.CodeInternal, "failed to list identity providers: %v", err)
				}
				if len(identityProviders) == 0 {
					return connect.NewError(connect.CodeInvalidArgument, "cannot disallow password signin when no identity provider is set")
				}
			}
		case "value.workspace_profile.enable_audit_log_stdout":
			// Audit stdout output is process-global; on a shared SaaS replica
			// it would affect other workspaces.
			if s.profile.SaaS {
				return connect.NewError(connect.CodeInvalidArgument, "the enable_audit_log_stdout cannot be changed in SaaS mode")
			}
			if payload.EnableAuditLogStdout {
				// Require TEAM or ENTERPRISE license
				if err := s.licenseService.IsFeatureEnabled(ctx, workspaceID, v1pb.PlanFeature_FEATURE_AUDIT_LOG); err != nil {
					return featureAccessError(err)
				}
			}
		case "value.workspace_profile.enable_metric_collection":
			if s.profile.SaaS {
				return connect.NewError(connect.CodeInvalidArgument, "the enable_metric_collection cannot be changed in SaaS mode")
			}
		case "value.workspace_profile.watermark":
			if payload.Watermark {
				if err := s.licenseService.IsFeatureEnabled(ctx, workspaceID, v1pb.PlanFeature_FEATURE_WATERMARK); err != nil {
					return featureAccessError(err)
				}
			}
		case "value.workspace_profile.directory_sync_token":
			if err := s.licenseService.IsFeatureEnabled(ctx, workspaceID, v1pb.PlanFeature_FEATURE_DIRECTORY_SYNC); err != nil {
				return featureAccessError(err)
			}
		case "value.workspace_profile.password_restriction":
			if s.profile.SaaS {
				return connect.NewError(connect.CodeInvalidArgument, "the password_restriction cannot be changed in SaaS mode")
			}
			if err := s.licenseService.IsFeatureEnabled(ctx, workspaceID, v1pb.PlanFeature_FEATURE_PASSWORD_RESTRICTIONS); err != nil {
				return featureAccessError(err)
			}
			if payload.PasswordRestriction != nil && payload.PasswordRestriction.MinLength < 8 {
				return connect.NewError(connect.CodeInvalidArgument, "invalid password minimum length: must be at least 8")
			}
		case "value.workspace_profile.sql_result_size":
			// Results are held in the memory of a replica that workspaces share.
			if s.profile.SaaS {
				return connect.NewError(connect.CodeInvalidArgument, "the sql_result_size cannot be changed in SaaS mode")
			}
			if payload.SqlResultSize < 0 {
				return connect.NewError(connect.CodeInvalidArgument, "SQL result size cannot be negative")
			}
		case "value.workspace_profile.query_timeout":
			if payload.QueryTimeout.AsDuration() < 0 {
				return connect.NewError(connect.CodeInvalidArgument, "query timeout cannot be negative")
			}
		case "value.workspace_profile.maximum_request_expiration":
			if payload.MaximumRequestExpiration.AsDuration() < 0 {
				return connect.NewError(connect.CodeInvalidArgument, "maximum request expiration cannot be negative")
			}
		case "value.workspace_profile.maximum_role_expiration":
			if payload.MaximumRoleExpiration.AsDuration() < 0 {
				return connect.NewError(connect.CodeInvalidArgument, "maximum role expiration cannot be negative")
			}
		case "value.workspace_profile.task_run_log_retention_days":
			// Bytebase Cloud uses one period for every workspace.
			if s.profile.SaaS {
				return connect.NewError(connect.CodeInvalidArgument, "the task_run_log_retention_days cannot be changed in SaaS mode")
			}
			if payload.TaskRunLogRetentionDays < 0 {
				return connect.NewError(connect.CodeInvalidArgument, "task run log retention days cannot be negative")
			}
		default:
			// Unknown paths are rejected by the merge pass.
		}
	}
	return nil
}

// mergeWorkspaceProfilePaths applies the request's update-mask paths onto
// oldSetting. It is pure apart from directory-sync token generation: it
// performs no database or license reads — those ran in
// preflightWorkspaceProfilePaths — because it executes inside the row-locking
// transaction. Only validations that are payload-local or need the merged
// state live here.
func mergeWorkspaceProfilePaths(request *v1pb.UpdateSettingRequest, payload *storepb.WorkspaceProfileSetting, oldSetting *storepb.WorkspaceProfileSetting) error {
	for _, path := range request.UpdateMask.Paths {
		switch path {
		case "value.workspace_profile.enable_debug":
			oldSetting.EnableDebug = payload.EnableDebug
		case "value.workspace_profile.disallow_signup":
			oldSetting.DisallowSignup = payload.DisallowSignup
		case "value.workspace_profile.external_url":
			oldSetting.ExternalUrl = payload.ExternalUrl
		case "value.workspace_profile.require_mfa":
			oldSetting.Require_2Fa = payload.Require_2Fa
		case "value.workspace_profile.access_token_duration":
			// Deprecated and ignored. Existing API clients still send it.
		case "value.workspace_profile.refresh_token_duration":
			oldSetting.RefreshTokenDuration = payload.RefreshTokenDuration
		case "value.workspace_profile.inactive_session_timeout":
			oldSetting.InactiveSessionTimeout = payload.InactiveSessionTimeout
		case "value.workspace_profile.announcement":
			oldSetting.Announcement = payload.Announcement
		case "value.workspace_profile.maximum_request_expiration":
			// 0 means no limit, which is stored as unset.
			if payload.MaximumRequestExpiration.AsDuration() == 0 {
				payload.MaximumRequestExpiration = nil
			}
			oldSetting.MaximumRequestExpiration = payload.MaximumRequestExpiration
		case "value.workspace_profile.maximum_role_expiration":
			// 0 means no limit, which is stored as unset.
			if payload.MaximumRoleExpiration.AsDuration() == 0 {
				payload.MaximumRoleExpiration = nil
			}
			oldSetting.MaximumRoleExpiration = payload.MaximumRoleExpiration
		case "value.workspace_profile.domains":
			if err := validateDomains(payload.Domains); err != nil {
				return connect.Errorf(connect.CodeInvalidArgument, "invalid domains, error %v", err)
			}
			oldSetting.Domains = payload.Domains
		case "value.workspace_profile.enforce_identity_domain":
			oldSetting.EnforceIdentityDomain = payload.EnforceIdentityDomain
		case "value.workspace_profile.database_change_mode":
			oldSetting.DatabaseChangeMode = payload.DatabaseChangeMode
		case "value.workspace_profile.allow_email_code_signin":
			oldSetting.AllowEmailCodeSignin = payload.AllowEmailCodeSignin
		case "value.workspace_profile.disallow_password_signin":
			oldSetting.DisallowPasswordSignin = payload.DisallowPasswordSignin
		case "value.workspace_profile.enable_metric_collection":
			oldSetting.EnableMetricCollection = payload.EnableMetricCollection
		case "value.workspace_profile.enable_audit_log_stdout":
			oldSetting.EnableAuditLogStdout = payload.EnableAuditLogStdout
		case "value.workspace_profile.watermark":
			oldSetting.Watermark = payload.Watermark
		case "value.workspace_profile.password_restriction":
			oldSetting.PasswordRestriction = payload.PasswordRestriction
		case "value.workspace_profile.sql_result_size":
			oldSetting.SqlResultSize = payload.SqlResultSize
		case "value.workspace_profile.query_timeout":
			oldSetting.QueryTimeout = payload.QueryTimeout
		case "value.workspace_profile.sql_editor_theme_id":
			oldSetting.SqlEditorThemeId = payload.SqlEditorThemeId
		case "value.workspace_profile.sql_editor_custom_theme":
			if err := validateSQLEditorCustomTheme(payload.SqlEditorCustomTheme); err != nil {
				return err
			}
			oldSetting.SqlEditorCustomTheme = payload.SqlEditorCustomTheme
		case "value.workspace_profile.task_run_log_retention_days":
			oldSetting.TaskRunLogRetentionDays = payload.TaskRunLogRetentionDays
		default:
			return connect.Errorf(connect.CodeInvalidArgument, "invalid update mask path %v", path)
		}
	}
	return nil
}

// TestEmailSetting sends a test email using the provided config.
func (s *SettingService) TestEmailSetting(ctx context.Context, req *v1pb.TestEmailSettingRequest) (*v1pb.TestEmailSettingResponse, error) {
	if s.profile.SaaS {
		return nil, connect.NewError(connect.CodeInvalidArgument, "email setting cannot be tested in SaaS mode")
	}
	emailSetting := convertEmailSetting(req.EmailSetting)
	if emailSetting == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, "email_setting is required")
	}

	if smtp := emailSetting.GetSmtp(); smtp != nil && smtp.Password == "" {
		existing, err := s.store.GetSetting(ctx, common.GetWorkspaceIDFromContext(ctx), storepb.SettingName_EMAIL)
		if err != nil {
			return nil, connect.Errorf(connect.CodeInternal, "failed to get email setting: %v", err).WithCause(err)
		}
		if existing != nil {
			stored, ok := existing.Value.(*storepb.EmailSetting)
			if !ok {
				return nil, connect.Errorf(connect.CodeInternal, "invalid setting value type for %s", storepb.SettingName_EMAIL)
			}
			if err := fillStoredSMTPPassword(smtp, stored.GetSmtp()); err != nil {
				return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
			}
		}
	}

	sender, err := mailer.NewSender(emailSetting)
	if err != nil {
		if checkingOnly(ctx) {
			return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
		}
		//lint:ignore nilerr TestEmailSetting reports delivery failures in the response body.
		return &v1pb.TestEmailSettingResponse{
			Success: false,
			Error:   err.Error(),
		}, nil
	}

	if err := endOfChecks(ctx); err != nil {
		return nil, err
	}
	err = sender.Send(ctx, &mailer.SendRequest{
		To:       []string{req.To},
		Subject:  "Bytebase email config test",
		TextBody: "This is a test email from Bytebase to verify your email configuration.",
	})
	if err != nil {
		//lint:ignore nilerr TestEmailSetting reports delivery failures in the response body.
		return &v1pb.TestEmailSettingResponse{
			Success: false,
			Error:   err.Error(),
		}, nil
	}

	return &v1pb.TestEmailSettingResponse{
		Success: true,
	}, nil
}

// fillStoredSMTPPassword completes a request that omits the password, which the
// API never returns. The stored password goes only to the server, account and
// encryption it was saved for, so a caller cannot have it sent elsewhere.
func fillStoredSMTPPassword(requested, stored *storepb.EmailSetting_SMTPConfig) error {
	if requested.Password != "" || stored.GetPassword() == "" || requested.Authentication == storepb.EmailSetting_SMTPConfig_AUTHENTICATION_NONE {
		return nil
	}
	saved := proto.CloneOf(stored)
	saved.Password = ""
	if !proto.Equal(saved, requested) {
		return errors.New("the SMTP password is required when the SMTP config differs from the saved one")
	}
	requested.Password = stored.Password
	return nil
}

func settingUpdatePermission(name storepb.SettingName) permission.Permission {
	switch name {
	case storepb.SettingName_ENVIRONMENT:
		return permission.EnvironmentSettingsSet
	case storepb.SettingName_WORKSPACE_PROFILE:
		return permission.WorkspaceProfileSettingsSet
	default:
		return permission.SettingsSet
	}
}

func (s *SettingService) checkSettingPermission(ctx context.Context, perm permission.Permission) error {
	user, ok := GetUserFromContext(ctx)
	if !ok {
		return connect.NewError(connect.CodeInternal, "user not found")
	}

	ok, err := s.iamManager.CheckPermission(ctx, perm, user, common.GetWorkspaceIDFromContext(ctx))
	if err != nil {
		return connect.Errorf(connect.CodeInternal, "failed to check permission with error: %v", err.Error())
	}
	if !ok {
		err := permissionDeniedError(ctx, errors.Errorf("user does not have permission %q", perm))
		if detail, detailErr := connectproto.NewErrorDetail(&v1pb.PermissionDeniedDetail{
			Method:              currentProcedure(ctx),
			RequiredPermissions: []string{string(perm)},
		}); detailErr == nil {
			err = err.WithDetail(detail)
		}
		return err
	}
	return nil
}

var domainRegexp = regexp.MustCompile(`^(?i:[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,}$`)
var disallowedDomains = map[string]bool{
	"gmail.com":      true,
	"googlemail.com": true,
	"outlook.com":    true,
	"hotmail.com":    true,
	"live.com":       true,
	"msn.com":        true,
	"icloud.com":     true,
	"me.com":         true,
	"mac.com":        true,
	"yahoo.com":      true,
	"ymail.com":      true,
	"rocketmail.com": true,
	"aol.com":        true,
	"aim.com":        true,
	"protonmail.com": true,
	"pm.me":          true,
	"zoho.com":       true,
	"mail.com":       true,
	"gmx.com":        true,
	"gmx.net":        true,
	"163.com":        true,
	"126.com":        true,
	"qq.com":         true,
	"yeah.net":       true,
}

func (*SettingService) isSettingDisallowed(name storepb.SettingName) bool {
	// Backend-only settings that should never be exposed via the API.
	switch name {
	case storepb.SettingName_SYSTEM:
		// SYSTEM: Internal system settings (auth secret, workspace ID, enterprise license)
		return true
	default:
		return false
	}
}

func validateApprovalTemplate(template *v1pb.ApprovalTemplate) error {
	if template == nil {
		return errors.Errorf("approval template cannot be nil")
	}
	if template.Flow == nil {
		return errors.Errorf("approval template flow cannot be nil")
	}
	// Empty roles means "no approval required" - issue will be auto-approved
	for i, role := range template.Flow.Roles {
		if strings.TrimSpace(role) == "" {
			return errors.Errorf("approval template role at position %d cannot be empty", i+1)
		}
	}
	return nil
}

func validateDomains(domains []string) error {
	for _, domain := range domains {
		if !domainRegexp.MatchString(domain) {
			return errors.Errorf("invalid domain %q", domain)
		}
		if disallowedDomains[domain] {
			return errors.Errorf("domain %q is not allowed", domain)
		}
	}
	return nil
}

// validateSQLEditorCustomTheme checks the SHAPE of a custom theme, not the
// frontend's token vocabulary. The `--color-*` token keys are a frontend/CSS
// concern owned by SQL_EDITOR_THEME_TOKENS; the server only ensures the stored
// value isn't garbage (non-empty tokens, each an opaque Color). The frontend
// derives the full token set and falls back to a built-in if one is missing, so
// the backend stays theme-catalog-agnostic.
func validateSQLEditorCustomTheme(t *storepb.SQLEditorThemeSetting) error {
	if t == nil {
		return nil // built-in reference or unset
	}
	if t.Id == "" {
		return connect.NewError(connect.CodeInvalidArgument, "sql_editor_custom_theme.id is required")
	}
	if t.Name == "" {
		return connect.NewError(connect.CodeInvalidArgument, "sql_editor_custom_theme.name is required")
	}
	// monaco_base is a registered VSCode color-theme id (e.g. "vs", "vs-dark",
	// "Dark Modern"). The valid set is owned by the frontend theme service, so the
	// server only requires it be non-empty rather than hardcoding the vocabulary.
	if t.MonacoBase == "" {
		return connect.NewError(connect.CodeInvalidArgument, "sql_editor_custom_theme.monaco_base is required")
	}
	if len(t.Tokens) == 0 {
		return connect.NewError(connect.CodeInvalidArgument, "sql_editor_custom_theme.tokens is required")
	}
	for k, v := range t.Tokens {
		if !isOpaqueColor(v) {
			return connect.Errorf(connect.CodeInvalidArgument, "sql_editor_custom_theme token %s invalid", k)
		}
	}
	return nil
}

func validateAnnouncementTheme(t *storepb.WorkspaceProfileSetting_Announcement_AnnouncementTheme) error {
	if t == nil {
		return nil
	}
	if !isOpaqueColor(t.Background) {
		return connect.NewError(connect.CodeInvalidArgument, "announcement theme background invalid")
	}
	if !isOpaqueColor(t.Text) {
		return connect.NewError(connect.CodeInvalidArgument, "announcement theme text invalid")
	}
	return nil
}

func (s *SettingService) validateEnvironments(ctx context.Context, workspaceID string, envs []*v1pb.EnvironmentSetting_Environment) error {
	used := map[string]bool{}
	for _, env := range envs {
		if env.Title == "" {
			return connect.NewError(connect.CodeInvalidArgument, "environment title cannot be empty")
		}
		if !common.IsValidResourceID(env.Id) {
			return connect.Errorf(connect.CodeInvalidArgument, "invalid environment ID %v", env.Id)
		}
		if used[env.Id] {
			return connect.Errorf(connect.CodeInvalidArgument, "duplicate environment ID %v", env.Id)
		}
		if env.Color != nil && !isOpaqueColor(env.Color) {
			return connect.NewError(connect.CodeInvalidArgument, "environment color invalid")
		}
		if v, ok := env.Tags["protected"]; ok && v == "protected" {
			if err := s.licenseService.IsFeatureEnabled(ctx, workspaceID, v1pb.PlanFeature_FEATURE_ENVIRONMENT_TIERS); err != nil {
				return featureAccessError(err)
			}
		}
		used[env.Id] = true
	}
	return nil
}

func validateEmailSetting(setting *storepb.EmailSetting) error {
	if setting.From == "" {
		return errors.Errorf("from address is required")
	}
	switch setting.Type {
	case storepb.EmailSetting_SMTP:
		smtp := setting.GetSmtp()
		if smtp == nil {
			return errors.Errorf("smtp config is required when type is SMTP")
		}
		if smtp.Host == "" {
			return errors.Errorf("smtp host is required")
		}
		if smtp.Port <= 0 {
			return errors.Errorf("smtp port must be positive")
		}
	default:
		return errors.Errorf("unsupported email type: %v", setting.Type)
	}
	return nil
}
