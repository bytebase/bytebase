package oidc

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/golang-jwt/jwt/v5"
	"github.com/pkg/errors"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/oauth2"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
)

func TestNewIdentityProvider(t *testing.T) {
	ctx := context.Background()
	tests := []struct {
		name        string
		config      *storepb.OIDCIdentityProviderConfig
		containsErr string
	}{
		{
			name: "no issuer",
			config: &storepb.OIDCIdentityProviderConfig{
				Issuer:       "",
				ClientId:     "test-client-id",
				ClientSecret: "test-client-secret",
				FieldMapping: &storepb.FieldMapping{
					Identifier: "sub",
				},
			},
			containsErr: `the field "issuer" is empty but required`,
		},
		{
			name: "no clientId",
			config: &storepb.OIDCIdentityProviderConfig{
				Issuer:       "https://oidc.example.com",
				ClientId:     "",
				ClientSecret: "test-client-secret",
				FieldMapping: &storepb.FieldMapping{
					Identifier: "sub",
				},
			},
			containsErr: `the field "clientId" is empty but required`,
		},
		{
			name: "no clientSecret",
			config: &storepb.OIDCIdentityProviderConfig{
				Issuer:       "https://oidc.example.com",
				ClientId:     "test-client-id",
				ClientSecret: "",
				FieldMapping: &storepb.FieldMapping{
					Identifier: "sub",
				},
			},
			containsErr: `the field "clientSecret" is empty but required`,
		},
		{
			name: "no fieldMapping.identifier",
			config: &storepb.OIDCIdentityProviderConfig{
				Issuer:       "https://oidc.example.com",
				ClientId:     "test-client-id",
				ClientSecret: "test-client-secret",
				FieldMapping: &storepb.FieldMapping{
					DisplayName: "name",
				},
			},
			containsErr: `the field "fieldMapping.identifier" is empty but required`,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := NewIdentityProvider(ctx, test.config)
			assert.ErrorContains(t, err, test.containsErr)
		})
	}
}

func newMockServer(t *testing.T, tls bool, userinfo []byte) *httptest.Server {
	const (
		testClientID    = "test-client-id"
		testNonce       = "test-nonce"
		testCode        = "test-code"
		testAccessToken = "test-access-token"
	)
	mux := http.NewServeMux()

	var openidConfig map[string]any
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		err := json.NewEncoder(w).Encode(openidConfig)
		require.NoError(t, err)
	})

	var rawIDToken string
	mux.HandleFunc("/oauth2/token", func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, http.MethodPost, r.Method)

		body, err := io.ReadAll(r.Body)
		require.NoError(t, err)
		vals, err := url.ParseQuery(string(body))
		require.NoError(t, err)

		require.Equal(t, testCode, vals.Get("code"))
		require.Equal(t, "authorization_code", vals.Get("grant_type"))
		require.Equal(t, "https://example.com/oidc/callback", vals.Get("redirect_uri"))

		w.Header().Set("Content-Type", "application/json")
		err = json.NewEncoder(w).Encode(map[string]any{
			"access_token":  testAccessToken,
			"token_type":    "Bearer",
			"refresh_token": "test-refresh-token",
			"expires_in":    3600,
			"id_token":      rawIDToken,
		})
		require.NoError(t, err)
	})
	mux.HandleFunc("/oauth2/userinfo", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, err := w.Write(userinfo)
		require.NoError(t, err)
	})

	rs256, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	mux.HandleFunc("/oauth/discovery/keys", func(w http.ResponseWriter, _ *http.Request) {
		key := jose.JSONWebKey{
			Key:       &rs256.PublicKey,
			Use:       "sig",
			Algorithm: "RS256",
		}
		marshalledKey, err := json.Marshal(key)
		require.NoError(t, err)

		w.Header().Set("Content-Type", "application/json")
		err = json.NewEncoder(w).Encode(map[string]any{
			"keys": []json.RawMessage{marshalledKey},
		})
		require.NoError(t, err)
	})

	var s *httptest.Server
	if tls {
		s = httptest.NewTLSServer(mux)
	} else {
		s = httptest.NewServer(mux)
	}

	openidConfig = map[string]any{
		"issuer":                                s.URL,
		"authorization_endpoint":                s.URL + "/oauth2/authorize",
		"token_endpoint":                        s.URL + "/oauth2/token",
		"userinfo_endpoint":                     s.URL + "/oauth2/userinfo",
		"jwks_uri":                              s.URL + "/oauth/discovery/keys",
		"id_token_signing_alg_values_supported": []string{"RS256"},
	}

	token := jwt.NewWithClaims(
		jwt.SigningMethodRS256,
		jwt.MapClaims{
			"iss":   s.URL,
			"sub":   "123456789",
			"aud":   testClientID,
			"exp":   time.Now().Add(time.Hour).Unix(),
			"iat":   time.Now().Unix(),
			"nonce": testNonce,
		},
	)
	rawIDToken, err = token.SignedString(rs256)
	require.NoError(t, err)
	return s
}

