package directorysync

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/pkg/errors"
	"golang.org/x/crypto/bcrypt"
	"google.golang.org/protobuf/proto"

	"github.com/labstack/echo/v5"

	v1api "github.com/bytebase/bytebase/backend/api/v1"
	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/log"
	"github.com/bytebase/bytebase/backend/enterprise"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/store"
)

const (
	entraIDSource = "Entra ID"
	oktaSource    = "Okta"
)

// detectSCIMSource detects the identity provider source based on User-Agent header.
// Okta sends "Okta SCIM Client" in User-Agent, Azure sends "Azure" or "Microsoft".
func detectSCIMSource(c *echo.Context) string {
	userAgent := c.Request().Header.Get("User-Agent")
	userAgentLower := strings.ToLower(userAgent)
	if strings.Contains(userAgentLower, "okta") {
		return oktaSource
	}
	return entraIDSource
}

// scimAuthMiddleware validates authentication and license for all SCIM endpoints.
func (s *Service) scimAuthMiddleware(next echo.HandlerFunc) echo.HandlerFunc {
	return func(c *echo.Context) error {
		// SCIM manages principals, which are not scoped to a workspace in SaaS mode.
		if s.profile.SaaS {
			return c.String(http.StatusForbidden, "directory sync is not available in SaaS mode")
		}
		ctx := c.Request().Context()
		if err := s.validRequestURL(ctx, c); err != nil {
			return c.String(http.StatusUnauthorized, err.Error())
		}
		workspaceID := c.Param("workspaceID")
		if err := s.licenseService.IsFeatureEnabled(ctx, workspaceID, v1pb.PlanFeature_FEATURE_DIRECTORY_SYNC); err != nil {
			if errors.Is(err, enterprise.ErrPolicyUnavailable) {
				return c.String(http.StatusServiceUnavailable, enterprise.ErrPolicyUnavailable.Error())
			}
			return c.String(http.StatusForbidden, err.Error())
		}
		return next(c)
	}
}

func scimMembershipError(c *echo.Context, err error) error {
	if errors.Is(err, enterprise.ErrPolicyUnavailable) {
		return c.String(http.StatusServiceUnavailable, enterprise.ErrPolicyUnavailable.Error())
	}
	var capacity *store.CapacityError
	if errors.As(err, &capacity) {
		return c.String(http.StatusConflict, "membership change would exceed workspace seat capacity")
	}
	return c.String(http.StatusInternalServerError, err.Error())
}

