package v1

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strings"

	"connectrpc.com/connect/v2"
	"github.com/pkg/errors"
	"google.golang.org/protobuf/proto"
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
func (s *IdentityProviderService) GetIdentityProvider(ctx context.Context, req *v1pb.GetIdentityProviderRequest) (*v1pb.IdentityProvider, error) {
	identityProviderMessage, err := s.getIdentityProviderMessage(ctx, req.Name)
	if err != nil {
		return nil, err
	}
	if err := checkSSOPolicy(ctx, s.licenseService, identityProviderMessage.Workspace); err != nil {
		return nil, err
	}
	identityProvider := convertToIdentityProvider(identityProviderMessage)
	return identityProvider, nil
}

// ListIdentityProviders lists the identity providers of the parent workspace.
func (s *IdentityProviderService) ListIdentityProviders(ctx context.Context, req *v1pb.ListIdentityProvidersRequest) (*v1pb.ListIdentityProvidersResponse, error) {
	workspaceID, err := common.GetWorkspaceID(req.Parent)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}
	// The permission was checked against the credential's workspace, so that is
	// the only workspace this request may name.
	if workspaceID != common.GetWorkspaceIDFromContext(ctx) {
		return nil, connect.NewError(connect.CodePermissionDenied, "cannot list the identity providers of another workspace")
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
	return response, nil
}

// CreateIdentityProvider creates an identity provider.
func (s *IdentityProviderService) CreateIdentityProvider(ctx context.Context, req *v1pb.CreateIdentityProviderRequest) (*v1pb.IdentityProvider, error) {
	if s.profile.SaaS {
		return nil, workspaceSSOUnavailable()
	}
	if req.IdentityProvider == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, "identity provider must be set")
	}
	idp := req.IdentityProvider
	if err := s.checkFeatureAvailable(ctx, storepb.IdentityProviderType(idp.Type), idp.Domain); err != nil {
		return nil, err
	}

	if _, err := utils.GetEffectiveExternalURL(ctx, s.store, s.profile, common.GetWorkspaceIDFromContext(ctx)); err != nil {
		return nil, err
	}

	if !common.IsValidResourceID(req.IdentityProviderId) {
		return nil, connect.Errorf(connect.CodeInvalidArgument, "invalid identity provider ID %v", req.IdentityProviderId)
	}
	if strings.ToLower(req.IdentityProvider.Domain) != req.IdentityProvider.Domain {
		return nil, connect.NewError(connect.CodeInvalidArgument, "domain name must use lower-case")
	}
	if err := validIdentityProviderConfig(req.IdentityProvider.Type, req.IdentityProvider.Config); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}
	identityProviderMessage := &store.IdentityProviderMessage{
		Workspace:  common.GetWorkspaceIDFromContext(ctx),
		ResourceID: req.IdentityProviderId,
		Title:      req.IdentityProvider.Title,
		Domain:     req.IdentityProvider.Domain,
		Type:       storepb.IdentityProviderType(req.IdentityProvider.Type),
		Config:     convertIdentityProviderConfigToStore(req.IdentityProvider.GetConfig()),
	}
	if req.ValidateOnly {
		identityProvider := convertToIdentityProvider(identityProviderMessage)
		return identityProvider, nil
	}

	if err := endOfChecks(ctx); err != nil {
		return nil, err
	}
	identityProviderMessage, err := s.store.CreateIdentityProvider(ctx, identityProviderMessage)
	if err != nil {
		if strings.Contains(err.Error(), "duplicate key") {
			return nil, connect.Errorf(connect.CodeAlreadyExists, "identity provider ID %q already exists", req.IdentityProviderId)
		}
		return nil, connect.Errorf(connect.CodeInternal, "failed to create identity provider: %v", err).WithCause(err)
	}
	identityProvider := convertToIdentityProvider(identityProviderMessage)
	return identityProvider, nil
}

