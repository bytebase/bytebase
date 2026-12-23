package oauth2

import (
	"context"
	"log/slog"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/pkg/errors"

	"github.com/bytebase/bytebase/backend/api/auth"
	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/component/config"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/utils"
)

// mcpResourcePath is the path of the MCP endpoint (registered as `/mcp` by the
// mcp package). Appended to the configured external URL it forms the canonical
// resource URI that RFC 8707 clients name in the `resource` parameter, and that
// our RFC 9728 metadata document publishes.
const mcpResourcePath = "/mcp"

// scopeLadder is the P1a scope vocabulary — one scope per predefined permission
// set — ordered narrowest to widest. Vocabulary per proposal v2 §4; the
// Metadata-only tier is deferred, so there are two rungs.
//
// The scopes are tiers rather than additive permissions, which is why a request
// naming several of them reduces to the highest one instead of their union. The
// consent page posts the one mode the person picked, and the MCP gate enforces
// it (auth.RefuseMCPMethodByCeiling).
var scopeLadder = []string{auth.MCPScopeReadOnly, auth.MCPScopeReadWrite}

// maxGrantProjects bounds the projects one grant can be held to. The access
// token carries them in a header on every request, and proxies commonly refuse a
// header line over 8 KB. The consent page stops at the same number.
const maxGrantProjects = 50

// projectLimitScope is posted beside the mode by a consent form that posts
// projects. A release that cannot read the projects refuses the scope, where it
// would otherwise ignore them and store a grant that reaches every project. It
// is not in scopeLadder, so it is never stored and a client cannot ask for it.
const projectLimitScope = "mcp:selected-projects"

// maxGrantProjectIDLength is above the 63 characters a new project's ID can
// have, since an older project's may not follow today's rule.
const maxGrantProjectIDLength = 100

// grantParams is what one grant was consented for.
type grantParams struct {
	// resource is canonical or empty.
	resource string
	// scope is the single mode the requested scope set resolved to, or empty.
	scope string
	// projects are the IDs of the projects picked, or nil when the person did
	// not limit the connection.
	projects []string
}

// storedGrant is the grant half of an authorization code's or a refresh token's
// stored config.
type storedGrant interface {
	GetResource() string
	GetScope() string
	GetProjectLimit() *storepb.OAuth2ProjectLimit
}

func grantFromStore(config storedGrant) grantParams {
	grant := grantParams{resource: config.GetResource(), scope: config.GetScope()}
	if limit := config.GetProjectLimit(); limit != nil {
		grant.resource = limit.GetResource()
		// Not nil even when empty: a limit with no project reaches none.
		grant.projects = append([]string{}, limit.GetProjects()...)
	}
	return grant
}

// stored returns the resource and project limit to store. The resource is in
// only one of them; storepb.OAuth2ProjectLimit says why.
func (g grantParams) stored() (string, *storepb.OAuth2ProjectLimit) {
	if g.projects == nil {
		return g.resource, nil
	}
	return "", &storepb.OAuth2ProjectLimit{Resource: g.resource, Projects: g.projects}
}

// parseGrantProjects reads the consent form's project fields, one name each, or
// nil when there is none. Whether a project is available is not checked: a grant
// only narrows, so one the workspace or the person's roles refuse stays refused.
func parseGrantProjects(values url.Values) ([]string, error) {
	names := values["project"]
	if len(names) == 0 {
		return nil, nil
	}
	projects := make([]string, 0, len(names))
	for _, name := range names {
		project, err := common.GetProjectID(name)
		if err != nil || project == "-" || len(project) > maxGrantProjectIDLength ||
			!utf8.ValidString(project) || strings.ContainsFunc(project, unicode.IsControl) {
			return nil, errors.Errorf("invalid project %q", name)
		}
		projects = append(projects, project)
	}
	slices.Sort(projects)
	projects = slices.Compact(projects)
	if len(projects) > maxGrantProjects {
		return nil, errors.Errorf("a connection can be limited to at most %d projects, got %d", maxGrantProjects, len(projects))
	}
	return projects, nil
}

// oauth2Failure carries an RFC 6749 error code plus a description so a helper
// can report why it refused without deciding how to render it — /authorize
// redirects its errors, /token returns a JSON body. Optional reason, err, and
// expiredAt enrich structured server logs without affecting wire responses.
type oauth2Failure struct {
	code        string
	description string
	reason      string
	err         error
	expiredAt   time.Time
}

