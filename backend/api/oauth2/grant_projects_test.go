package oauth2

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/encoding/protojson"

	"github.com/bytebase/bytebase/backend/api/auth"
	"github.com/bytebase/bytebase/backend/common"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
)

func TestParseGrantProjects(t *testing.T) {
	names := func(count int) []string {
		var names []string
		for i := range count {
			names = append(names, fmt.Sprintf("projects/p%02d", i))
		}
		return names
	}
	for _, tt := range []struct {
		name    string
		posted  []string
		want    []string
		wantErr string
	}{
		{name: "none is every project"},
		{name: "sorted, without duplicates", posted: []string{"projects/b", "projects/a", "projects/b"}, want: []string{"a", "b"}},
		{name: "an ID from before today's naming rule", posted: []string{"projects/Old_Project"}, want: []string{"Old_Project"}},
		{name: "an ID with no prefix", posted: []string{"a"}, wantErr: "invalid project"},
		{name: "an empty value", posted: []string{""}, wantErr: "invalid project"},
		{name: "a resource inside a project", posted: []string{"projects/a/issues/1"}, wantErr: "invalid project"},
		{name: "the wildcard for every project", posted: []string{"projects/-"}, wantErr: "invalid project"},
		{name: "an ID with a zero byte", posted: []string{"projects/a\x00b"}, wantErr: "invalid project"},
		{name: "an ID with a line break", posted: []string{"projects/a\nb"}, wantErr: "invalid project"},
		{name: "an ID that is not UTF-8", posted: []string{"projects/a\xff"}, wantErr: "invalid project"},
		{name: "an ID over the length limit", posted: []string{"projects/" + strings.Repeat("a", maxGrantProjectIDLength+1)}, wantErr: "invalid project"},
		{name: "too many", posted: names(maxGrantProjects + 1), wantErr: "at most 50 projects"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parseGrantProjects(url.Values{"project": tt.posted})
			if tt.wantErr != "" {
				require.ErrorContains(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tt.want, got)
		})
	}
	most, err := parseGrantProjects(url.Values{"project": names(maxGrantProjects)})
	require.NoError(t, err)
	require.Len(t, most, maxGrantProjects)
}

func TestGrantStoredAndReadBack(t *testing.T) {
	for _, projects := range [][]string{nil, {"a", "b"}, {}} {
		grant := grantParams{resource: testResource, scope: auth.MCPScopeReadOnly, projects: projects}
		resource, limit := grant.stored()
		config := &storepb.OAuth2RefreshTokenConfig{Resource: resource, Scope: grant.scope, ProjectLimit: limit}
		stored, err := json.Marshal(grantFromStore(roundTrip(t, config)).projects)
		require.NoError(t, err)
		want, err := json.Marshal(projects)
		require.NoError(t, err)
		require.Equal(t, string(want), string(stored), "no list and an empty list stay apart")
		require.Equal(t, testResource, grantFromStore(config).resource)
		// Releases since 3.22.1 refuse a grant whose own resource field is empty.
		require.Equal(t, projects != nil, config.GetResource() == "", "a release that cannot read the projects must refuse the grant")
	}
}

func roundTrip(t *testing.T, config *storepb.OAuth2RefreshTokenConfig) *storepb.OAuth2RefreshTokenConfig {
	t.Helper()
	data, err := protojson.Marshal(config)
	require.NoError(t, err)
	out := &storepb.OAuth2RefreshTokenConfig{}
	require.NoError(t, common.ProtojsonUnmarshaler.Unmarshal(data, out))
	return out
}

// TestPickedProjectsStayOnTheConnection takes the consent form's projects
// through the code, the access token and two refreshes.
func TestPickedProjectsStayOnTheConnection(t *testing.T) {
	const verifier = "testVerifier_testVerifier_testVerifier_test"
	f := newTokenLoggingFixture(t, false)
	session, err := auth.GenerateAccessToken(f.user.Email, f.workspaceID, f.svc.secret, time.Hour)
	require.NoError(t, err)
	sum := sha256.Sum256([]byte(verifier))
	consent := func(scope string, projects ...string) string {
		form := url.Values{
			"client_id": {f.clientID}, "redirect_uri": {f.redirectURI}, "state": {"s"}, "action": {"allow"},
			"code_challenge": {base64.RawURLEncoding.EncodeToString(sum[:])}, "code_challenge_method": {"S256"},
			"scope": {scope}, "project": projects,
		}
		req := httptest.NewRequest(http.MethodPost, "/api/oauth2/authorize", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Authorization", "Bearer "+session)
		rec := httptest.NewRecorder()
		f.echo.ServeHTTP(rec, req)
		return html.UnescapeString(rec.Body.String()) + rec.Header().Get("Location")
	}
	codePattern := regexp.MustCompile(`[?&]code=([^&"'\s]+)`)
	token := func(form url.Values) (tokenResponse, []string) {
		form.Set("client_id", f.clientID)
		status, body := f.postForm("/api/oauth2/token", form, "")
		require.Equal(t, http.StatusOK, status, string(body))
		var resp tokenResponse
		require.NoError(t, json.Unmarshal(body, &resp))
		claims := jwt.MapClaims{}
		_, err := jwt.ParseWithClaims(resp.AccessToken, claims, func(*jwt.Token) (any, error) { return []byte(f.svc.secret), nil })
		require.NoError(t, err)
		require.Equal(t, jwt.ClaimStrings{testResource}, mustAudience(t, claims))
		return resp, auth.GrantProjectsFromClaims(claims)
	}

	const limitedScope = auth.MCPScopeReadWrite + " " + projectLimitScope
	for _, tt := range []struct {
		name   string
		scope  string
		posted []string
		want   []string
	}{
		{name: "every project", scope: auth.MCPScopeReadWrite},
		{name: "some projects", scope: limitedScope, posted: []string{"projects/b", "projects/a"}, want: []string{"a", "b"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			match := codePattern.FindStringSubmatch(consent(tt.scope, tt.posted...))
			require.Len(t, match, 2)
			resp, got := token(url.Values{
				"grant_type": {"authorization_code"}, "code": {match[1]}, "redirect_uri": {f.redirectURI}, "code_verifier": {verifier},
				"resource": {testResource},
			})
			require.Equal(t, tt.want, got)
			require.Equal(t, auth.MCPScopeReadWrite, resp.Scope)
			for range 2 {
				resp, got = token(url.Values{"grant_type": {"refresh_token"}, "refresh_token": {resp.RefreshToken}, "resource": {testResource}})
				require.Equal(t, tt.want, got)
			}
		})
	}

	for _, refused := range []string{
		consent(limitedScope, "projects/a", "not-a-project"),
		consent(limitedScope, "projects/a\x00b"),
		consent(limitedScope),
		consent(auth.MCPScopeReadWrite, "projects/a"),
	} {
		require.Contains(t, refused, "error=invalid_request")
		require.NotRegexp(t, codePattern, refused)
	}

	// Releases since 3.22.1 check the posted scope with this function alone, and
	// it is also what checks a scope a client asks for.
	_, err = canonicalizeScope(limitedScope)
	require.ErrorContains(t, err, "unknown scope")
}

func mustAudience(t *testing.T, claims jwt.MapClaims) jwt.ClaimStrings {
	t.Helper()
	audience, err := claims.GetAudience()
	require.NoError(t, err)
	return audience
}