// https://developer.xurrent.com/v1/scim/service_provider_config/
// https://scim.cloud/
// https://learn.microsoft.com/en-us/entra/identity/app-provisioning/use-scim-to-provision-users-and-groups
// https://developer.okta.com/docs/reference/scim/scim-20/
func (s *Service) RegisterDirectorySyncRoutes(g *echo.Group) {
	// Apply authentication and license check middleware to all SCIM endpoints.
	g.Use(s.scimAuthMiddleware)

	// ServiceProviderConfig endpoint allows SCIM clients to discover server capabilities.
	// This is required by Okta and recommended by the SCIM 2.0 specification.
	// Docs: https://datatracker.ietf.org/doc/html/rfc7644#section-4
	g.GET("/workspaces/:workspaceID/ServiceProviderConfig", func(c *echo.Context) error {
		config := &ServiceProviderConfig{
			Schemas: []string{
				"urn:ietf:params:scim:schemas:core:2.0:ServiceProviderConfig",
			},
			DocumentationURI: "https://www.bytebase.com/docs/administration/scim/overview",
			Patch: ServiceProviderConfigPatch{
				Supported: true,
			},
			Bulk: ServiceProviderConfigBulk{
				Supported:      false,
				MaxOperations:  0,
				MaxPayloadSize: 0,
			},
			Filter: ServiceProviderConfigFilter{
				Supported:  true,
				MaxResults: 100,
			},
			ChangePassword: ServiceProviderConfigSupported{
				Supported: false,
			},
			Sort: ServiceProviderConfigSupported{
				Supported: false,
			},
			Etag: ServiceProviderConfigSupported{
				Supported: false,
			},
			AuthenticationSchemes: []AuthenticationScheme{
				{
					Type:        "oauthbearertoken",
					Name:        "OAuth Bearer Token",
					Description: "Authentication scheme using the OAuth Bearer Token Standard",
				},
			},
		}
		return c.JSON(http.StatusOK, config)
	})

	g.POST("/workspaces/:workspaceID/Users", func(c *echo.Context) error {
		ctx := c.Request().Context()
		source := detectSCIMSource(c)

		body, err := io.ReadAll(c.Request().Body)
		if err != nil {
			return c.String(http.StatusInternalServerError, fmt.Sprintf("failed to read body, error %v", err))
		}

		var scimUser SCIMUser
		if err := json.Unmarshal(body, &scimUser); err != nil {
			return c.String(http.StatusBadRequest, fmt.Sprintf("failed to unmarshal body, error %v", err))
		}

		// Normalize email to lowercase as Bytebase requires lowercase emails
		normalizedEmail := normalizeEmail(scimUser.UserName)
		if !common.IsValidEmail(normalizedEmail) {
			return c.String(http.StatusBadRequest, fmt.Sprintf("email %q contains non-ASCII characters", scimUser.UserName))
		}
		user, err := s.store.GetUserByEmail(ctx, normalizedEmail)
		if err != nil {
			return c.String(http.StatusInternalServerError, fmt.Sprintf("failed to get user %s, error %v", scimUser.UserName, err))
		}
		if user == nil {
			password, err := common.RandomString(20)
			if err != nil {
				return c.String(http.StatusInternalServerError, fmt.Sprintf("failed to generate random password, error %v", err))
			}
			passwordHash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
			if err != nil {
				return c.String(http.StatusInternalServerError, fmt.Sprintf("failed to generate password hash, error %v", err))
			}
			newUser, err := s.store.CreateUser(ctx, &store.UserMessage{
				Name:          scimUser.DisplayName,
				Email:         normalizedEmail,
				Type:          storepb.PrincipalType_END_USER,
				MemberDeleted: !scimUser.Active,
				PasswordHash:  string(passwordHash),
				Profile: &storepb.UserProfile{
					Source: source,
				},
			})
			if err != nil {
				return scimMembershipError(c, errors.Wrapf(err, `failed to create user "%s"`, scimUser.UserName))
			}
			user = newUser
		} else {
			updatedUser, err := s.updateUserFromSCIM(ctx, user, &scimUser, source)
			if err != nil {
				return updateUserError(c, err)
			}
			user = updatedUser
		}

		return c.JSON(http.StatusCreated, convertToSCIMUser(user))
	})

	// Get a single user. The user id is the Bytebase user uid.
	g.GET("/workspaces/:workspaceID/Users/:userID", func(c *echo.Context) error {
		ctx := c.Request().Context()
		slog.Debug("get user", slog.String("source", detectSCIMSource(c)), slog.String("id", c.Param("userID")))

		user, err := s.getUser(ctx, c)
		if err != nil {
			return c.String(http.StatusInternalServerError, err.Error())
		}
		if user == nil {
			return c.JSON(http.StatusNotFound, map[string]any{
				"schemas": []string{"urn:ietf:params:scim:api:messages:2.0:Error"},
				"status":  "404",
			})
		}

		return c.JSON(http.StatusOK, convertToSCIMUser(user))
	})

	// List users. SCIM clients (Okta, Azure) send ?filter=userName eq "{email}" query.
	// userName maps to userPrincipalName in Azure or login in Okta, which is typically the user's email.
	// Docs: https://learn.microsoft.com/en-us/entra/identity/app-provisioning/use-scim-to-provision-users-and-groups#get-user-by-query
	// Docs: https://developer.okta.com/docs/reference/scim/scim-20/
	g.GET("/workspaces/:workspaceID/Users", func(c *echo.Context) error {
		ctx := c.Request().Context()
		response := &ListUsersResponse{
			Schemas: []string{
				"urn:ietf:params:scim:api:messages:2.0:ListResponse",
			},
			TotalResults: 0,
			Resources:    []*SCIMUser{},
		}

		filter := c.QueryParam("filter")
		if filter == "" {
			return c.JSON(http.StatusOK, response)
		}
		source := detectSCIMSource(c)
		slog.Debug("list user", slog.String("source", source), slog.String("filter", filter))

		filters, err := v1api.ParseFilter(filter)
		if err != nil {
			return c.String(http.StatusInternalServerError, fmt.Sprintf("failed to parse filter, error %v", err))
		}

		find := &store.FindUserMessage{}
		for _, expr := range filters {
			if expr.Operator != v1api.ComparatorTypeEqual {
				slog.Warn("unsupport filter operation", slog.String("key", expr.Key), slog.String("operator", string(expr.Operator)), slog.String("value", expr.Value))
				continue
			}
			if expr.Key != "userName" {
				slog.Warn("unsupport filter key", slog.String("key", expr.Key), slog.String("operator", string(expr.Operator)), slog.String("value", expr.Value))
				continue
			}
			// Normalize email to lowercase for consistent lookup
			normalizedEmail := normalizeEmail(expr.Value)
			if !common.IsValidEmail(normalizedEmail) {
				// Azure sends UUID as userName for connectivity health checks, expecting empty response.
				// This is expected behavior, so we just log at debug level and return empty.
				slog.Debug("skipping filter with invalid email format", slog.String("key", expr.Key), slog.String("value", expr.Value))
				continue
			}
			find.Email = &normalizedEmail
		}

		if find.Email == nil {
			return c.JSON(http.StatusOK, response)
		}

		users, err := s.store.ListUsers(ctx, find)
		if err != nil {
			return c.String(http.StatusInternalServerError, fmt.Sprintf(`failed to list user, error %v`, err))
		}

		for _, user := range users {
			if user.MemberDeleted {
				continue
			}
			if user.Profile.Source != source {
				continue
			}
			response.TotalResults++
			response.Resources = append(response.Resources, convertToSCIMUser(user))
		}

		return c.JSON(http.StatusOK, response)
	})

	g.DELETE("/workspaces/:workspaceID/Users/:userID", func(c *echo.Context) error {
		ctx := c.Request().Context()
		slog.Debug("delete user", slog.String("source", detectSCIMSource(c)), slog.String("id", c.Param("userID")))

		user, err := s.getUser(ctx, c)
		if err != nil {
			return c.String(http.StatusInternalServerError, err.Error())
		}
		if user == nil {
			return c.JSON(http.StatusNotFound, map[string]any{
				"schemas": []string{"urn:ietf:params:scim:api:messages:2.0:Error"},
				"status":  "404",
			})
		}

		if _, err := s.updateUser(ctx, user, &store.UpdateUserMessage{}, new(false)); err != nil {
			return c.String(http.StatusInternalServerError, fmt.Sprintf("failed to delete user, error %v", err))
		}

		return c.String(http.StatusNoContent, "")
	})

	// PUT replaces the entire user resource. Required by SCIM 2.0 (RFC 7644 Section 3.5.1).
	// Body format is same as POST (full SCIMUser object).
	g.PUT("/workspaces/:workspaceID/Users/:userID", func(c *echo.Context) error {
		ctx := c.Request().Context()
		source := detectSCIMSource(c)
		slog.Debug("put user", slog.String("source", source), slog.String("id", c.Param("userID")))

		user, err := s.getUser(ctx, c)
		if err != nil {
			return c.String(http.StatusInternalServerError, err.Error())
		}
		if user == nil {
			return c.JSON(http.StatusNotFound, map[string]any{
				"schemas": []string{"urn:ietf:params:scim:api:messages:2.0:Error"},
				"status":  "404",
			})
		}

		body, err := io.ReadAll(c.Request().Body)
		if err != nil {
			return c.String(http.StatusInternalServerError, fmt.Sprintf("failed to read body, error %v", err))
		}

		var scimUser SCIMUser
		if err := json.Unmarshal(body, &scimUser); err != nil {
			return c.String(http.StatusBadRequest, fmt.Sprintf("failed to unmarshal body, error %v", err))
		}

		updatedUser, err := s.updateUserFromSCIM(ctx, user, &scimUser, source)
		if err != nil {
			return updateUserError(c, err)
		}

		return c.JSON(http.StatusOK, convertToSCIMUser(updatedUser))
	})

	g.PATCH("/workspaces/:workspaceID/Users/:userID", func(c *echo.Context) error {
		ctx := c.Request().Context()
		source := detectSCIMSource(c)
		slog.Debug("patch user", slog.String("source", source), slog.String("id", c.Param("userID")))

		body, err := io.ReadAll(c.Request().Body)
		if err != nil {
			return c.String(http.StatusInternalServerError, fmt.Sprintf("failed to read body, error %v", err))
		}

		var patch PatchRequest
		if err := json.Unmarshal(body, &patch); err != nil {
			return c.String(http.StatusBadRequest, fmt.Sprintf("failed to unmarshal body, error %v", err))
		}

		uid, err := strconv.Atoi(c.Param("userID"))
		if err != nil {
			return c.String(http.StatusInternalServerError, fmt.Sprintf("failed to parse user id, error %v", err))
		}

		user, err := s.store.GetUserByID(ctx, uid)
		if err != nil {
			return c.String(http.StatusInternalServerError, fmt.Sprintf("failed to get user, error %v", err))
		}
		if user == nil {
			return c.String(http.StatusNotFound, "cannot found user")
		}

		updateUser := &store.UpdateUserMessage{
			Profile: proto.CloneOf(user.Profile),
		}
		if user.Profile.Source != source {
			updateUser.Profile.Source = source
		}
		newEmail := user.Email
		var active *bool
		for _, op := range patch.Operations {
			// SCIM PATCH operations are case-insensitive per RFC 7644.
			// Azure uses PascalCase (Add/Replace), Okta uses lowercase (add/replace).
			opLower := strings.ToLower(op.OP)
			// Support both "add" and "replace" operations for user attributes.
			// Per RFC 7644, "add" sets the value if not present, "replace" overwrites.
			// For simplicity, we treat them the same since we're just updating user fields.
			if opLower != "add" && opLower != "replace" {
				slog.Warn("unsupported operation type", slog.String("operation", op.OP), slog.String("path", op.Path), slog.Any("value", op.Value))
				continue
			}

			switch op.Path {
			case "displayName", "name.formatted":
				displayName, ok := op.Value.(string)
				if !ok {
					slog.Warn("unsupport value, expect string", slog.String("operation", op.OP), slog.String("path", op.Path))
					continue
				}
				updateUser.Name = &displayName
			case "userName":
				email, ok := op.Value.(string)
				if !ok {
					slog.Warn("unsupport value, expect string", slog.String("operation", op.OP), slog.String("path", op.Path))
					continue
				}
				// Normalize email to lowercase as Bytebase requires lowercase emails
				normalizedEmail := normalizeEmail(email)
				if !common.IsValidEmail(normalizedEmail) {
					slog.Warn("skipping userName with non-ASCII email", slog.String("operation", op.OP), slog.String("value", email))
					continue
				}
				newEmail = normalizedEmail
			case "active":
				v, ok := parseBoolValue(op.Value)
				if !ok {
					slog.Warn("unsupport value, expect bool or string", slog.String("operation", op.OP), slog.String("path", op.Path), slog.Any("value", op.Value))
					continue
				}
				active = &v
			case "":
				// Empty path with replace operation - Okta sends full resource attributes.
				// Per RFC 7644 Section 3.5.2.3: If path is omitted, the value must be a complex
				// attribute containing sub-attributes to replace.
				valueMap, ok := op.Value.(map[string]any)
				if !ok {
					slog.Warn("unsupport value for empty path, expect object", slog.String("operation", op.OP), slog.Any("value", op.Value))
					continue
				}
				// Extract user attributes from the value object
				if displayName, ok := valueMap["displayName"].(string); ok {
					updateUser.Name = &displayName
				}
				if userName, ok := valueMap["userName"].(string); ok {
					normalizedEmail := normalizeEmail(userName)
					if !common.IsValidEmail(normalizedEmail) {
						slog.Warn("skipping userName with non-ASCII email", slog.String("operation", op.OP), slog.String("value", userName))
					} else {
						newEmail = normalizedEmail
					}
				}
				if v, ok := parseBoolValue(valueMap["active"]); ok {
					active = &v
				}
				// Handle nested name object (name.givenName, name.familyName)
				if nameObj, ok := valueMap["name"].(map[string]any); ok {
					var nameParts []string
					if givenName, ok := nameObj["givenName"].(string); ok {
						nameParts = append(nameParts, givenName)
					}
					if familyName, ok := nameObj["familyName"].(string); ok {
						nameParts = append(nameParts, familyName)
					}
					if len(nameParts) > 0 {
						updateUser.Name = new(strings.Join(nameParts, " "))
					}
				}
			default:
				// Silently ignore other valid SCIM attributes that Bytebase doesn't use
				// (e.g., externalId, name.givenName, name.familyName, preferredLanguage, addresses, phoneNumbers, etc.)
				slog.Debug("ignoring unsupported user patch path", slog.String("operation", op.OP), slog.String("path", op.Path), slog.Any("value", op.Value))
			}
		}

		updatedUser, err := s.updateUser(ctx, user, updateUser, active)
		if err != nil {
			return updateUserError(c, err)
		}
		if newEmail != updatedUser.Email {
			updatedUser, err = s.store.UpdateUserEmail(ctx, updatedUser, newEmail)
			if err != nil {
				return updateUserError(c, err)
			}
		}

		return c.JSON(http.StatusOK, convertToSCIMUser(updatedUser))
	})

	g.POST("/workspaces/:workspaceID/Groups", func(c *echo.Context) error {
		ctx := c.Request().Context()
		source := detectSCIMSource(c)

		body, err := io.ReadAll(c.Request().Body)
		if err != nil {
			return c.String(http.StatusInternalServerError, fmt.Sprintf("failed to read body, error %v", err))
		}

		var scimGroup SCIMGroup
		if err := json.Unmarshal(body, &scimGroup); err != nil {
			return c.String(http.StatusBadRequest, fmt.Sprintf("failed to unmarshal body, error %v", err))
		}

		slog.Debug("post group", slog.String("source", detectSCIMSource(c)), slog.String("id", scimGroup.ExternalID), slog.String("email", scimGroup.Email))

		// SCIM sync group process:
		// - Azure: POST group without members, then PATCH to add members
		// - Okta: May POST group with members directly
		members, err := s.getGroupMembers(ctx, scimGroup.Members)
		if err != nil {
			return c.String(http.StatusInternalServerError, err.Error())
		}

		group, err := s.store.GetGroupByName(ctx, c.Param("workspaceID"), common.FormatGroupEmail(scimGroup.ExternalID))
		if err != nil {
			return c.String(http.StatusInternalServerError, fmt.Sprintf(`failed to find group, error %v`, err))
		}

		if group == nil {
			email := scimGroup.Email
			if email == "" && strings.Contains(scimGroup.ExternalID, "@") {
				email = scimGroup.ExternalID
			}
			newGroup, err := s.store.CreateGroup(ctx, &store.GroupMessage{
				Workspace: c.Param("workspaceID"),
				ID:        scimGroup.ExternalID,
				Email:     email,
				Title:     scimGroup.DisplayName,
				Payload: &storepb.GroupPayload{
					Source:  source,
					Members: members,
				},
			})
			if err != nil {
				return scimMembershipError(c, errors.Wrap(err, "failed to create group"))
			}
			return c.JSON(http.StatusCreated, convertToSCIMGroup(newGroup))
		}

		patch := &store.UpdateGroupMessage{
			ID:        group.ID,
			Workspace: group.Workspace,
			Title:     &scimGroup.DisplayName,
		}
		email := scimGroup.Email
		if email != "" {
			patch.Email = &email
		}
		if len(members) > 0 {
			patch.Payload = &storepb.GroupPayload{
				Source:  source,
				Members: members,
			}
		}
		updatedGroup, err := s.store.UpdateGroup(ctx, patch)
		if err != nil {
			return scimMembershipError(c, errors.Wrap(err, "failed to update group"))
		}
		return c.JSON(http.StatusCreated, convertToSCIMGroup(updatedGroup))
	})

	// Get a single group. The group id is the Bytebase group resource id.
	g.GET("/workspaces/:workspaceID/Groups/:groupID", func(c *echo.Context) error {
		ctx := c.Request().Context()
		slog.Debug("get group", slog.String("source", detectSCIMSource(c)), slog.String("id", c.Param("groupID")))

		group, err := s.getGroup(ctx, c)
		if err != nil {
			return c.String(http.StatusInternalServerError, err.Error())
		}
		if group == nil {
			return c.JSON(http.StatusNotFound, map[string]any{
				"schemas": []string{
					"urn:ietf:params:scim:api:messages:2.0:Error",
				},
				"status": "404",
			})
		}

		return c.JSON(http.StatusOK, convertToSCIMGroup(group))
	})

	// List groups. SCIM clients (Okta, Azure) send ?filter=externalId eq "{value}" query.
	// externalId can be the IdP's group ID or group email depending on customer's attribute mapping:
	//   - Default: objectId/groupId -> externalId (recommended, stable across email changes)
	//   - Legacy mapping: mail -> externalId (for backward compatibility)
	// Docs: https://learn.microsoft.com/en-us/entra/identity/app-provisioning/use-scim-to-provision-users-and-groups#get-group-by-query
	// Docs: https://developer.okta.com/docs/reference/scim/scim-20/
	g.GET("/workspaces/:workspaceID/Groups", func(c *echo.Context) error {
		ctx := c.Request().Context()
		response := &ListGroupsResponse{
			Schemas: []string{
				"urn:ietf:params:scim:api:messages:2.0:ListResponse",
			},
			TotalResults: 0,
			Resources:    []*SCIMGroup{},
		}

		filter := c.QueryParam("filter")
		if filter == "" {
			return c.JSON(http.StatusOK, response)
		}

		slog.Debug("list group", slog.String("source", detectSCIMSource(c)), slog.String("filter", filter))

		filters, err := v1api.ParseFilter(filter)
		if err != nil {
			return c.String(http.StatusInternalServerError, fmt.Sprintf("failed to parse filter, error %v", err))
		}

		var groupName string
		for _, expr := range filters {
			if expr.Operator != v1api.ComparatorTypeEqual {
				slog.Warn("unsupport filter operation", slog.String("key", expr.Key), slog.String("operator", string(expr.Operator)), slog.String("value", expr.Value))
				continue
			}
			if expr.Key != "externalId" {
				slog.Warn("unsupport filter key", slog.String("key", expr.Key), slog.String("operator", string(expr.Operator)), slog.String("value", expr.Value))
				continue
			}
			groupName = expr.Value
		}

		group, err := s.store.GetGroupByName(ctx, c.Param("workspaceID"), common.FormatGroupEmail(groupName))
		if err != nil {
			return c.String(http.StatusInternalServerError, fmt.Sprintf(`failed to find group, error %v`, err))
		}
		if group == nil {
			return c.JSON(http.StatusOK, response)
		}

		response.TotalResults++
		response.Resources = append(response.Resources, convertToSCIMGroup(group))

		return c.JSON(http.StatusOK, response)
	})

	g.DELETE("/workspaces/:workspaceID/Groups/:groupID", func(c *echo.Context) error {
		ctx := c.Request().Context()
		slog.Debug("delete group", slog.String("source", detectSCIMSource(c)), slog.String("id", c.Param("groupID")))

		group, err := s.getGroup(ctx, c)
		if err != nil {
			return c.String(http.StatusInternalServerError, err.Error())
		}
		if group == nil {
			return c.JSON(http.StatusNotFound, map[string]any{
				"schemas": []string{
					"urn:ietf:params:scim:api:messages:2.0:Error",
				},
				"status": "404",
			})
		}

		if err := s.store.DeleteGroup(ctx, group.Workspace, group.ID); err != nil {
			return scimMembershipError(c, errors.Wrap(err, "failed to delete group"))
		}

		if err := s.iamManager.ReloadCache(ctx); err != nil {
			return c.String(http.StatusInternalServerError, fmt.Sprintf("failed to reload iam cache, error %v", err))
		}

		return c.JSON(http.StatusNoContent, "")
	})

	// PUT replaces the entire group resource. Required by SCIM 2.0 (RFC 7644 Section 3.5.1).
	// Body format is same as POST (full SCIMGroup object).
	g.PUT("/workspaces/:workspaceID/Groups/:groupID", func(c *echo.Context) error {
		ctx := c.Request().Context()
		source := detectSCIMSource(c)
		slog.Debug("put group", slog.String("source", source), slog.String("id", c.Param("groupID")))

		group, err := s.getGroup(ctx, c)
		if err != nil {
			return c.String(http.StatusInternalServerError, err.Error())
		}
		if group == nil {
			return c.JSON(http.StatusNotFound, map[string]any{
				"schemas": []string{
					"urn:ietf:params:scim:api:messages:2.0:Error",
				},
				"status": "404",
			})
		}

		body, err := io.ReadAll(c.Request().Body)
		if err != nil {
			return c.String(http.StatusInternalServerError, fmt.Sprintf("failed to read body, error %v", err))
		}

		var scimGroup SCIMGroup
		if err := json.Unmarshal(body, &scimGroup); err != nil {
			return c.String(http.StatusBadRequest, fmt.Sprintf("failed to unmarshal body, error %v", err))
		}

		updatedGroup, err := s.updateGroupFromSCIM(ctx, group, &scimGroup, source)
		if err != nil {
			return scimMembershipError(c, errors.Wrap(err, "failed to update group"))
		}

		if err := s.iamManager.ReloadCache(ctx); err != nil {
			return c.String(http.StatusInternalServerError, fmt.Sprintf("failed to reload iam cache, error %v", err))
		}

		return c.JSON(http.StatusOK, convertToSCIMGroup(updatedGroup))
	})

	g.PATCH("/workspaces/:workspaceID/Groups/:groupID", func(c *echo.Context) error {
		ctx := c.Request().Context()
		source := detectSCIMSource(c)
		slog.Debug("patch group", slog.String("source", source), slog.String("id", c.Param("groupID")))

		group, err := s.getGroup(ctx, c)
		if err != nil {
			return c.String(http.StatusInternalServerError, err.Error())
		}
		if group == nil {
			return c.JSON(http.StatusNotFound, map[string]any{
				"schemas": []string{
					"urn:ietf:params:scim:api:messages:2.0:Error",
				},
				"status": "404",
			})
		}

		body, err := io.ReadAll(c.Request().Body)
		if err != nil {
			return c.String(http.StatusInternalServerError, fmt.Sprintf("failed to read body, error %v", err))
		}

		var patch PatchRequest
		if err := json.Unmarshal(body, &patch); err != nil {
			return c.String(http.StatusBadRequest, fmt.Sprintf("failed to unmarshal body, error %v", err))
		}

		var memberValues []any
		for _, op := range patch.Operations {
			op.normalizeMemberRemoval()
			memberValues = append(memberValues, op.memberValues()...)
		}
		users, err := s.getMemberUsers(ctx, memberValues)
		if err != nil {
			return c.String(http.StatusInternalServerError, err.Error())
		}

		updateGroup := &store.UpdateGroupMessage{
			ID:        group.ID,
			Workspace: group.Workspace,
			Payload:   proto.CloneOf(group.Payload),
		}
		if group.Payload.Source != source {
			updateGroup.Payload.Source = source
		}
		for _, op := range patch.Operations {
			// SCIM PATCH operations are case-insensitive per RFC 7644.
			opLower := strings.ToLower(op.OP)

			switch op.Path {
			case "members":
				values, ok := op.Value.([]any)
				if !ok {
					slog.Warn("unsupport value, expect SCIMMember slice", slog.Any("value", op.Value), slog.String("operation", op.OP), slog.String("path", op.Path))
					continue
				}

				// For replace operation, clear existing members first
				if opLower == "replace" {
					updateGroup.Payload.Members = []*storepb.GroupMember{}
				}

				for _, value := range values {
					member, err := getGroupMember(users, value, opLower == "remove")
					if err != nil {
						slog.Error("failed to get scim group member", slog.Any("value", value), log.BBError(err))
						continue
					}

					// Azure uses PascalCase (Add/Remove), Okta uses lowercase (add/remove).
					switch opLower {
					case "add":
						// For add: only add if not already a member
						index := slices.IndexFunc(updateGroup.Payload.Members, func(m *storepb.GroupMember) bool {
							return m.Member == member.Member
						})
						if index < 0 {
							updateGroup.Payload.Members = append(updateGroup.Payload.Members, member)
						}
					case "remove":
						index := slices.IndexFunc(updateGroup.Payload.Members, func(m *storepb.GroupMember) bool {
							return m.Member == member.Member
						})
						if index >= 0 {
							updateGroup.Payload.Members = slices.Delete(updateGroup.Payload.Members, index, index+1)
						}
					case "replace":
						// For replace: members already cleared, just add all
						updateGroup.Payload.Members = append(updateGroup.Payload.Members, member)
					default:
						slog.Warn("unsupport operation type for members", slog.String("operation", op.OP), slog.String("path", op.Path))
						continue
					}
				}
			case "email":
				if opLower != "add" && opLower != "replace" {
					slog.Warn("unsupport operation type for email", slog.String("operation", op.OP), slog.String("path", op.Path))
					continue
				}
				email, ok := op.Value.(string)
				if !ok {
					slog.Warn("unsupport value, expect string", slog.String("operation", op.OP), slog.String("path", op.Path), slog.Any("value", op.Value))
					continue
				}
				updateGroup.Email = &email
			case "displayName":
				if opLower != "add" && opLower != "replace" {
					slog.Warn("unsupport operation type for displayName", slog.String("operation", op.OP), slog.String("path", op.Path))
					continue
				}
				displayName, ok := op.Value.(string)
				if !ok {
					slog.Warn("unsupport value, expect string", slog.String("operation", op.OP), slog.String("path", op.Path), slog.Any("value", op.Value))
					continue
				}
				updateGroup.Title = &displayName
			case "externalId":
				if opLower != "replace" {
					slog.Warn("unsupport operation type for externalId", slog.String("operation", op.OP), slog.String("path", op.Path))
					continue
				}
				externalID, ok := op.Value.(string)
				if !ok {
					slog.Warn("unsupport value, expect string", slog.String("operation", op.OP), slog.String("path", op.Path), slog.Any("value", op.Value))
					continue
				}
				if strings.Contains(externalID, "@") {
					updateGroup.Email = &externalID
				}
			case "":
				// Empty path with replace operation - Okta sends full resource attributes.
				// Per RFC 7644 Section 3.5.2.3: If path is omitted, the value must be a complex
				// attribute containing sub-attributes to replace.
				if opLower != "replace" {
					slog.Warn("empty path only supports replace operation", slog.String("operation", op.OP))
					continue
				}
				valueMap, ok := op.Value.(map[string]any)
				if !ok {
					slog.Warn("unsupport value for empty path, expect object", slog.String("operation", op.OP), slog.Any("value", op.Value))
					continue
				}
				// Extract group attributes from the value object
				if displayName, ok := valueMap["displayName"].(string); ok {
					updateGroup.Title = &displayName
				}
				if members, ok := valueMap["members"].([]any); ok {
					updateGroup.Payload.Members = nil
					for _, memberValue := range members {
						member, err := getGroupMember(users, memberValue, false)
						if err != nil {
							slog.Error("failed to get scim group member", slog.Any("value", memberValue), log.BBError(err))
							continue
						}
						updateGroup.Payload.Members = append(updateGroup.Payload.Members, member)
					}
				}
			default:
				slog.Warn("unsupport patch path", slog.String("operation", op.OP), slog.String("path", op.Path), slog.Any("value", op.Value))
			}
		}

		updatedGroup, err := s.store.UpdateGroup(ctx, updateGroup)
		if err != nil {
			slog.Error("failed to update group", log.BBError(err), slog.String("group", updateGroup.ID))
			return scimMembershipError(c, errors.Wrap(err, "failed to update group"))
		}
		// Reload IAM cache to make sure the group members are updated.
		if err := s.iamManager.ReloadCache(ctx); err != nil {
			return c.String(http.StatusInternalServerError, fmt.Sprintf("failed to reload iam cache, error %v", err))
		}

		return c.JSON(http.StatusOK, convertToSCIMGroup(updatedGroup))
	})
}

