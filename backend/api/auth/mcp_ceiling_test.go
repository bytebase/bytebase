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

// TestEffectiveMCPSetting pins D15 of docs/design/mcp-consent-layout.md: a
// connection does no more than the narrower of the workspace's mode and the
// mode it was approved with, and a grant with no stored mode follows the
// workspace.
func TestEffectiveMCPSetting(t *testing.T) {
	ceiling := func(capability storepb.MCPSetting_Capability) *storepb.MCPSetting {
		return &storepb.MCPSetting{Capability: capability}
	}
	for _, tt := range []struct {
		name        string
		workspace   storepb.MCPSetting_Capability
		scope       string
		want        storepb.MCPSetting_Capability
		wantByGrant bool
	}{
		{"read-write workspace, read-only grant", storepb.MCPSetting_READ_WRITE, MCPScopeReadOnly, storepb.MCPSetting_READ_ONLY, true},
		{"read-write workspace, read-write grant", storepb.MCPSetting_READ_WRITE, MCPScopeReadWrite, storepb.MCPSetting_READ_WRITE, false},
		{"read-write workspace, no stored mode", storepb.MCPSetting_READ_WRITE, "", storepb.MCPSetting_READ_WRITE, false},
		{"read-only workspace, read-only grant", storepb.MCPSetting_READ_ONLY, MCPScopeReadOnly, storepb.MCPSetting_READ_ONLY, false},
		{"read-only workspace, read-write grant", storepb.MCPSetting_READ_ONLY, MCPScopeReadWrite, storepb.MCPSetting_READ_ONLY, false},
		{"disabled workspace, read-only grant", storepb.MCPSetting_DISABLED, MCPScopeReadOnly, storepb.MCPSetting_DISABLED, false},
		{"a value from a newer build", 99, MCPScopeReadOnly, 99, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			stored := ceiling(tt.workspace)
			got, byGrant := EffectiveMCPSetting(stored, tt.scope)
			require.Equal(t, tt.want, got.Capability)
			require.Equal(t, tt.wantByGrant, byGrant)
			require.Equal(t, tt.workspace, stored.Capability, "the workspace's own setting is not changed")
		})
	}
	got, byGrant := EffectiveMCPSetting(nil, MCPScopeReadOnly)
	require.Nil(t, got)
	require.False(t, byGrant)
}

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
