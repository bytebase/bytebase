package v1

import (
	"context"
	"regexp"
	"slices"
	"strings"

	"connectrpc.com/connect/v2"
	"github.com/pkg/errors"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/emptypb"

	"github.com/bytebase/omni/v1review"

	"github.com/bytebase/bytebase/backend/common"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/generated-go/v1/v1connect"
	"github.com/bytebase/bytebase/backend/store"
)

// ReviewConfigService implements the review config service.
type ReviewConfigService struct {
	v1connect.UnimplementedReviewConfigServiceHandler
	store *store.Store
}

// NewReviewConfigService creates a new ReviewConfigService.
func NewReviewConfigService(store *store.Store) *ReviewConfigService {
	return &ReviewConfigService{
		store: store,
	}
}

// CreateReviewConfig creates a new review config.
func (s *ReviewConfigService) CreateReviewConfig(ctx context.Context, req *v1pb.CreateReviewConfigRequest) (*v1pb.ReviewConfig, error) {
	if err := validateSQLReviewRules(req.ReviewConfig.Rules); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}
	reviewConfigMessage, err := convertToReviewConfigMessage(req.ReviewConfig)
	if err != nil {
		return nil, err
	}

	reviewConfigMessage.Workspace = common.GetWorkspaceIDFromContext(ctx)

	if err := endOfChecks(ctx); err != nil {
		return nil, err
	}
	created, err := s.store.CreateReviewConfig(ctx, reviewConfigMessage)
	if err != nil {
		if strings.Contains(err.Error(), "duplicate key") {
			return nil, connect.Errorf(connect.CodeAlreadyExists, "review config ID %q already exists", reviewConfigMessage.ID)
		}
		return nil, connect.NewError(connect.CodeInternal, err.Error()).WithCause(err)
	}
	result, err := s.convertToV1ReviewConfig(ctx, created)
	if err != nil {
		return nil, err
	}
	return result, nil
}

// ListReviewConfigs lists the review configs.
func (s *ReviewConfigService) ListReviewConfigs(ctx context.Context, _ *v1pb.ListReviewConfigsRequest) (*v1pb.ListReviewConfigsResponse, error) {
	messages, err := s.store.ListReviewConfigs(ctx, &store.FindReviewConfigMessage{Workspace: common.GetWorkspaceIDFromContext(ctx)})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err.Error()).WithCause(err)
	}

	reviewConfigs, err := s.convertToV1ReviewConfigs(ctx, messages)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err.Error()).WithCause(err)
	}
	return &v1pb.ListReviewConfigsResponse{ReviewConfigs: reviewConfigs}, nil
}

// GetReviewConfig gets the review config.
func (s *ReviewConfigService) GetReviewConfig(ctx context.Context, req *v1pb.GetReviewConfigRequest) (*v1pb.ReviewConfig, error) {
	id, err := common.GetReviewConfigID(req.Name)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}

	message, err := s.store.GetReviewConfig(ctx, common.GetWorkspaceIDFromContext(ctx), id)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err.Error()).WithCause(err)
	}
	if message == nil {
		return nil, connect.Errorf(connect.CodeNotFound, "cannot found review config %s", req.Name)
	}
	result, err := s.convertToV1ReviewConfig(ctx, message)
	if err != nil {
		return nil, err
	}
	return result, nil
}