func (s *Service) validRequestURL(ctx context.Context, c *echo.Context) error {
	authorization := strings.TrimPrefix(c.Request().Header.Get("Authorization"), "Bearer ")
	if authorization == "" {
		return errors.Errorf("missing authorization token")
	}

	workspaceID := c.Param("workspaceID")

	workspaceProfileSetting, err := s.store.GetWorkspaceProfileSetting(ctx, workspaceID)
	if err != nil {
		return errors.Wrapf(err, "failed to get workspace profile setting")
	}

	return checkDirectorySyncToken(workspaceProfileSetting, authorization)
}

// checkDirectorySyncToken validates a presented SCIM bearer token against the
// stored SHA-256 hash. The token value itself is never stored, so a leaked
// database gives an attacker nothing they can present here.
func checkDirectorySyncToken(setting *storepb.WorkspaceProfileSetting, presented string) error {
	hash := setting.GetDirectorySyncTokenHash()
	if hash == "" {
		return errors.Errorf("directory sync token is not configured")
	}

	if subtle.ConstantTimeCompare([]byte(common.HashDirectorySyncToken(presented)), []byte(hash)) != 1 {
		return errors.Errorf("invalid authorization token")
	}
	return nil
}

func (s *Service) getUser(ctx context.Context, c *echo.Context) (*store.UserMessage, error) {
	uid, err := strconv.Atoi(c.Param("userID"))
	if err != nil {
		return nil, errors.Errorf("failed to parse user id %v, error %v", c.Param("userID"), err)
	}

	user, err := s.store.GetUserByID(ctx, uid)
	if err != nil {
		return nil, errors.Errorf("failed to get user, error %v", err)
	}
	return user, nil
}

