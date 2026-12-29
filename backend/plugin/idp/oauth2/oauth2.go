// Package oauth2 is the plugin for OAuth2 Identity Provider.
package oauth2

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"

	"github.com/pkg/errors"
	"golang.org/x/oauth2"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/log"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/idp"
)

// IdentityProvider represents an OAuth2 Identity Provider.
type IdentityProvider struct {
	client *http.Client
	config *storepb.OAuth2IdentityProviderConfig
}

// NewIdentityProvider initializes a new OAuth2 Identity Provider with the given configuration.
func NewIdentityProvider(config *storepb.OAuth2IdentityProviderConfig) (*IdentityProvider, error) {
	for v, field := range map[string]string{
		config.GetClientId():                     "clientId",
		config.GetClientSecret():                 "clientSecret",
		config.GetTokenUrl():                     "tokenUrl",
		config.GetUserInfoUrl():                  "userInfoUrl",
		config.GetFieldMapping().GetIdentifier(): "fieldMapping.identifier",
	} {
		if v == "" {
			return nil, errors.Errorf(`the field "%s" is empty but required`, field)
		}
	}

	return &IdentityProvider{
		client: &http.Client{
			Transport: &http.Transport{
				TLSClientConfig: &tls.Config{
					InsecureSkipVerify: config.SkipTlsVerify,
				},
			},
		},
		config: config,
	}, nil
}

// ExchangeToken returns the exchanged OAuth2 token using the given authorization code.
func (p *IdentityProvider) ExchangeToken(ctx context.Context, redirectURL, code string) (string, error) {
	authStyle := oauth2.AuthStyleInParams
	if p.config.GetAuthStyle() == storepb.OAuth2AuthStyle_IN_HEADER {
		authStyle = oauth2.AuthStyleInHeader
	}
	conf := &oauth2.Config{
		ClientID:     p.config.ClientId,
		ClientSecret: p.config.ClientSecret,
		RedirectURL:  redirectURL,
		Scopes:       p.config.Scopes,
		Endpoint: oauth2.Endpoint{
			AuthURL:   p.config.AuthUrl,
			TokenURL:  p.config.TokenUrl,
			AuthStyle: authStyle,
		},
	}

	client, recorder := idp.RecordResponses(p.client)
	ctx = context.WithValue(ctx, oauth2.HTTPClient, client)
	token, err := conf.Exchange(ctx, code)
	if err != nil {
		err = recorder.Error("token endpoint", err)
		slog.Error("Failed to exchange access token", log.BBError(err))
		return "", errors.Wrap(err, "failed to exchange access token")
	}

	accessToken, ok := token.Extra("access_token").(string)
	if !ok {
		slog.Error(`Missing "access_token" from authorization response`)
		return "", errors.New(`missing "access_token" from authorization response`)
	}

	return accessToken, nil
}

// UserInfo returns the parsed user information using the given OAuth2 token.
func (p *IdentityProvider) UserInfo(token string) (*storepb.IdentityProviderUserInfo, map[string]any, error) {
	req, err := http.NewRequest(http.MethodGet, p.config.UserInfoUrl, nil)
	if err != nil {
		return nil, nil, errors.Wrap(err, "failed to new http request")
	}
	req.Header.Set("Authorization", fmt.Sprintf("Bearer %s", token))
	client, recorder := idp.RecordResponses(p.client)
	resp, err := client.Do(req)
	if err != nil {
		err = recorder.Error("user info endpoint", err)
		slog.Error("Failed to get user information", log.BBError(err))
		return nil, nil, errors.Wrap(err, "failed to get user information")
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		err = recorder.Error("user info endpoint", err)
		slog.Error("Failed to read response body", log.BBError(err))
		return nil, nil, errors.Wrap(err, "failed to read response body")
	}

	if resp.StatusCode != http.StatusOK {
		slog.Error("Unexpected status code from user info endpoint", slog.Int("status", resp.StatusCode))
		return nil, nil, errors.Errorf("user info request failed with status %d", resp.StatusCode)
	}

	var claims map[string]any
	if err := json.Unmarshal(body, &claims); err != nil {
		// The decoder can quote a value, so its error is left out.
		slog.Error("User info response is not a JSON object")
		return nil, nil, errors.New("user info response is not a JSON object")
	}
	slog.Debug("User info", slog.Any("claims", idp.ClaimNames(claims)))

	userInfo := &storepb.IdentityProviderUserInfo{}
	if v, ok := idp.GetValueWithKey(claims, p.config.FieldMapping.Identifier).(string); ok {
		userInfo.Identifier = v
	}

	// GitHub-specific: when the identifier field (typically "email") is missing because the
	// user's email is private, fetch it from the /user/emails endpoint.
	if userInfo.Identifier == "" && p.config.FieldMapping.Identifier == "email" && isGitHubUserInfoURL(p.config.UserInfoUrl) {
		if email, err := p.fetchGitHubPrimaryEmail(token); err == nil && email != "" {
			userInfo.Identifier = email
			claims["email"] = email
		}
	}

	if p.config.FieldMapping.DisplayName != "" {
		if v, ok := idp.GetValueWithKey(claims, p.config.FieldMapping.DisplayName).(string); ok {
			userInfo.DisplayName = v
		}
	}
	if userInfo.DisplayName == "" {
		userInfo.DisplayName = userInfo.Identifier
	}
	if p.config.FieldMapping.Phone != "" {
		if v, ok := idp.GetValueWithKey(claims, p.config.FieldMapping.Phone).(string); ok {
			// Only set phone if it's valid.
			if err := common.ValidatePhone(v); err == nil {
				userInfo.Phone = v
			}
		}
	}
	return userInfo, claims, nil
}

// isGitHubUserInfoURL checks if the URL points to the GitHub API.
func isGitHubUserInfoURL(rawURL string) bool {
	u, err := url.Parse(rawURL)
	if err != nil {
		return false
	}
	return u.Host == "api.github.com"
}

// fetchGitHubPrimaryEmail fetches the primary verified email from GitHub's /user/emails endpoint.
func (p *IdentityProvider) fetchGitHubPrimaryEmail(token string) (string, error) {
	req, err := http.NewRequest(http.MethodGet, "https://api.github.com/user/emails", nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", fmt.Sprintf("Bearer %s", token))
	req.Header.Set("Accept", "application/vnd.github+json")

	resp, err := p.client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}

	var emails []struct {
		Email    string `json:"email"`
		Primary  bool   `json:"primary"`
		Verified bool   `json:"verified"`
	}
	if err := json.Unmarshal(body, &emails); err != nil {
		return "", err
	}

	for _, e := range emails {
		if e.Primary && e.Verified {
			return e.Email, nil
		}
	}
	return "", nil
}
