package auth

import (
	"strings"
	"testing"

	"github.com/pkg/errors"
	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
)

// TestClassifyMCPCeiling pins the one split three doors depend on.
//
// The line that matters is between a stored value and a failed read. A value
// nobody can interpret never succeeds on retry, so telling a client to retry is
// a lie; a read that failed is an outage, so blaming an admin is a lie the
// other way. Everything this build cannot act on refuses either way, which is
// what makes the distinction about the message and the audit row rather than
// about access.
func TestClassifyMCPCeiling(t *testing.T) {
	tests := []struct {
		name     string
		settings *storepb.MCPSetting
		err      error
		want     MCPCeilingVerdict
		policy   bool
	}{
		{"read-write serves", &storepb.MCPSetting{Capability: storepb.MCPSetting_READ_WRITE}, nil, MCPCeilingServes, false},
		{"read-only serves", &storepb.MCPSetting{Capability: storepb.MCPSetting_READ_ONLY}, nil, MCPCeilingServes, false},
		{"disabled", &storepb.MCPSetting{Capability: storepb.MCPSetting_DISABLED}, nil, MCPCeilingDisabled, true},
		{"customized serves", customized(storepb.MCPSetting_Customized_READ_WORKSPACE), nil, MCPCeilingServes, false},
		{"customized with no list", customized(), nil, MCPCeilingUnserved, true},
		{"unspecified", &storepb.MCPSetting{Capability: storepb.MCPSetting_CAPABILITY_UNSPECIFIED}, nil, MCPCeilingUnserved, true},
		{"the reserved number", &storepb.MCPSetting{Capability: storepb.MCPSetting_Capability(2)}, nil, MCPCeilingUnserved, true},
		{"a value from a newer build", &storepb.MCPSetting{Capability: storepb.MCPSetting_Capability(99)}, nil, MCPCeilingUnserved, true},
		{"nobody resolved it", nil, nil, MCPCeilingUnavailable, false},
		{"the read failed", nil, errors.New("connection refused"), MCPCeilingUnavailable, false},
		{"the read failed on a permissive workspace", &storepb.MCPSetting{Capability: storepb.MCPSetting_READ_WRITE}, errors.New("connection refused"), MCPCeilingUnavailable, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ClassifyMCPCeiling(tt.settings, tt.err)
			require.Equal(t, tt.want, got)
			require.Equal(t, tt.policy, got.IsPolicy())
		})
	}
}

// TestEveryVerdictThatRefusesHasWording holds the one wording table against the
// verdicts that reach a caller. It replaces a per-door version of this check
// that each door carried: while the sentences were per-door, coverage was all a
// lint could hold them to — the wording itself was free to drift, and it did.
//
// The list spans every refusing value, including an outage. Only Serves is
// silent.
func TestEveryVerdictThatRefusesHasWording(t *testing.T) {
	for _, v := range []MCPCeilingVerdict{
		MCPCeilingDisabled, MCPCeilingUnserved, MCPCeilingUnavailable,
	} {
		refusal := v.Refusal()
		require.NotEmpty(t, refusal, "%v reaches a caller and must say what is wrong", v)
		require.NotEmpty(t, v.Heading(), "%v reaches a caller and must have a heading", v)

		// Composed into a larger error at every door but the consent page, so
		// it starts lowercase and ends unterminated.
		require.Equal(t, strings.ToLower(refusal[:1]), refusal[:1],
			"%v: a door prefixes this, so it must not start a sentence", v)
		require.NotEqual(t, ".", refusal[len(refusal)-1:],
			"%v: the consent page terminates it; the others compose it", v)

		// Every refusal names the remedy, not only the fault. A denial an
		// operator cannot act on is the failure this series exists to fix.
		require.Contains(t, refusal, MCPCeilingLocation, "%v must name where the fix is", v)
	}

	require.Empty(t, MCPCeilingServes.Refusal(), "serving refuses nothing")
	require.Empty(t, MCPCeilingServes.Heading(), "serving has no refusal heading")
}