func (s *Service) getGroup(ctx context.Context, c *echo.Context) (*store.GroupMessage, error) {
	groupName, err := decodeGroupIdentifier(c.Param("groupID"))
	if err != nil {
		return nil, errors.Errorf("failed to parse group %v, error %v", c.Param("groupID"), err)
	}
	group, err := s.store.GetGroupByName(ctx, c.Param("workspaceID"), common.FormatGroupEmail(groupName))
	if err != nil {
		return nil, errors.Errorf("failed to find group, error %v", err)
	}
	return group, nil
}

func decodeGroupIdentifier(groupID string) (string, error) {
	identifier, err := url.QueryUnescape(groupID)
	if err != nil {
		return "", errors.Wrapf(err, "failed to decode group id %s", groupID)
	}
	return identifier, nil
}

// getGroupMembers converts the members of a pushed group, logging and skipping
// the ones that are malformed or have no active user.
func (s *Service) getGroupMembers(ctx context.Context, scimMembers []*SCIMMember) ([]*storepb.GroupMember, error) {
	var memberValues []any
	for _, scimMember := range scimMembers {
		memberValues = append(memberValues, scimMember)
	}
	users, err := s.getMemberUsers(ctx, memberValues)
	if err != nil {
		return nil, err
	}
	var members []*storepb.GroupMember
	for _, scimMember := range scimMembers {
		member, err := getGroupMember(users, scimMember, false)
		if err != nil {
			slog.Error("failed to get scim group member", slog.Any("member", scimMember), log.BBError(err))
			continue
		}
		members = append(members, member)
	}
	return members, nil
}

