package oauth2

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
)

func TestNewIdentityProvider(t *testing.T) {
	tests := []struct {
		name        string
		config      *storepb.OAuth2IdentityProviderConfig
		containsErr string
	}{
		{
			name: "no tokenUrl",
			config: &storepb.OAuth2IdentityProviderConfig{
				ClientId:     "test-client-id",
				ClientSecret: "test-client-secret",
				AuthUrl:      "",
				TokenUrl:     "",
				UserInfoUrl:  "https://example.com/api/user",
				FieldMapping: &storepb.FieldMapping{
					Identifier: "login",
				},
			},
			containsErr: `the field "tokenUrl" is empty but required`,
		},
		{
			name: "no userInfoUrl",
			config: &storepb.OAuth2IdentityProviderConfig{
				ClientId:     "test-client-id",
				ClientSecret: "test-client-secret",
				AuthUrl:      "",
				TokenUrl:     "https://example.com/token",
				UserInfoUrl:  "",
				FieldMapping: &storepb.FieldMapping{
					Identifier: "login",
				},
			},
			containsErr: `the field "userInfoUrl" is empty but required`,
		},
		{
			name: "no field mapping identifier",
			config: &storepb.OAuth2IdentityProviderConfig{
				ClientId:     "test-client-id",
				ClientSecret: "test-client-secret",
				AuthUrl:      "",
				TokenUrl:     "https://example.com/token",
				UserInfoUrl:  "https://example.com/api/user",
				FieldMapping: &storepb.FieldMapping{
					Identifier: "",
				},
			},
			containsErr: `the field "fieldMapping.identifier" is empty but required`,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := NewIdentityProvider(test.config)
			assert.ErrorContains(t, err, test.containsErr)
		})
	}
}

func newMockServer(t *testing.T, tls bool, code, accessToken string, userinfo []byte) *httptest.Server {
	mux := http.NewServeMux()

	var rawIDToken string
	mux.HandleFunc("/oauth2/token", func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, http.MethodPost, r.Method)

		body, err := io.ReadAll(r.Body)
		require.NoError(t, err)
		vals, err := url.ParseQuery(string(body))
		require.NoError(t, err)

		require.Equal(t, code, vals.Get("code"))
		require.Equal(t, "authorization_code", vals.Get("grant_type"))

		w.Header().Set("Content-Type", "application/json")
		err = json.NewEncoder(w).Encode(map[string]any{
			"access_token":  accessToken,
			"token_type":    "Bearer",
			"refresh_token": "test-refresh-token",
			"expires_in":    3600,
			"id_token":      rawIDToken,
		})
		require.NoError(t, err)
	})
	mux.HandleFunc("/oauth2/userinfo", func(w http.ResponseWriter, r *http.Request) {
		// Regression guard: a body-less userinfo GET must not declare a request
		// media type. OCI IAM Identity Domains reject such a request with HTTP 415
		// and an empty body, which previously surfaced as a misleading JSON
		// unmarshal error.
		if r.Header.Get("Content-Type") != "" {
			w.WriteHeader(http.StatusUnsupportedMediaType)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, err := w.Write(userinfo)
		require.NoError(t, err)
	})

	var s *httptest.Server
	if tls {
		s = httptest.NewTLSServer(mux)
	} else {
		s = httptest.NewServer(mux)
	}

	return s
}

