package auth

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/store"
)

// MCPCeilingVerdict is what a read of a workspace's MCP capability ceiling
// means to a caller deciding whether to proceed. Every reader of the setting
// decides from it — the consent, the token endpoint, the /mcp connection gate,
// the per-request gate, the tools that ask the user to confirm a write, and the
// MCP info read — so no two can disagree about a workspace. Every door but the info read says so with Refusal; that one
// answers the policy verdicts in its response body and keeps Refusal for the
// outage (BOT-106).
type MCPCeilingVerdict int

// Each value names what an admin would have to do about it, which is what the
// doors turn into a sentence.
const (
	// The ceiling admits work; which work is decided per method and per statement.
	MCPCeilingServes MCPCeilingVerdict = iota
	// An admin turned MCP off. Raising the ceiling fixes it.
	MCPCeilingDisabled
	// No mode this build has serves the parsed value: the reserved 2 or
	// UNSPECIFIED. An admin has to choose a known value.
	MCPCeilingUnserved
	// The read itself failed. The only one of these a retry may fix.
	MCPCeilingUnavailable
)

// IsPolicy reports whether the verdict is a decision about the workspace, which
// is what makes a refusal an audited outcome.
func (v MCPCeilingVerdict) IsPolicy() bool {
	switch v {
	case MCPCeilingDisabled, MCPCeilingUnserved:
		return true
	default:
		return false
	}
}

// ClassifyMCPCeiling turns the result of store.GetMCPSettings into the
// verdict its caller acts on. Everything this build cannot act on refuses; what
// the split decides is the message and the audit row. A value nobody can
// interpret never succeeds on retry; an outage may.
func ClassifyMCPCeiling(settings *storepb.MCPSetting, err error) MCPCeilingVerdict {
	if err != nil {
		return MCPCeilingUnavailable
	}
	if settings == nil {
		return MCPCeilingUnavailable
	}
	switch store.MCPMode(settings) {
	case storepb.MCPSetting_DISABLED:
		return MCPCeilingDisabled
	case storepb.MCPSetting_READ_ONLY, storepb.MCPSetting_READ_WRITE, storepb.MCPSetting_CUSTOMIZED:
		return MCPCeilingServes
	default:
		return MCPCeilingUnserved
	}
}

// MCPCeilingLocation is where an admin changes the ceiling; every refusal names it.
const MCPCeilingLocation = "Integration > MCP > Access policy"

// MCPLeftOutNoteHeader is on an internal API response that leaves out what this
// session may not see. Its value is the sentence that tells the agent so.
const MCPLeftOutNoteHeader = "X-Bytebase-Mcp-Left-Out-Note"

// MCPPartlyDoneHeader is on an internal API error of a batch that saved some of
// its items first. Its value is the clause that tells the agent so.
const MCPPartlyDoneHeader = "X-Bytebase-Mcp-Partly-Done"

// MCPNotRunHeader is on an internal API outage that stopped the request before
// its handler, so nothing was saved. A handler's own outage does not carry it.
const MCPNotRunHeader = "X-Bytebase-Mcp-Not-Run"

// MCPHiddenNameHeader is on an internal API response once per item its list
// left out, holding the item's resource name, path-escaped. The MCP tools read
// it to decide; it never goes to the agent.
const MCPHiddenNameHeader = "X-Bytebase-Mcp-Hidden-Name"

// MCPHiddenCauseHeader comes with MCPHiddenNameHeader and holds the
// MCPProjectLimitCause, as a number.
const MCPHiddenCauseHeader = "X-Bytebase-Mcp-Hidden-Cause"