// parseGrantParams extracts and validates the `resource` (RFC 8707) and `scope`
// (RFC 6749) parameters of an authorization request, and the projects the
// consent page posts. All are optional, and a value that is present is validated
// strictly; multiple occurrences of resource or scope are rejected.
//
// The resulting grant is always resource-bound (P1a PR 3): the stored resource
// becomes the access token's audience, so a client that omits `resource`
// (mandatory for MCP clients per RFC 8707, but not every DCR client is one) is
// bound to the canonical MCP resource — the only value validateResource would
// accept anyway. Leaving such a grant unbound instead would mint tokens no
// audience check accepts once the legacy migration window closes.
func (s *Service) parseGrantParams(ctx context.Context, values url.Values, workspaceID string) (grantParams, *oauth2Failure) {
	resource, err := singleValue(values, "resource")
	if err != nil {
		return grantParams{}, &oauth2Failure{code: "invalid_target", description: err.Error()}
	}
	requestedScope, err := singleValue(values, "scope")
	if err != nil {
		return grantParams{}, &oauth2Failure{code: "invalid_scope", description: err.Error()}
	}
	scopes := strings.Fields(requestedScope)
	limited := slices.Contains(scopes, projectLimitScope)
	scopes = slices.DeleteFunc(scopes, func(scope string) bool { return scope == projectLimitScope })
	scope, err := canonicalizeScope(strings.Join(scopes, " "))
	if err != nil {
		return grantParams{}, &oauth2Failure{code: "invalid_scope", description: err.Error()}
	}

	projects, err := parseGrantProjects(values)
	if err != nil {
		return grantParams{}, &oauth2Failure{code: "invalid_request", description: err.Error()}
	}
	if limited != (projects != nil) {
		return grantParams{}, &oauth2Failure{code: "invalid_request", description: "project and the scope " + projectLimitScope + " must be sent together"}
	}

	// Every consent needs the trusted external URL now that every grant is
	// bound. GetEffectiveExternalURL reports "not configured" as an error, never
	// as an empty string. Fail closed with the actionable setup error, never
	// fall back to the request.
	externalURL, err := utils.GetEffectiveExternalURL(ctx, s.store, s.profile, workspaceID)
	if err != nil {
		slog.Error("rejected an MCP OAuth consent because no external URL is configured",
			slog.String("resource", resource))
		return grantParams{}, &oauth2Failure{code: "server_error", description: err.Error()}
	}

	if resource == "" {
		return grantParams{resource: externalURL + mcpResourcePath, scope: scope, projects: projects}, nil
	}
	canonical, err := validateResource(resource, externalURL)
	if err != nil {
		return grantParams{}, &oauth2Failure{code: "invalid_target", description: err.Error()}
	}
	return grantParams{resource: canonical, scope: scope, projects: projects}, nil
}

// checkConsentedResource verifies a token request's `resource` against the value
// the grant was consented for. Omitting it is allowed (the consented value
// stands); naming a different one is not, because the token would then be bound
// somewhere the user never approved.
//
// The bare origin is accepted here too, matching what validateResource accepts at
// consent time. The equivalence is derived from the stored value rather than from
// the configured external URL on purpose: comparing against live config would make
// every outstanding grant unusable the moment an admin changes the external URL.
//
// A grant with no stored resource has no constraint to check, so the parameter is
// accepted and ignored rather than rejected — see the comment on the empty case
// below.
func checkConsentedResource(values url.Values, consented string) *oauth2Failure {
	requested, err := singleValue(values, "resource")
	if err != nil {
		return &oauth2Failure{code: "invalid_target", description: err.Error(), reason: "invalid_resource"}
	}
	if requested == "" {
		return nil
	}
	canonical, err := config.NormalizeExternalURL(requested)
	if err != nil {
		return &oauth2Failure{code: "invalid_target", description: err.Error(), reason: "invalid_resource"}
	}
	// Codes and refresh tokens issued before 3.22.1 read back with no resource.
	// The parameter check accepts anything for them so the refusal such a grant
	// gets is the deliberate one: the legacy gate right after these checks
	// (legacyGrantFailure) refuses the grant itself with re-auth guidance,
	// rather than a confusing mismatch error against a value that was never
	// consented. An unbound grant still cannot acquire a binding here.
	if consented == "" {
		return nil
	}
	if canonical != consented && canonical+mcpResourcePath != consented {
		return &oauth2Failure{
			code:        "invalid_target",
			description: "resource does not match the resource this grant was authorized for",
			reason:      "resource_mismatch",
		}
	}
	return nil
}

