package v1

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strings"

	"connectrpc.com/connect"
	"github.com/pkg/errors"
	"google.golang.org/protobuf/types/known/emptypb"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/log"
	"github.com/bytebase/bytebase/backend/component/config"
	"github.com/bytebase/bytebase/backend/enterprise"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/generated-go/v1/v1connect"
	"github.com/bytebase/bytebase/backend/plugin/idp/ldap"
	"github.com/bytebase/bytebase/backend/plugin/idp/oauth2"
	"github.com/bytebase/bytebase/backend/plugin/idp/oidc"
	"github.com/bytebase/bytebase/backend/store"
	"github.com/bytebase/bytebase/backend/utils"
)

// IdentityProviderService implements the identity provider service.
type IdentityProviderService struct {
	v1connect.UnimplementedIdentityProviderServiceHandler
	store          *store.Store
	licenseService *enterprise.LicenseService
	profile        *config.Profile
}

// NewIdentityProviderService creates a new IdentityProviderService.
func NewIdentityProviderService(store *store.Store, licenseService *enterprise.LicenseService, profile *config.Profile) *IdentityProviderService {
	return &IdentityProviderService{
		store:          store,
		licenseService: licenseService,
		profile:        profile,
	}
}

// GetIdentityProvider gets an identity provider.
func (s *IdentityProviderService) GetIdentityProvider(ctx context.Context, req *connect.Request[v1pb.GetIdentityProviderRequest]) (*connect.Response[v1pb.IdentityProvider], error) {
	identityProviderMessage, err := s.getIdentityProviderMessage(ctx, req.Msg.Name)
	if err != nil {
		return nil, err
	}
	identityProvider := convertToIdentityProvider(identityProviderMessage)
	return connect.NewResponse(identityProvider), nil
}

// ListIdentityProviders lists the identity providers of the parent workspace.
func (s *IdentityProviderService) ListIdentityProviders(ctx context.Context, req *connect.Request[v1pb.ListIdentityProvidersRequest]) (*connect.Response[v1pb.ListIdentityProvidersResponse], error) {
	workspaceID, err := common.GetWorkspaceID(req.Msg.Parent)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	// The permission was checked against the credential's workspace, so that is
	// the only workspace this request may name.
	if workspaceID != common.GetWorkspaceIDFromContext(ctx) {
		return nil, connect.NewError(connect.CodePermissionDenied, errors.Errorf("cannot list the identity providers of another workspace"))
	}

	identityProviders, err := listAvailableIdentityProviders(ctx, s.store, s.licenseService, s.profile.SaaS, workspaceID)
	if err != nil {
		return nil, err
	}

	response := &v1pb.ListIdentityProvidersResponse{}
	for _, identityProviderMessage := range identityProviders {
		identityProvider := convertToIdentityProvider(identityProviderMessage)
		response.IdentityProviders = append(response.IdentityProviders, identityProvider)
	}
	return connect.NewResponse(response), nil
}