// UpdateIdentityProvider updates an identity provider.
func (s *IdentityProviderService) UpdateIdentityProvider(ctx context.Context, req *v1pb.UpdateIdentityProviderRequest) (*v1pb.IdentityProvider, error) {
	if req.IdentityProvider == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, "identity provider must be set")
	}
	if req.UpdateMask == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, "update_mask must be set")
	}
	identityProviderMessage, err := s.getIdentityProviderMessage(ctx, req.IdentityProvider.Name)
	if err != nil {
		if req.AllowMissing && connect.CodeOf(err) == connect.CodeNotFound {
			if err := createAsConfirmed(ctx); err != nil {
				return nil, err
			}
			id, err := common.GetIdentityProviderID(req.IdentityProvider.Name)
			if err != nil {
				return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
			}
			return s.CreateIdentityProvider(ctx, &v1pb.CreateIdentityProviderRequest{
				IdentityProviderId: id,
				IdentityProvider:   req.IdentityProvider,
			})
		}
		return nil, err
	}

	if len(req.UpdateMask.Paths) == 0 {
		return nil, connect.NewError(connect.CodeInvalidArgument, "update_mask must name title, domain or config")
	}

	// Unmasked fields may be absent or differ from the stored provider.
	domain := identityProviderMessage.Domain
	patch := &store.UpdateIdentityProviderMessage{
		ResourceID: identityProviderMessage.ResourceID,
		ValidateReplaced: updateAsConfirmed(ctx, req.UpdateMask.Paths, func(previous *store.IdentityProviderMessage) proto.Message {
			return convertToIdentityProvider(previous)
		}),
	}
	for _, path := range req.UpdateMask.Paths {
		switch path {
		case "title":
			patch.Title = &req.IdentityProvider.Title
		case "domain":
			if strings.ToLower(req.IdentityProvider.Domain) != req.IdentityProvider.Domain {
				return nil, connect.NewError(connect.CodeInvalidArgument, "domain name must use lower-case")
			}
			domain = req.IdentityProvider.Domain
			patch.Domain = &domain
		case "config":
		default:
			return nil, connect.Errorf(connect.CodeInvalidArgument, `unsupported update_mask "%s", use title, domain or config`, path)
		}
	}
	if err := s.checkFeatureAvailable(ctx, identityProviderMessage.Type, domain); err != nil {
		return nil, err
	}
	if slices.Contains(req.UpdateMask.Paths, "config") {
		if err := validIdentityProviderConfig(v1pb.IdentityProviderType(identityProviderMessage.Type), req.IdentityProvider.Config); err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
		}
		patch.Config = convertIdentityProviderConfigToStore(req.IdentityProvider.Config)
		// Don't update client secret if it's empty string.
		switch identityProviderMessage.Type {
		case storepb.IdentityProviderType_OAUTH2:
			if req.IdentityProvider.Config.GetOauth2Config().ClientSecret == "" {
				stored := identityProviderMessage.Config.GetOauth2Config()
				if stored == nil {
					return nil, unreadableSecretError("config.oauth2_config.client_secret")
				}
				secret, err := savedSecretFor(patch.Config, identityProviderMessage.Config, "config.oauth2_config.client_secret")
				if err != nil {
					return nil, err
				}
				patch.Config.GetOauth2Config().ClientSecret = secret
			}
		case storepb.IdentityProviderType_OIDC:
			if req.IdentityProvider.Config.GetOidcConfig().ClientSecret == "" {
				stored := identityProviderMessage.Config.GetOidcConfig()
				if stored == nil {
					return nil, unreadableSecretError("config.oidc_config.client_secret")
				}
				secret, err := savedSecretFor(patch.Config, identityProviderMessage.Config, "config.oidc_config.client_secret")
				if err != nil {
					return nil, err
				}
				patch.Config.GetOidcConfig().ClientSecret = secret
			}
		case storepb.IdentityProviderType_LDAP:
			if req.IdentityProvider.Config.GetLdapConfig().BindPassword == "" {
				stored := identityProviderMessage.Config.GetLdapConfig()
				if stored == nil {
					return nil, unreadableSecretError("config.ldap_config.bind_password")
				}
				secret, err := savedSecretFor(patch.Config, identityProviderMessage.Config, "config.ldap_config.bind_password")
				if err != nil {
					return nil, err
				}
				patch.Config.GetLdapConfig().BindPassword = secret
			}
		default:
		}
	}

	if err := endOfChecks(ctx); err != nil {
		return nil, err
	}
	identityProviderMessage, err = s.store.UpdateIdentityProvider(ctx, patch)
	if err != nil {
		return nil, storeUpdateError(err, func(err error) error { return connect.NewError(connect.CodeInternal, err.Error()).WithCause(err) })
	}
	identityProvider := convertToIdentityProvider(identityProviderMessage)
	return identityProvider, nil
}