func TestIdentityProvider(t *testing.T) {
	ctx := context.Background()

	const (
		testClientID    = "test-client-id"
		testNonce       = "test-nonce"
		testCode        = "test-code"
		testAccessToken = "test-access-token"
		testSubject     = "123456789"
		testName        = "John Doe"
		testEmail       = "john.doe@example.com"
	)
	userinfo, err := json.Marshal(
		map[string]any{
			"sub":    testSubject,
			"name":   testName,
			"email":  testEmail,
			"groups": []any{"Dev", "Admin"},
		},
	)
	require.NoError(t, err)

	s := newMockServer(t, false, userinfo)
	oidc, err := NewIdentityProvider(
		ctx,
		&storepb.OIDCIdentityProviderConfig{
			Issuer:       s.URL,
			ClientId:     testClientID,
			ClientSecret: "test-client-secret",
			FieldMapping: &storepb.FieldMapping{
				Identifier:  "sub",
				DisplayName: "name",
				Groups:      "groups",
			},
		},
	)
	require.NoError(t, err)

	oauthToken, err := oidc.ExchangeToken(ctx, "https://example.com/oidc/callback", testCode)
	require.NoError(t, err)
	require.Equal(t, testAccessToken, oauthToken.AccessToken)

	userInfo, _, err := oidc.UserInfo(ctx, oauthToken, testNonce)
	require.NoError(t, err)

	wantUserInfo := &storepb.IdentityProviderUserInfo{
		Identifier:  testSubject,
		DisplayName: testName,
		Groups:      []string{"Dev", "Admin"},
		HasGroups:   true,
	}
	assert.Equal(t, wantUserInfo, userInfo)
}

func TestIdentityProvider_SelfSigned(t *testing.T) {
	ctx := context.Background()

	const (
		testClientID    = "test-client-id"
		testNonce       = "test-nonce"
		testCode        = "test-code"
		testAccessToken = "test-access-token"
		testSubject     = "123456789"
		testName        = "John Doe"
		testEmail       = "john.doe@example.com"
	)
	userinfo, err := json.Marshal(
		map[string]any{
			"sub":    testSubject,
			"name":   testName,
			"email":  testEmail,
			"groups": []any{"Dev", "Admin"},
		},
	)
	require.NoError(t, err)

	t.Run("verify TLS", func(t *testing.T) {
		s := newMockServer(t, true, userinfo)
		_, err := NewIdentityProvider(
			ctx,
			&storepb.OIDCIdentityProviderConfig{
				Issuer:       s.URL,
				ClientId:     testClientID,
				ClientSecret: "test-client-secret",
				FieldMapping: &storepb.FieldMapping{
					Identifier:  "sub",
					DisplayName: "name",
					Groups:      "groups",
				},
			},
		)
		assert.ErrorContains(t, err, "x509: certificate signed by unknown authority")
	})

	t.Run("skip TLS verify", func(t *testing.T) {
		s := newMockServer(t, true, userinfo)
		oidc, err := NewIdentityProvider(
			ctx,
			&storepb.OIDCIdentityProviderConfig{
				Issuer:       s.URL,
				ClientId:     testClientID,
				ClientSecret: "test-client-secret",
				FieldMapping: &storepb.FieldMapping{
					Identifier:  "sub",
					DisplayName: "name",
					Groups:      "groups",
				},
				SkipTlsVerify: true,
			},
		)
		require.NoError(t, err)

		oauthToken, err := oidc.ExchangeToken(ctx, "https://example.com/oidc/callback", testCode)
		require.NoError(t, err)
		require.Equal(t, testAccessToken, oauthToken.AccessToken)

		userInfo, _, err := oidc.UserInfo(ctx, oauthToken, testNonce)
		require.NoError(t, err)

		wantUserInfo := &storepb.IdentityProviderUserInfo{
			Identifier:  testSubject,
			DisplayName: testName,
			Groups:      []string{"Dev", "Admin"},
			HasGroups:   true,
		}
		assert.Equal(t, wantUserInfo, userInfo)
	})
}