// Refusal is what a door tells the caller it is refusing: what is wrong with
// this workspace's ceiling, and what an admin does about it. Empty for
// MCPCeilingServes, which refuses nothing.
//
// Door-neutral on purpose. Each door used to keep its own copy ending in "so
// the connection fails closed" / "so authorization fails closed", and the
// copies drifted — the token endpoint borrowed the consent's clause, so a
// refused refresh told the client that no client could be authorized. Which
// door refused is already carried by the status, the page, and the audit row's
// method, so the sentence does not say it again.
//
// Lowercase and unterminated: every door but the consent page composes this
// into a larger error, and that page ends the sentence itself.
func (v MCPCeilingVerdict) Refusal() string {
	switch v {
	case MCPCeilingDisabled:
		return "a workspace admin has turned MCP access off for this workspace. " +
			"Ask them to raise the MCP ceiling under " + MCPCeilingLocation
	case MCPCeilingUnserved:
		return "this workspace's stored MCP capability ceiling is not one this build serves. " +
			"Ask a workspace admin to set the MCP ceiling to a supported value under " + MCPCeilingLocation
	case MCPCeilingUnavailable:
		return "this workspace's MCP capability ceiling could not be read. " +
			"Retry shortly; if it persists, ask a workspace admin to check " + MCPCeilingLocation
	default:
		return ""
	}
}

// Heading returns the short title for a refusal. Empty for MCPCeilingServes,
// which refuses nothing.
func (v MCPCeilingVerdict) Heading() string {
	switch v {
	case MCPCeilingDisabled:
		return "MCP access is turned off"
	case MCPCeilingUnserved:
		return "This workspace's MCP setting is not one this version supports"
	case MCPCeilingUnavailable:
		return "MCP settings are temporarily unavailable"
	default:
		return ""
	}
}

// mcpServingClasses is the ceiling: which method classes each stored capability
// serves. RefuseMCPMethodByCeiling evaluates it, and the lint in
// backend/api/v1/mcp_gate_test.go holds the annotations against it: a second
// table would let the lint stay green while the runtime rules drifted away.
//
// It is keyed on the STORE enum because that is what a workspace's setting row
// holds and what the gate reads back; TestMCPCapabilityEnumsAgree pins the v1
// enum the settings API writes against it, so the two cannot drift apart.
//
// DISABLED serves nothing. It is here rather than omitted because a missing key
// and an empty list mean different things to the gate: an empty list is a mode
// that decided to serve nothing, a missing key is a mode nobody decided about,
// and only the first may reach a caller as an ordinary denial.
var mcpServingClasses = map[storepb.MCPSetting_Capability][]v1pb.MCPMethodClass{
	storepb.MCPSetting_DISABLED:   {},
	storepb.MCPSetting_READ_ONLY:  {v1pb.MCPMethodClass_READ},
	storepb.MCPSetting_READ_WRITE: {v1pb.MCPMethodClass_READ, v1pb.MCPMethodClass_WRITE},
	// The outer limit only: RefuseMCPRows then holds the request to the rows an
	// admin picked.
	storepb.MCPSetting_CUSTOMIZED: {v1pb.MCPMethodClass_READ, v1pb.MCPMethodClass_WRITE},
}

// MCPServingClasses returns the serving table, for the lint that holds every
// annotated class against it.
func MCPServingClasses() map[storepb.MCPSetting_Capability][]v1pb.MCPMethodClass {
	return maps.Clone(mcpServingClasses)
}

// The modes a person grants an MCP connection on the consent page, stored as the
// grant's scope.
const (
	MCPScopeReadOnly  = "mcp:read-only"
	MCPScopeReadWrite = "mcp:read-write"
)

// MCPGrantIsReadOnly reports whether a grant limits its connection to reads. The
// limit applies beside the workspace's setting and is never written into it, so
// it holds whatever else the setting carries. A grant with no stored mode sets
// no limit and follows the workspace. A mode this build does not know limits to
// reads: a newer build stored it, and it may be narrower than Read and write.
func MCPGrantIsReadOnly(grantScope string) bool {
	return grantScope != "" && grantScope != MCPScopeReadWrite
}

// MCPGrantReadOnlyWayOut is what a refusal caused by a Read only grant tells the
// caller to do. Only a person can widen a grant, by connecting again.
const MCPGrantReadOnlyWayOut = "To allow it, connect again and choose Read and write where the consent page offers it"