// DeleteIdentityProvider deletes an identity provider.
func (s *IdentityProviderService) DeleteIdentityProvider(ctx context.Context, req *v1pb.DeleteIdentityProviderRequest) (*emptypb.Empty, error) {
	identityProvider, err := s.getIdentityProviderMessage(ctx, req.Name)
	if err != nil {
		return nil, err
	}
	if err := checkSSOPolicy(ctx, s.licenseService, identityProvider.Workspace); err != nil {
		return nil, err
	}

	if err := endOfChecks(ctx); err != nil {
		return nil, err
	}
	if err := s.store.DeleteIdentityProvider(ctx, identityProvider.ResourceID); err != nil {
		return nil, connect.NewError(connect.CodeInternal, err.Error()).WithCause(err)
	}
	return &emptypb.Empty{}, nil
}

func identityProviderFeature(kind storepb.IdentityProviderType, domain string) v1pb.PlanFeature {
	if kind == storepb.IdentityProviderType_OAUTH2 && (domain == "google.com" || domain == "github.com") {
		return v1pb.PlanFeature_FEATURE_GOOGLE_AND_GITHUB_SSO
	}
	return v1pb.PlanFeature_FEATURE_ENTERPRISE_SSO
}

// Stored providers remain usable after expiry, but a policy read failure must not grant access.
func checkSSOPolicy(ctx context.Context, licenses *enterprise.LicenseService, workspaceID string) error {
	if workspaceID == "" {
		return nil // Global providers have no workspace license.
	}
	if _, err := licenses.FeaturePolicy(ctx, workspaceID); err != nil {
		return featureAccessError(err)
	}
	return nil
}

func workspaceSSOUnavailable() error {
	return connect.NewError(connect.CodePermissionDenied, "workspace identity providers are not available in SaaS mode")
}

func listAvailableIdentityProviders(ctx context.Context, stores *store.Store, licenses *enterprise.LicenseService, saas bool, workspaceID string) ([]*store.IdentityProviderMessage, error) {
	if saas {
		return nil, nil
	}
	providers, err := stores.ListIdentityProviders(ctx, &store.FindIdentityProviderMessage{Workspace: &workspaceID})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err.Error()).WithCause(err)
	}
	if len(providers) > 0 {
		if err := checkSSOPolicy(ctx, licenses, workspaceID); err != nil {
			return nil, err
		}
	}
	return providers, nil
}

func (s *IdentityProviderService) checkFeatureAvailable(ctx context.Context, kind storepb.IdentityProviderType, domain string) error {
	workspaceID := common.GetWorkspaceIDFromContext(ctx)
	if err := s.licenseService.IsFeatureEnabled(ctx, workspaceID, identityProviderFeature(kind, domain)); err != nil {
		return featureAccessError(err)
	}
	return nil
}