// CreateIdentityProvider creates an identity provider.
func (s *IdentityProviderService) CreateIdentityProvider(ctx context.Context, req *connect.Request[v1pb.CreateIdentityProviderRequest]) (*connect.Response[v1pb.IdentityProvider], error) {
	if s.profile.SaaS {
		return nil, workspaceSSOUnavailable()
	}
	if req.Msg.IdentityProvider == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.Errorf("identity provider must be set"))
	}
	idp := req.Msg.IdentityProvider
	if err := s.checkFeatureAvailable(ctx, storepb.IdentityProviderType(idp.Type), idp.Domain, idp.Config.GetOauth2Config()); err != nil {
		return nil, err
	}

	if _, err := utils.GetEffectiveExternalURL(ctx, s.store, s.profile, common.GetWorkspaceIDFromContext(ctx)); err != nil {
		return nil, err
	}

	if !common.IsValidResourceID(req.Msg.IdentityProviderId) {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.Errorf("invalid identity provider ID %v", req.Msg.IdentityProviderId))
	}
	if strings.ToLower(req.Msg.IdentityProvider.Domain) != req.Msg.IdentityProvider.Domain {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.Errorf("domain name must use lower-case"))
	}
	if err := validIdentityProviderConfig(req.Msg.IdentityProvider.Type, req.Msg.IdentityProvider.Config); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	identityProviderMessage := &store.IdentityProviderMessage{
		Workspace:  common.GetWorkspaceIDFromContext(ctx),
		ResourceID: req.Msg.IdentityProviderId,
		Title:      req.Msg.IdentityProvider.Title,
		Domain:     req.Msg.IdentityProvider.Domain,
		Type:       storepb.IdentityProviderType(req.Msg.IdentityProvider.Type),
		Config:     convertIdentityProviderConfigToStore(req.Msg.IdentityProvider.GetConfig()),
	}
	if req.Msg.ValidateOnly {
		identityProvider := convertToIdentityProvider(identityProviderMessage)
		return connect.NewResponse(identityProvider), nil
	}

	identityProviderMessage, err := s.store.CreateIdentityProvider(ctx, identityProviderMessage)
	if err != nil {
		if strings.Contains(err.Error(), "duplicate key") {
			return nil, connect.NewError(connect.CodeAlreadyExists, errors.Errorf("identity provider ID %q already exists", req.Msg.IdentityProviderId))
		}
		return nil, connect.NewError(connect.CodeInternal, errors.Wrapf(err, "failed to create identity provider"))
	}
	identityProvider := convertToIdentityProvider(identityProviderMessage)
	return connect.NewResponse(identityProvider), nil
}

// UpdateIdentityProvider updates an identity provider.
func (s *IdentityProviderService) UpdateIdentityProvider(ctx context.Context, req *connect.Request[v1pb.UpdateIdentityProviderRequest]) (*connect.Response[v1pb.IdentityProvider], error) {
	if req.Msg.IdentityProvider == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.Errorf("identity provider must be set"))
	}
	if req.Msg.UpdateMask == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.Errorf("update_mask must be set"))
	}
	identityProviderMessage, err := s.getIdentityProviderMessage(ctx, req.Msg.IdentityProvider.Name)
	if err != nil {
		if req.Msg.AllowMissing && connect.CodeOf(err) == connect.CodeNotFound {
			id, err := common.GetIdentityProviderID(req.Msg.IdentityProvider.Name)
			if err != nil {
				return nil, connect.NewError(connect.CodeInvalidArgument, err)
			}
			return s.CreateIdentityProvider(ctx, connect.NewRequest(&v1pb.CreateIdentityProviderRequest{
				IdentityProviderId: id,
				IdentityProvider:   req.Msg.IdentityProvider,
			}))
		}
		return nil, err
	}

	// Unmasked fields may be absent or differ from the stored provider.
	domain := identityProviderMessage.Domain
	var endpoints oauthEndpoints = identityProviderMessage.Config.GetOauth2Config()
	patch := &store.UpdateIdentityProviderMessage{
		ResourceID: identityProviderMessage.ResourceID,
	}
	for _, path := range req.Msg.UpdateMask.Paths {
		switch path {
		case "title":
			patch.Title = &req.Msg.IdentityProvider.Title
		case "domain":
			if strings.ToLower(req.Msg.IdentityProvider.Domain) != req.Msg.IdentityProvider.Domain {
				return nil, connect.NewError(connect.CodeInvalidArgument, errors.Errorf("domain name must use lower-case"))
			}
			domain = req.Msg.IdentityProvider.Domain
			patch.Domain = &domain
		case "config":
			endpoints = req.Msg.IdentityProvider.Config.GetOauth2Config()
		default:
		}
	}
	if err := s.checkFeatureAvailable(ctx, identityProviderMessage.Type, domain, endpoints); err != nil {
		return nil, err
	}
	if slices.Contains(req.Msg.UpdateMask.Paths, "config") {
		if err := validIdentityProviderConfig(v1pb.IdentityProviderType(identityProviderMessage.Type), req.Msg.IdentityProvider.Config); err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, err)
		}
		patch.Config = convertIdentityProviderConfigToStore(req.Msg.IdentityProvider.Config)
		// Don't update client secret if it's empty string.
		switch identityProviderMessage.Type {
		case storepb.IdentityProviderType_OAUTH2:
			if req.Msg.IdentityProvider.Config.GetOauth2Config().ClientSecret == "" {
				patch.Config.GetOauth2Config().ClientSecret = identityProviderMessage.Config.GetOauth2Config().ClientSecret
			}
		case storepb.IdentityProviderType_OIDC:
			if req.Msg.IdentityProvider.Config.GetOidcConfig().ClientSecret == "" {
				patch.Config.GetOidcConfig().ClientSecret = identityProviderMessage.Config.GetOidcConfig().ClientSecret
			}
		case storepb.IdentityProviderType_LDAP:
			if req.Msg.IdentityProvider.Config.GetLdapConfig().BindPassword == "" {
				patch.Config.GetLdapConfig().BindPassword = identityProviderMessage.Config.GetLdapConfig().BindPassword
			}
		default:
		}
	}

	identityProviderMessage, err = s.store.UpdateIdentityProvider(ctx, patch)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	identityProvider := convertToIdentityProvider(identityProviderMessage)
	return connect.NewResponse(identityProvider), nil
}