// UpdateReviewConfig updates the review config.
func (s *ReviewConfigService) UpdateReviewConfig(ctx context.Context, req *v1pb.UpdateReviewConfigRequest) (*v1pb.ReviewConfig, error) {
	id, err := common.GetReviewConfigID(req.ReviewConfig.Name)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}

	existed, err := s.store.GetReviewConfig(ctx, common.GetWorkspaceIDFromContext(ctx), id)
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to get review config %q: %v", id, err).WithCause(err)
	}
	if existed == nil {
		if req.AllowMissing {
			if err := createAsConfirmed(ctx); err != nil {
				return nil, err
			}
			return s.CreateReviewConfig(ctx, &v1pb.CreateReviewConfigRequest{
				ReviewConfig: req.ReviewConfig,
			})
		}
		return nil, connect.Errorf(connect.CodeNotFound, "review config %q not found", id)
	}

	if req.UpdateMask == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, "update_mask must be set")
	}
	patch := &store.PatchReviewConfigMessage{
		ID:        id,
		Workspace: common.GetWorkspaceIDFromContext(ctx),
		ValidateReplaced: updateAsConfirmed(ctx, req.UpdateMask.GetPaths(), func(previous *store.ReviewConfigMessage) proto.Message {
			return convertToV1StoredReviewConfig(previous)
		}),
	}

	for _, path := range req.UpdateMask.Paths {
		switch path {
		case "title":
			patch.Name = &req.ReviewConfig.Title
		case "rules":
			if err := validateSQLReviewRules(req.ReviewConfig.Rules); err != nil {
				return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
			}
			ruleList, err := ConvertToSQLReviewRules(req.ReviewConfig.Rules)
			if err != nil {
				return nil, connect.Errorf(connect.CodeInternal, "failed to convert rules: %v", err).WithCause(err)
			}
			patch.Payload = &storepb.ReviewConfigPayload{
				SqlReviewRules: ruleList,
			}
		case "enabled":
			patch.Enforce = &req.ReviewConfig.Enabled
		default:
			return nil, connect.Errorf(connect.CodeInvalidArgument, "invalid update mask path %q", path)
		}
	}

	if err := endOfChecks(ctx); err != nil {
		return nil, err
	}
	message, err := s.store.UpdateReviewConfig(ctx, patch)
	if err != nil {
		return nil, storeUpdateError(err, func(err error) error { return connect.NewError(connect.CodeInternal, err.Error()).WithCause(err) })
	}
	result, err := s.convertToV1ReviewConfig(ctx, message)
	if err != nil {
		return nil, err
	}
	return result, nil
}

// DeleteReviewConfig deletes the review config.
func (s *ReviewConfigService) DeleteReviewConfig(ctx context.Context, req *v1pb.DeleteReviewConfigRequest) (*emptypb.Empty, error) {
	id, err := common.GetReviewConfigID(req.Name)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}

	if err := endOfChecks(ctx); err != nil {
		return nil, err
	}
	if err := s.store.DeleteReviewConfig(ctx, common.GetWorkspaceIDFromContext(ctx), id); err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to delete review config: %v", err).WithCause(err)
	}

	policyType := storepb.Policy_TAG
	policies, err := s.store.ListPolicies(ctx, &store.FindPolicyMessage{
		Workspace: common.GetWorkspaceIDFromContext(ctx),
		Type:      &policyType,
	})
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to list tag policy: %v", err).WithCause(err)
	}
	for _, policy := range policies {
		payload := &storepb.TagPolicy{}
		if err := common.ProtojsonUnmarshaler.Unmarshal([]byte(policy.Payload), payload); err != nil {
			return nil, connect.Errorf(connect.CodeInternal, "failed to unmarshal rollout policy payload: %v", err).WithCause(err)
		}
		reviewConfigName, ok := payload.Tags[common.ReservedTagReviewConfig]
		if !ok {
			continue
		}
		if reviewConfigName != req.Name {
			continue
		}
		delete(payload.Tags, common.ReservedTagReviewConfig)

		payloadBytes, err := protojson.Marshal(payload)
		if err != nil {
			return nil, connect.Errorf(connect.CodeInternal, "failed to marshal tag policy: %v", err).WithCause(err)
		}
		updatedPolicy, err := s.store.UpdatePolicy(ctx, &store.UpdatePolicyMessage{
			ResourceType: policy.ResourceType,
			Type:         storepb.Policy_TAG,
			Resource:     policy.Resource,
			Workspace:    policy.Workspace,
			Payload:      new(string(payloadBytes)),
		})
		if err != nil {
			return nil, connect.Errorf(connect.CodeInternal, "failed to update tag policy: %v", err).WithCause(err)
		}
		if updatedPolicy == nil {
			return nil, connect.Errorf(connect.CodeInternal, "tag policy %q not found", policy.Resource)
		}
	}

	return &emptypb.Empty{}, nil
}