// TestRefusalsDistinguishTheStoredStates pins that the policy verdicts do not
// collapse into one message.
func TestRefusalsDistinguishTheStoredStates(t *testing.T) {
	seen := map[string]MCPCeilingVerdict{}
	for _, v := range []MCPCeilingVerdict{MCPCeilingDisabled, MCPCeilingUnserved} {
		refusal := v.Refusal()
		if other, dup := seen[refusal]; dup {
			require.Failf(t, "verdicts share wording", "%v and %v say the same thing", other, v)
		}
		seen[refusal] = v
	}
	require.Contains(t, MCPCeilingDisabled.Refusal(), "turned MCP access off")
	require.Contains(t, MCPCeilingUnserved.Refusal(), "not one this build serves")
}

// TestRefuseMCPMethodByCeiling includes the table of D15 in
// docs/design/mcp-consent-layout.md: a connection does no more than the narrower
// of the workspace's mode and the mode it was approved with, and a grant with no
// stored mode follows the workspace.
func TestRefuseMCPMethodByCeiling(t *testing.T) {
	const procedure = "/bytebase.v1.IssueService/ApproveIssue"
	ceiling := func(capability storepb.MCPSetting_Capability) *storepb.MCPSetting {
		return &storepb.MCPSetting{Capability: capability}
	}
	for _, tt := range []struct {
		name     string
		settings *storepb.MCPSetting
		err      error
		scope    string
		class    v1pb.MCPMethodClass
		// want is part of the reason, or empty when the ceiling serves the class.
		want    string
		policy  bool
		byGrant bool
	}{
		{"read-write serves a write", ceiling(storepb.MCPSetting_READ_WRITE), nil, "", v1pb.MCPMethodClass_WRITE, "", false, false},
		{"read-only serves a read", ceiling(storepb.MCPSetting_READ_ONLY), nil, "", v1pb.MCPMethodClass_READ, "", false, false},
		{"read-only refuses a write", ceiling(storepb.MCPSetting_READ_ONLY), nil, "", v1pb.MCPMethodClass_WRITE, "is a WRITE method and this workspace's MCP capability ceiling is READ_ONLY, which serves READ methods", true, false},
		{"disabled serves no method", ceiling(storepb.MCPSetting_DISABLED), nil, "", v1pb.MCPMethodClass_READ, "ceiling is DISABLED, which serves no method", true, false},
		{"a value from a newer build", ceiling(99), nil, "", v1pb.MCPMethodClass_READ, MCPCeilingUnserved.Refusal(), true, false},
		{"the read failed", nil, errors.New("connection refused"), "", v1pb.MCPMethodClass_READ, MCPCeilingUnavailable.Refusal(), false, false},
		{"a read-write grant in a read-write workspace serves a write", ceiling(storepb.MCPSetting_READ_WRITE), nil, MCPScopeReadWrite, v1pb.MCPMethodClass_WRITE, "", false, false},
		{"a read-only grant serves a read", ceiling(storepb.MCPSetting_READ_WRITE), nil, MCPScopeReadOnly, v1pb.MCPMethodClass_READ, "", false, false},
		{"a read-only grant in a read-write workspace refuses a write", ceiling(storepb.MCPSetting_READ_WRITE), nil, MCPScopeReadOnly, v1pb.MCPMethodClass_WRITE, "is a WRITE method and this MCP connection was approved as Read only", true, true},
		{"a grant mode from a newer build serves a read", ceiling(storepb.MCPSetting_READ_WRITE), nil, "mcp:from-a-newer-build", v1pb.MCPMethodClass_READ, "", false, false},
		{"a grant mode from a newer build refuses a write", ceiling(storepb.MCPSetting_READ_WRITE), nil, "mcp:from-a-newer-build", v1pb.MCPMethodClass_WRITE, "is a WRITE method and this MCP connection was approved as Read only", true, true},
		{"a read-only workspace refuses a read-write grant's write", ceiling(storepb.MCPSetting_READ_ONLY), nil, MCPScopeReadWrite, v1pb.MCPMethodClass_WRITE, "this workspace's MCP capability ceiling is READ_ONLY", true, false},
		{"a disabled workspace refuses a read-only grant's read", ceiling(storepb.MCPSetting_DISABLED), nil, MCPScopeReadOnly, v1pb.MCPMethodClass_READ, "ceiling is DISABLED, which serves no method", true, false},
		{"a read-only grant does not make an unserved value served", ceiling(99), nil, MCPScopeReadOnly, v1pb.MCPMethodClass_READ, MCPCeilingUnserved.Refusal(), true, false},
		{"customized serves a write", customized(storepb.MCPSetting_Customized_READ_WORKSPACE), nil, "", v1pb.MCPMethodClass_WRITE, "", false, false},
		{"customized with no list serves no read", customized(), nil, "", v1pb.MCPMethodClass_READ, MCPCeilingUnserved.Refusal(), true, false},
		{"a read-only workspace is named before a read-only grant", ceiling(storepb.MCPSetting_READ_ONLY), nil, MCPScopeReadOnly, v1pb.MCPMethodClass_WRITE, "this workspace's MCP capability ceiling is READ_ONLY", true, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := RefuseMCPMethodByCeiling(tt.settings, tt.err, tt.scope, procedure, tt.class)
			if tt.want == "" {
				require.Nil(t, got)
				return
			}
			require.NotNil(t, got)
			require.Contains(t, got.Reason, procedure)
			require.Contains(t, got.Reason, tt.want)
			require.NotContains(t, got.Reason, "connection refused")
			require.Equal(t, tt.policy, got.IsPolicy())
			require.Equal(t, tt.byGrant, got.ByGrant)
			if tt.byGrant {
				require.Contains(t, got.Reason, "connect again and choose Read and write")
				require.Contains(t, got.Reason, "Bytebase console")
				require.NotContains(t, got.Reason, "workspace admin")
			} else {
				require.Contains(t, got.Reason, MCPCeilingLocation)
			}
		})
	}
}

