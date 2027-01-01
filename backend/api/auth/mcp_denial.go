package auth

import (
	"maps"

	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
)

// MCPDenialWording is one reason's sentence plus the class it belongs to. The
// class is carried here because a reason implies one — a mechanism that breaks
// the MCP boundary is what FORBIDDEN means, a scope decision is what EXCLUDED
// means — and one table saying so is what lets the lint check the pairing and
// the gate refuse to print the wrong half of it.
type MCPDenialWording struct {
	Class    v1pb.MCPMethodClass
	Sentence string
}

// mcpDenialReasons is UX copy, NOT the classification and NOT the mapping.
// Both of those live on the RPC itself, as the bytebase.v1.mcp_method_class and
// bytebase.v1.mcp_denial_reason annotations, beside permission / audit /
// auth_method — one source of truth, visible where the RPC is defined. The gate
// reads them off the AuthContext the auth interceptor resolves, and MCP
// discovery reads them off the same descriptors; the table lives here, like
// MCPClassIsRefused, so both give the same reason. It only turns a reason into a
// sentence the agent can act on, so it has one row per mechanism rather than
// one per method, and a missing row costs wording, never enforcement.
//
// Each sentence completes "<procedure> is not available to MCP sessions because
// ___", so it states what the method does rather than merely that it is
// refused: a denial whose stated reason has drifted from the mechanism is worse
// than a bare refusal, because it is the thing the next reader trusts.
var mcpDenialReasons = map[v1pb.MCPDenialReason]MCPDenialWording{
	// The method hands a token back to the caller. For a non-web caller — and
	// an MCP session is always one — finalizeLogin and switchWorkspaceInternal
	// put a plain bb.user.access token in the response body. That token is not
	// audience-bound to the MCP resource, survives revocation of the OAuth
	// grant, and ignores the workspace MCP kill switch, so obtaining one ends
	// the MCP boundary for good.
	v1pb.MCPDenialReason_MINTS_CREDENTIAL: {v1pb.MCPMethodClass_FORBIDDEN, "it hands back a login token that would outlive the MCP grant"},

	// The method drives the out-of-band reset flow — mailing a reset or login
	// code, or consuming one — that sets or delivers the very secret Login
	// accepts. Denying Login alone would leave the agent holding the credential
	// for the next human login.
	v1pb.MCPDenialReason_RESETS_CREDENTIAL: {v1pb.MCPMethodClass_FORBIDDEN, "it drives the credential-reset flow that sets or delivers the secret a login accepts"},

	// UpdateUser's password and MFA branches take no proof of the old password.
	// A caller updating itself needs no permission at all, and on self-hosted a
	// caller holding bb.users.update reaches any other end user's password too
	// (user_service.go: the caller != subject branch checks that permission and
	// nothing further). Either way the session ends up holding credentials it
	// can log in with. The whole method is refused, not just those branches —
	// the classification is per method.
	v1pb.MCPDenialReason_TAKES_OVER_ACCOUNT: {v1pb.MCPMethodClass_FORBIDDEN, "it can rewrite an account's credentials, which would let the session take that account over"},

	// Logout deletes the web refresh token and expires the session cookies. It
	// mints nothing; it destroys the human's own login session, which an agent
	// acting on their behalf has no business doing. ReportActivity is the reverse: an
	// agent must not keep an unattended session alive.
	v1pb.MCPDenialReason_ENDS_SESSION: {v1pb.MCPMethodClass_FORBIDDEN, "it ends or extends the human's own login session"},

	// The workspace-lifecycle pair. Both end in
	// AuthService.switchWorkspaceInternal, which mints a plain workspace token
	// whenever the caller has no refresh cookie — and an MCP session never has
	// one — after having already destroyed the caller's membership.
	v1pb.MCPDenialReason_ENDS_MEMBERSHIP: {v1pb.MCPMethodClass_FORBIDDEN, "it destroys the caller's own workspace membership and mints a plain workspace token"},

	// The method leaves someone holding a principal the caller is not. Two
	// ways, both annotated:
	//   - issuing the credential outright — a caller-chosen password on a new
	//     account;
	//   - redirecting where one gets delivered — UpdateEmail rebinds any
	//     account to an address the caller picked, and the reset flow mails the
	//     code to whatever address the account then carries.
	// The levers that contain a runaway session all act on the caller's own
	// principal: revoke the OAuth grant, flip the workspace MCP switch,
	// deactivate the human. None of them reaches a user that was never the
	// caller. Service accounts, workload identities and directory sync are
	// served instead: each change asks the user first, and an admin sees and
	// removes them.
	v1pb.MCPDenialReason_MINTS_CREDENTIAL_FOR_OTHERS: {v1pb.MCPMethodClass_FORBIDDEN, "it hands someone control of a principal other than the caller, which revoking this session would not take back"},

	// The other refused class: a scope decision an admin could argue with, where
	// a FORBIDDEN method breaks the MCP boundary. The class on each row keeps the
	// two apart.
	v1pb.MCPDenialReason_MANAGES_BILLING:             {v1pb.MCPMethodClass_EXCLUDED, "it buys, changes or reads the workspace's subscription, and no MCP mode serves billing"},
	v1pb.MCPDenialReason_READS_OTHER_USERS_SQL:       {v1pb.MCPMethodClass_EXCLUDED, "it lists saved queries that other people did not share, which nobody can list in the console"},
	v1pb.MCPDenialReason_OPENS_AN_ADMIN_CONNECTION:   {v1pb.MCPMethodClass_EXCLUDED, "it runs any SQL on the instance's admin connection, without checking the statement or masking the result"},
	v1pb.MCPDenialReason_SENDS_DATA_TO_A_THIRD_PARTY: {v1pb.MCPMethodClass_EXCLUDED, "it spends a stored workspace credential to send whatever the caller passes to a third party"},
}

// The fallback wording, per class, for a method whose reason is unset, unknown
// to this build, or recorded for the other refused class. The class annotation
// is what denies; the table only supplies a better sentence.
const (
	reasonForbiddenClass = "it is not reachable by an AI agent session"
	reasonExcludedClass  = "no MCP mode serves it"
)

// MCPDenialReasons returns the wording table, for the lint that holds every
// annotated reason against it.
func MCPDenialReasons() map[v1pb.MCPDenialReason]MCPDenialWording {
	return maps.Clone(mcpDenialReasons)
}

// MCPDenialSentence is the sentence for a refused method's recorded reason, or
// its class's fallback.
//
// The class is checked here as well as in the lint, and that is the point of
// carrying it on the row. One enum means a reason recorded for the wrong class
// is a value, not a parse error, so the runtime has to decline it: a FORBIDDEN
// method must never explain itself with an exclusion's sentence. A mismatch
// costs wording, the way a missing row does — never enforcement.
func MCPDenialSentence(class v1pb.MCPMethodClass, reason v1pb.MCPDenialReason) string {
	if wording, ok := mcpDenialReasons[reason]; ok && wording.Class == class {
		return wording.Sentence
	}
	if class == v1pb.MCPMethodClass_FORBIDDEN {
		return reasonForbiddenClass
	}
	return reasonExcludedClass
}

// MCPDenialWayOut is what to do instead of a method refused for this reason, or
// "" when the user can do it in the console.
func MCPDenialWayOut(reason v1pb.MCPDenialReason) string {
	if reason == v1pb.MCPDenialReason_READS_OTHER_USERS_SQL {
		return "The console has no such list either. Instead, where the MCP access policy allows them, SearchSavedQueries returns the user's own saved queries and the " +
			"ones shared with them, and ListQueryHistories what people ran, for a user who may see it"
	}
	return ""
}