func convertToReviewConfigMessage(reviewConfig *v1pb.ReviewConfig) (*store.ReviewConfigMessage, error) {
	ruleList, err := ConvertToSQLReviewRules(reviewConfig.Rules)
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to convert rules: %v", err).WithCause(err)
	}

	id, err := common.GetReviewConfigID(reviewConfig.Name)
	if err != nil {
		return nil, connect.Errorf(connect.CodeInvalidArgument, "invalid config name %s: %v", reviewConfig.Name, err).WithCause(err)
	}

	if !common.IsValidResourceID(id) {
		return nil, connect.Errorf(connect.CodeInvalidArgument, "invalid config id %v", reviewConfig.Name)
	}

	return &store.ReviewConfigMessage{
		ID:      id,
		Name:    reviewConfig.Title,
		Enforce: reviewConfig.Enabled,
		Payload: &storepb.ReviewConfigPayload{
			SqlReviewRules: ruleList,
		},
	}, nil
}

func (s *ReviewConfigService) convertToV1ReviewConfig(ctx context.Context, reviewConfigMessage *store.ReviewConfigMessage) (*v1pb.ReviewConfig, error) {
	reviewConfigs, err := s.convertToV1ReviewConfigs(ctx, []*store.ReviewConfigMessage{reviewConfigMessage})
	if err != nil {
		return nil, err
	}
	if len(reviewConfigs) == 0 {
		return nil, errors.New("review config not found")
	}
	return reviewConfigs[0], nil
}

// convertToV1StoredReviewConfig converts what the config's own row holds, which
// leaves out the resources it applies to.
func convertToV1StoredReviewConfig(message *store.ReviewConfigMessage) *v1pb.ReviewConfig {
	return &v1pb.ReviewConfig{
		Name:    common.FormatReviewConfig(message.ID),
		Title:   message.Name,
		Enabled: message.Enforce,
		Rules:   ConvertToV1PBSQLReviewRules(message.Payload.GetSqlReviewRules()),
	}
}

func (s *ReviewConfigService) convertToV1ReviewConfigs(ctx context.Context, reviewConfigMessages []*store.ReviewConfigMessage) ([]*v1pb.ReviewConfig, error) {
	configs := make([]*v1pb.ReviewConfig, 0, len(reviewConfigMessages))
	configByName := make(map[string]*v1pb.ReviewConfig, len(reviewConfigMessages))
	for _, message := range reviewConfigMessages {
		config := convertToV1StoredReviewConfig(message)
		configs = append(configs, config)
		configByName[config.Name] = config
	}

	policyType := storepb.Policy_TAG
	tagPolicies, err := s.store.ListPolicies(ctx, &store.FindPolicyMessage{
		Workspace: common.GetWorkspaceIDFromContext(ctx),
		Type:      &policyType,
		ShowAll:   false,
	})
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to list tag policy: %v", err).WithCause(err)
	}

	environments, err := s.store.GetEnvironment(ctx, common.GetWorkspaceIDFromContext(ctx))
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to get environments: %v", err).WithCause(err)
	}

	for _, policy := range tagPolicies {
		p := &v1pb.TagPolicy{}
		if err := common.ProtojsonUnmarshaler.Unmarshal([]byte(policy.Payload), p); err != nil {
			return nil, connect.Errorf(connect.CodeInternal, "failed to unmarshal tag policy: %v", err).WithCause(err)
		}
		config, ok := configByName[p.Tags[common.ReservedTagReviewConfig]]
		if !ok {
			continue
		}

		switch policy.ResourceType {
		case storepb.Policy_ENVIRONMENT:
			environmentID, err := common.GetEnvironmentID(policy.Resource)
			if err != nil {
				return nil, err
			}
			if !slices.ContainsFunc(environments.GetEnvironments(), func(e *storepb.EnvironmentSetting_Environment) bool { return e.Id == environmentID }) {
				continue
			}
			config.Resources = append(config.Resources, common.FormatEnvironment(environmentID))
		case storepb.Policy_PROJECT:
			projectID, err := common.GetProjectID(policy.Resource)
			if err != nil {
				return nil, err
			}
			project, err := s.store.GetProject(ctx, &store.FindProjectMessage{
				Workspace:   common.GetWorkspaceIDFromContext(ctx),
				ResourceID:  &projectID,
				ShowDeleted: false,
			})
			if err != nil {
				return nil, connect.Errorf(connect.CodeInternal, "failed to get project %s: %v", projectID, err).WithCause(err)
			}
			if project == nil {
				continue
			}
			config.Resources = append(config.Resources, common.FormatProject(project.ResourceID))
		default:
		}
	}

	return configs, nil
}