// DeleteIdentityProvider deletes an identity provider.
func (s *IdentityProviderService) DeleteIdentityProvider(ctx context.Context, req *connect.Request[v1pb.DeleteIdentityProviderRequest]) (*connect.Response[emptypb.Empty], error) {
	identityProvider, err := s.getIdentityProviderMessage(ctx, req.Msg.Name)
	if err != nil {
		return nil, err
	}

	if err := s.store.DeleteIdentityProvider(ctx, identityProvider.ResourceID); err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	return connect.NewResponse(&emptypb.Empty{}), nil
}

func identityProviderFeature(kind storepb.IdentityProviderType, domain string) v1pb.PlanFeature {
	if kind == storepb.IdentityProviderType_OAUTH2 && (domain == "google.com" || domain == "github.com") {
		return v1pb.PlanFeature_FEATURE_GOOGLE_AND_GITHUB_SSO
	}
	return v1pb.PlanFeature_FEATURE_ENTERPRISE_SSO
}

type oauthEndpoints interface {
	GetAuthUrl() string
	GetTokenUrl() string
	GetUserInfoUrl() string
}

// The domain is user-editable. Check all three endpoints before treating a
// provider as a built-in template where custom SSO is unavailable.
func builtInSSO(kind storepb.IdentityProviderType, domain string, config oauthEndpoints) bool {
	if kind != storepb.IdentityProviderType_OAUTH2 {
		return false
	}
	switch domain {
	case "google.com":
		return config.GetAuthUrl() == "https://accounts.google.com/o/oauth2/v2/auth" &&
			config.GetTokenUrl() == "https://oauth2.googleapis.com/token" &&
			config.GetUserInfoUrl() == "https://www.googleapis.com/oauth2/v2/userinfo"
	case "github.com":
		return config.GetAuthUrl() == "https://github.com/login/oauth/authorize" &&
			config.GetTokenUrl() == "https://github.com/login/oauth/access_token" &&
			config.GetUserInfoUrl() == "https://api.github.com/user"
	default:
		return false
	}
}

// Tiered plans retain access to stored providers even after license expiry.
// Only a feature with no upgrade path is unavailable for existing sign-ins.
func supportsCustomSSO(ctx context.Context, licenses *enterprise.LicenseService, workspaceID string) (bool, error) {
	if workspaceID == "" {
		return true, nil // Global sign-in providers are deployment-owned.
	}
	policy, err := licenses.FeaturePolicy(ctx, workspaceID)
	if err != nil {
		return false, connect.NewError(connect.CodeUnavailable, enterprise.ErrPolicyUnavailable)
	}
	const feature = v1pb.PlanFeature_FEATURE_ENTERPRISE_SSO
	return policy.HasFeature(feature) || policy.MinimumPlan(feature) != v1pb.PlanType_PLAN_TYPE_UNSPECIFIED, nil
}

func checkStoredSSO(ctx context.Context, licenses *enterprise.LicenseService, idp *store.IdentityProviderMessage) error {
	return checkSSOAccess(ctx, licenses, idp.Workspace, builtInSSO(idp.Type, idp.Domain, idp.Config.GetOauth2Config()))
}