// TestIdentityProvider tests an identity provider connection.
func (s *IdentityProviderService) TestIdentityProvider(ctx context.Context, req *v1pb.TestIdentityProviderRequest) (*v1pb.TestIdentityProviderResponse, error) {
	if s.profile.SaaS {
		return nil, workspaceSSOUnavailable()
	}
	identityProvider := req.IdentityProvider
	if identityProvider == nil {
		return nil, connect.NewError(connect.CodeNotFound, "identity provider not found")
	}
	if err := checkSSOPolicy(ctx, s.licenseService, common.GetWorkspaceIDFromContext(ctx)); err != nil {
		return nil, err
	}

	externalURL, err := utils.GetEffectiveExternalURL(ctx, s.store, s.profile, common.GetWorkspaceIDFromContext(ctx))
	if err != nil {
		return nil, err
	}

	if err := validIdentityProviderConfig(identityProvider.Type, identityProvider.Config); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}

	switch identityProvider.Type {
	case v1pb.IdentityProviderType_OAUTH2:
		// Find client secret for those existed identity providers.
		if identityProvider.Config.GetOauth2Config().ClientSecret == "" {
			secret, err := s.getSavedSecret(ctx, identityProvider, "config.oauth2_config.client_secret")
			if err != nil {
				return nil, err
			}
			identityProvider.Config.GetOauth2Config().ClientSecret = secret
		}
		oauth2Context := req.GetOauth2Context()
		if oauth2Context == nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, "missing OAuth2 context")
		}
		identityProviderConfig := convertIdentityProviderConfigToStore(identityProvider.Config)
		oauth2IdentityProvider, err := oauth2.NewIdentityProvider(identityProviderConfig.GetOauth2Config())
		if err != nil {
			return nil, connect.Errorf(connect.CodeInternal, "failed to create new OAuth2 identity provider: %v", err).WithCause(err)
		}

		if err := endOfChecks(ctx); err != nil {
			return nil, err
		}
		redirectURL := fmt.Sprintf("%s/oauth/callback", externalURL)
		token, err := oauth2IdentityProvider.ExchangeToken(ctx, redirectURL, oauth2Context.Code)
		if err != nil {
			return nil, connect.Errorf(connect.CodeInvalidArgument, "failed to exchange access token, error: %s", err.Error())
		}
		userInfo, claims, err := oauth2IdentityProvider.UserInfo(token)
		if err != nil {
			return nil, connect.Errorf(connect.CodeInvalidArgument, "failed to get user info, error: %s", err.Error())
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
		return &v1pb.TestIdentityProviderResponse{Claims: claimsMap, UserInfo: userInfoMap}, nil
	case v1pb.IdentityProviderType_OIDC:
		// Find client secret for those existed identity providers.
		if identityProvider.Config.GetOidcConfig().ClientSecret == "" {
			secret, err := s.getSavedSecret(ctx, identityProvider, "config.oidc_config.client_secret")
			if err != nil {
				return nil, err
			}
			identityProvider.Config.GetOidcConfig().ClientSecret = secret
		}

		oidcContext := req.GetOidcContext()
		if oidcContext == nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, "missing OIDC context")
		}

		if err := endOfChecks(ctx); err != nil {
			return nil, err
		}
		identityProviderConfig := convertIdentityProviderConfigToStore(identityProvider.Config)
		oidcIdentityProvider, err := oidc.NewIdentityProvider(ctx, identityProviderConfig.GetOidcConfig())
		if err != nil {
			return nil, connect.Errorf(connect.CodeInternal, "failed to create new OIDC identity provider: %v", err).WithCause(err)
		}

		redirectURL := fmt.Sprintf("%s/oidc/callback", externalURL)
		token, err := oidcIdentityProvider.ExchangeToken(ctx, redirectURL, oidcContext.Code)
		if err != nil {
			return nil, connect.Errorf(connect.CodeInvalidArgument, "failed to exchange access token, error: %s", err.Error())
		}
		userInfo, claims, err := oidcIdentityProvider.UserInfo(ctx, token, "")
		if err != nil {
			return nil, connect.Errorf(connect.CodeInvalidArgument, "failed to get user info, error: %s", err.Error())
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
		return &v1pb.TestIdentityProviderResponse{Claims: claimsMap, UserInfo: userInfoMap}, nil
	case v1pb.IdentityProviderType_LDAP:
		// Retrieve bind password from stored identity provider if not provided.
		if identityProvider.Config.GetLdapConfig().BindPassword == "" {
			secret, err := s.getSavedSecret(ctx, identityProvider, "config.ldap_config.bind_password")
			if err != nil {
				return nil, err
			}
			identityProvider.Config.GetLdapConfig().BindPassword = secret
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
			return nil, connect.Errorf(connect.CodeInternal, "failed to create new LDAP identity provider: %v", err).WithCause(err)
		}
		if err := endOfChecks(ctx); err != nil {
			return nil, err
		}

		// With user credentials, run the full sign-in flow (search with the user
		// filter, bind as the matched user, read attributes) so the base DN, user
		// filter, and field mapping are actually verified.
		if ldapContext := req.GetLdapContext(); ldapContext != nil {
			if ldapContext.Username == "" || ldapContext.Password == "" {
				return nil, connect.NewError(connect.CodeInvalidArgument, "username and password are required to test LDAP sign-in")
			}
			userInfo, attributes, err := ldapIdentityProvider.TestAuthenticate(ldapContext.Username, ldapContext.Password)
			if err != nil {
				return nil, connect.Errorf(connect.CodeInvalidArgument, "failed to test sign-in, error: %s", err.Error())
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
			return &v1pb.TestIdentityProviderResponse{Claims: attributes, UserInfo: userInfoMap}, nil
		}

		// Without credentials, only connectivity and the service-account bind can
		// be verified.
		conn, err := ldapIdentityProvider.Connect()
		if err != nil {
			return nil, connect.Errorf(connect.CodeInvalidArgument, "failed to test connection, error: %s", err.Error())
		}
		_ = conn.Close()
		return &v1pb.TestIdentityProviderResponse{Claims: make(map[string]string)}, nil
	default:
		return nil, connect.Errorf(connect.CodeInvalidArgument, "identity provider type %s not supported", identityProvider.Type.String())
	}
}