// getMemberUsers reads the users that memberValues refer to, keyed by user ID.
// It ignores malformed values, which getGroupMember reports.
func (s *Service) getMemberUsers(ctx context.Context, memberValues []any) (map[int]*store.UserMessage, error) {
	var uids []int
	for _, memberValue := range memberValues {
		if uid, err := parseMemberUID(memberValue); err == nil {
			uids = append(uids, uid)
		}
	}
	users, err := s.store.BatchGetUsersByIDs(ctx, uids)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get group member users")
	}
	usersByID := make(map[int]*store.UserMessage, len(users))
	for _, user := range users {
		usersByID[user.ID] = user
	}
	return usersByID, nil
}

func parseMemberUID(memberValue any) (int, error) {
	var scimMember SCIMMember
	bytes, err := json.Marshal(memberValue)
	if err != nil {
		return 0, err
	}
	if err := json.Unmarshal(bytes, &scimMember); err != nil {
		return 0, err
	}
	// principal.id is a 32-bit column, and one larger ID would fail the whole batch.
	uid, err := strconv.ParseInt(scimMember.Value, 10, 32)
	if err != nil {
		return 0, err
	}
	return int(uid), nil
}

// getGroupMember converts memberValue using the users from getMemberUsers. Only
// a removal may name a deactivated user: left in the group, they would regain
// its access when reactivated.
func getGroupMember(users map[int]*store.UserMessage, memberValue any, removing bool) (*storepb.GroupMember, error) {
	uid, err := parseMemberUID(memberValue)
	if err != nil {
		return nil, err
	}
	user := users[uid]
	if user == nil {
		return nil, errors.Errorf("cannot find user %v", uid)
	}
	if user.MemberDeleted && !removing {
		return nil, errors.Errorf("user %v is deactivated", uid)
	}

	return &storepb.GroupMember{
		Member: common.FormatUserEmail(user.Email),
		Role:   storepb.GroupMember_MEMBER,
	}, nil
}