// MCPCeilingRefusal is why a workspace's ceiling does not serve a method.
type MCPCeilingRefusal struct {
	// Verdict is what the read of the ceiling meant. It is MCPCeilingServes when
	// the ceiling serves other classes than the method's.
	Verdict MCPCeilingVerdict
	// Reason is the sentence the caller is told, lowercase past the procedure
	// and unterminated.
	Reason string
	// ByGrant reports that the connection's Read only grant refused it, not the
	// workspace's ceiling.
	ByGrant bool
}

// IsPolicy reports whether the refusal is a decision about the workspace, which
// is what makes it an audited outcome. The other kind is an outage a retry may
// fix.
func (r *MCPCeilingRefusal) IsPolicy() bool {
	return r.Verdict != MCPCeilingUnavailable
}

// RefuseMCPMethodByCeiling holds a method's class against a read of the
// workspace's ceiling and then against the grant's mode, and returns nil when
// both serve it. The per-request gate enforces it; a tool that asks the user to
// confirm a write reads it first, so both give one answer in one wording.
//
// DISABLED reaches the serving table, which holds an explicit empty list for it,
// so a mode that serves nothing reads as an ordinary per-method denial naming
// the class — the more useful answer at a per-method door than a
// workspace-level sentence.
//
// Under CUSTOMIZED it leaves a Read only connection to RefuseMCPRows, which the
// caller must call too: only the rows tell whether the workspace or the
// connection refuses a write.
func RefuseMCPMethodByCeiling(settings *storepb.MCPSetting, readErr error, grantScope, procedure string, class v1pb.MCPMethodClass) *MCPCeilingRefusal {
	verdict := ClassifyMCPCeiling(settings, readErr)
	switch verdict {
	case MCPCeilingServes, MCPCeilingDisabled:
	default:
		return &MCPCeilingRefusal{Verdict: verdict, Reason: fmt.Sprintf("%s is refused: %s", procedure, verdict.Refusal())}
	}
	mode := store.MCPMode(settings)
	served, known := mcpServingClasses[mode]
	if !known {
		// Unreachable: a capability no mode serves is MCPCeilingUnserved, which
		// the switch above already refused. Kept because the serving table and
		// the classifier are two statements of one rule, and this is what a
		// caller gets if they ever part company.
		return &MCPCeilingRefusal{Verdict: MCPCeilingUnserved, Reason: fmt.Sprintf("%s is refused: %s", procedure, MCPCeilingUnserved.Refusal())}
	}
	if !slices.Contains(served, class) {
		return &MCPCeilingRefusal{Verdict: verdict, Reason: fmt.Sprintf(
			"%s is a %v method and this workspace's MCP capability ceiling is %v, which serves %s. "+
				"Ask a workspace admin to raise the MCP ceiling under %s, "+
				"or perform this action signed in to the Bytebase console instead",
			procedure, class, mode, describeServedClasses(served), MCPCeilingLocation)}
	}
	if mode != storepb.MCPSetting_CUSTOMIZED && MCPGrantIsReadOnly(grantScope) && !slices.Contains(mcpServingClasses[storepb.MCPSetting_READ_ONLY], class) {
		return &MCPCeilingRefusal{Verdict: verdict, ByGrant: true, Reason: fmt.Sprintf(
			"%s is a %v method and this MCP connection was approved as Read only. "+
				"%s, or perform this action signed in to the Bytebase console instead",
			procedure, class, MCPGrantReadOnlyWayOut)}
	}
	return nil
}

// describeServedClasses renders a mode's serving list for a denial message.
func describeServedClasses(served []v1pb.MCPMethodClass) string {
	if len(served) == 0 {
		return "no method"
	}
	names := make([]string, 0, len(served))
	for _, class := range served {
		names = append(names, class.String())
	}
	return strings.Join(names, " and ") + " methods"
}