func customized(rows ...MCPRow) *storepb.MCPSetting {
	return &storepb.MCPSetting{Capability: storepb.MCPSetting_CUSTOMIZED, Customized: &storepb.MCPSetting_Customized{AllowedRows: rows}}
}

func TestMCPAllowedRows(t *testing.T) {
	t.Parallel()
	const (
		workspace = storepb.MCPSetting_Customized_READ_WORKSPACE
		schemas   = storepb.MCPSetting_Customized_READ_SCHEMAS
		propose   = storepb.MCPSetting_Customized_PROPOSE_CHANGES
		signIn    = storepb.MCPSetting_Customized_MANAGE_SIGN_IN
	)
	reads := []MCPRow{
		workspace, schemas, storepb.MCPSetting_Customized_RUN_READ_ONLY_QUERIES,
		storepb.MCPSetting_Customized_READ_CHANGES, storepb.MCPSetting_Customized_READ_AUDIT_LOG, storepb.MCPSetting_Customized_READ_POLICIES,
	}
	var every []MCPRow
	for number := range storepb.MCPSetting_Customized_Row_name {
		if number != 0 {
			every = append(every, MCPRow(number))
		}
	}
	require.Len(t, every, 25)
	mode := func(capability storepb.MCPSetting_Capability) *storepb.MCPSetting {
		return &storepb.MCPSetting{Capability: capability, Customized: customized(workspace, signIn).Customized}
	}
	for _, tc := range []struct {
		name     string
		settings *storepb.MCPSetting
		scope    string
		want     []MCPRow
	}{
		{"Disabled", mode(storepb.MCPSetting_DISABLED), "", nil},
		{"Read-only", mode(storepb.MCPSetting_READ_ONLY), "", reads},
		{"Read-only, connected for writes", mode(storepb.MCPSetting_READ_ONLY), MCPScopeReadWrite, reads},
		{"Read-write", mode(storepb.MCPSetting_READ_WRITE), "", every},
		{"Read-write, connected Read only", mode(storepb.MCPSetting_READ_WRITE), MCPScopeReadOnly, reads},
		{"Customized", customized(workspace, schemas, propose), MCPScopeReadWrite, []MCPRow{workspace, schemas, propose}},
		{"Customized, connected Read only", customized(workspace, schemas, propose), MCPScopeReadOnly, []MCPRow{workspace, schemas}},
		{"Customized with a row from a newer build", customized(workspace, 999), "", []MCPRow{workspace}},
		{"a mode from a newer build", mode(99), "", nil},
		{"nothing resolved", nil, "", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			require.ElementsMatch(t, tc.want, MCPAllowedRows(tc.settings, tc.scope))
		})
	}
}