// updateUser applies patch and the SCIM active state in one write. A nil active
// leaves the state as it is.
func (s *Service) updateUser(ctx context.Context, user *store.UserMessage, patch *store.UpdateUserMessage, active *bool) (*store.UserMessage, error) {
	switch {
	case active == nil:
		return s.store.UpdateUser(ctx, user, patch)
	case *active:
		return s.store.ReactivateUser(ctx, user, patch)
	default:
		return s.store.DeactivateUser(ctx, user, patch, s.profile.SaaS)
	}
}

// updateUserError responds to a failed user update. RFC 7644 Section 3.12 defines
// the uniqueness error.
func updateUserError(c *echo.Context, err error) error {
	if common.ErrorCode(err) == common.Conflict {
		return c.JSON(http.StatusConflict, map[string]any{
			"schemas":  []string{"urn:ietf:params:scim:api:messages:2.0:Error"},
			"status":   "409",
			"scimType": "uniqueness",
			"detail":   err.Error(),
		})
	}
	return scimMembershipError(c, errors.Wrap(err, "failed to update user"))
}

// updateUserFromSCIM updates an existing user with data from SCIMUser.
// Used by both POST (when user exists) and PUT operations.
func (s *Service) updateUserFromSCIM(ctx context.Context, user *store.UserMessage, scimUser *SCIMUser, source string) (*store.UserMessage, error) {
	normalizedEmail := normalizeEmail(scimUser.UserName)
	if !common.IsValidEmail(normalizedEmail) {
		return nil, errors.Errorf("email %q contains non-ASCII characters", scimUser.UserName)
	}
	patch := &store.UpdateUserMessage{
		Name:    &scimUser.DisplayName,
		Profile: proto.CloneOf(user.Profile),
	}
	patch.Profile.Source = source
	updatedUser, err := s.updateUser(ctx, user, patch, &scimUser.Active)
	if err != nil {
		return nil, err
	}
	if normalizedEmail == updatedUser.Email {
		return updatedUser, nil
	}
	return s.store.UpdateUserEmail(ctx, updatedUser, normalizedEmail)
}