// getSavedSecret returns the secret that a test request leaves out. field is the
// path of that secret in the provider.
func (s *IdentityProviderService) getSavedSecret(ctx context.Context, requested *v1pb.IdentityProvider, field string) (string, error) {
	if _, err := common.GetIdentityProviderID(requested.Name); err != nil {
		return "", connect.Errorf(connect.CodeInvalidArgument, "%s is required because the request does not name a saved identity provider", field)
	}
	saved, err := s.getIdentityProviderMessage(ctx, requested.Name)
	if err != nil {
		return "", err
	}
	return savedSecretFor(convertIdentityProviderConfigToStore(requested.Config), saved.Config, field)
}

// savedSecretFor returns the secret in saved for use with requested, or an empty
// one if saved has none. The caller may not know the secret, so it goes only to
// the address, and over the kind of connection, that it was saved for.
func savedSecretFor(requested, saved *storepb.IdentityProviderConfig, field string) (string, error) {
	var secret string
	var sameDestination bool
	switch requested.GetConfig().(type) {
	case *storepb.IdentityProviderConfig_Oauth2Config:
		r, s := requested.GetOauth2Config(), saved.GetOauth2Config()
		secret = s.GetClientSecret()
		sameDestination = r.GetTokenUrl() == s.GetTokenUrl() && r.GetSkipTlsVerify() == s.GetSkipTlsVerify()
	case *storepb.IdentityProviderConfig_OidcConfig:
		r, s := requested.GetOidcConfig(), saved.GetOidcConfig()
		secret = s.GetClientSecret()
		sameDestination = r.GetIssuer() == s.GetIssuer() && r.GetSkipTlsVerify() == s.GetSkipTlsVerify()
	case *storepb.IdentityProviderConfig_LdapConfig:
		r, s := requested.GetLdapConfig(), saved.GetLdapConfig()
		secret = s.GetBindPassword()
		sameDestination = r.GetHost() == s.GetHost() &&
			ldap.EffectivePort(int(r.GetPort()), r.GetSecurityProtocol()) == ldap.EffectivePort(int(s.GetPort()), s.GetSecurityProtocol()) &&
			r.GetSecurityProtocol() == s.GetSecurityProtocol() && r.GetSkipTlsVerify() == s.GetSkipTlsVerify()
	default:
	}
	if secret != "" && !sameDestination {
		return "", connect.Errorf(connect.CodeInvalidArgument, "%s is required because the address or TLS settings differ from the saved ones", field)
	}
	return secret, nil
}