// TestRefuseMCPRows pins who a refusal sends the user to. A row the workspace
// turned off is the admin's to turn on, whatever the connection was approved as.
func TestRefuseMCPRows(t *testing.T) {
	t.Parallel()
	const (
		procedure = "/bytebase.v1.PlanService/CreatePlan"
		workspace = storepb.MCPSetting_Customized_READ_WORKSPACE
		schemas   = storepb.MCPSetting_Customized_READ_SCHEMAS
		propose   = storepb.MCPSetting_Customized_PROPOSE_CHANGES
	)
	for _, tc := range []struct {
		name     string
		settings *storepb.MCPSetting
		scope    string
		uses     []MCPRow
		// off is the row the refusal names, or empty when nothing is refused.
		off     string
		byGrant bool
	}{
		{"every row is on", customized(workspace, schemas, propose), "", []MCPRow{propose, schemas}, "", false},
		{"one of two rows is off", customized(workspace, propose), "", []MCPRow{propose, schemas}, "Read database schemas", false},
		{"the connection may only read", customized(workspace, propose), MCPScopeReadOnly, []MCPRow{propose}, "Propose database changes", true},
		{"off, and the connection may only read", customized(workspace), MCPScopeReadOnly, []MCPRow{propose}, "Propose database changes", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := RefuseMCPRows(tc.settings, tc.scope, procedure, tc.uses...)
			if tc.off == "" {
				require.Nil(t, got)
				return
			}
			require.NotNil(t, got)
			require.True(t, got.IsPolicy())
			require.Contains(t, got.Reason, procedure)
			require.Contains(t, got.Reason, `"`+tc.off+`"`)
			require.Equal(t, tc.byGrant, got.ByGrant)
			if tc.byGrant {
				require.Contains(t, got.Reason, MCPGrantReadOnlyWayOut)
				require.NotContains(t, got.Reason, "workspace admin")
			} else {
				require.Contains(t, got.Reason, "Ask a workspace admin")
				require.Contains(t, got.Reason, MCPCeilingLocation)
			}
		})
	}
}

// TestRefusedProposalKeepsTheUserInCharge covers R8 of the Customized design:
// an agent that cannot file a change must not write it directly unasked.
func TestRefusedProposalKeepsTheUserInCharge(t *testing.T) {
	t.Parallel()
	const (
		procedure = "/bytebase.v1.SheetService/CreateSheet"
		unasked   = "do not make the change another way unless the user chooses to"
		workspace = storepb.MCPSetting_Customized_READ_WORKSPACE
		propose   = storepb.MCPSetting_Customized_PROPOSE_CHANGES
		rollOut   = storepb.MCPSetting_Customized_ROLL_OUT_CHANGES
		request   = storepb.MCPSetting_Customized_REQUEST_ACCESS
	)
	settings := customized(workspace)
	require.Contains(t, RefuseMCPRows(settings, "", procedure, propose).Reason, unasked)
	// The row also covers a comment and canceling checks, which change nothing.
	require.Contains(t, RefuseMCPRows(settings, "", procedure, propose).Reason, "If this was to send a change for review,")
	require.NotContains(t, RefuseMCPRows(settings, "", procedure, propose).Reason, MCPRowLabel(storepb.MCPSetting_Customized_RUN_DML_DDL))
	require.NotContains(t, RefuseMCPRows(settings, "", procedure, rollOut).Reason, unasked)
	require.NotContains(t, RefuseMCPRowChoice(settings, "", procedure, request, propose).Reason, unasked, "the request may not be a change")
}