// updateGroupFromSCIM updates an existing group with data from SCIMGroup.
// Used by both POST (when group exists) and PUT operations.
func (s *Service) updateGroupFromSCIM(ctx context.Context, group *store.GroupMessage, scimGroup *SCIMGroup, source string) (*store.GroupMessage, error) {
	members, err := s.getGroupMembers(ctx, scimGroup.Members)
	if err != nil {
		return nil, err
	}

	return s.store.UpdateGroup(ctx, &store.UpdateGroupMessage{
		ID:        group.ID,
		Workspace: group.Workspace,
		Title:     &scimGroup.DisplayName,
		Payload: &storepb.GroupPayload{
			Source:  source,
			Members: members,
		},
	})
}

func convertToSCIMUser(user *store.UserMessage) *SCIMUser {
	return &SCIMUser{
		Schemas: []string{
			"urn:ietf:params:scim:schemas:core:2.0:User",
		},
		UserName:    user.Email,
		Active:      !user.MemberDeleted,
		DisplayName: user.Name,
		ID:          fmt.Sprintf("%d", user.ID),
		Emails: []*SCIMUserEmail{
			{
				Type:    "work",
				Primary: true,
				Value:   user.Email,
			},
		},
		Meta: &SCIMResourceMeta{
			ResourceType: "User",
		},
	}
}