func (s *IdentityProviderService) getIdentityProviderMessage(ctx context.Context, name string) (*store.IdentityProviderMessage, error) {
	if s.profile.SaaS {
		return nil, workspaceSSOUnavailable()
	}
	identityProviderID, err := common.GetIdentityProviderID(name)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}

	wsID := common.GetWorkspaceIDFromContext(ctx)
	identityProvider, err := s.store.GetIdentityProvider(ctx, &store.FindIdentityProviderMessage{
		Workspace:  &wsID,
		ResourceID: &identityProviderID,
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err.Error()).WithCause(err)
	}
	if identityProvider == nil {
		return nil, connect.Errorf(connect.CodeNotFound, "identity provider %q not found", name)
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
			Identifier:  v.FieldMapping.GetIdentifier(),
			DisplayName: v.FieldMapping.GetDisplayName(),
			Phone:       v.FieldMapping.GetPhone(),
			Groups:      v.FieldMapping.GetGroups(),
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
			Identifier:  v.FieldMapping.GetIdentifier(),
			DisplayName: v.FieldMapping.GetDisplayName(),
			Phone:       v.FieldMapping.GetPhone(),
			Groups:      v.FieldMapping.GetGroups(),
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
			Identifier:  v.FieldMapping.GetIdentifier(),
			DisplayName: v.FieldMapping.GetDisplayName(),
			Phone:       v.FieldMapping.GetPhone(),
			Groups:      v.FieldMapping.GetGroups(),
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

// unreadableSecretError refuses an update that would keep a stored secret, when
// the stored config cannot be decoded. Saving it would erase the secret.
func unreadableSecretError(field string) error {
	return connect.Errorf(connect.CodeInvalidArgument, "%s is required because the stored one cannot be read", field)
}

// validIdentityProviderConfig checks that a request carries every message that
// convertIdentityProviderConfigToStore reads. Empty values inside them are
// refused by the provider packages, when the provider is used.
func validIdentityProviderConfig(identityProviderType v1pb.IdentityProviderType, identityProviderConfig *v1pb.IdentityProviderConfig) error {
	var field string
	var hasConfig bool
	var fieldMapping *v1pb.FieldMapping
	switch identityProviderType {
	case v1pb.IdentityProviderType_OAUTH2:
		v := identityProviderConfig.GetOauth2Config()
		field, hasConfig, fieldMapping = "config.oauth2_config", v != nil, v.GetFieldMapping()
	case v1pb.IdentityProviderType_OIDC:
		v := identityProviderConfig.GetOidcConfig()
		field, hasConfig, fieldMapping = "config.oidc_config", v != nil, v.GetFieldMapping()
	case v1pb.IdentityProviderType_LDAP:
		v := identityProviderConfig.GetLdapConfig()
		field, hasConfig, fieldMapping = "config.ldap_config", v != nil, v.GetFieldMapping()
	default:
		return errors.Errorf("unexpected provider type %s", identityProviderType)
	}
	if !hasConfig {
		return errors.Errorf("%s is required for provider type %s", field, identityProviderType)
	}
	if fieldMapping == nil {
		return errors.Errorf("%s.field_mapping is required", field)
	}
	return nil
}