func TestIdentityProvider(t *testing.T) {
	ctx := context.Background()

	const (
		testClientID    = "test-client-id"
		testCode        = "test-code"
		testAccessToken = "test-access-token"
		testSubject     = "123456789"
		testName        = "John Doe"
		testEmail       = "john.doe@example.com"
	)
	userInfo, err := json.Marshal(
		map[string]any{
			"sub":   testSubject,
			"name":  testName,
			"email": testEmail,
		},
	)
	require.NoError(t, err)

	s := newMockServer(t, false, testCode, testAccessToken, userInfo)

	oauth2, err := NewIdentityProvider(
		&storepb.OAuth2IdentityProviderConfig{
			ClientId:     testClientID,
			ClientSecret: "test-client-secret",
			TokenUrl:     fmt.Sprintf("%s/oauth2/token", s.URL),
			UserInfoUrl:  fmt.Sprintf("%s/oauth2/userinfo", s.URL),
			FieldMapping: &storepb.FieldMapping{
				Identifier:  "sub",
				DisplayName: "name",
			},
		},
	)
	require.NoError(t, err)

	redirectURL := "https://example.com/oauth/callback"
	oauthToken, err := oauth2.ExchangeToken(ctx, redirectURL, testCode)
	require.NoError(t, err)
	require.Equal(t, testAccessToken, oauthToken)

	userInfoResult, _, err := oauth2.UserInfo(oauthToken)
	require.NoError(t, err)

	wantUserInfo := &storepb.IdentityProviderUserInfo{
		Identifier:  testSubject,
		DisplayName: testName,
	}
	assert.Equal(t, wantUserInfo, userInfoResult)
}

func TestUserInfo_NonOKStatusSurfacesError(t *testing.T) {
	// The user info endpoint returns a non-2xx status with an empty body (e.g.
	// OCI's HTTP 415). The error must surface the status instead of the
	// misleading "unexpected end of JSON input".
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnsupportedMediaType)
	}))
	defer s.Close()

	p, err := NewIdentityProvider(
		&storepb.OAuth2IdentityProviderConfig{
			ClientId:     "test-client-id",
			ClientSecret: "test-client-secret",
			TokenUrl:     fmt.Sprintf("%s/oauth2/token", s.URL),
			UserInfoUrl:  fmt.Sprintf("%s/oauth2/userinfo", s.URL),
			FieldMapping: &storepb.FieldMapping{
				Identifier: "sub",
			},
		},
	)
	require.NoError(t, err)

	_, _, err = p.UserInfo("test-access-token")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "415")
	assert.NotContains(t, err.Error(), "unexpected end of JSON input")
}

func TestIdentityProvider_SelfSigned(t *testing.T) {
	ctx := context.Background()

	const (
		testClientID    = "test-client-id"
		testCode        = "test-code"
		testAccessToken = "test-access-token"
		testSubject     = "123456789"
		testName        = "John Doe"
		testEmail       = "john.doe@example.com"
	)
	userInfo, err := json.Marshal(
		map[string]any{
			"sub":   testSubject,
			"name":  testName,
			"email": testEmail,
		},
	)
	require.NoError(t, err)

	t.Run("verify TLS", func(t *testing.T) {
		s := newMockServer(t, true, testCode, testAccessToken, userInfo)
		oauth2, err := NewIdentityProvider(
			&storepb.OAuth2IdentityProviderConfig{
				ClientId:     testClientID,
				ClientSecret: "test-client-secret",
				TokenUrl:     fmt.Sprintf("%s/oauth2/token", s.URL),
				UserInfoUrl:  fmt.Sprintf("%s/oauth2/userinfo", s.URL),
				FieldMapping: &storepb.FieldMapping{
					Identifier:  "sub",
					DisplayName: "name",
				},
			},
		)
		require.NoError(t, err)

		redirectURL := "https://example.com/oauth/callback"
		_, err = oauth2.ExchangeToken(ctx, redirectURL, testCode)
		assert.ErrorContains(t, err, "x509: certificate signed by unknown authority")
	})

	t.Run("skip TLS verify", func(t *testing.T) {
		s := newMockServer(t, true, testCode, testAccessToken, userInfo)
		oauth2, err := NewIdentityProvider(
			&storepb.OAuth2IdentityProviderConfig{
				ClientId:     testClientID,
				ClientSecret: "test-client-secret",
				TokenUrl:     fmt.Sprintf("%s/oauth2/token", s.URL),
				UserInfoUrl:  fmt.Sprintf("%s/oauth2/userinfo", s.URL),
				FieldMapping: &storepb.FieldMapping{
					Identifier:  "sub",
					DisplayName: "name",
				},
				SkipTlsVerify: true,
			},
		)
		require.NoError(t, err)

		redirectURL := "https://example.com/oauth/callback"
		oauthToken, err := oauth2.ExchangeToken(ctx, redirectURL, testCode)
		require.NoError(t, err)
		require.Equal(t, testAccessToken, oauthToken)

		userInfoResult, _, err := oauth2.UserInfo(oauthToken)
		require.NoError(t, err)

		wantUserInfo := &storepb.IdentityProviderUserInfo{
			Identifier:  testSubject,
			DisplayName: testName,
		}
		assert.Equal(t, wantUserInfo, userInfoResult)
	})
}