func convertToSCIMGroup(group *store.GroupMessage) *SCIMGroup {
	// Return empty members array. IdPs track members on their side and use PATCH to update.
	// Note: Returning actual members would require looking up user IDs for each member email,
	// which is expensive and not typically needed since IdPs don't rely on GET responses for member state.
	return &SCIMGroup{
		Schemas: []string{
			"urn:ietf:params:scim:schemas:core:2.0:Group",
		},
		// We use the IdP's group object id (external id) to create the group.
		// So both ID and ExternalID should be the group.ID (equals external id).
		ID:          group.ID,
		ExternalID:  group.ID,
		Email:       group.Email,
		DisplayName: group.Title,
		Members:     []*SCIMMember{},
		Meta: &SCIMResourceMeta{
			ResourceType: "Group",
		},
	}
}

// normalizeEmail converts email to lowercase to ensure consistency.
// Bytebase requires all emails to be lowercase for proper user lookup and authentication.
func normalizeEmail(email string) string {
	return strings.ToLower(email)
}

// parseBoolValue parses a value that can be either a boolean or a string representation of a boolean.
// Azure AD sends "True"/"False" as strings, while Okta sends actual booleans.
func parseBoolValue(value any) (bool, bool) {
	if b, ok := value.(bool); ok {
		return b, true
	}
	if s, ok := value.(string); ok {
		switch strings.ToLower(s) {
		case "true":
			return true, true
		case "false":
			return false, true
		}
	}
	return false, false
}