func checkSSOAccess(ctx context.Context, licenses *enterprise.LicenseService, workspaceID string, builtIn bool) error {
	custom, err := supportsCustomSSO(ctx, licenses, workspaceID)
	if err != nil {
		return err
	}
	if !custom && !builtIn {
		return connect.NewError(connect.CodePermissionDenied, errors.New("custom identity providers are unavailable in this workspace"))
	}
	return nil
}

func workspaceSSOUnavailable() error {
	return connect.NewError(connect.CodePermissionDenied, errors.New("workspace identity providers are not available in SaaS mode"))
}

func listAvailableIdentityProviders(ctx context.Context, stores *store.Store, licenses *enterprise.LicenseService, saas bool, workspaceID string) ([]*store.IdentityProviderMessage, error) {
	if saas && workspaceID != "" {
		return nil, nil
	}
	find := &store.FindIdentityProviderMessage{}
	if workspaceID != "" {
		find.Workspace = &workspaceID
	}
	providers, err := stores.ListIdentityProviders(ctx, find)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	if len(providers) == 0 {
		return providers, nil
	}
	custom, err := supportsCustomSSO(ctx, licenses, workspaceID)
	if err != nil {
		return nil, err
	}
	if !custom {
		providers = slices.DeleteFunc(providers, func(idp *store.IdentityProviderMessage) bool {
			return !builtInSSO(idp.Type, idp.Domain, idp.Config.GetOauth2Config())
		})
	}
	return providers, nil
}

func (s *IdentityProviderService) checkFeatureAvailable(ctx context.Context, kind storepb.IdentityProviderType, domain string, endpoints oauthEndpoints) error {
	workspaceID := common.GetWorkspaceIDFromContext(ctx)
	if err := s.licenseService.IsFeatureEnabled(ctx, workspaceID, identityProviderFeature(kind, domain)); err != nil {
		return featureAccessError(err)
	}
	return checkSSOAccess(ctx, s.licenseService, workspaceID, builtInSSO(kind, domain, endpoints))
}