// checkConsentedScope verifies a token request's `scope` against the consented
// scope. Omitting it is allowed (the consented scope stands). A request for the
// consented mode or a wider one gets the consented mode, which the response
// echoes: a client resends what it first asked for, and the person may have
// picked less on the consent page, so refusing the wider request would break the
// connection over the client's habit. A narrower request is refused: the grant
// record is the authority, and changing what a session may do happens on the
// consent page, never by asking for a different scope at the token endpoint.
//
// The requested value is normalized the same way consent normalized it, so a
// client that keeps sending its full requested set matches the single mode that
// set resolved to.
//
// A grant with no stored scope is treated the same way as one with no stored
// resource, and for the same upgrade reason: RFC 6749 §6 lets a client send
// `scope` on a refresh, so a pre-3.22.1 grant would start failing its refreshes.
// That case returns before normalization on purpose — a legacy client may be
// sending a custom scope that was simply ignored before this change, and running
// it through the vocabulary check would turn "ignored" into "rejected".
func checkConsentedScope(values url.Values, consented string) *oauth2Failure {
	requested, err := singleValue(values, "scope")
	if err != nil {
		return &oauth2Failure{code: "invalid_scope", description: err.Error(), reason: "invalid_scope"}
	}
	if requested == "" || consented == "" {
		return nil
	}
	canonical, err := canonicalizeScope(requested)
	if err != nil {
		return &oauth2Failure{code: "invalid_scope", description: err.Error(), reason: "invalid_scope"}
	}
	if slices.Index(scopeLadder, canonical) < slices.Index(scopeLadder, consented) {
		return &oauth2Failure{
			code:        "invalid_scope",
			description: "scope cannot be changed when exchanging or refreshing a token; reconnect to authorize a different scope",
			reason:      "scope_mismatch",
		}
	}
	return nil
}

// singleValue returns the sole value of name, "" when absent, and an error when
// it appears more than once. A repeated parameter is ambiguous — one value would
// end up bound to the token and the other silently dropped — so RFC 6749 §3.1
// forbids it and we reject rather than pick.
func singleValue(values url.Values, name string) (string, error) {
	got := values[name]
	if len(got) > 1 {
		return "", errors.Errorf("%s must appear at most once, got %d values", name, len(got))
	}
	if len(got) == 0 {
		return "", nil
	}
	return got[0], nil
}

// validateResource checks that a client-supplied resource indicator names this
// server and returns the form to consent to. externalURL comes from deployment
// config and is already normalized.
//
// Accepted inputs: the canonical MCP resource URI (<base>/mcp) and the bare
// origin (<base>) — the two values our own RFC 9728 metadata documents publish,
// so a client that read either one must not be turned away.
//
// Stored form: always <base>/mcp, whichever of the two was sent. PR 3 binds the
// access token's audience to this stored value, and two accepted spellings of one
// resource would mean two audiences to accept at /mcp — forever, since grants are
// long-lived. Normalizing at the door keeps the audience single-valued.
func validateResource(resource, externalURL string) (string, error) {
	mcpResource := externalURL + mcpResourcePath
	canonical, err := config.NormalizeExternalURL(resource)
	if err != nil {
		return "", err
	}
	if canonical != externalURL && canonical != mcpResource {
		return "", errors.Errorf("resource %q is not this server's MCP resource; expected %q", canonical, mcpResource)
	}
	return mcpResource, nil
}

// canonicalizeScope reduces a requested scope set to the one mode a grant can be
// bound to: the requested maximum, the highest rung named. Returns "" for an
// empty or whitespace-only request.
//
// A set is normal input, not a malformed request, though most clients send no
// scope at all: neither the 401 challenge nor the metadata advertises one. The
// consent page posts the person's one pick, which may be below the client's
// requested maximum. Two values are tracked separately: the client's requested
// maximum, which this produces, and the durable consented grant, which is always
// exactly one mode.
//
// Unknown tokens are rejected rather than dropped, so a client never believes it
// holds something we did not grant.
func canonicalizeScope(scope string) (string, error) {
	canonical, highest := "", -1
	for token := range strings.FieldsSeq(scope) {
		rung := slices.Index(scopeLadder, token)
		if rung < 0 {
			return "", errors.Errorf("unknown scope %q; supported scopes are %s", token, strings.Join(scopeLadder, " "))
		}
		if rung > highest {
			canonical, highest = token, rung
		}
	}
	return canonical, nil
}