func TestSignInSecretsStayOutOfLogsAndErrors(t *testing.T) {
	const (
		code         = "secret-code"
		clientSecret = "secret-client/+="
		accessToken  = "secret-access"
		// A form-encoded token that is a number is not returned as a string.
		numericToken = "5550001234"
		userEmail    = "private@example.com"
	)
	respond := func(status int, contentType, body string) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", contentType)
			w.WriteHeader(status)
			_, _ = io.WriteString(w, body)
		}
	}
	notHTTP := func(w http.ResponseWriter, _ *http.Request) {
		conn, _, err := http.NewResponseController(w).Hijack()
		if err != nil {
			panic(err)
		}
		_, _ = io.WriteString(conn, "secret-body\r\n\r\n")
		_ = conn.Close()
	}
	tokenOK := respond(http.StatusOK, "application/json", `{"access_token":"`+accessToken+`","refresh_token":"secret-refresh"}`)

	for _, test := range []struct {
		name            string
		token, userInfo http.HandlerFunc
		wantErr         string
		wantLog         string
	}{
		{
			name:    "token endpoint fails without an OAuth2 error",
			token:   respond(http.StatusBadGateway, "text/html", "secret-body "+code+" "+clientSecret),
			wantErr: "status 502",
			wantLog: "status 502",
		},
		{
			name:    "token endpoint fails with an OAuth2 error",
			token:   respond(http.StatusBadRequest, "application/json", `{"error":"invalid_grant","error_description":"code `+code+` of `+url.QueryEscape(clientSecret)+` expired","error_uri":"https://example.com/secret-uri","hint":"secret-body"}`),
			wantErr: `status 400 "invalid_grant"`,
			wantLog: "invalid_grant",
		},
		{
			name:    "token endpoint reports a GitHub error with status 200",
			token:   respond(http.StatusOK, "application/json", `{"error":"bad_verification_code","error_description":"secret-body"}`),
			wantErr: `status 200 "bad_verification_code"`,
			wantLog: "bad_verification_code",
		},
		{
			name:    "token endpoint fails with an unknown OAuth2 error",
			token:   respond(http.StatusBadRequest, "application/json", `{"error":"`+clientSecret+`"}`),
			wantErr: "status 400 with an unknown error code",
			wantLog: "unknown error code",
		},
		{
			name:    "token response has a field that cannot be parsed",
			token:   respond(http.StatusOK, "application/json", `{"access_token":"`+accessToken+`","expires_in":"`+clientSecret+`"}`),
			wantErr: "unusable response with status 200",
			wantLog: "status 200",
		},
		{
			name: "token endpoint redirects to an address that cannot be reached",
			token: func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Location", "http://127.0.0.1:1/?code="+code)
				w.WriteHeader(http.StatusTemporaryRedirect)
			},
			wantErr: "unusable response with status 307",
			wantLog: "status 307",
		},
		{
			name:    "token endpoint does not answer in HTTP",
			token:   notHTTP,
			wantErr: "token endpoint returned an invalid HTTP response",
			wantLog: "invalid HTTP response",
		},
		{
			name: "token endpoint does not answer",
			token: func(http.ResponseWriter, *http.Request) {
				panic(http.ErrAbortHandler)
			},
			wantErr: "EOF",
			wantLog: "EOF",
		},
		{
			name:    "token endpoint fails with a description but no OAuth2 error",
			token:   respond(http.StatusBadRequest, "application/json", `{"error_description":"secret-body"}`),
			wantErr: "status 400",
			wantLog: "status 400",
		},
		{
			name:    "access token is not a string",
			token:   respond(http.StatusOK, "application/x-www-form-urlencoded", "access_token="+numericToken+"&refresh_token=secret-refresh"),
			wantErr: `missing "access_token"`,
			wantLog: "access_token",
		},
		{
			name:  "user info request fails",
			token: tokenOK,
			userInfo: func(http.ResponseWriter, *http.Request) {
				panic(http.ErrAbortHandler)
			},
			wantErr: "failed to get user information",
			wantLog: "EOF",
		},
		{
			name:  "user info body is cut short",
			token: tokenOK,
			userInfo: func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Length", "1000")
				_, _ = io.WriteString(w, "secret-body "+userEmail)
			},
			wantErr: "unusable response with status 200",
			wantLog: "status 200",
		},
		{
			name:  "user info body ends in a malformed trailer",
			token: tokenOK,
			userInfo: func(w http.ResponseWriter, _ *http.Request) {
				conn, _, err := http.NewResponseController(w).Hijack()
				if err != nil {
					panic(err)
				}
				_, _ = io.WriteString(conn, "HTTP/1.1 200 OK\r\nTransfer-Encoding: chunked\r\n\r\n2\r\n{}\r\n0\r\nsecret-trailer "+userEmail+"\r\n\r\n")
				_ = conn.Close()
			},
			wantErr: "unusable response with status 200",
			wantLog: "status 200",
		},
		{
			name:     "user info status is not OK",
			token:    tokenOK,
			userInfo: respond(http.StatusForbidden, "text/plain", "secret-body "+accessToken+" "+userEmail),
			wantErr:  "status 403",
			wantLog:  "403",
		},
		{
			name:     "user info is not JSON",
			token:    tokenOK,
			userInfo: respond(http.StatusOK, "text/html", "<html>secret-body "+userEmail),
			wantErr:  "not a JSON object",
			wantLog:  "not a JSON object",
		},
		{
			name:     "user info endpoint does not answer in HTTP",
			token:    tokenOK,
			userInfo: notHTTP,
			wantErr:  "user info endpoint returned an invalid HTTP response",
			wantLog:  "invalid HTTP response",
		},
		{
			name:     "sign-in succeeds",
			token:    tokenOK,
			userInfo: respond(http.StatusOK, "application/json", `{"email":"`+userEmail+`","bio":"secret-body"}`),
			wantLog:  `["bio","email"]`,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			var logs bytes.Buffer
			previous := slog.Default()
			t.Cleanup(func() { slog.SetDefault(previous) })
			slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug})))

			mux := http.NewServeMux()
			mux.HandleFunc("/token", test.token)
			if test.userInfo != nil {
				mux.HandleFunc("/userinfo", test.userInfo)
			}
			s := httptest.NewServer(mux)
			defer s.Close()
			p, err := NewIdentityProvider(&storepb.OAuth2IdentityProviderConfig{
				ClientId:     "test-client-id",
				ClientSecret: clientSecret,
				TokenUrl:     s.URL + "/token",
				UserInfoUrl:  s.URL + "/userinfo",
				FieldMapping: &storepb.FieldMapping{Identifier: "email"},
			})
			require.NoError(t, err)

			token, err := p.ExchangeToken(t.Context(), "https://example.com/oauth/callback", code)
			if err == nil {
				_, _, err = p.UserInfo(token)
			}
			if test.wantErr == "" {
				require.NoError(t, err)
			} else {
				require.ErrorContains(t, err, test.wantErr)
			}
			require.Contains(t, logs.String(), test.wantLog)
			for _, text := range []string{logs.String(), fmt.Sprintf("%+v", err)} {
				require.NotContains(t, text, "secret-")
				require.NotContains(t, text, numericToken)
				require.NotContains(t, text, userEmail)
			}
		})
	}
}