// TestIdentityProvider tests an identity provider connection.
func (s *IdentityProviderService) TestIdentityProvider(ctx context.Context, req *connect.Request[v1pb.TestIdentityProviderRequest]) (*connect.Response[v1pb.TestIdentityProviderResponse], error) {
	if s.profile.SaaS {
		return nil, workspaceSSOUnavailable()
	}
	identityProvider := req.Msg.IdentityProvider
	if identityProvider == nil {
		return nil, connect.NewError(connect.CodeNotFound, errors.Errorf("identity provider not found"))
	}
	builtIn := builtInSSO(storepb.IdentityProviderType(identityProvider.Type), identityProvider.Domain, identityProvider.Config.GetOauth2Config())
	if err := checkSSOAccess(ctx, s.licenseService, common.GetWorkspaceIDFromContext(ctx), builtIn); err != nil {
		return nil, err
	}

	externalURL, err := utils.GetEffectiveExternalURL(ctx, s.store, s.profile, common.GetWorkspaceIDFromContext(ctx))
	if err != nil {
		return nil, err
	}

	switch identityProvider.Type {
	case v1pb.IdentityProviderType_OAUTH2:
		// Find client secret for those existed identity providers.
		if identityProvider.Config.GetOauth2Config().ClientSecret == "" {
			storedIdentityProvider, err := s.getIdentityProviderMessage(ctx, identityProvider.Name)
			if err != nil {
				return nil, err
			}
			if storedIdentityProvider == nil {
				return nil, connect.NewError(connect.CodeInternal, errors.Errorf("identity provider %s not found", identityProvider.Name))
			}
			identityProvider.Config.GetOauth2Config().ClientSecret = storedIdentityProvider.Config.GetOauth2Config().ClientSecret
		}
		oauth2Context := req.Msg.GetOauth2Context()
		if oauth2Context == nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.Errorf("missing OAuth2 context"))
		}
		identityProviderConfig := convertIdentityProviderConfigToStore(identityProvider.Config)
		oauth2IdentityProvider, err := oauth2.NewIdentityProvider(identityProviderConfig.GetOauth2Config())
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, errors.Errorf("failed to new oauth2 identity provider"))
		}

		redirectURL := fmt.Sprintf("%s/oauth/callback", externalURL)
		token, err := oauth2IdentityProvider.ExchangeToken(ctx, redirectURL, oauth2Context.Code)
		if err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.Errorf("failed to exchange access token, error: %s", err.Error()))
		}
		userInfo, claims, err := oauth2IdentityProvider.UserInfo(token)
		if err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.Errorf("failed to get user info, error: %s", err.Error()))
		}

		claimsMap := make(map[string]string)
		for key, value := range claims {
			claimsMap[key] = fmt.Sprintf("%v", value)
		}
		userInfoMap := make(map[string]string)
		if userInfo != nil {
			if userInfo.Identifier != "" {
				userInfoMap["email"] = userInfo.Identifier
			}
			if userInfo.DisplayName != "" {
				userInfoMap["title"] = userInfo.DisplayName
			}
			if userInfo.Phone != "" {
				userInfoMap["phone"] = userInfo.Phone
			}
		}
		return connect.NewResponse(&v1pb.TestIdentityProviderResponse{Claims: claimsMap, UserInfo: userInfoMap}), nil
	case v1pb.IdentityProviderType_OIDC:
		// Find client secret for those existed identity providers.
		if identityProvider.Config.GetOidcConfig().ClientSecret == "" {
			storedIdentityProvider, err := s.getIdentityProviderMessage(ctx, identityProvider.Name)
			if err != nil {
				return nil, connect.NewError(connect.CodeInternal, errors.Errorf("failed to find identity provider, error: %s", err.Error()))
			}
			if storedIdentityProvider == nil {
				return nil, connect.NewError(connect.CodeInternal, errors.Errorf("identity provider %s not found", identityProvider.Name))
			}
			identityProvider.Config.GetOidcConfig().ClientSecret = storedIdentityProvider.Config.GetOidcConfig().ClientSecret
		}

		oidcContext := req.Msg.GetOidcContext()
		if oidcContext == nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.Errorf("missing OIDC context"))
		}

		identityProviderConfig := convertIdentityProviderConfigToStore(identityProvider.Config)
		oidcIdentityProvider, err := oidc.NewIdentityProvider(ctx, identityProviderConfig.GetOidcConfig())
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, errors.Wrapf(err, "failed to create new OIDC identity provider"))
		}

		redirectURL := fmt.Sprintf("%s/oidc/callback", externalURL)
		token, err := oidcIdentityProvider.ExchangeToken(ctx, redirectURL, oidcContext.Code)
		if err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.Errorf("failed to exchange access token, error: %s", err.Error()))
		}
		userInfo, claims, err := oidcIdentityProvider.UserInfo(ctx, token, "")
		if err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.Errorf("failed to get user info, error: %s", err.Error()))
		}

		claimsMap := make(map[string]string)
		for key, value := range claims {
			claimsMap[key] = fmt.Sprintf("%v", value)
		}
		userInfoMap := make(map[string]string)
		if userInfo != nil {
			if userInfo.Identifier != "" {
				userInfoMap["email"] = userInfo.Identifier
			}
			if userInfo.DisplayName != "" {
				userInfoMap["title"] = userInfo.DisplayName
			}
			if userInfo.Phone != "" {
				userInfoMap["phone"] = userInfo.Phone
			}
			if userInfo.Groups != nil {
				userInfoMap["groups"] = fmt.Sprintf("%v", userInfo.Groups)
			}
		}
		return connect.NewResponse(&v1pb.TestIdentityProviderResponse{Claims: claimsMap, UserInfo: userInfoMap}), nil
	case v1pb.IdentityProviderType_LDAP:
		// Retrieve bind password from stored identity provider if not provided.
		if identityProvider.Config.GetLdapConfig().BindPassword == "" {
			storedIdentityProvider, err := s.getIdentityProviderMessage(ctx, identityProvider.Name)
			if err != nil {
				return nil, connect.NewError(connect.CodeInternal, errors.Errorf("failed to find identity provider, error: %s", err.Error()))
			}
			if storedIdentityProvider == nil {
				return nil, connect.NewError(connect.CodeInternal, errors.Errorf("identity provider %s not found", identityProvider.Name))
			}
			identityProvider.Config.GetLdapConfig().BindPassword = storedIdentityProvider.Config.GetLdapConfig().BindPassword
		}
		identityProviderConfig := convertIdentityProviderConfigToStore(identityProvider.Config).GetLdapConfig()
		ldapIdentityProvider, err := ldap.NewIdentityProvider(
			ldap.IdentityProviderConfig{
				Host:             identityProviderConfig.Host,
				Port:             int(identityProviderConfig.Port),
				SkipTLSVerify:    identityProviderConfig.SkipTlsVerify,
				BindDN:           identityProviderConfig.BindDn,
				BindPassword:     identityProviderConfig.BindPassword,
				BaseDN:           identityProviderConfig.BaseDn,
				UserFilter:       identityProviderConfig.UserFilter,
				SecurityProtocol: identityProviderConfig.SecurityProtocol,
				FieldMapping:     identityProviderConfig.FieldMapping,
			},
		)
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, errors.Wrapf(err, "failed to create new LDAP identity provider"))
		}

		// With user credentials, run the full sign-in flow (search with the user
		// filter, bind as the matched user, read attributes) so the base DN, user
		// filter, and field mapping are actually verified.
		if ldapContext := req.Msg.GetLdapContext(); ldapContext != nil {
			if ldapContext.Username == "" || ldapContext.Password == "" {
				return nil, connect.NewError(connect.CodeInvalidArgument, errors.Errorf("username and password are required to test LDAP sign-in"))
			}
			userInfo, attributes, err := ldapIdentityProvider.TestAuthenticate(ldapContext.Username, ldapContext.Password)
			if err != nil {
				return nil, connect.NewError(connect.CodeInvalidArgument, errors.Errorf("failed to test sign-in, error: %s", err.Error()))
			}
			userInfoMap := make(map[string]string)
			if userInfo.Identifier != "" {
				userInfoMap["email"] = userInfo.Identifier
			}
			if userInfo.DisplayName != "" {
				userInfoMap["title"] = userInfo.DisplayName
			}
			if userInfo.Phone != "" {
				userInfoMap["phone"] = userInfo.Phone
			}
			return connect.NewResponse(&v1pb.TestIdentityProviderResponse{Claims: attributes, UserInfo: userInfoMap}), nil
		}

		// Without credentials, only connectivity and the service-account bind can
		// be verified.
		conn, err := ldapIdentityProvider.Connect()
		if err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.Errorf("failed to test connection, error: %s", err.Error()))
		}
		_ = conn.Close()
		return connect.NewResponse(&v1pb.TestIdentityProviderResponse{Claims: make(map[string]string)}), nil
	default:
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.Errorf("identity provider type %s not supported", identityProvider.Type.String()))
	}
}