func TestIdentityProvider_GroupsParsing(t *testing.T) {
	ctx := context.Background()

	const (
		testClientID    = "test-client-id"
		testNonce       = "test-nonce"
		testCode        = "test-code"
		testAccessToken = "test-access-token"
		testSubject     = "123456789"
		testName        = "John Doe"
		testEmail       = "john.doe@example.com"
	)

	tests := []struct {
		name           string
		groupsClaim    any
		expectedGroups []string
	}{
		{
			name:           "normal array groups",
			groupsClaim:    []any{"Dev", "Admin"},
			expectedGroups: []string{"Dev", "Admin"},
		},
		{
			name:           "2D array groups (JSON-encoded string in array)",
			groupsClaim:    []any{`["a1b2c3d4-e5f6-7890-abcd-ef1234567890","f9e8d7c6-b5a4-3210-9876-543210fedcba"]`},
			expectedGroups: []string{"a1b2c3d4-e5f6-7890-abcd-ef1234567890", "f9e8d7c6-b5a4-3210-9876-543210fedcba"},
		},
		{
			name:           "mixed groups (normal strings and JSON)",
			groupsClaim:    []any{"Admin", `["group1","group2"]`, "Dev"},
			expectedGroups: []string{"Admin", "group1", "group2", "Dev"},
		},
		{
			name:           "malformed JSON (should be treated as string)",
			groupsClaim:    []any{`["invalid json"`},
			expectedGroups: []string{`["invalid json"`},
		},
		{
			name:           "empty JSON array",
			groupsClaim:    []any{`[]`},
			expectedGroups: nil,
		},
		{
			name:           "non-JSON string starting with bracket",
			groupsClaim:    []any{"[not-json]"},
			expectedGroups: []string{"[not-json]"},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			userinfo, err := json.Marshal(
				map[string]any{
					"sub":    testSubject,
					"name":   testName,
					"email":  testEmail,
					"groups": test.groupsClaim,
				},
			)
			require.NoError(t, err)

			s := newMockServer(t, false, userinfo)
			oidc, err := NewIdentityProvider(
				ctx,
				&storepb.OIDCIdentityProviderConfig{
					Issuer:       s.URL,
					ClientId:     testClientID,
					ClientSecret: "test-client-secret",
					FieldMapping: &storepb.FieldMapping{
						Identifier:  "sub",
						DisplayName: "name",
						Groups:      "groups",
					},
				},
			)
			require.NoError(t, err)

			oauthToken, err := oidc.ExchangeToken(ctx, "https://example.com/oidc/callback", testCode)
			require.NoError(t, err)

			userInfo, _, err := oidc.UserInfo(ctx, oauthToken, testNonce)
			require.NoError(t, err)

			assert.Equal(t, test.expectedGroups, userInfo.Groups)
			// HasGroups is true whenever groups field exists in claims, regardless of content
			assert.True(t, userInfo.HasGroups)
		})
	}
}

func TestGetOpenIDConfigration(t *testing.T) {
	tests := []struct {
		issuer   string
		response *OpenIDConfigurationResponse
	}{
		{
			issuer: "https://accounts.google.com",
			response: &OpenIDConfigurationResponse{
				AuthorizationEndpoint: "https://accounts.google.com/o/oauth2/v2/auth",
			},
		},
	}

	for _, test := range tests {
		t.Run(test.issuer, func(t *testing.T) {
			response, err := GetOpenIDConfiguration(test.issuer, false)
			require.NoError(t, err)
			assert.Equal(t, test.response, response)
		})
	}
}