// validateSQLReviewRules validates the SQL review rule.
func validateSQLReviewRules(rules []*v1pb.SQLReviewRule) error {
	if len(rules) == 0 {
		return errors.Errorf("invalid payload, rule list cannot be empty")
	}
	for _, rule := range rules {
		if rule.Level == v1pb.SQLReviewRule_LEVEL_UNSPECIFIED {
			return errors.Errorf("invalid rule level: LEVEL_UNSPECIFIED is not allowed for rule %q", rule.Type)
		}
		if rule.Type == v1pb.SQLReviewRule_TYPE_UNSPECIFIED {
			return errors.Errorf("invalid rule type: TYPE_UNSPECIFIED is not allowed")
		}
		if rule.Engine == v1pb.Engine_ENGINE_UNSPECIFIED {
			return errors.Errorf("invalid rule engine: ENGINE_UNSPECIFIED is not allowed for rule %q", rule.Type)
		}
		if err := validateSQLReviewRule(rule); err != nil {
			return err
		}
	}
	return nil
}

// validateSQLReviewRule validates a single SQL review rule's payload.
func validateSQLReviewRule(rule *v1pb.SQLReviewRule) error {
	ruleType := storepb.SQLReviewRule_Type(rule.Type)

	switch ruleType {
	// Naming rules, whose format is a pattern or a template
	case storepb.SQLReviewRule_NAMING_TABLE, storepb.SQLReviewRule_NAMING_COLUMN, storepb.SQLReviewRule_NAMING_COLUMN_AUTO_INCREMENT,
		storepb.SQLReviewRule_NAMING_INDEX_FK, storepb.SQLReviewRule_NAMING_INDEX_IDX, storepb.SQLReviewRule_NAMING_INDEX_UK, storepb.SQLReviewRule_NAMING_INDEX_PK, storepb.SQLReviewRule_TABLE_DROP_NAMING_CONVENTION:
		payload := rule.GetNamingPayload()
		if payload == nil {
			return errors.Errorf("rule %s requires naming payload", ruleType)
		}
		// At least one of format or maxLength must be set
		if payload.Format == "" && payload.MaxLength <= 0 {
			return errors.Errorf("naming rule must specify either format or max_length for rule %s", ruleType)
		}
		switch ruleType {
		case storepb.SQLReviewRule_NAMING_TABLE, storepb.SQLReviewRule_NAMING_COLUMN, storepb.SQLReviewRule_NAMING_COLUMN_AUTO_INCREMENT:
			if _, err := regexp.Compile(payload.Format); err != nil {
				return errors.Wrapf(err, "invalid naming rule format pattern %q for rule %s", payload.Format, ruleType)
			}
		default:
			if token := v1review.UnknownTemplateToken(ruleType.String(), payload.Format); token != "" {
				return errors.Errorf("invalid template token %s for rule %s", token, ruleType)
			}
		}
		// If maxLength is set, validate it's positive (maxLength == 0 means not set)
		if payload.MaxLength < 0 {
			return errors.Errorf("naming rule max_length cannot be negative for rule %s, got %d", ruleType, payload.MaxLength)
		}

	// Number payload rules
	case storepb.SQLReviewRule_STATEMENT_INSERT_ROW_LIMIT,
		storepb.SQLReviewRule_STATEMENT_AFFECTED_ROW_LIMIT,
		storepb.SQLReviewRule_STATEMENT_WHERE_MAXIMUM_LOGICAL_OPERATOR_COUNT,
		storepb.SQLReviewRule_STATEMENT_MAXIMUM_STATEMENTS_IN_TRANSACTION,
		storepb.SQLReviewRule_BUILTIN_STATEMENT_MAXIMUM_SQL_SIZE,
		storepb.SQLReviewRule_COLUMN_MAXIMUM_CHARACTER_LENGTH,
		storepb.SQLReviewRule_COLUMN_MAXIMUM_VARCHAR_LENGTH,
		storepb.SQLReviewRule_COLUMN_AUTO_INCREMENT_INITIAL_VALUE,
		storepb.SQLReviewRule_INDEX_KEY_NUMBER_LIMIT,
		storepb.SQLReviewRule_INDEX_TOTAL_NUMBER_LIMIT,
		storepb.SQLReviewRule_TABLE_TEXT_FIELDS_TOTAL_LENGTH,
		storepb.SQLReviewRule_TABLE_LIMIT_SIZE,
		storepb.SQLReviewRule_SYSTEM_COMMENT_LENGTH,
		storepb.SQLReviewRule_ADVICE_ONLINE_MIGRATION:
		payload := rule.GetNumberPayload()
		if payload == nil {
			return errors.Errorf("rule %s requires number payload", ruleType)
		}
		if payload.Number <= 0 {
			return errors.Errorf("number payload must be positive for rule %s, got %d", ruleType, payload.Number)
		}

	// String array payload rules that require non-empty arrays
	case storepb.SQLReviewRule_COLUMN_REQUIRED,
		storepb.SQLReviewRule_COLUMN_TYPE_DISALLOW_LIST,
		storepb.SQLReviewRule_INDEX_PRIMARY_KEY_TYPE_ALLOWLIST,
		storepb.SQLReviewRule_INDEX_TYPE_ALLOW_LIST,
		storepb.SQLReviewRule_SYSTEM_CHARSET_ALLOWLIST,
		storepb.SQLReviewRule_SYSTEM_COLLATION_ALLOWLIST,
		storepb.SQLReviewRule_SYSTEM_FUNCTION_DISALLOWED_LIST,
		storepb.SQLReviewRule_TABLE_DISALLOW_DDL,
		storepb.SQLReviewRule_TABLE_DISALLOW_DML:
		payload := rule.GetStringArrayPayload()
		if payload == nil {
			return errors.Errorf("rule %s requires string array payload", ruleType)
		}
		if len(payload.List) == 0 {
			return errors.Errorf("string array payload cannot be empty for rule %s", ruleType)
		}

	// Comment convention payload rules
	case storepb.SQLReviewRule_COLUMN_COMMENT, storepb.SQLReviewRule_TABLE_COMMENT:
		payload := rule.GetCommentConventionPayload()
		if payload == nil {
			return errors.Errorf("rule %s requires comment convention payload", ruleType)
		}
		if payload.MaxLength <= 0 {
			return errors.Errorf("comment convention max_length must be positive for rule %s, got %d", ruleType, payload.MaxLength)
		}

	// Naming case payload rules
	case storepb.SQLReviewRule_NAMING_IDENTIFIER_CASE:
		payload := rule.GetNamingCasePayload()
		if payload == nil {
			return errors.Errorf("rule %s requires naming case payload", ruleType)
		}
		// Upper field is boolean, no value validation needed

	default:
		if _, ok := storepb.SQLReviewRule_Type_name[int32(ruleType)]; !ok {
			return errors.Errorf("unknown rule type %s", ruleType)
		}
		if rule.Payload != nil {
			return errors.Errorf("rule %s should not have a payload", ruleType)
		}
	}

	return nil
}