func (s *IdentityProviderService) getIdentityProviderMessage(ctx context.Context, name string) (*store.IdentityProviderMessage, error) {
	if s.profile.SaaS {
		return nil, workspaceSSOUnavailable()
	}
	identityProviderID, err := common.GetIdentityProviderID(name)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}

	wsID := common.GetWorkspaceIDFromContext(ctx)
	identityProvider, err := s.store.GetIdentityProvider(ctx, &store.FindIdentityProviderMessage{
		Workspace:  &wsID,
		ResourceID: &identityProviderID,
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	if identityProvider == nil {
		return nil, connect.NewError(connect.CodeNotFound, errors.Errorf("identity provider %q not found", name))
	}
	if err := checkStoredSSO(ctx, s.licenseService, identityProvider); err != nil {
		return nil, err
	}

	return identityProvider, nil
}

func convertToIdentityProvider(identityProvider *store.IdentityProviderMessage) *v1pb.IdentityProvider {
	identityProviderType := v1pb.IdentityProviderType(identityProvider.Type)
	config := convertIdentityProviderConfigFromStore(identityProvider.Config)
	return &v1pb.IdentityProvider{
		Name:   fmt.Sprintf("%s%s", common.IdentityProviderNamePrefix, identityProvider.ResourceID),
		Title:  identityProvider.Title,
		Domain: identityProvider.Domain,
		Type:   identityProviderType,
		Config: config,
	}
}

func convertIdentityProviderConfigFromStore(identityProviderConfig *storepb.IdentityProviderConfig) *v1pb.IdentityProviderConfig {
	if v := identityProviderConfig.GetOauth2Config(); v != nil {
		fieldMapping := v1pb.FieldMapping{
			Identifier:  v.FieldMapping.Identifier,
			DisplayName: v.FieldMapping.DisplayName,
			Phone:       v.FieldMapping.Phone,
			Groups:      v.FieldMapping.Groups,
		}
		return &v1pb.IdentityProviderConfig{
			Config: &v1pb.IdentityProviderConfig_Oauth2Config{
				Oauth2Config: &v1pb.OAuth2IdentityProviderConfig{
					AuthUrl:       v.AuthUrl,
					TokenUrl:      v.TokenUrl,
					UserInfoUrl:   v.UserInfoUrl,
					ClientId:      v.ClientId,
					ClientSecret:  "", // SECURITY: We do not expose the client secret
					Scopes:        v.Scopes,
					FieldMapping:  &fieldMapping,
					SkipTlsVerify: v.SkipTlsVerify,
					AuthStyle:     v1pb.OAuth2AuthStyle(v.AuthStyle),
				},
			},
		}
	} else if v := identityProviderConfig.GetOidcConfig(); v != nil {
		fieldMapping := v1pb.FieldMapping{
			Identifier:  v.FieldMapping.Identifier,
			DisplayName: v.FieldMapping.DisplayName,
			Phone:       v.FieldMapping.Phone,
			Groups:      v.FieldMapping.Groups,
		}
		oidcConfig := &v1pb.OIDCIdentityProviderConfig{
			Issuer:        v.Issuer,
			ClientId:      v.ClientId,
			ClientSecret:  "", // SECURITY: We do not expose the client secret
			FieldMapping:  &fieldMapping,
			SkipTlsVerify: v.SkipTlsVerify,
			AuthStyle:     v1pb.OAuth2AuthStyle(v.AuthStyle),
			Scopes:        v.Scopes,
			AuthEndpoint:  "", // Leave it empty as it's not stored in the database.
		}

		// Fetch openid configuration to get the auth endpoint.
		openidConfiguration, err := oidc.GetOpenIDConfiguration(v.Issuer, v.SkipTlsVerify)
		if err != nil {
			// Log the error but continue as it's not critical.
			slog.Warn("failed to fetch openid configuration", slog.String("issuer", v.Issuer), log.BBError(err))
		}
		if openidConfiguration != nil {
			// Update the auth endpoint if it's available.
			oidcConfig.AuthEndpoint = openidConfiguration.AuthorizationEndpoint
		}
		return &v1pb.IdentityProviderConfig{
			Config: &v1pb.IdentityProviderConfig_OidcConfig{
				OidcConfig: oidcConfig,
			},
		}
	} else if v := identityProviderConfig.GetLdapConfig(); v != nil {
		fieldMapping := v1pb.FieldMapping{
			Identifier:  v.FieldMapping.Identifier,
			DisplayName: v.FieldMapping.DisplayName,
			Phone:       v.FieldMapping.Phone,
			Groups:      v.FieldMapping.Groups,
		}
		return &v1pb.IdentityProviderConfig{
			Config: &v1pb.IdentityProviderConfig_LdapConfig{
				LdapConfig: &v1pb.LDAPIdentityProviderConfig{
					Host:             v.Host,
					Port:             v.Port,
					SkipTlsVerify:    v.SkipTlsVerify,
					BindDn:           v.BindDn,
					BindPassword:     "", // SECURITY: We do not expose the bind password
					BaseDn:           v.BaseDn,
					UserFilter:       v.UserFilter,
					SecurityProtocol: v1pb.LDAPIdentityProviderConfig_SecurityProtocol(v.SecurityProtocol),
					FieldMapping:     &fieldMapping,
				},
			},
		}
	}
	return nil
}

func convertIdentityProviderConfigToStore(identityProviderConfig *v1pb.IdentityProviderConfig) *storepb.IdentityProviderConfig {
	if v := identityProviderConfig.GetOauth2Config(); v != nil {
		fieldMapping := storepb.FieldMapping{
			Identifier:  v.FieldMapping.Identifier,
			DisplayName: v.FieldMapping.DisplayName,
			Phone:       v.FieldMapping.Phone,
			Groups:      v.FieldMapping.Groups,
		}
		return &storepb.IdentityProviderConfig{
			Config: &storepb.IdentityProviderConfig_Oauth2Config{
				Oauth2Config: &storepb.OAuth2IdentityProviderConfig{
					AuthUrl:       v.AuthUrl,
					TokenUrl:      v.TokenUrl,
					UserInfoUrl:   v.UserInfoUrl,
					ClientId:      v.ClientId,
					ClientSecret:  v.ClientSecret,
					Scopes:        v.Scopes,
					FieldMapping:  &fieldMapping,
					SkipTlsVerify: v.SkipTlsVerify,
					AuthStyle:     storepb.OAuth2AuthStyle(v.AuthStyle),
				},
			},
		}
	} else if v := identityProviderConfig.GetOidcConfig(); v != nil {
		fieldMapping := storepb.FieldMapping{
			Identifier:  v.FieldMapping.Identifier,
			DisplayName: v.FieldMapping.DisplayName,
			Phone:       v.FieldMapping.Phone,
			Groups:      v.FieldMapping.Groups,
		}
		return &storepb.IdentityProviderConfig{
			Config: &storepb.IdentityProviderConfig_OidcConfig{
				OidcConfig: &storepb.OIDCIdentityProviderConfig{
					Issuer:        v.Issuer,
					ClientId:      v.ClientId,
					ClientSecret:  v.ClientSecret,
					FieldMapping:  &fieldMapping,
					SkipTlsVerify: v.SkipTlsVerify,
					AuthStyle:     storepb.OAuth2AuthStyle(v.AuthStyle),
					Scopes:        v.Scopes,
				},
			},
		}
	} else if v := identityProviderConfig.GetLdapConfig(); v != nil {
		fieldMapping := storepb.FieldMapping{
			Identifier:  v.FieldMapping.Identifier,
			DisplayName: v.FieldMapping.DisplayName,
			Phone:       v.FieldMapping.Phone,
			Groups:      v.FieldMapping.Groups,
		}
		return &storepb.IdentityProviderConfig{
			Config: &storepb.IdentityProviderConfig_LdapConfig{
				LdapConfig: &storepb.LDAPIdentityProviderConfig{
					Host:             v.Host,
					Port:             v.Port,
					SkipTlsVerify:    v.SkipTlsVerify,
					BindDn:           v.BindDn,
					BindPassword:     v.BindPassword,
					BaseDn:           v.BaseDn,
					UserFilter:       v.UserFilter,
					SecurityProtocol: storepb.LDAPIdentityProviderConfig_SecurityProtocol(v.SecurityProtocol),
					FieldMapping:     &fieldMapping,
				},
			},
		}
	}
	return nil
}

// validIdentityProviderConfig validates the identity provider's config is a valid JSON.
func validIdentityProviderConfig(identityProviderType v1pb.IdentityProviderType, identityProviderConfig *v1pb.IdentityProviderConfig) error {
	switch identityProviderType {
	case v1pb.IdentityProviderType_OAUTH2:
		if identityProviderConfig.GetOauth2Config() == nil {
			return errors.Errorf("unexpected provider config value")
		}
	case v1pb.IdentityProviderType_OIDC:
		if identityProviderConfig.GetOidcConfig() == nil {
			return errors.Errorf("unexpected provider config value")
		}
	case v1pb.IdentityProviderType_LDAP:
		if identityProviderConfig.GetLdapConfig() == nil {
			return errors.Errorf("unexpected provider config value")
		}
	default:
		return errors.Errorf("unexpected provider type %s", identityProviderType)
	}
	return nil
}