func TestSignInSecretsStayOutOfLogsAndErrors(t *testing.T) {
	const userEmail = "private@example.com"
	config := func(issuer string) *storepb.OIDCIdentityProviderConfig {
		return &storepb.OIDCIdentityProviderConfig{
			Issuer:       issuer,
			ClientId:     "test-client-id",
			ClientSecret: "secret-client",
			FieldMapping: &storepb.FieldMapping{Identifier: "sub", Groups: "groups"},
		}
	}
	captureLogs := func(t *testing.T) *bytes.Buffer {
		var logs bytes.Buffer
		previous := slog.Default()
		t.Cleanup(func() { slog.SetDefault(previous) })
		slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
		return &logs
	}

	for _, test := range []struct {
		name, contentType, body string
		status                  int
		wantErr                 string
	}{
		{"token endpoint fails without an OAuth2 error", "text/html", "secret-body secret-code secret-client", http.StatusBadGateway, "status 502"},
		{"token endpoint fails with an OAuth2 error", "application/json", `{"error":"invalid_grant","error_description":"code secret-code of secret-client expired: secret-body","error_uri":"https://example.com/secret-uri","hint":"secret-body"}`, http.StatusBadRequest, `status 400 "invalid_grant"`},
		{"token endpoint fails with a description but no OAuth2 error", "application/json", `{"error_description":"secret-body"}`, http.StatusBadGateway, "status 502"},
		{"token response has a field that cannot be parsed", "application/json", `{"access_token":"secret-access","expires_in":"secret-client"}`, http.StatusOK, "unusable response with status 200"},
	} {
		t.Run(test.name, func(t *testing.T) {
			logs := captureLogs(t)
			mux := http.NewServeMux()
			s := httptest.NewServer(mux)
			defer s.Close()
			mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, _ *http.Request) {
				_ = json.NewEncoder(w).Encode(map[string]any{"issuer": s.URL, "token_endpoint": s.URL + "/token"})
			})
			mux.HandleFunc("/token", func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", test.contentType)
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})
			p, err := NewIdentityProvider(t.Context(), config(s.URL))
			require.NoError(t, err)
			_, err = p.ExchangeToken(t.Context(), "https://example.com/oidc/callback", "secret-code")
			require.ErrorContains(t, err, test.wantErr)
			require.NotContains(t, fmt.Sprintf("%+v", err)+logs.String(), "secret-")
		})
	}

	for _, test := range []struct {
		name, contentType, body string
		status                  int
		wantLogs                []string
	}{
		{"user info status is not OK", "text/plain", "secret-body test-access-token " + userEmail, http.StatusForbidden, []string{"status 403"}},
		{"user info request gets no response", "", "", 0, []string{"no response"}},
		{"user info is not JSON", "application/json", "<html>secret-body " + userEmail, http.StatusOK, []string{"status 200"}},
		{"user info has a claim of the wrong type", "application/json", `{"sub":"123456789","email_verified":"` + userEmail + `"}`, http.StatusOK, []string{"status 200"}},
		{"user info has a number that cannot be parsed", "application/json", `{"sub":"123456789","phone":5550001234e999}`, http.StatusOK, []string{"Failed to parse UserInfo claims"}},
		{"signed user info is malformed", "application/jwt", base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"RS256","kid":"key","jwk":{"kty":"secret-type"}}`)) + ".e30.c2ln", http.StatusOK, []string{"status 200"}},
		{"sign-in succeeds", "application/json", `{"sub":"123456789","email":"` + userEmail + `","groups":["secret-group"]}`, http.StatusOK, []string{`"email"`, `"count":1`}},
	} {
		t.Run(test.name, func(t *testing.T) {
			logs := captureLogs(t)
			issuer := newMockServer(t, false, nil)
			defer issuer.Close()
			p, err := NewIdentityProvider(t.Context(), config(issuer.URL))
			require.NoError(t, err)
			token, err := p.ExchangeToken(t.Context(), "https://example.com/oidc/callback", "test-code")
			require.NoError(t, err)
			p.client.Transport = userInfoResponse{p.client.Transport, test.contentType, test.status, test.body}
			userInfo, _, err := p.UserInfo(t.Context(), token, "")
			require.NoError(t, err)
			require.Equal(t, "123456789", userInfo.Identifier)
			for _, want := range test.wantLogs {
				require.Contains(t, logs.String(), want)
			}
			idToken, ok := token.Extra("id_token").(string)
			require.True(t, ok)
			for _, private := range []string{"secret-", "test-access-token", "test-refresh-token", idToken, userEmail, "123456789", "5550001234"} {
				require.NotContains(t, logs.String(), private)
			}
		})
	}

	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: key}, nil)
	require.NoError(t, err)
	sign := func(claims string) func(*testing.T, string) string {
		return func(t *testing.T, issuer string) string {
			signed, err := signer.Sign([]byte(fmt.Sprintf(claims, issuer)))
			require.NoError(t, err)
			token, err := signed.CompactSerialize()
			require.NoError(t, err)
			return token
		}
	}
	withAlgorithm := func(algorithm string) func(*testing.T, string) string {
		return func(t *testing.T, _ string) string {
			header, err := json.Marshal(map[string]string{"alg": algorithm})
			require.NoError(t, err)
			return base64.RawURLEncoding.EncodeToString(header) + ".e30.c2ln"
		}
	}
	for _, test := range []struct {
		name    string
		idToken func(t *testing.T, issuer string) string
		wantErr string
	}{
		{"ID token has a number that cannot be parsed", sign(`{"iss":%q,"aud":"test-client-id","exp":32503680000,"sub":"secret-sub","phone":5550001234e999}`), "parse ID token claims"},
		{"ID token has an expiry that cannot be parsed", sign(`{"iss":%q,"aud":"test-client-id","exp":5550001234e999,"sub":"secret-sub"}`), "malformed ID token"},
		{"ID token has a malformed header", func(*testing.T, string) string {
			return base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"RS256","kid":"key","jwk":{"kty":"secret-type"}}`)) + ".e30.c2ln"
		}, "malformed ID token"},
		{"ID token names an unknown algorithm", withAlgorithm("secret-alg"), "ID token signed with unsupported algorithm"},
		{"ID token names an algorithm that ends like a known one", withAlgorithm(`secret-alg got "HS256`), "ID token signed with unsupported algorithm"},
		{"ID token uses another known algorithm", withAlgorithm("HS256"), `expected ["RS256"] got "HS256"`},
		{"ID token has another nonce", sign(`{"iss":%q,"aud":"test-client-id","exp":32503680000,"sub":"secret-sub","nonce":"secret-nonce"}`), "mismatched nonce"},
		{"ID token is for another client", sign(`{"iss":%q,"aud":"other-client-id","exp":32503680000,"sub":"secret-sub"}`), `expected audience "test-client-id" got ["other-client-id"]`},
		{"ID token is expired", sign(`{"iss":%q,"aud":"test-client-id","exp":1,"sub":"secret-sub"}`), "token is expired"},
	} {
		t.Run(test.name, func(t *testing.T) {
			logs := captureLogs(t)
			mux := http.NewServeMux()
			s := httptest.NewServer(mux)
			defer s.Close()
			mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, _ *http.Request) {
				_ = json.NewEncoder(w).Encode(map[string]any{"issuer": s.URL, "jwks_uri": s.URL + "/keys"})
			})
			mux.HandleFunc("/keys", func(w http.ResponseWriter, _ *http.Request) {
				_ = json.NewEncoder(w).Encode(jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: &key.PublicKey, Use: "sig", Algorithm: "RS256"}}})
			})
			p, err := NewIdentityProvider(t.Context(), config(s.URL))
			require.NoError(t, err)
			token := (&oauth2.Token{AccessToken: "secret-access"}).WithExtra(map[string]any{"id_token": test.idToken(t, s.URL)})
			_, _, err = p.UserInfo(t.Context(), token, "test-nonce")
			require.ErrorContains(t, err, test.wantErr)
			text := fmt.Sprintf("%+v", err) + logs.String()
			require.NotContains(t, text, "secret-")
			require.NotContains(t, text, "5550001234")
		})
	}
}

// userInfoResponse answers the user info request in place of the issuer.
type userInfoResponse struct {
	http.RoundTripper
	contentType string
	status      int
	body        string
}

func (r userInfoResponse) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.Path != "/oauth2/userinfo" {
		return r.RoundTripper.RoundTrip(req)
	}
	if r.status == 0 {
		return nil, errors.New("no response")
	}
	recorder := httptest.NewRecorder()
	recorder.Header().Set("Content-Type", r.contentType)
	recorder.WriteHeader(r.status)
	_, _ = recorder.WriteString(r.body)
	return recorder.Result(), nil
}
