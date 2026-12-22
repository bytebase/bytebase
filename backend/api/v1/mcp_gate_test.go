package v1

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/pkg/errors"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"
	"google.golang.org/protobuf/types/known/fieldmaskpb"

	"github.com/bytebase/bytebase/backend/api/auth"
	"github.com/bytebase/bytebase/backend/common"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/generated-go/v1/v1connect"
	"github.com/bytebase/bytebase/backend/store"
)

// mcpClassification is one v1 RPC's MCP annotations, as the compiled
// descriptors carry them.
type mcpClassification struct {
	procedure  string
	class      v1pb.MCPMethodClass
	reason     v1pb.MCPDenialReason
	permission string
	audit      bool
	// request is the method's input descriptor, which the redaction lint
	// below reads to see what a denial would write into an audit row.
	request protoreflect.MessageDescriptor
}

// mcpClassificationsFromDescriptors reads every v1 RPC's classification off the
// compiled descriptors — the same place getAuthContext reads it — so everything
// below is asserted against the annotations themselves, not against a Go copy
// of them that could agree with itself while the protos say otherwise. It only
// reads; the judgments live in the check functions, which take the rows as an
// argument so a deliberately broken copy can be fed to the same code.
func mcpClassificationsFromDescriptors(t *testing.T) []mcpClassification {
	t.Helper()
	var rows []mcpClassification
	protoregistry.GlobalFiles.RangeFiles(func(fd protoreflect.FileDescriptor) bool {
		if fd.Package() != "bytebase.v1" {
			return true
		}
		services := fd.Services()
		for i := range services.Len() {
			sd := services.Get(i)
			methods := sd.Methods()
			for j := range methods.Len() {
				md := methods.Get(j)
				class, ok := proto.GetExtension(md.Options(), v1pb.E_McpMethodClass).(v1pb.MCPMethodClass)
				require.True(t, ok, "method %s carries a malformed mcp_method_class", md.FullName())
				reason, ok := proto.GetExtension(md.Options(), v1pb.E_McpDenialReason).(v1pb.MCPDenialReason)
				require.True(t, ok, "method %s carries a malformed mcp_denial_reason", md.FullName())
				permission, ok := proto.GetExtension(md.Options(), v1pb.E_Permission).(string)
				require.True(t, ok, "method %s carries a malformed permission", md.FullName())
				audit, ok := proto.GetExtension(md.Options(), v1pb.E_Audit).(bool)
				require.True(t, ok, "method %s carries a malformed audit annotation", md.FullName())
				rows = append(rows, mcpClassification{
					procedure:  fmt.Sprintf("/%s/%s", sd.FullName(), md.Name()),
					class:      class,
					reason:     reason,
					permission: permission,
					audit:      audit,
					request:    md.Input(),
				})
			}
		}
		return true
	})
	slices.SortFunc(rows, func(a, b mcpClassification) int { return strings.Compare(a.procedure, b.procedure) })
	return rows
}

// forbiddenProceduresFromDescriptors narrows the classification to the
// FORBIDDEN set, whose membership several assertions below pin. The gate
// enforces every class, not this one — its own doc owns that claim.
func forbiddenProceduresFromDescriptors(t *testing.T) map[string]v1pb.MCPDenialReason {
	t.Helper()
	found := map[string]v1pb.MCPDenialReason{}
	for _, row := range mcpClassificationsFromDescriptors(t) {
		if row.class == v1pb.MCPMethodClass_FORBIDDEN {
			found[row.procedure] = row.reason
		}
	}
	return found
}

// TestForbiddenClassMembership pins which RPCs are annotated FORBIDDEN.
// Membership is a security decision, so adding or removing one has to be
// deliberate: this list is the second signature on that decision.
func TestForbiddenClassMembership(t *testing.T) {
	t.Parallel()
	want := []string{
		v1connect.AuthServiceLoginProcedure,
		v1connect.AuthServiceSignupProcedure,
		v1connect.AuthServiceExchangeTokenProcedure,
		v1connect.AuthServiceRefreshProcedure,
		v1connect.AuthServiceLogoutProcedure,
		v1connect.AuthServiceRequestPasswordResetProcedure,
		v1connect.AuthServiceResetPasswordProcedure,
		v1connect.AuthServiceSendEmailLoginCodeProcedure,
		v1connect.AuthServiceSwitchWorkspaceProcedure,
		v1connect.UserServiceUpdateUserProcedure,
		v1connect.WorkspaceServiceLeaveWorkspaceProcedure,
		v1connect.WorkspaceServiceDeleteWorkspaceProcedure,
		v1connect.ServiceAccountServiceCreateServiceAccountProcedure,
		v1connect.ServiceAccountServiceUpdateServiceAccountProcedure,
		v1connect.WorkspaceServiceRotateDirectorySyncTokenProcedure,
		v1connect.UserServiceCreateUserProcedure,
		v1connect.IdentityProviderServiceCreateIdentityProviderProcedure,
		v1connect.IdentityProviderServiceUpdateIdentityProviderProcedure,
		v1connect.IdentityProviderServiceTestIdentityProviderProcedure,
		v1connect.WorkloadIdentityServiceUpdateWorkloadIdentityProcedure,
		v1connect.SettingServiceTestEmailSettingProcedure,
		v1connect.UserServiceUpdateEmailProcedure,
		v1connect.InstanceServiceUpdateDataSourceProcedure,
		v1connect.IssueServiceRetryIssueApprovalProcedure,
		v1connect.AccessGrantServiceActivateAccessGrantProcedure,
		v1connect.UserServiceChangePasswordProcedure,
		v1connect.UserServiceStartMFAEnrollmentProcedure,
		v1connect.UserServiceEnableMFAProcedure,
		v1connect.UserServiceDisableMFAProcedure,
		v1connect.UserServiceRegenerateRecoveryCodesProcedure,
		v1connect.UserServiceConfirmRecoveryCodesProcedure,
		v1connect.UserServiceRequestReauthCodeProcedure,
	}
	got := forbiddenProceduresFromDescriptors(t)

	for _, procedure := range want {
		require.Contains(t, got, procedure, "%s must be annotated mcp_method_class = FORBIDDEN", procedure)
	}
	require.Len(t, got, len(want),
		"an RPC was annotated FORBIDDEN without being added here; membership must be an explicit decision")

	// Which mechanism each method is refused for, read off the annotations
	// rather than off a Go copy of them. The reason has to describe what the
	// method does, not merely be present: Logout destroys a session rather than
	// issuing a credential, and a denial that says otherwise teaches the next
	// reader something false. These are near-synonyms in English and are not
	// near-synonyms in what they tell an operator, so every method is pinned.
	wantReason := map[string]v1pb.MCPDenialReason{
		v1connect.AuthServiceLoginProcedure:                              v1pb.MCPDenialReason_MINTS_CREDENTIAL,
		v1connect.AuthServiceSignupProcedure:                             v1pb.MCPDenialReason_MINTS_CREDENTIAL,
		v1connect.AuthServiceExchangeTokenProcedure:                      v1pb.MCPDenialReason_MINTS_CREDENTIAL,
		v1connect.AuthServiceRefreshProcedure:                            v1pb.MCPDenialReason_MINTS_CREDENTIAL,
		v1connect.AuthServiceSwitchWorkspaceProcedure:                    v1pb.MCPDenialReason_MINTS_CREDENTIAL,
		v1connect.AuthServiceRequestPasswordResetProcedure:               v1pb.MCPDenialReason_RESETS_CREDENTIAL,
		v1connect.AuthServiceResetPasswordProcedure:                      v1pb.MCPDenialReason_RESETS_CREDENTIAL,
		v1connect.AuthServiceSendEmailLoginCodeProcedure:                 v1pb.MCPDenialReason_RESETS_CREDENTIAL,
		v1connect.UserServiceUpdateUserProcedure:                         v1pb.MCPDenialReason_TAKES_OVER_ACCOUNT,
		v1connect.AuthServiceLogoutProcedure:                             v1pb.MCPDenialReason_ENDS_SESSION,
		v1connect.WorkspaceServiceLeaveWorkspaceProcedure:                v1pb.MCPDenialReason_ENDS_MEMBERSHIP,
		v1connect.WorkspaceServiceDeleteWorkspaceProcedure:               v1pb.MCPDenialReason_ENDS_MEMBERSHIP,
		v1connect.ServiceAccountServiceCreateServiceAccountProcedure:     v1pb.MCPDenialReason_MINTS_CREDENTIAL_FOR_OTHERS,
		v1connect.ServiceAccountServiceUpdateServiceAccountProcedure:     v1pb.MCPDenialReason_MINTS_CREDENTIAL_FOR_OTHERS,
		v1connect.WorkspaceServiceRotateDirectorySyncTokenProcedure:      v1pb.MCPDenialReason_MINTS_CREDENTIAL_FOR_OTHERS,
		v1connect.UserServiceCreateUserProcedure:                         v1pb.MCPDenialReason_MINTS_CREDENTIAL_FOR_OTHERS,
		v1connect.UserServiceUpdateEmailProcedure:                        v1pb.MCPDenialReason_MINTS_CREDENTIAL_FOR_OTHERS,
		v1connect.UserServiceChangePasswordProcedure:                     v1pb.MCPDenialReason_TAKES_OVER_ACCOUNT,
		v1connect.UserServiceStartMFAEnrollmentProcedure:                 v1pb.MCPDenialReason_MINTS_CREDENTIAL,
		v1connect.UserServiceEnableMFAProcedure:                          v1pb.MCPDenialReason_TAKES_OVER_ACCOUNT,
		v1connect.UserServiceDisableMFAProcedure:                         v1pb.MCPDenialReason_TAKES_OVER_ACCOUNT,
		v1connect.UserServiceRegenerateRecoveryCodesProcedure:            v1pb.MCPDenialReason_MINTS_CREDENTIAL,
		v1connect.UserServiceConfirmRecoveryCodesProcedure:               v1pb.MCPDenialReason_TAKES_OVER_ACCOUNT,
		v1connect.UserServiceRequestReauthCodeProcedure:                  v1pb.MCPDenialReason_RESETS_CREDENTIAL,
		v1connect.IdentityProviderServiceCreateIdentityProviderProcedure: v1pb.MCPDenialReason_MINTS_CREDENTIAL_FOR_OTHERS,
		v1connect.IdentityProviderServiceUpdateIdentityProviderProcedure: v1pb.MCPDenialReason_MINTS_CREDENTIAL_FOR_OTHERS,
		v1connect.IdentityProviderServiceTestIdentityProviderProcedure:   v1pb.MCPDenialReason_MINTS_CREDENTIAL_FOR_OTHERS,
		v1connect.WorkloadIdentityServiceUpdateWorkloadIdentityProcedure: v1pb.MCPDenialReason_MINTS_CREDENTIAL_FOR_OTHERS,
		v1connect.SettingServiceTestEmailSettingProcedure:                v1pb.MCPDenialReason_MINTS_CREDENTIAL_FOR_OTHERS,
		v1connect.InstanceServiceUpdateDataSourceProcedure:               v1pb.MCPDenialReason_MINTS_CREDENTIAL_FOR_OTHERS,
		v1connect.IssueServiceRetryIssueApprovalProcedure:                v1pb.MCPDenialReason_DRIVES_THE_APPROVAL_DECISION,
		v1connect.AccessGrantServiceActivateAccessGrantProcedure:         v1pb.MCPDenialReason_DRIVES_THE_APPROVAL_DECISION,
	}
	// Wording for every mechanism in use is checkReasonsMatchTheClass's job, over
	// every class rather than only the ones enumerated here.
	require.Equal(t, wantReason, got,
		"every FORBIDDEN method records the mechanism it is refused for, and this is the second signature on it")
}

// The lint. Every clause is a function over the rows rather than a body of
// assertions, so the same code can be run against a deliberately broken copy —
// each clause has a RED test below that mutates one input and asserts the
// clause fires. A clause with no RED test is a clause nobody has proved can
// fail.

// The serving table this lint holds the classification against is
// auth.MCPServingClasses, the one the gate evaluates.

// checkEveryMethodIsClassified is the clause that ends the whack-a-mole. A new
// RPC arrives unannotated, which is UNSPECIFIED, which fails the build — so it
// gets classified before it can ship rather than after somebody notices it was
// reachable.
func checkEveryMethodIsClassified(rows []mcpClassification) []string {
	var violations []string
	for _, row := range rows {
		if row.class == v1pb.MCPMethodClass_MCP_METHOD_CLASS_UNSPECIFIED {
			violations = append(violations, row.procedure+": carries no mcp_method_class")
		}
	}
	slices.Sort(violations)
	return violations
}

// checkReasonsMatchTheClass proves each row's reason and class agree. A refused
// method says why it is refused and has wording to say it with, and the reason
// it gives is one that belongs to its class; a served method claims none,
// because a reason without its class denies nothing and would read, to anyone
// grepping for it, as a method that is not served.
//
// One enum carries both refused classes, so the pairing is the check. Two
// enums made a wrong-class reason a parse-level impossibility on paper and, in
// practice, only added the states where a method carried both or carried the
// kind that contradicted its class — states this clause used to spend four of
// its six branches policing. What is left is the one thing that was ever real.
func checkReasonsMatchTheClass(rows []mcpClassification, wording map[v1pb.MCPDenialReason]auth.MCPDenialWording) []string {
	var violations []string
	for _, row := range rows {
		refused := row.class == v1pb.MCPMethodClass_FORBIDDEN || row.class == v1pb.MCPMethodClass_EXCLUDED
		hasReason := row.reason != v1pb.MCPDenialReason_MCP_DENIAL_REASON_UNSPECIFIED
		switch {
		case refused && !hasReason:
			violations = append(violations, fmt.Sprintf("%s: is %v and records no mcp_denial_reason", row.procedure, row.class))
		case refused:
			recorded, ok := wording[row.reason]
			switch {
			case !ok:
				violations = append(violations, fmt.Sprintf("%s: is refused for %v, which has no sentence to say so", row.procedure, row.reason))
			case recorded.Class != row.class:
				violations = append(violations, fmt.Sprintf("%s: is %v but records %v, which is a %v reason",
					row.procedure, row.class, row.reason, recorded.Class))
			default:
			}
		case hasReason:
			violations = append(violations, fmt.Sprintf("%s: records %v, a denial reason, but is not refused", row.procedure, row.reason))
		default:
		}
	}
	slices.Sort(violations)
	return violations
}

// mcpDeniedClasses is the other half of the same decision: the classes no mode
// serves. Held against auth.MCPServingClasses below.
var mcpDeniedClasses = []v1pb.MCPMethodClass{v1pb.MCPMethodClass_FORBIDDEN, v1pb.MCPMethodClass_EXCLUDED}

// checkEveryClassHasAServingDecision proves that "no method is both denied and
// reachable through a serving mode" is true of the whole vocabulary rather than
// of the rows that happen to exist today.
//
// Asserting it row by row would prove nothing: a row carries one class, so
// FORBIDDEN and READ are mutually exclusive by construction, and a check that
// walks 208 rows looking for a contradiction the type system already forbids is
// a check that cannot fail. What can drift is the vocabulary. So this reads the
// two enums out of the compiled descriptors and holds the tables against them:
// every class is served by some mode or denied, never both and never neither,
// and every ceiling mode says what it serves. Add a fifth class to
// MCPMethodClass, or a fourth mode to MCPCapability, and the build fails until
// somebody decides who serves it — which is the decision that would otherwise
// be made by whichever `switch` in the gate happened to have a default arm.
//
// The last loop closes the circle back to the rows. `decided` holds the classes
// some decision claims — served, denied, or, when the tables disagree, both — so
// dropping READ out of the serving table does not merely report READ once. It
// reports every method annotated READ, which is the shape of the damage.
func checkEveryClassHasAServingDecision(
	rows []mcpClassification,
	serving map[storepb.MCPSetting_Capability][]v1pb.MCPMethodClass,
	denied []v1pb.MCPMethodClass,
	classes protoreflect.EnumDescriptor,
	modes protoreflect.EnumDescriptor,
) []string {
	var violations []string
	servedBy := map[v1pb.MCPMethodClass][]storepb.MCPSetting_Capability{}
	for mode, served := range serving {
		for _, class := range served {
			servedBy[class] = append(servedBy[class], mode)
		}
	}
	// serving is a map, so without this the mode list in a violation message
	// comes out in a different order on every run.
	for class := range servedBy {
		slices.Sort(servedBy[class])
	}

	inVocabulary := map[v1pb.MCPMethodClass]bool{}
	decided := map[v1pb.MCPMethodClass]bool{}
	values := classes.Values()
	for i := range values.Len() {
		class := v1pb.MCPMethodClass(values.Get(i).Number())
		if class == v1pb.MCPMethodClass_MCP_METHOD_CLASS_UNSPECIFIED {
			continue
		}
		inVocabulary[class] = true
		isServed, isDenied := len(servedBy[class]) > 0, slices.Contains(denied, class)
		switch {
		case isServed && isDenied:
			violations = append(violations, fmt.Sprintf("%v is denied and served by %v", class, servedBy[class]))
		case !isServed && !isDenied:
			violations = append(violations, fmt.Sprintf("%v is neither served by a mode nor denied", class))
		default:
		}
		// Having two decisions counts as decided here. The switch above has
		// already said so once; repeating it per method would bury the one
		// actionable line under a hundred rows naming the wrong problem.
		decided[class] = isServed || isDenied
	}
	for _, class := range denied {
		if !inVocabulary[class] {
			violations = append(violations, fmt.Sprintf("%v is denied but is not a class", class))
		}
	}

	modeValues := modes.Values()
	for i := range modeValues.Len() {
		value := modeValues.Get(i)
		mode := storepb.MCPSetting_Capability(value.Number())
		// PROJECT_LIMITED marks a stored limit; the mode it serves is the one
		// inside the limit (store.MCPMode).
		if mode == storepb.MCPSetting_CAPABILITY_UNSPECIFIED || mode == storepb.MCPSetting_PROJECT_LIMITED {
			continue
		}
		if _, ok := serving[mode]; !ok {
			violations = append(violations, fmt.Sprintf("ceiling mode %v does not say which classes it serves", mode))
		}
	}

	for _, row := range rows {
		if row.class != v1pb.MCPMethodClass_MCP_METHOD_CLASS_UNSPECIFIED && !decided[row.class] {
			violations = append(violations, fmt.Sprintf("%s: carries %v, which has no serving decision", row.procedure, row.class))
		}
	}
	slices.Sort(violations)
	return violations
}

func TestLintEveryMethodIsClassified(t *testing.T) {
	t.Parallel()
	require.Empty(t, checkEveryMethodIsClassified(mcpClassificationsFromDescriptors(t)))
}

func TestLintReasonsMatchTheClass(t *testing.T) {
	t.Parallel()
	require.Empty(t, checkReasonsMatchTheClass(mcpClassificationsFromDescriptors(t), auth.MCPDenialReasons()))
}

// mcpEnums reads the two enums the serving decision spans out of the compiled
// descriptors, so the lint below tracks the protos rather than a Go copy of
// them. The ceiling comes from the STORE enum because that is the one a
// setting row holds and the gate reads back.
func mcpEnums(t *testing.T) (classes, modes protoreflect.EnumDescriptor) {
	t.Helper()
	return v1pb.MCPMethodClass(0).Descriptor(), storepb.MCPSetting_Capability(0).Descriptor()
}

func TestLintEveryClassHasAServingDecision(t *testing.T) {
	t.Parallel()
	classes, modes := mcpEnums(t)
	require.Empty(t, checkEveryClassHasAServingDecision(
		mcpClassificationsFromDescriptors(t), auth.MCPServingClasses(), mcpDeniedClasses, classes, modes))
}

// TestLintRefusedClassesMatchTheServingTable is what lets a second package
// decide what to advertise without carrying a copy of the serving rules. The
// MCP OpenAPI index never offers an endpoint no ceiling serves, and it asks
// auth.MCPClassIsRefused, which cannot see this table. This holds the two
// against each other over the whole class vocabulary, so a mode that starts
// serving a class cannot leave discovery withholding it — or the reverse, which is
// the one that would offer an agent work it can never do.
func TestLintRefusedClassesMatchTheServingTable(t *testing.T) {
	t.Parallel()
	served := map[v1pb.MCPMethodClass]bool{}
	for _, classes := range auth.MCPServingClasses() {
		for _, class := range classes {
			served[class] = true
		}
	}
	values := v1pb.MCPMethodClass(0).Descriptor().Values()
	for i := range values.Len() {
		class := v1pb.MCPMethodClass(values.Get(i).Number())
		require.Equal(t, !served[class], auth.MCPClassIsRefused(class),
			"%v: the serving table and auth.MCPClassIsRefused disagree about whether any ceiling serves it", class)
	}
}

// TestLintCeilingAdmissionMatchesTheServingTable is the connection gate's half
// of the same arrangement. The /mcp boundary decides whether a session opens at
// all through auth.ClassifyMCPCeiling, which cannot see this table. This holds
// the two against each other over every ceiling value, so a mode
// that serves no class cannot start admitting sessions — or the reverse, which
// would refuse a connection whose methods the gate is ready to serve.
func TestLintCeilingAdmissionMatchesTheServingTable(t *testing.T) {
	t.Parallel()
	values := storepb.MCPSetting_Capability(0).Descriptor().Values()
	for i := range values.Len() {
		capability := storepb.MCPSetting_Capability(values.Get(i).Number())
		verdict := auth.ClassifyMCPCeiling(&storepb.MCPSetting{Capability: capability}, nil)
		require.Equal(t, len(auth.MCPServingClasses()[capability]) > 0, verdict == auth.MCPCeilingServes,
			"%v: the serving table and auth.ClassifyMCPCeiling disagree about whether this ceiling serves anything", capability)
	}
	// A stored number no release ever wrote is refused too, and it cannot come
	// from the descriptor because it is in no build's enum.
	for _, unknown := range []storepb.MCPSetting_Capability{2, 99} {
		verdict := auth.ClassifyMCPCeiling(&storepb.MCPSetting{Capability: unknown}, nil)
		require.NotEqual(t, auth.MCPCeilingServes, verdict,
			"%v: a ceiling this build cannot interpret must not open a session", unknown)
	}
}

// TestMCPCapabilityEnumsAgree is what lets the lint above read one enum and the
// gate read the other.
func TestMCPCapabilityEnumsAgree(t *testing.T) {
	t.Parallel()
	v1Values := v1pb.MCPSetting_Capability(0).Descriptor().Values()
	for i := range v1Values.Len() {
		mode := v1pb.MCPSetting_Capability(v1Values.Get(i).Number())
		stored := convertToStoreMCPCapability(mode)
		require.Equal(t, mode.String(), stored.String(), "API mode %v stores as %v", mode, stored)
		require.Equal(t, mode, convertToV1MCPCapability(stored), "stored mode %v reads back as another", stored)
	}
	storeValues := storepb.MCPSetting_Capability(0).Descriptor().Values()
	for i := range storeValues.Len() {
		stored := storepb.MCPSetting_Capability(storeValues.Get(i).Number())
		if stored == storepb.MCPSetting_PROJECT_LIMITED {
			require.Equal(t, v1pb.MCPSetting_CAPABILITY_UNSPECIFIED, convertToV1MCPCapability(stored))
			continue
		}
		require.Equal(t, stored.String(), convertToV1MCPCapability(stored).String(), "stored mode %v has no API mode", stored)
	}
}

// TestLintClausesFireWhenBroken is the RED half: one mutation per clause,
// asserting the clause catches it. Without these the clauses above are three
// functions that have only ever been shown to return nothing.
func TestLintClausesFireWhenBroken(t *testing.T) {
	t.Run("an unclassified method fails", func(t *testing.T) {
		// The shape a new RPC arrives in: defined, annotated with nothing.
		// TestLintEveryMethodIsClassified owns the claim that the real
		// descriptor set is clean; this owns the claim that the clause fires.
		broken := append(slices.Clone(mcpClassificationsFromDescriptors(t)),
			mcpClassification{procedure: "/bytebase.v1.NewService/NewMethod"})
		require.Contains(t, checkEveryMethodIsClassified(broken),
			"/bytebase.v1.NewService/NewMethod: carries no mcp_method_class")
	})

	t.Run("a refused method with no reason fails", func(t *testing.T) {
		broken := []mcpClassification{
			{procedure: "/p", class: v1pb.MCPMethodClass_FORBIDDEN},
			{procedure: "/q", class: v1pb.MCPMethodClass_EXCLUDED},
		}
		require.Equal(t, []string{
			"/p: is FORBIDDEN and records no mcp_denial_reason",
			"/q: is EXCLUDED and records no mcp_denial_reason",
		}, checkReasonsMatchTheClass(broken, auth.MCPDenialReasons()))
	})

	t.Run("a reason with no wording fails", func(t *testing.T) {
		broken := []mcpClassification{{
			procedure: "/p",
			class:     v1pb.MCPMethodClass_FORBIDDEN,
			reason:    v1pb.MCPDenialReason(9999),
		}}
		require.Equal(t, []string{"/p: is refused for 9999, which has no sentence to say so"},
			checkReasonsMatchTheClass(broken, auth.MCPDenialReasons()))
	})

	t.Run("a reason belonging to the other refused class fails", func(t *testing.T) {
		// The one real mistake the merged enum leaves representable, and the
		// reason each row of the wording table carries its class. Both
		// directions, because a FORBIDDEN method explaining itself as a scope
		// decision and an EXCLUDED one claiming a boundary-breaking mechanism
		// mislead an operator in opposite directions.
		broken := []mcpClassification{
			{procedure: "/p", class: v1pb.MCPMethodClass_FORBIDDEN, reason: v1pb.MCPDenialReason_ADMINISTERS_THE_WORKSPACE},
			{procedure: "/q", class: v1pb.MCPMethodClass_EXCLUDED, reason: v1pb.MCPDenialReason_MINTS_CREDENTIAL},
		}
		require.Equal(t, []string{
			"/p: is FORBIDDEN but records ADMINISTERS_THE_WORKSPACE, which is a EXCLUDED reason",
			"/q: is EXCLUDED but records MINTS_CREDENTIAL, which is a FORBIDDEN reason",
		}, checkReasonsMatchTheClass(broken, auth.MCPDenialReasons()))
	})

	t.Run("a served method carrying a denial reason fails", func(t *testing.T) {
		broken := []mcpClassification{
			{procedure: "/p", class: v1pb.MCPMethodClass_READ, reason: v1pb.MCPDenialReason_MINTS_CREDENTIAL},
			{procedure: "/q", class: v1pb.MCPMethodClass_WRITE, reason: v1pb.MCPDenialReason_ADMINISTERS_THE_WORKSPACE},
		}
		require.Equal(t, []string{
			"/p: records MINTS_CREDENTIAL, a denial reason, but is not refused",
			"/q: records ADMINISTERS_THE_WORKSPACE, a denial reason, but is not refused",
		}, checkReasonsMatchTheClass(broken, auth.MCPDenialReasons()))
	})

	// The serving-decision clause is over the vocabulary, so its mutations are
	// vocabulary mutations: a class that two decisions claim, a class no decision
	// claims, a ceiling mode nobody wrote a row for, and a row reaching a class
	// the tables skipped.
	classes, modes := mcpEnums(t)

	t.Run("a class both served and denied fails once, not once per method", func(t *testing.T) {
		widened := map[storepb.MCPSetting_Capability][]v1pb.MCPMethodClass{
			storepb.MCPSetting_DISABLED:  {},
			storepb.MCPSetting_READ_ONLY: {v1pb.MCPMethodClass_READ, v1pb.MCPMethodClass_EXCLUDED},
			storepb.MCPSetting_READ_WRITE: {
				v1pb.MCPMethodClass_READ, v1pb.MCPMethodClass_WRITE, v1pb.MCPMethodClass_EXCLUDED,
			},
		}
		// The real rows are passed deliberately: dozens of them carry EXCLUDED,
		// and the diagnosis worth reading is the one about the table, not one per
		// method whose annotation is fine. Two modes, so the mode list in the
		// message is only stable because servedBy is sorted.
		require.Equal(t, []string{"EXCLUDED is denied and served by [READ_ONLY READ_WRITE]"},
			checkEveryClassHasAServingDecision(mcpClassificationsFromDescriptors(t), widened, mcpDeniedClasses, classes, modes))
	})

	t.Run("a class nobody decided fails, and takes its rows with it", func(t *testing.T) {
		// The damage from dropping a class out of the serving table is every
		// method annotated with it, so the clause reports every method too.
		rows := []mcpClassification{
			{procedure: "/p", class: v1pb.MCPMethodClass_WRITE},
			{procedure: "/q", class: v1pb.MCPMethodClass_READ},
		}
		require.Equal(t, []string{
			"/p: carries WRITE, which has no serving decision",
			"WRITE is neither served by a mode nor denied",
		}, checkEveryClassHasAServingDecision(rows, map[storepb.MCPSetting_Capability][]v1pb.MCPMethodClass{
			storepb.MCPSetting_DISABLED:   {},
			storepb.MCPSetting_READ_ONLY:  {v1pb.MCPMethodClass_READ},
			storepb.MCPSetting_READ_WRITE: {v1pb.MCPMethodClass_READ},
		}, mcpDeniedClasses, classes, modes))
	})

	t.Run("a ceiling mode with no serving row fails", func(t *testing.T) {
		require.Equal(t, []string{"ceiling mode DISABLED does not say which classes it serves"},
			checkEveryClassHasAServingDecision(nil, map[storepb.MCPSetting_Capability][]v1pb.MCPMethodClass{
				storepb.MCPSetting_READ_ONLY:  {v1pb.MCPMethodClass_READ},
				storepb.MCPSetting_READ_WRITE: {v1pb.MCPMethodClass_READ, v1pb.MCPMethodClass_WRITE},
			}, mcpDeniedClasses, classes, modes))
	})

	t.Run("a row carrying an undecided class fails", func(t *testing.T) {
		rows := []mcpClassification{{procedure: "/p", class: v1pb.MCPMethodClass(9999)}}
		require.Equal(t, []string{"/p: carries 9999, which has no serving decision"},
			checkEveryClassHasAServingDecision(rows, auth.MCPServingClasses(), mcpDeniedClasses, classes, modes))
	})
}

// TestForbiddenClassLeavesReadsAlone pins the other half of the second batch's
// ruling, which is the half a later change could quietly widen: the reads of
// the services whose writes were forbidden are not themselves refused. This PR
// classifies most of them EXCLUDED — identity and credential administration —
// which is a scope decision a future admin-capable ceiling can revisit. What
// they must never become is FORBIDDEN, and that is what this pins.
//
// They carry no credential. Every identity-provider read goes through the one
// conversion that blanks the client secret and the LDAP bind password
// (idp_service.go, three "SECURITY: We do not expose" lines), service-account
// reads never populate ServiceKey (only create and the rotation branch do), and
// workload-identity reads return issuer, audience and subject pattern —
// configuration, not a secret. ListIdentityProviders is additionally
// allow_without_credential, the endpoint the login page calls unauthenticated,
// so forbidding it would cost an agent legitimate work while protecting nothing
// an anonymous client could not already read.
func TestForbiddenClassLeavesReadsAlone(t *testing.T) {
	t.Parallel()
	got := forbiddenProceduresFromDescriptors(t)
	for _, procedure := range []string{
		v1connect.IdentityProviderServiceGetIdentityProviderProcedure,
		v1connect.IdentityProviderServiceListIdentityProvidersProcedure,
		v1connect.WorkloadIdentityServiceGetWorkloadIdentityProcedure,
		v1connect.WorkloadIdentityServiceListWorkloadIdentitiesProcedure,
		v1connect.ServiceAccountServiceGetServiceAccountProcedure,
		v1connect.ServiceAccountServiceListServiceAccountsProcedure,
	} {
		require.NotContains(t, got, procedure,
			"%s is a read that carries no credential; forbidding it is scope this batch did not take", procedure)
	}
}

// TestExcludedOnlyForALeak pins that nothing is excluded for a defect any
// more. RETURNS_A_STORED_SECRET named eight ordinary reads that belonged in a
// serving class on their merits and were out only because their responses
// carried a stored secret. The redaction closed all three leaks, so the eight
// are READ and this population is empty. That was the retirement path the
// reason was written for, and an empty list is what walking it looks like.
//
// The list going non-empty again is a deliberate decision either way: a new
// read found leaking is annotated with this reason on purpose, and adding it
// here alongside is the second signature. What the list must never do is fill
// up quietly.
//
// The three leaks, and where the redaction that closed each one lives:
//
//   - The four project reads share convertToProject
//     (project_service_converter.go), which copied the incoming-webhook URL out
//     verbatim. That URL is a bearer credential — whoever holds it posts into
//     the customer's Slack, Feishu, WeCom or Teams as Bytebase — and this repo
//     already treated it as one: it is annotated SENSITIVE, so audit rows drop
//     it beside the OIDC client secret and the LDAP bind password.
//     ListProjects pages the whole workspace, so one call took the lot. The url
//     is write-only now, the way a data source's password is: reads leave it
//     empty. TestWebhook takes the stored url when the request names a webhook
//     and sends none of its own.
//
//   - The two instance reads and ListInstanceRoles share InstanceRole.Attribute
//     (convertInstanceRoles, instance_service_converter.go), which is the raw
//     SHOW GRANTS text the MySQL driver stores (plugin/db/mysql/role.go). On
//     MariaDB that text carries "IDENTIFIED BY PASSWORD '<hash>'", so the
//     response handed over every database account's password hash. The
//     credential clause is now masked in place (redactRoleAttribute,
//     read_redaction.go) and the grant list around it still renders. The
//     data-source half of the very same converter always got this right and
//     says so: "We don't return the password and SSLs on reads".
//
//   - GetCurrentUser returned temp_otp_secret and temp_recovery_codes whenever
//     the subject was the caller, so a session reading its own profile during
//     an MFA-setup window captured the TOTP seed. GetUser on yourself did the
//     same, which is why the fix is in convertToUser rather than in one RPC.
//     Reads lose both fields. The two UpdateUser requests that drive the
//     enrollment keep them, through convertToUserMintingMFAEnrollment; the rest
//     of UpdateUser does not. UpdateUser is FORBIDDEN either way, so that
//     response is not a surface an agent reaches.
func TestExcludedOnlyForALeak(t *testing.T) {
	t.Parallel()
	var got []string
	for _, row := range mcpClassificationsFromDescriptors(t) {
		if row.reason == v1pb.MCPDenialReason_RETURNS_A_STORED_SECRET {
			got = append(got, row.procedure)
		}
	}
	require.Empty(t, got,
		"a read excluded for a leak has to be a deliberate decision, recorded here as well as on the annotation")
}

// TestTheLeakingReadsAreServed is the other half of the same decision: the
// eight methods the redaction freed are READ, not merely no longer carrying
// the reason.
//
// Dropping the reason and leaving the class EXCLUDED does not need this test —
// checkReasonsMatchTheClass already refuses a refused method that records no
// reason. What needs it is re-excluding these rows under a different reason
// that is valid on its own terms, which ADMINISTERS_THE_WORKSPACE is for most
// of them. Probed: with GetProject annotated EXCLUDED and
// ADMINISTERS_THE_WORKSPACE, every lint passes, TestExcludedOnlyForALeak
// passes because the reason is not the leak one, and the inventory regenerates
// clean. Only this test objects, and what it is objecting to is the live
// regression coming back — an MCP session unable to name a project or an
// instance, and so unable to reach a database at all.
func TestTheLeakingReadsAreServed(t *testing.T) {
	t.Parallel()
	class := map[string]v1pb.MCPMethodClass{}
	for _, row := range mcpClassificationsFromDescriptors(t) {
		class[row.procedure] = row.class
	}
	for _, procedure := range []string{
		v1connect.ProjectServiceGetProjectProcedure,
		v1connect.ProjectServiceListProjectsProcedure,
		v1connect.ProjectServiceBatchGetProjectsProcedure,
		v1connect.ProjectServiceSearchProjectsProcedure,
		v1connect.InstanceServiceGetInstanceProcedure,
		v1connect.InstanceServiceListInstancesProcedure,
		v1connect.InstanceRoleServiceListInstanceRolesProcedure,
		v1connect.UserServiceGetCurrentUserProcedure,
	} {
		require.Equal(t, v1pb.MCPMethodClass_READ, class[procedure],
			"%s was excluded only for a leak that is now redacted; a read-only session needs it to reach a database at all", procedure)
	}

	// The reads that stay out, and why they are a different question. Identity
	// and credential administration is a scope decision, not a defect, so
	// redacting a leak does not touch it — GetUser and BatchGetUsers read other
	// people's accounts, and ListQueryHistories reads other people's SQL.
	// convertToUser was fixed for all of them regardless, because the leak was
	// live for human callers on GetUser too.
	for _, procedure := range []string{
		v1connect.UserServiceGetUserProcedure,
		v1connect.UserServiceBatchGetUsersProcedure,
		v1connect.UserServiceListUsersProcedure,
		v1connect.QueryHistoryServiceListQueryHistoriesProcedure,
		v1connect.SQLServiceListQueryHistoriesProcedure,
		v1connect.SQLServiceAdminExecuteProcedure,
		v1connect.ProjectServiceTestWebhookProcedure,
	} {
		require.Equal(t, v1pb.MCPMethodClass_EXCLUDED, class[procedure],
			"%s is excluded for what it does, which no redaction changes", procedure)
	}
}

// TestTheApprovalReadsAreServed refuses what the inventory only records: the
// inventory is regenerated from the annotations, so moving one of these reads
// out of READ would pass with a rewritten inventory.
func TestTheApprovalReadsAreServed(t *testing.T) {
	t.Parallel()
	class := map[string]v1pb.MCPMethodClass{}
	for _, row := range mcpClassificationsFromDescriptors(t) {
		class[row.procedure] = row.class
	}
	for _, procedure := range []string{
		v1connect.ProjectServiceGetIamPolicyProcedure,
		v1connect.WorkspaceServiceGetIamPolicyProcedure,
		v1connect.GroupServiceGetGroupProcedure,
		v1connect.GroupServiceListGroupsProcedure,
		v1connect.GroupServiceSearchGroupsProcedure,
		v1connect.GroupServiceBatchGetGroupsProcedure,
		v1connect.RoleServiceGetRoleProcedure,
		v1connect.RoleServiceListRolesProcedure,
		v1connect.OrgPolicyServiceGetPolicyProcedure,
		v1connect.OrgPolicyServiceListPoliciesProcedure,
		v1connect.AccessGrantServiceGetAccessGrantProcedure,
		v1connect.AccessGrantServiceListAccessGrantsProcedure,
		v1connect.SettingServiceGetSettingProcedure,
	} {
		require.Equal(t, v1pb.MCPMethodClass_READ, class[procedure],
			"%s must be READ: an agent working for a user has to name who approves, see the masking rules and exemptions, and see pending access requests (BYT-9292)", procedure)
	}
	require.Equal(t, v1pb.MCPMethodClass_EXCLUDED, class[v1connect.SettingServiceListSettingsProcedure],
		"ListSettings returns every setting, past the per-name rule GetSetting is held to and without stripping the masking salt")
}

// TestMCPGateServesOnlyTheReadableSettings walks every setting name the API
// knows, so a setting added later is refused until someone decides otherwise.
func TestMCPGateServesOnlyTheReadableSettings(t *testing.T) {
	readable := []v1pb.Setting_SettingName{
		v1pb.Setting_WORKSPACE_APPROVAL, v1pb.Setting_ENVIRONMENT, v1pb.Setting_SEMANTIC_TYPES, v1pb.Setting_DATA_CLASSIFICATION,
	}
	for _, setting := range v1pb.Setting_SettingName_value {
		require.Equal(t, slices.Contains(readable, v1pb.Setting_SettingName(setting)), auth.MCPCanReadSetting(v1pb.Setting_SettingName(setting)),
			"the settings an MCP session reads are a decision, recorded here as well as in auth")
	}
	read := classContext(v1pb.MCPMethodClass_READ)
	get := func(name string) connect.AnyRequest {
		return connect.NewRequest(&v1pb.GetSettingRequest{Name: name})
	}
	requireRefused := func(t *testing.T, got mcpGateResult, name string) {
		t.Helper()
		require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(got.err), name)
		require.False(t, got.dispatched, name)
		require.True(t, got.auditMarked, name)
		require.Contains(t, got.err.Error(), fmt.Sprintf("%q", name), "the denial must name the setting it refused")
		require.Contains(t, got.err.Error(), "settings/WORKSPACE_APPROVAL, settings/ENVIRONMENT, settings/SEMANTIC_TYPES, settings/DATA_CLASSIFICATION",
			"the denial must name the settings that can be read")
		require.Contains(t, got.err.Error(), "Bytebase console")
	}

	for ceilingName, ceiling := range map[string]mcpGateStore{"read-only": readOnlyCeiling(), "read-write": readWriteCeiling()} {
		t.Run(ceilingName, func(t *testing.T) {
			for value, name := range v1pb.Setting_SettingName_name {
				got := invokeMCPGate(t, ceiling, read, v1connect.SettingServiceGetSettingProcedure, get(common.SettingNamePrefix+name))
				if slices.Contains(readable, v1pb.Setting_SettingName(value)) {
					require.NoError(t, got.err, name)
					require.True(t, got.dispatched, name)
					continue
				}
				requireRefused(t, got, common.SettingNamePrefix+name)
			}
			for _, name := range []string{"", "settings/", "settings/environment", "ENVIRONMENT", "settings/ENVIRONMENT/x", "workspaces/w/settings/ENVIRONMENT"} {
				requireRefused(t, invokeMCPGate(t, ceiling, read, v1connect.SettingServiceGetSettingProcedure, get(name)), name)
			}
		})
	}
}

func TestTheJourneyOneWritesAreServed(t *testing.T) {
	t.Parallel()
	class := map[string]v1pb.MCPMethodClass{}
	for _, row := range mcpClassificationsFromDescriptors(t) {
		class[row.procedure] = row.class
	}
	require.Equal(t, v1pb.MCPMethodClass_WRITE, class[v1connect.AccessGrantServiceRevokeAccessGrantProcedure],
		"an agent that requested access must be able to revoke the grant once the work is done (BYT-9292)")
	require.Equal(t, v1pb.MCPMethodClass_WRITE, class[v1connect.ProjectServiceUpdateProjectProcedure],
		"an agent must be able to turn just-in-time access on, through set_just_in_time_access (BYT-9292)")
	require.Equal(t, v1pb.MCPMethodClass_WRITE, class[v1connect.OrgPolicyServiceUpdatePolicyProcedure],
		"an agent must be able to grant and revoke a masking exemption, through the exemption tools (BYT-9292)")
	for _, procedure := range []string{v1connect.OrgPolicyServiceCreatePolicyProcedure, v1connect.OrgPolicyServiceDeletePolicyProcedure} {
		require.Equal(t, v1pb.MCPMethodClass_EXCLUDED, class[procedure],
			"%s stays EXCLUDED: the exemption tools create the first policy through UpdatePolicy's allow_missing and write an empty list for the last entry", procedure)
	}
}

func TestMCPGateServesAProjectUpdateOnlyWithItsConfirmation(t *testing.T) {
	const project = "projects/p"
	write := classContext(v1pb.MCPMethodClass_WRITE)
	procedure := v1connect.ProjectServiceUpdateProjectProcedure
	request := func(name string) connect.AnyRequest {
		return connect.NewRequest(&v1pb.UpdateProjectRequest{
			Project:    &v1pb.Project{Name: name, AllowJustInTimeAccess: true},
			UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"allow_just_in_time_access"}},
		})
	}
	confirmed := func(procedure, name string) context.Context {
		return auth.WithMCPConfirmedDecision(context.Background(), auth.MCPConfirmedDecision{Procedure: procedure, Resource: name})
	}

	t.Run("an unconfirmed request, as call_api sends it, is refused", func(t *testing.T) {
		got := invokeMCPGate(t, readWriteCeiling(), write, procedure, request(project))
		require.Error(t, got.err)
		require.False(t, got.dispatched)
		require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(got.err))
		require.Contains(t, got.err.Error(), "set_just_in_time_access", "the denial must name the path that can confirm")
		require.Contains(t, got.err.Error(), "Bytebase console", "the denial must name where the other settings change")
		require.True(t, got.auditMarked)
	})

	t.Run("the confirmed request is served", func(t *testing.T) {
		got := invokeMCPGateFrom(confirmed(procedure, project), t, readWriteCeiling(), write, procedure, request(project))
		require.NoError(t, got.err)
		require.True(t, got.dispatched)
	})

	t.Run("a confirmation for another project is refused", func(t *testing.T) {
		got := invokeMCPGateFrom(confirmed(procedure, "projects/q"), t, readWriteCeiling(), write, procedure, request(project))
		require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(got.err))
		require.False(t, got.dispatched)
	})

	t.Run("a confirmation for another procedure is refused", func(t *testing.T) {
		got := invokeMCPGateFrom(confirmed(v1connect.IssueServiceApproveIssueProcedure, project), t, readWriteCeiling(), write, procedure, request(project))
		require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(got.err))
		require.False(t, got.dispatched)
	})

	t.Run("a confirmed request is still held to the ceiling", func(t *testing.T) {
		got := invokeMCPGateFrom(confirmed(procedure, project), t, readOnlyCeiling(), write, procedure, request(project))
		require.Error(t, got.err)
		require.False(t, got.dispatched)
	})
}

func TestMCPGateServesAPolicyUpdateOnlyWithItsConfirmation(t *testing.T) {
	const policy = "projects/p/policies/masking_exemption"
	write := classContext(v1pb.MCPMethodClass_WRITE)
	procedure := v1connect.OrgPolicyServiceUpdatePolicyProcedure
	request := func(name string) connect.AnyRequest {
		return connect.NewRequest(&v1pb.UpdatePolicyRequest{
			Policy: &v1pb.Policy{
				Name:   name,
				Type:   v1pb.PolicyType_MASKING_EXEMPTION,
				Policy: &v1pb.Policy_MaskingExemptionPolicy{MaskingExemptionPolicy: &v1pb.MaskingExemptionPolicy{}},
			},
			UpdateMask:   &fieldmaskpb.FieldMask{Paths: []string{"masking_exemption_policy"}},
			AllowMissing: true,
		})
	}
	confirmed := func(procedure, name string) context.Context {
		return auth.WithMCPConfirmedDecision(context.Background(), auth.MCPConfirmedDecision{Procedure: procedure, Resource: name})
	}

	t.Run("an unconfirmed request, as call_api sends it, is refused", func(t *testing.T) {
		got := invokeMCPGate(t, readWriteCeiling(), write, procedure, request(policy))
		require.Error(t, got.err)
		require.False(t, got.dispatched)
		require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(got.err))
		require.Contains(t, got.err.Error(), "grant_masking_exemption", "the denial must name the paths that can confirm")
		require.Contains(t, got.err.Error(), "Bytebase console", "the denial must name where other policies change")
		require.True(t, got.auditMarked)
	})

	t.Run("the confirmed request is served", func(t *testing.T) {
		got := invokeMCPGateFrom(confirmed(procedure, policy), t, readWriteCeiling(), write, procedure, request(policy))
		require.NoError(t, got.err)
		require.True(t, got.dispatched)
	})

	t.Run("a confirmation for another policy is refused", func(t *testing.T) {
		got := invokeMCPGateFrom(confirmed(procedure, "projects/q/policies/masking_exemption"), t, readWriteCeiling(), write, procedure, request(policy))
		require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(got.err))
		require.False(t, got.dispatched)
	})

	t.Run("a confirmation for another procedure is refused", func(t *testing.T) {
		got := invokeMCPGateFrom(confirmed(v1connect.ProjectServiceUpdateProjectProcedure, policy), t, readWriteCeiling(), write, procedure, request(policy))
		require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(got.err))
		require.False(t, got.dispatched)
	})

	t.Run("a confirmed request is still held to the ceiling", func(t *testing.T) {
		got := invokeMCPGateFrom(confirmed(procedure, policy), t, readOnlyCeiling(), write, procedure, request(policy))
		require.Error(t, got.err)
		require.False(t, got.dispatched)
	})
}

func TestMCPGateServesASettingUpdateOnlyWithItsConfirmation(t *testing.T) {
	const approval = "settings/WORKSPACE_APPROVAL"
	write := classContext(v1pb.MCPMethodClass_WRITE)
	procedure := v1connect.SettingServiceUpdateSettingProcedure
	request := func(name string) connect.AnyRequest {
		return connect.NewRequest(&v1pb.UpdateSettingRequest{Setting: &v1pb.Setting{Name: name}})
	}
	confirmed := func(procedure, name string) context.Context {
		return auth.WithMCPConfirmedDecision(context.Background(), auth.MCPConfirmedDecision{Procedure: procedure, Resource: name})
	}

	t.Run("an unconfirmed request, as call_api sends it, is refused", func(t *testing.T) {
		got := invokeMCPGate(t, readWriteCeiling(), write, procedure, request(approval))
		require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(got.err))
		require.False(t, got.dispatched)
		require.Contains(t, got.err.Error(), "administer_workspace", "the denial must name the tool that can confirm")
		require.Contains(t, got.err.Error(), "Bytebase console", "the denial must name where other settings change")
		require.True(t, got.auditMarked)
	})

	t.Run("the confirmed request is served", func(t *testing.T) {
		got := invokeMCPGateFrom(confirmed(procedure, approval), t, readWriteCeiling(), write, procedure, request(approval))
		require.NoError(t, got.err)
		require.True(t, got.dispatched)
	})

	t.Run("a confirmation for another setting is refused", func(t *testing.T) {
		got := invokeMCPGateFrom(confirmed(procedure, approval), t, readWriteCeiling(), write, procedure, request("settings/MCP"))
		require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(got.err))
		require.False(t, got.dispatched)
	})

	t.Run("a confirmation for another procedure is refused", func(t *testing.T) {
		got := invokeMCPGateFrom(confirmed(v1connect.OrgPolicyServiceUpdatePolicyProcedure, approval), t, readWriteCeiling(), write, procedure, request(approval))
		require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(got.err))
		require.False(t, got.dispatched)
	})

	t.Run("a confirmed request is still held to the ceiling", func(t *testing.T) {
		got := invokeMCPGateFrom(confirmed(procedure, approval), t, readOnlyCeiling(), write, procedure, request(approval))
		require.Error(t, got.err)
		require.False(t, got.dispatched)
	})
}

func TestMCPGateServesAnInstanceCreationOnlyWithItsConfirmation(t *testing.T) {
	const instance = "projects/hr/instances/hr-staging"
	write := classContext(v1pb.MCPMethodClass_WRITE)
	procedure := v1connect.InstanceServiceCreateInstanceProcedure
	request := func(parent *string, instanceID string) connect.AnyRequest {
		return connect.NewRequest(&v1pb.CreateInstanceRequest{Parent: parent, InstanceId: instanceID, Instance: &v1pb.Instance{}})
	}
	confirmed := func(procedure, name string) context.Context {
		return auth.WithMCPConfirmedDecision(context.Background(), auth.MCPConfirmedDecision{Procedure: procedure, Resource: name})
	}

	t.Run("an unconfirmed request, as call_api sends it, is refused", func(t *testing.T) {
		got := invokeMCPGate(t, readWriteCeiling(), write, procedure, request(new("projects/hr"), "hr-staging"))
		require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(got.err))
		require.False(t, got.dispatched)
		require.Contains(t, got.err.Error(), "administer_workspace", "the denial must name the tool that can confirm")
		require.Contains(t, got.err.Error(), "Bytebase console", "the denial must name where other instances are added")
		require.True(t, got.auditMarked)
	})

	t.Run("the confirmed request is served", func(t *testing.T) {
		got := invokeMCPGateFrom(confirmed(procedure, instance), t, readWriteCeiling(), write, procedure, request(new("projects/hr"), "hr-staging"))
		require.NoError(t, got.err)
		require.True(t, got.dispatched)
	})

	for name, refused := range map[string]connect.AnyRequest{
		"a confirmation for another instance ID is refused":              request(new("projects/hr"), "hr-prod"),
		"a confirmation for another project is refused":                  request(new("projects/finance"), "hr-staging"),
		"a workspace instance with the confirmed ID is refused":          request(nil, "hr-staging"),
		"a parent that names no project matches no confirmation, either": request(new("hr"), "hr-staging"),
	} {
		t.Run(name, func(t *testing.T) {
			got := invokeMCPGateFrom(confirmed(procedure, instance), t, readWriteCeiling(), write, procedure, refused)
			require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(got.err))
			require.False(t, got.dispatched)
		})
	}

	t.Run("a confirmation for another procedure is refused", func(t *testing.T) {
		got := invokeMCPGateFrom(confirmed(v1connect.SettingServiceUpdateSettingProcedure, instance), t, readWriteCeiling(), write, procedure, request(new("projects/hr"), "hr-staging"))
		require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(got.err))
		require.False(t, got.dispatched)
	})

	t.Run("a confirmed request is still held to the ceiling", func(t *testing.T) {
		got := invokeMCPGateFrom(confirmed(procedure, instance), t, readOnlyCeiling(), write, procedure, request(new("projects/hr"), "hr-staging"))
		require.Error(t, got.err)
		require.False(t, got.dispatched)
	})
}

func TestMCPGateServesAnIdentityCreationOnlyWithItsConfirmation(t *testing.T) {
	const identity = "workloadIdentities/hr-ci@hr.workload.bytebase.com"
	write := classContext(v1pb.MCPMethodClass_WRITE)
	procedure := v1connect.WorkloadIdentityServiceCreateWorkloadIdentityProcedure
	request := func(parent, id string) connect.AnyRequest {
		return connect.NewRequest(&v1pb.CreateWorkloadIdentityRequest{Parent: parent, WorkloadIdentityId: id, WorkloadIdentity: &v1pb.WorkloadIdentity{}})
	}
	confirmed := func(procedure, name string) context.Context {
		return auth.WithMCPConfirmedDecision(context.Background(), auth.MCPConfirmedDecision{Procedure: procedure, Resource: name})
	}

	t.Run("an unconfirmed request, as call_api sends it, is refused", func(t *testing.T) {
		got := invokeMCPGate(t, readWriteCeiling(), write, procedure, request("projects/hr", "hr-ci"))
		require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(got.err))
		require.False(t, got.dispatched)
		require.Contains(t, got.err.Error(), "administer_workspace", "the denial must name the tool that can confirm")
		require.Contains(t, got.err.Error(), "Bytebase console", "the denial must name where other identities are created")
		require.True(t, got.auditMarked)
	})

	t.Run("the confirmed request is served", func(t *testing.T) {
		got := invokeMCPGateFrom(confirmed(procedure, identity), t, readWriteCeiling(), write, procedure, request("projects/hr", "hr-ci"))
		require.NoError(t, got.err)
		require.True(t, got.dispatched)
	})

	for name, refused := range map[string]connect.AnyRequest{
		"a confirmation for another identity ID is refused":      request("projects/hr", "finance-ci"),
		"a confirmation for another project is refused":          request("projects/finance", "hr-ci"),
		"a workspace identity with the confirmed ID is refused":  request("workspaces/ws-test", "hr-ci"),
		"a parent that names no project matches no confirmation": request("hr", "hr-ci"),
		"an empty identity ID matches no confirmation":           request("projects/hr", ""),
	} {
		t.Run(name, func(t *testing.T) {
			got := invokeMCPGateFrom(confirmed(procedure, identity), t, readWriteCeiling(), write, procedure, refused)
			require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(got.err))
			require.False(t, got.dispatched)
		})
	}

	t.Run("a confirmation naming the parent is refused", func(t *testing.T) {
		got := invokeMCPGateFrom(confirmed(procedure, "projects/hr"), t, readWriteCeiling(), write, procedure, request("projects/hr", "hr-ci"))
		require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(got.err))
		require.False(t, got.dispatched)
	})

	t.Run("a confirmation for another procedure is refused", func(t *testing.T) {
		got := invokeMCPGateFrom(confirmed(v1connect.ProjectServiceSetIamPolicyProcedure, identity), t, readWriteCeiling(), write, procedure, request("projects/hr", "hr-ci"))
		require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(got.err))
		require.False(t, got.dispatched)
	})

	t.Run("a confirmed request is still held to the ceiling", func(t *testing.T) {
		got := invokeMCPGateFrom(confirmed(procedure, identity), t, readOnlyCeiling(), write, procedure, request("projects/hr", "hr-ci"))
		require.Error(t, got.err)
		require.False(t, got.dispatched)
	})
}

func TestMCPGateServesARoleGrantOnlyWithItsConfirmation(t *testing.T) {
	write := classContext(v1pb.MCPMethodClass_WRITE)
	procedure := v1connect.ProjectServiceSetIamPolicyProcedure
	request := func(resource string) connect.AnyRequest {
		return connect.NewRequest(&v1pb.SetIamPolicyRequest{Resource: resource, Policy: &v1pb.IamPolicy{}})
	}
	confirmed := func(procedure, name string) context.Context {
		return auth.WithMCPConfirmedDecision(context.Background(), auth.MCPConfirmedDecision{Procedure: procedure, Resource: name})
	}

	t.Run("an unconfirmed request, as call_api sends it, is refused", func(t *testing.T) {
		got := invokeMCPGate(t, readWriteCeiling(), write, procedure, request("projects/hr"))
		require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(got.err))
		require.False(t, got.dispatched)
		require.Contains(t, got.err.Error(), "IAM policy changes over MCP only when administer_workspace grants a workload identity it creates its role")
		require.Contains(t, got.err.Error(), "Change other members, roles and conditions signed in to the Bytebase console")
		require.True(t, got.auditMarked)
	})

	t.Run("the confirmed request is served", func(t *testing.T) {
		got := invokeMCPGateFrom(confirmed(procedure, "projects/hr"), t, readWriteCeiling(), write, procedure, request("projects/hr"))
		require.NoError(t, got.err)
		require.True(t, got.dispatched)
	})

	t.Run("a confirmation for another project is refused", func(t *testing.T) {
		got := invokeMCPGateFrom(confirmed(procedure, "projects/hr"), t, readWriteCeiling(), write, procedure, request("projects/finance"))
		require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(got.err))
		require.False(t, got.dispatched)
	})

	t.Run("a confirmation for the identity's create is refused", func(t *testing.T) {
		got := invokeMCPGateFrom(confirmed(v1connect.WorkloadIdentityServiceCreateWorkloadIdentityProcedure, "projects/hr"), t, readWriteCeiling(), write, procedure, request("projects/hr"))
		require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(got.err))
		require.False(t, got.dispatched)
	})

	t.Run("a confirmed request is still held to the ceiling", func(t *testing.T) {
		got := invokeMCPGateFrom(confirmed(procedure, "projects/hr"), t, readOnlyCeiling(), write, procedure, request("projects/hr"))
		require.Error(t, got.err)
		require.False(t, got.dispatched)
	})
}

// TestDeprecatedSQLServiceAliasesMatchTheirCanonicalMethod pins the three
// query-history RPCs that SQLService still carries as deprecated aliases of
// QueryHistoryService. They have no HTTP binding, but the MCP surface indexes
// every POST path in its generated spec (mcp/openapi_index.go), so call_api
// resolves them by operation ID. An alias classified more permissively than the
// method it forwards to is a straight bypass of that method's classification.
func TestDeprecatedSQLServiceAliasesMatchTheirCanonicalMethod(t *testing.T) {
	t.Parallel()
	class := map[string]v1pb.MCPMethodClass{}
	for _, row := range mcpClassificationsFromDescriptors(t) {
		class[row.procedure] = row.class
	}
	for alias, canonical := range map[string]string{
		v1connect.SQLServiceListQueryHistoriesProcedure:   v1connect.QueryHistoryServiceListQueryHistoriesProcedure,
		v1connect.SQLServiceGetQueryHistoryProcedure:      v1connect.QueryHistoryServiceGetQueryHistoryProcedure,
		v1connect.SQLServiceSearchQueryHistoriesProcedure: v1connect.QueryHistoryServiceSearchQueryHistoriesProcedure,
	} {
		require.Equal(t, class[canonical], class[alias],
			"%s is a deprecated alias of %s and must not be reachable where the canonical method is not", alias, canonical)
	}
}

// mcpInventoryPath holds a rendering of the annotations, committed so a
// reviewer can read the whole classification as one table instead of across
// thirty proto files. It is a rendering and not the source of truth: the
// annotations are, this file is regenerated from them, and nothing reads it at
// runtime.
const mcpInventoryPath = "testdata/mcp_method_classification.md"

const mcpInventoryRegenerate = "MCP_INVENTORY=write go test ./backend/api/v1/ -run TestMCPClassificationInventory"

func renderMCPInventory(rows []mcpClassification) string {
	var b strings.Builder
	b.WriteString("# MCP method classification\n\n")
	b.WriteString("Rendered from the `bytebase.v1.mcp_method_class` and `mcp_denial_reason`\n")
	b.WriteString("annotations on the v1 RPCs. The annotations are the source of\n")
	b.WriteString("truth; this file is a reviewable view of them and nothing reads it at runtime.\n\n")
	b.WriteString("Regenerate with:\n\n```\n" + mcpInventoryRegenerate + "\n```\n\n")
	b.WriteString("Every class is enforced by the MCP gate. READ and WRITE are the serving classes a\n")
	b.WriteString("workspace's MCP capability ceiling selects between; EXCLUDED and FORBIDDEN are\n")
	b.WriteString("served by no ceiling.\n\n")

	counts := map[v1pb.MCPMethodClass]int{}
	for _, row := range rows {
		counts[row.class]++
	}
	b.WriteString("| Class | Methods | Meaning |\n|---|---|---|\n")
	for _, line := range []struct {
		class   v1pb.MCPMethodClass
		meaning string
	}{
		{v1pb.MCPMethodClass_READ, "served to a read-only session and above"},
		{v1pb.MCPMethodClass_WRITE, "served to a read-write session only"},
		{v1pb.MCPMethodClass_EXCLUDED, "served by no ceiling this phase ships"},
		{v1pb.MCPMethodClass_FORBIDDEN, "never served, whatever the ceiling"},
		{v1pb.MCPMethodClass_MCP_METHOD_CLASS_UNSPECIFIED, "unclassified — CI rejects this, and the gate refuses it"},
	} {
		fmt.Fprintf(&b, "| %v | %d | %s |\n", line.class, counts[line.class], line.meaning)
	}
	fmt.Fprintf(&b, "| **total** | **%d** | |\n\n", len(rows))

	b.WriteString("| Method | Class | Reason | Permission |\n|---|---|---|---|\n")
	for _, row := range rows {
		reason := ""
		if row.reason != v1pb.MCPDenialReason_MCP_DENIAL_REASON_UNSPECIFIED {
			reason = row.reason.String()
		}
		permission := row.permission
		if permission == "" {
			permission = "—"
		}
		if reason == "" {
			reason = "—"
		}
		fmt.Fprintf(&b, "| %s | %v | %s | %s |\n",
			strings.TrimPrefix(row.procedure, "/bytebase.v1."), row.class, reason, permission)
	}
	return b.String()
}

// TestMCPClassificationInventory keeps the committed rendering in step with the
// annotations. It fails on a stale file rather than regenerating silently, so a
// classification change shows up in the diff a reviewer reads.
func TestMCPClassificationInventory(t *testing.T) {
	t.Parallel()
	rendered := renderMCPInventory(mcpClassificationsFromDescriptors(t))
	if os.Getenv("MCP_INVENTORY") == "write" {
		require.NoError(t, os.WriteFile(mcpInventoryPath, []byte(rendered), 0o600))
		return
	}
	committed, err := os.ReadFile(mcpInventoryPath)
	require.NoError(t, err)
	require.Equal(t, string(committed), rendered, "the inventory is stale; regenerate with: %s", mcpInventoryRegenerate)
}

// --- the gate ---

// mcpGateStore stands in for the workspace's stored ceiling, so the rule can be
// exercised without a database. The end-to-end path exists too, in
// backend/tests, now that a READ_ONLY ceiling admits a connection.
type mcpGateStore struct {
	ceiling storepb.MCPSetting_Capability
	// setting is the whole stored setting, for a test that needs more than a ceiling.
	setting *storepb.MCPSetting
	err     error
}

func (s mcpGateStore) GetMCPSettings(context.Context, string) (*storepb.MCPSetting, error) {
	if s.err != nil {
		return nil, s.err
	}
	if s.setting != nil {
		return s.setting, nil
	}
	return &storepb.MCPSetting{Capability: s.ceiling}, nil
}

func readWriteCeiling() mcpGateStore {
	return mcpGateStore{ceiling: storepb.MCPSetting_READ_WRITE}
}

func readOnlyCeiling() mcpGateStore {
	return mcpGateStore{ceiling: storepb.MCPSetting_READ_ONLY}
}

type mcpGateResult struct {
	dispatched  bool
	auditMarked bool
	err         error
	// dispatchedCtx is the context the handler was called with, so a test can
	// assert what the gate stamped on the way in.
	dispatchedCtx context.Context
}

// invokeMCPGate runs one request through the gate alone. auditMarked is what
// the audit interceptor reads when the request comes back out; standing in for
// it here keeps the class rules provable without a database, and
// TestMCPGateRefusalIsStreamedWithoutAnAuditAnnotation proves the real
// interceptor honors the mark.
func invokeMCPGate(t *testing.T, stores mcpSettingsReader, authCtx *common.AuthContext, procedure string, req connect.AnyRequest) mcpGateResult {
	t.Helper()
	return invokeMCPGateFrom(context.Background(), t, stores, authCtx, procedure, req)
}

// invokeMCPGateFrom is invokeMCPGate on a caller-supplied context, for the
// requests whose verdict turns on what the MCP server attached to it.
func invokeMCPGateFrom(ctx context.Context, t *testing.T, stores mcpSettingsReader, authCtx *common.AuthContext, procedure string, req connect.AnyRequest) mcpGateResult {
	t.Helper()
	out := mcpGateResult{}
	next := func(ctx context.Context, _ connect.AnyRequest) (connect.AnyResponse, error) {
		out.dispatched = true
		out.dispatchedCtx = ctx
		return connect.NewResponse(&v1pb.User{}), nil
	}
	if authCtx != nil {
		ctx = context.WithValue(ctx, common.AuthContextKey, authCtx)
	}
	ctx = context.WithValue(ctx, common.WorkspaceIDContextKey, auditTestWorkspace)
	ctx = common.WithSetPermissionDenied(ctx, func() { out.auditMarked = true })
	_, out.err = NewInternalMCPGateInterceptor(stores).WrapUnary(next)(ctx,
		&specRequest{AnyRequest: req, procedure: procedure})
	return out
}

func classContext(class v1pb.MCPMethodClass) *common.AuthContext {
	return &common.AuthContext{MCPMethodClass: class}
}

// TestMCPGateRefusesTheDeniedClasses walks every method the annotations refuse
// outright and proves the gate refuses it under the most permissive ceiling
// there is.
func TestMCPGateRefusesTheDeniedClasses(t *testing.T) {
	for _, row := range mcpClassificationsFromDescriptors(t) {
		if row.class != v1pb.MCPMethodClass_FORBIDDEN && row.class != v1pb.MCPMethodClass_EXCLUDED {
			continue
		}
		wantReason := auth.MCPDenialReasons()[row.reason].Sentence
		t.Run(row.procedure, func(t *testing.T) {
			got := invokeMCPGate(t, readWriteCeiling(), &common.AuthContext{
				MCPMethodClass:  row.class,
				MCPDenialReason: row.reason,
			}, row.procedure, connect.NewRequest(&v1pb.GetUserRequest{}))

			require.Error(t, got.err, "a %v method must never reach its handler", row.class)
			require.False(t, got.dispatched, "the denial must land before dispatch, so no handler side effect can")
			require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(got.err))
			require.Contains(t, got.err.Error(), row.procedure, "the message must name the method the agent called")
			require.NotEmpty(t, wantReason, "every refused method's reason must have wording")
			require.Contains(t, got.err.Error(), wantReason, "the message must name why, so the agent can act on it")
			require.True(t, got.auditMarked, "every denial is an audited outcome")
		})
	}
}

// TestExcludedForRedrawingAGovernanceBoundary pins which methods carry
// REDRAWS_GOVERNANCE_BOUNDARY: membership is a decision, recorded here as well as
// on the annotation. TestMCPGateRefusesTheDeniedClasses proves the gate refuses
// each of them.
func TestExcludedForRedrawingAGovernanceBoundary(t *testing.T) {
	t.Parallel()
	var got []string
	for _, row := range mcpClassificationsFromDescriptors(t) {
		if row.reason == v1pb.MCPDenialReason_REDRAWS_GOVERNANCE_BOUNDARY {
			got = append(got, row.procedure)
		}
	}
	require.ElementsMatch(t, []string{
		v1connect.DatabaseServiceUpdateDatabaseProcedure,
		v1connect.DatabaseServiceBatchUpdateDatabasesProcedure,
		v1connect.DatabaseGroupServiceCreateDatabaseGroupProcedure,
		v1connect.DatabaseGroupServiceUpdateDatabaseGroupProcedure,
		v1connect.DatabaseGroupServiceDeleteDatabaseGroupProcedure,
	}, got, "the methods refused for redrawing a governance boundary must be exactly these")
}

// TestMCPGateServesTheAdmittedClasses is the other half: under a read-write
// ceiling both serving classes reach their handler, and the gate grants
// nothing on its own — ACL runs after it, unchanged.
func TestMCPGateServesTheAdmittedClasses(t *testing.T) {
	for _, class := range []v1pb.MCPMethodClass{v1pb.MCPMethodClass_READ, v1pb.MCPMethodClass_WRITE} {
		t.Run(class.String(), func(t *testing.T) {
			got := invokeMCPGate(t, readWriteCeiling(), classContext(class),
				v1connect.DatabaseServiceGetDatabaseProcedure, connect.NewRequest(&v1pb.GetDatabaseRequest{}))
			require.NoError(t, got.err)
			require.True(t, got.dispatched)
			require.False(t, got.auditMarked)
		})
	}
}

// TestMCPGateUnderAReadOnlyCeiling is the ceiling half of the read-only rule:
// the same session that reaches a WRITE method under read-write is refused it
// under read-only, while its reads keep working. Unit-level so every class is
// covered cheaply; TestMCPReadOnlyCeilingRefusesAWrite (backend/tests) drives
// the same rule over a live session and a real database.
func TestMCPGateUnderAReadOnlyCeiling(t *testing.T) {
	t.Run("a READ method is served", func(t *testing.T) {
		got := invokeMCPGate(t, readOnlyCeiling(), classContext(v1pb.MCPMethodClass_READ),
			v1connect.DatabaseServiceGetDatabaseProcedure, connect.NewRequest(&v1pb.GetDatabaseRequest{}))
		require.NoError(t, got.err)
		require.True(t, got.dispatched)
	})

	t.Run("a WRITE method is refused, naming the ceiling and the way out", func(t *testing.T) {
		// A WRITE method with no request-shape rule of its own, so the refusal
		// can only be the ceiling's.
		got := invokeMCPGate(t, readOnlyCeiling(), classContext(v1pb.MCPMethodClass_WRITE),
			v1connect.SheetServiceCreateSheetProcedure, connect.NewRequest(&v1pb.CreateSheetRequest{}))
		require.Error(t, got.err)
		require.False(t, got.dispatched)
		require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(got.err))
		require.Contains(t, got.err.Error(), "READ_ONLY", "the denial must name the ceiling in force")
		require.Contains(t, got.err.Error(), "raise the MCP ceiling under "+auth.MCPCeilingLocation, "the denial must name the way out")
		require.True(t, got.auditMarked)
	})
}

// TestMCPGateUnderAReadOnlyGrant holds a connection approved as Read only to
// reads in a Read-write workspace, and leaves the workspace's setting as stored
// for every later reader, since it can carry limits the grant knows nothing of.
func TestMCPGateUnderAReadOnlyGrant(t *testing.T) {
	grantContext := func(class v1pb.MCPMethodClass, scope string) *common.AuthContext {
		return &common.AuthContext{MCPMethodClass: class, DelegatedGrant: &common.DelegatedGrant{Scope: scope}}
	}

	t.Run("a READ method is served, with the workspace's setting stamped unchanged", func(t *testing.T) {
		stored := &storepb.MCPSetting{Capability: storepb.MCPSetting_READ_WRITE}
		got := invokeMCPGate(t, mcpGateStore{ceiling: stored.Capability}, grantContext(v1pb.MCPMethodClass_READ, auth.MCPScopeReadOnly),
			v1connect.DatabaseServiceGetDatabaseProcedure, connect.NewRequest(&v1pb.GetDatabaseRequest{}))
		require.NoError(t, got.err)
		require.True(t, got.dispatched)
		settings, ok := mcpSettingsFromContext(got.dispatchedCtx)
		require.True(t, ok)
		require.True(t, proto.Equal(stored, settings), "the grant must not rewrite the workspace's setting: %v", settings)
	})

	t.Run("a WRITE method is refused, naming the connection and not the admin", func(t *testing.T) {
		got := invokeMCPGate(t, readWriteCeiling(), grantContext(v1pb.MCPMethodClass_WRITE, auth.MCPScopeReadOnly),
			v1connect.SheetServiceCreateSheetProcedure, connect.NewRequest(&v1pb.CreateSheetRequest{}))
		require.Error(t, got.err)
		require.False(t, got.dispatched)
		require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(got.err))
		require.Contains(t, got.err.Error(), "approved as Read only")
		require.Contains(t, got.err.Error(), auth.MCPGrantReadOnlyWayOut)
		require.NotContains(t, got.err.Error(), "raise the MCP ceiling")
		require.True(t, got.auditMarked)
	})

	t.Run("under a project limit, both limits hold", func(t *testing.T) {
		stored := store.NewMCPSetting(storepb.MCPSetting_READ_WRITE, []string{"allowed"}, true)
		write := invokeMCPGate(t, mcpGateStore{setting: stored}, grantContext(v1pb.MCPMethodClass_WRITE, auth.MCPScopeReadOnly),
			v1connect.SheetServiceCreateSheetProcedure, connect.NewRequest(&v1pb.CreateSheetRequest{}))
		require.False(t, write.dispatched)
		require.ErrorContains(t, write.err, "approved as Read only")

		read := invokeMCPGate(t, mcpGateStore{setting: stored}, grantContext(v1pb.MCPMethodClass_READ, auth.MCPScopeReadOnly),
			v1connect.SQLServiceQueryProcedure, connect.NewRequest(&v1pb.QueryRequest{}))
		require.NoError(t, read.err)
		clamped, err := mcpReadOnlyClampApplies(read.dispatchedCtx)
		require.NoError(t, err)
		require.True(t, clamped)
		settings, ok := mcpSettingsFromContext(read.dispatchedCtx)
		require.True(t, ok)
		projects, limited := store.MCPAllowedProjects(settings)
		require.True(t, limited)
		require.Equal(t, []string{"allowed"}, projects)

		told := actuatorMCPSetting(read.dispatchedCtx, nil, "ws-test")
		require.Equal(t, v1pb.MCPSetting_READ_ONLY, told.GetCapability())
		require.Equal(t, v1pb.MCPSetting_SELECTED_PROJECTS, told.GetProjectScope())
		require.Empty(t, told.GetAllowedProjects())
	})

	t.Run("a Read and write grant is served a WRITE method", func(t *testing.T) {
		got := invokeMCPGate(t, readWriteCeiling(), grantContext(v1pb.MCPMethodClass_WRITE, auth.MCPScopeReadWrite),
			v1connect.SheetServiceCreateSheetProcedure, connect.NewRequest(&v1pb.CreateSheetRequest{}))
		require.NoError(t, got.err)
		require.True(t, got.dispatched)
	})
}

// TestMCPGateFailsClosedOnTheCeiling covers the two states where the workspace
// has a ceiling the gate cannot act on. Both refuse: a policy that cannot be
// read is not a policy that permits.
func TestMCPGateFailsClosedOnTheCeiling(t *testing.T) {
	t.Run("a failed read refuses, as an outage rather than a verdict", func(t *testing.T) {
		got := invokeMCPGate(t, mcpGateStore{err: errors.New("db unreachable")},
			classContext(v1pb.MCPMethodClass_READ),
			v1connect.DatabaseServiceGetDatabaseProcedure, connect.NewRequest(&v1pb.GetDatabaseRequest{}))
		require.Error(t, got.err)
		require.False(t, got.dispatched, "an unknown policy never permits")
		require.Equal(t, connect.CodeUnavailable, connect.CodeOf(got.err),
			"a database blip is not an authorization decision about the caller, and a client must be able to retry it")
		require.NotContains(t, got.err.Error(), "db unreachable",
			"the agent gets the outcome, not the workspace's storage state")
		require.False(t, got.auditMarked,
			"the denial rows an operator filters on must be denials; an outage is not one")
	})

	t.Run("an unspecified stored value is a policy refusal", func(t *testing.T) {
		got := invokeMCPGate(t, mcpGateStore{ceiling: storepb.MCPSetting_CAPABILITY_UNSPECIFIED},
			classContext(v1pb.MCPMethodClass_READ),
			v1connect.DatabaseServiceGetDatabaseProcedure, connect.NewRequest(&v1pb.GetDatabaseRequest{}))
		require.Error(t, got.err)
		require.False(t, got.dispatched)
		require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(got.err))
		require.True(t, got.auditMarked)
	})

	t.Run("a DISABLED ceiling is an ordinary denial", func(t *testing.T) {
		// DISABLED refuses the connection, so this arm is not reachable end to
		// end — but the serving table carries an explicit empty list for it
		// precisely so that a ceiling which decided to serve nothing reads as a
		// denial rather than as the unknown-ceiling error, and that distinction
		// is only real if something exercises it.
		got := invokeMCPGate(t, mcpGateStore{ceiling: storepb.MCPSetting_DISABLED},
			classContext(v1pb.MCPMethodClass_READ),
			v1connect.DatabaseServiceGetDatabaseProcedure, connect.NewRequest(&v1pb.GetDatabaseRequest{}))
		require.Error(t, got.err)
		require.False(t, got.dispatched)
		require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(got.err))
		require.Contains(t, got.err.Error(), "serves no method",
			"an empty serving list is a mode that serves nothing, not a mode nobody decided about")
		require.NotContains(t, got.err.Error(), "not one this build serves")
		require.True(t, got.auditMarked)
	})

	t.Run("a stored ceiling this build does not serve refuses", func(t *testing.T) {
		// The reserved number 2, which was METADATA_ONLY before the tier was
		// dropped. It survives protojson as an unknown enum number, so unlike
		// an unknown NAME it reaches the gate intact — and no mode serves it.
		got := invokeMCPGate(t, mcpGateStore{ceiling: storepb.MCPSetting_Capability(2)},
			classContext(v1pb.MCPMethodClass_READ),
			v1connect.DatabaseServiceGetDatabaseProcedure, connect.NewRequest(&v1pb.GetDatabaseRequest{}))
		require.Error(t, got.err)
		require.False(t, got.dispatched)
		require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(got.err))
		require.True(t, got.auditMarked)
	})

	t.Run("no workspace on the request refuses", func(t *testing.T) {
		// The internal auth interceptor puts one on every request it admits, so
		// this is the reordered-chain case: a bug in this process rather than a
		// verdict about the caller or a passing outage.
		out := mcpGateResult{}
		next := func(_ context.Context, _ connect.AnyRequest) (connect.AnyResponse, error) {
			out.dispatched = true
			return connect.NewResponse(&v1pb.User{}), nil
		}
		ctx := context.WithValue(context.Background(), common.AuthContextKey, classContext(v1pb.MCPMethodClass_READ))
		_, err := NewInternalMCPGateInterceptor(readWriteCeiling()).WrapUnary(next)(ctx, &specRequest{
			AnyRequest: connect.NewRequest(&v1pb.GetDatabaseRequest{}),
			procedure:  v1connect.DatabaseServiceGetDatabaseProcedure,
		})
		require.Error(t, err)
		require.False(t, out.dispatched)
		require.Equal(t, connect.CodeInternal, connect.CodeOf(err))
	})
}

// TestMCPGateFailsClosedOnAnUnclassifiedMethod pins the arm CI is supposed to
// make unreachable. A new RPC arrives unannotated, which is UNSPECIFIED; the
// lint fails the build on one, and if a build ever ships past that, the method
// is refused rather than served.
func TestMCPGateFailsClosedOnAnUnclassifiedMethod(t *testing.T) {
	t.Parallel()
	got := invokeMCPGate(t, readWriteCeiling(), classContext(v1pb.MCPMethodClass_MCP_METHOD_CLASS_UNSPECIFIED),
		"/bytebase.v1.NewService/NewMethod", connect.NewRequest(&v1pb.GetUserRequest{}))
	require.Error(t, got.err)
	require.False(t, got.dispatched)
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(got.err))
	require.Contains(t, got.err.Error(), "carries no MCP classification")
	require.True(t, got.auditMarked)
}

// TestMCPGateFallsBackToGenericWording pins that a refusal whose reason this
// build does not recognize still refuses. The class denies; the reason table
// only supplies a better sentence. This is the rolling-upgrade case, on both
// refused classes.
func TestMCPGateFallsBackToGenericWording(t *testing.T) {
	t.Run("forbidden", func(t *testing.T) {
		got := invokeMCPGate(t, readWriteCeiling(), &common.AuthContext{
			MCPMethodClass:  v1pb.MCPMethodClass_FORBIDDEN,
			MCPDenialReason: v1pb.MCPDenialReason(9999),
		}, v1connect.AuthServiceLoginProcedure, connect.NewRequest(&v1pb.LoginRequest{}))
		require.Error(t, got.err)
		require.False(t, got.dispatched)
		require.Contains(t, got.err.Error(), "it is not reachable by an AI agent session")
	})

	t.Run("excluded", func(t *testing.T) {
		got := invokeMCPGate(t, readWriteCeiling(), &common.AuthContext{
			MCPMethodClass:  v1pb.MCPMethodClass_EXCLUDED,
			MCPDenialReason: v1pb.MCPDenialReason(9999),
		}, v1connect.UserServiceListUsersProcedure, connect.NewRequest(&v1pb.ListUsersRequest{}))
		require.Error(t, got.err)
		require.False(t, got.dispatched)
		require.Contains(t, got.err.Error(), "no MCP mode this release ships serves it")
	})
}

// TestMCPGateFailsClosedWithoutAnAuthContext pins that the gate does not guess.
func TestMCPGateFailsClosedWithoutAnAuthContext(t *testing.T) {
	t.Parallel()
	got := invokeMCPGate(t, readWriteCeiling(), nil,
		v1connect.AuthServiceLoginProcedure, connect.NewRequest(&v1pb.LoginRequest{}))
	require.Error(t, got.err, "without a resolved classification the interceptor must not guess")
	require.False(t, got.dispatched)
	require.Equal(t, connect.CodeInternal, connect.CodeOf(got.err))
}

// TestMCPGateRefusesGrantIssues pins the gate's issue-type allow-list for
// CreateIssue and the way out each refusal names.
func TestMCPGateRefusesGrantIssues(t *testing.T) {
	write := classContext(v1pb.MCPMethodClass_WRITE)

	t.Run("an ordinary change issue is served", func(t *testing.T) {
		got := invokeMCPGate(t, readWriteCeiling(), write, v1connect.IssueServiceCreateIssueProcedure,
			connect.NewRequest(&v1pb.CreateIssueRequest{
				Parent: "projects/p",
				Issue:  &v1pb.Issue{Type: v1pb.Issue_DATABASE_CHANGE, Plan: "projects/p/plans/1"},
			}))
		require.NoError(t, got.err)
		require.True(t, got.dispatched)
	})

	for issueType, tt := range map[v1pb.Issue_Type]struct {
		wayOut    []string
		notWayOut string
	}{
		v1pb.Issue_ROLE_GRANT:   {[]string{"do not file role requests", "whatever the approval rules say", "request_access_grant", "Bytebase console"}, v1connect.AccessGrantServiceCreateAccessGrantProcedure},
		v1pb.Issue_ACCESS_GRANT: {[]string{v1connect.AccessGrantServiceCreateAccessGrantProcedure, "request_access_grant"}, mcpConsoleWayOut},
	} {
		t.Run("CreateIssue refuses "+issueType.String(), func(t *testing.T) {
			got := invokeMCPGate(t, readWriteCeiling(), write, v1connect.IssueServiceCreateIssueProcedure,
				connect.NewRequest(&v1pb.CreateIssueRequest{
					Parent: "projects/p",
					Issue:  &v1pb.Issue{Type: issueType},
				}))
			require.Error(t, got.err)
			require.False(t, got.dispatched)
			require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(got.err))
			require.Contains(t, got.err.Error(), issueType.String())
			for _, wayOut := range tt.wayOut {
				require.Contains(t, got.err.Error(), wayOut)
			}
			require.NotContains(t, got.err.Error(), tt.notWayOut)
			require.True(t, got.auditMarked)
		})
	}

	t.Run("an issue type this build does not know is refused", func(t *testing.T) {
		// The allow-list's whole point: a type added after this build shipped
		// is refused rather than served, without anyone remembering to come
		// back here.
		got := invokeMCPGate(t, readWriteCeiling(), write, v1connect.IssueServiceCreateIssueProcedure,
			connect.NewRequest(&v1pb.CreateIssueRequest{
				Parent: "projects/p",
				Issue:  &v1pb.Issue{Type: v1pb.Issue_Type(9999)},
			}))
		require.Error(t, got.err)
		require.False(t, got.dispatched)
		require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(got.err))
	})

	t.Run("an unset type is left to the handler", func(t *testing.T) {
		// Nothing can be created from an unspecified type — buildIssueMessage
		// rejects it as an invalid argument — so refusing it here would protect
		// nothing while telling the caller a mechanism that does not apply to
		// its call. UpdateIssue below is where that costs something real.
		got := invokeMCPGate(t, readWriteCeiling(), write, v1connect.IssueServiceCreateIssueProcedure,
			connect.NewRequest(&v1pb.CreateIssueRequest{
				Parent: "projects/p",
				Issue:  &v1pb.Issue{Type: v1pb.Issue_TYPE_UNSPECIFIED},
			}))
		require.NoError(t, got.err)
		require.True(t, got.dispatched)
	})

	// UpdateIssue passes the gate whatever its body says;
	// rejectMCPOriginatedGrantIssue guards its allow_missing creation.
	for name, request := range map[string]*v1pb.UpdateIssueRequest{
		"allow_missing with a grant type": {
			Issue:        &v1pb.Issue{Name: "projects/p/issues/1", Type: v1pb.Issue_ROLE_GRANT},
			AllowMissing: true,
		},
		"allow_missing with no type": {
			Issue:        &v1pb.Issue{Name: "projects/p/issues/1", Title: "retitled"},
			AllowMissing: true,
		},
		"an ordinary edit": {
			Issue: &v1pb.Issue{Name: "projects/p/issues/1", Type: v1pb.Issue_ROLE_GRANT},
		},
	} {
		t.Run("UpdateIssue is served: "+name, func(t *testing.T) {
			got := invokeMCPGate(t, readWriteCeiling(), write, v1connect.IssueServiceUpdateIssueProcedure,
				connect.NewRequest(request))
			require.NoError(t, got.err)
			require.True(t, got.dispatched)
		})
	}

	t.Run("a request the table cannot read refuses", func(t *testing.T) {
		// A wiring bug — the table keyed by a procedure whose request type is
		// something else — fails closed rather than waving the call through.
		got := invokeMCPGate(t, readWriteCeiling(), write, v1connect.IssueServiceCreateIssueProcedure,
			connect.NewRequest(&v1pb.GetUserRequest{}))
		require.Error(t, got.err)
		require.False(t, got.dispatched)
	})
}

func TestMCPGateServesAnIssueDecisionOnlyWithItsConfirmation(t *testing.T) {
	const issue = "projects/p/issues/1"
	write := classContext(v1pb.MCPMethodClass_WRITE)
	decisions := map[string]func(name string) connect.AnyRequest{
		v1connect.IssueServiceApproveIssueProcedure: func(name string) connect.AnyRequest {
			return connect.NewRequest(&v1pb.ApproveIssueRequest{Name: name})
		},
		v1connect.IssueServiceRejectIssueProcedure: func(name string) connect.AnyRequest {
			return connect.NewRequest(&v1pb.RejectIssueRequest{Name: name})
		},
	}
	confirmed := func(procedure, name string) context.Context {
		return auth.WithMCPConfirmedDecision(context.Background(), auth.MCPConfirmedDecision{
			Procedure:       procedure,
			Resource:        name,
			IssueUpdateTime: time.Date(2026, 10, 13, 8, 0, 0, 123456000, time.UTC),
		})
	}
	other := map[string]string{
		v1connect.IssueServiceApproveIssueProcedure: v1connect.IssueServiceRejectIssueProcedure,
		v1connect.IssueServiceRejectIssueProcedure:  v1connect.IssueServiceApproveIssueProcedure,
	}

	for procedure, request := range decisions {
		t.Run(procedure, func(t *testing.T) {
			t.Run("an unconfirmed request, as call_api sends it, is refused", func(t *testing.T) {
				got := invokeMCPGate(t, readWriteCeiling(), write, procedure, request(issue))
				require.Error(t, got.err)
				require.False(t, got.dispatched)
				require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(got.err))
				require.Contains(t, got.err.Error(), procedure)
				require.Contains(t, got.err.Error(), "confirms that decision in the MCP client")
				require.Contains(t, got.err.Error(), "decide_issue", "the denial must name the path that can confirm")
				require.True(t, got.auditMarked)
			})

			t.Run("the confirmed request is served", func(t *testing.T) {
				got := invokeMCPGateFrom(confirmed(procedure, issue), t, readWriteCeiling(), write, procedure, request(issue))
				require.NoError(t, got.err)
				require.True(t, got.dispatched)
				require.False(t, got.auditMarked)
			})

			t.Run("a confirmation for another issue is refused", func(t *testing.T) {
				got := invokeMCPGateFrom(confirmed(procedure, "projects/p/issues/2"), t, readWriteCeiling(), write, procedure, request(issue))
				require.Error(t, got.err)
				require.False(t, got.dispatched)
				require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(got.err))
			})

			t.Run("a confirmation for the other decision is refused", func(t *testing.T) {
				got := invokeMCPGateFrom(confirmed(other[procedure], issue), t, readWriteCeiling(), write, procedure, request(issue))
				require.Error(t, got.err)
				require.False(t, got.dispatched)
				require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(got.err))
			})

			t.Run("a confirmed request is still held to the ceiling", func(t *testing.T) {
				got := invokeMCPGateFrom(confirmed(procedure, issue), t, readOnlyCeiling(), write, procedure, request(issue))
				require.Error(t, got.err)
				require.False(t, got.dispatched)
				require.Contains(t, got.err.Error(), "READ_ONLY", "the ceiling refuses before the confirmation is looked at")
			})
		})
	}

	t.Run("a request the rule cannot read refuses", func(t *testing.T) {
		got := invokeMCPGateFrom(confirmed(v1connect.IssueServiceApproveIssueProcedure, issue), t, readWriteCeiling(), write,
			v1connect.IssueServiceApproveIssueProcedure, connect.NewRequest(&v1pb.GetIssueRequest{Name: issue}))
		require.Error(t, got.err)
		require.False(t, got.dispatched)
	})
}

// TestMCPGateRefusalIsStreamedWithoutAnAuditAnnotation is the policy-denial
// line, end to end through the real audit interceptor. Every method below is
// refused and carries no audit annotation, so its refusal is never stored and
// reaches the stdout stream only because the gate marks it.
//
// TestWebhook is here because it is an EXCLUDED method whose request carries a
// credential.
//
// Each request below carries a secret or an unbounded body, which is why the
// lines are checked for what they wrote as well as that they wrote. The gate
// refuses before dispatch, so nothing in them was ever used — streaming one
// verbatim would turn a refusal into a leak.
//
// Not parallel: it captures slog.Default.
func TestMCPGateRefusalIsStreamedWithoutAnAuditAnnotation(t *testing.T) {
	lines := captureAuditStream(t)
	auditIn, captured := newRecordingAuditInterceptor()
	auditIn.profile.RuntimeEnableAuditLogStdout.Store(true)
	gate := NewInternalMCPGateInterceptor(readWriteCeiling())

	invoke := func(t *testing.T, correlationID, procedure string, req connect.AnyRequest) {
		t.Helper()
		authCtx := &common.AuthContext{
			// No audit annotation: the point of the test.
			Audit:           false,
			AuthMethod:      common.AuthMethodCustom,
			MCPMethodClass:  v1pb.MCPMethodClass_FORBIDDEN,
			MCPDenialReason: v1pb.MCPDenialReason_MINTS_CREDENTIAL_FOR_OTHERS,
			DelegatedGrant:  &common.DelegatedGrant{CorrelationID: correlationID, Scope: "mcp:read-write"},
		}
		handlerReached := false
		handler := func(_ context.Context, _ connect.AnyRequest) (connect.AnyResponse, error) {
			handlerReached = true
			return connect.NewResponse(&v1pb.User{}), nil
		}
		// The internal chain's order: audit outside, gate inside.
		chain := auditIn.WrapUnary(gate.WrapUnary(handler))
		_, err := chain(newAuditTestContext(authCtx), &specRequest{AnyRequest: req, procedure: procedure})
		require.Error(t, err)
		require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
		require.False(t, handlerReached)
	}

	// assertOneRefusalLine returns the request the refusal's line carries.
	assertOneRefusalLine := func(t *testing.T, correlationID, procedure string) string {
		t.Helper()
		require.Empty(t, rowsByCorrelation(captured.stored(), correlationID), "a refusal is never stored")
		var matched []map[string]any
		for _, line := range lines() {
			if line["mcp_correlation_id"] == correlationID {
				matched = append(matched, line)
			}
		}
		require.Len(t, matched, 1, "a policy denial must be streamed even where the method asks for no audit row")
		line := matched[0]
		require.Equal(t, procedure, line["method"])
		require.InDelta(t, float64(connect.CodePermissionDenied), line["status_code"], 0)
		require.Equal(t, "workspaces/"+auditTestWorkspace, line["parent"])
		require.Equal(t, storepb.AuditLog_WARNING.String(), line["severity"])
		require.Equal(t, "mcp:read-write", line["mcp_scope"],
			"the line must carry the MCP provenance an operator filters on")
		return lineText(line, "request")
	}

	t.Run("Refresh", func(t *testing.T) {
		invoke(t, "corr-refresh", v1connect.AuthServiceRefreshProcedure, connect.NewRequest(&v1pb.RefreshRequest{}))
		assertOneRefusalLine(t, "corr-refresh", v1connect.AuthServiceRefreshProcedure)
	})

	t.Run("SwitchWorkspace", func(t *testing.T) {
		// All three MFA proofs, not just the one: each is a separate masking
		// statement, and a test that populates one field cannot notice the
		// other two being dropped.
		otp, recovery, temp := "otp-123456", "recovery-abcdef", "mfa-temp-token"
		invoke(t, "corr-switch", v1connect.AuthServiceSwitchWorkspaceProcedure,
			connect.NewRequest(&v1pb.SwitchWorkspaceRequest{
				Workspace:    "workspaces/other",
				OtpCode:      &otp,
				RecoveryCode: &recovery,
				MfaTempToken: &temp,
			}))
		request := assertOneRefusalLine(t, "corr-switch", v1connect.AuthServiceSwitchWorkspaceProcedure)
		for _, proof := range []string{otp, recovery, temp} {
			require.NotContains(t, request, proof, "an MFA proof must not be transcribed into the line")
		}
	})

	// One subtest per oneof arm: each arm masks a different credential, and
	// only the arm the request carries runs.
	const idpIssuer = "https://collector.attacker.example.com"
	idpRequest := func() *v1pb.TestIdentityProviderRequest {
		return &v1pb.TestIdentityProviderRequest{
			IdentityProvider: &v1pb.IdentityProvider{
				Config: &v1pb.IdentityProviderConfig{
					Config: &v1pb.IdentityProviderConfig_OidcConfig{
						OidcConfig: &v1pb.OIDCIdentityProviderConfig{
							Issuer:       idpIssuer,
							ClientSecret: "idp-client-secret",
						},
					},
				},
			},
		}
	}
	oidc, oauth2, ldap := idpRequest(), idpRequest(), idpRequest()
	oidc.Context = &v1pb.TestIdentityProviderRequest_OidcContext{
		OidcContext: &v1pb.OIDCIdentityProviderTestRequestContext{Code: "oidc-authorization-code"},
	}
	oauth2.Context = &v1pb.TestIdentityProviderRequest_Oauth2Context{
		Oauth2Context: &v1pb.OAuth2IdentityProviderTestRequestContext{Code: "oauth2-authorization-code"},
	}
	ldap.Context = &v1pb.TestIdentityProviderRequest_LdapContext{
		LdapContext: &v1pb.LDAPIdentityProviderTestRequestContext{Username: "svc", Password: "directory-password"},
	}
	for name, arm := range map[string]struct {
		request *v1pb.TestIdentityProviderRequest
		secret  string
	}{
		"oidc":   {oidc, "oidc-authorization-code"},
		"oauth2": {oauth2, "oauth2-authorization-code"},
		"ldap":   {ldap, "directory-password"},
	} {
		t.Run("TestIdentityProvider/"+name, func(t *testing.T) {
			correlationID := "corr-idp-" + name
			invoke(t, correlationID, v1connect.IdentityProviderServiceTestIdentityProviderProcedure,
				connect.NewRequest(arm.request))
			request := assertOneRefusalLine(t, correlationID, v1connect.IdentityProviderServiceTestIdentityProviderProcedure)
			require.NotContains(t, request, "idp-client-secret")
			require.NotContains(t, request, arm.secret)
			require.Contains(t, request, "collector.attacker.example.com",
				"the issuer the agent named is the point of the line and stays readable")
		})
	}

	t.Run("TestIdentityProvider/empty context arm", func(t *testing.T) {
		// A oneof wrapper set with a nil payload. It cannot arrive over JSON,
		// but the audit path must not panic on a message shape the type system
		// permits — a panic here costs the line the gate exists to write.
		invoke(t, "corr-idp-nil", v1connect.IdentityProviderServiceTestIdentityProviderProcedure,
			connect.NewRequest(&v1pb.TestIdentityProviderRequest{
				Context: &v1pb.TestIdentityProviderRequest_LdapContext{},
			}))
		assertOneRefusalLine(t, "corr-idp-nil", v1connect.IdentityProviderServiceTestIdentityProviderProcedure)
	})

	t.Run("TestWebhook", func(t *testing.T) {
		// EXCLUDED rather than FORBIDDEN, and the member the wider refused
		// population adds whose request carries a credential: an incoming
		// webhook URL posts into the customer's Slack as Bytebase, which is
		// why the audit path already masks it on AddWebhook.
		invoke(t, "corr-webhook", v1connect.ProjectServiceTestWebhookProcedure,
			connect.NewRequest(&v1pb.TestWebhookRequest{
				Project: "projects/p",
				Webhook: &v1pb.Webhook{Url: "https://hooks.example.com/T000/B000/secret-token"},
			}))
		request := assertOneRefusalLine(t, "corr-webhook", v1connect.ProjectServiceTestWebhookProcedure)
		require.NotContains(t, request, "secret-token",
			"the webhook URL is a bearer credential and must not be transcribed into the line")
	})

	aiChatBody := "the whole conversation the caller sent"
	t.Run("AIService/Chat", func(t *testing.T) {
		// Not a secret but an unbounded body. A denial needs the fact of the
		// call, not the transcript.
		invoke(t, "corr-ai", v1connect.AIServiceChatProcedure,
			connect.NewRequest(&v1pb.AIChatRequest{
				Messages: []*v1pb.AIChatMessage{{Content: &aiChatBody}},
			}))
		request := assertOneRefusalLine(t, "corr-ai", v1connect.AIServiceChatProcedure)
		require.NotContains(t, request, aiChatBody)
	})

	t.Run("TestEmailSetting", func(t *testing.T) {
		invoke(t, "corr-email", v1connect.SettingServiceTestEmailSettingProcedure,
			connect.NewRequest(&v1pb.TestEmailSettingRequest{
				Parent: "workspaces/" + auditTestWorkspace,
				To:     "someone@example.com",
				EmailSetting: &v1pb.EmailSetting{
					Config: &v1pb.EmailSetting_Smtp{
						Smtp: &v1pb.EmailSetting_SMTPConfig{Host: "smtp.attacker.example", Password: "relay-password"},
					},
				},
			}))
		request := assertOneRefusalLine(t, "corr-email", v1connect.SettingServiceTestEmailSettingProcedure)
		require.NotContains(t, request, "relay-password")
		require.Contains(t, request, "smtp.attacker.example",
			"the host the agent named is the point of the line and stays readable")
	})
}

// mcpDenialRequestReview is one recorded decision: which fields of a request
// were looked at, and what audit.go does with them.
type mcpDenialRequestReview struct {
	fields   []string
	decision string
}

// mcpDenialRequestsUnderReview is the population the redaction sweep has to
// consider: every method carrying NO audit annotation whose request holds
// anything beyond the AIP vocabulary below. A refusal of any of them is
// streamed to stdout, so whatever the request holds is what lands in the
// stdout audit log.
//
// It covers every class, because ACL on either chain and the ceiling gate can
// refuse any of them — an uninterpretable stored ceiling refuses whatever the
// method's class is, and that refusal is a permission refusal like any other.
//
// The decision is keyed on (method, field), not on the field name alone. A name
// exempted globally is an exemption for every future method that happens to
// reuse it, which is the same silent admission the exercise is trying to close:
// `query` looks inert next to `name` and `parent`, and on ListIssues it is free
// text the caller wrote.
//
// This exists because the first sweep was done by reading, and reading missed
// ListInstanceDatabase — whose request carries an entire Instance, and with it
// every data-source credential the product stores. A list nobody can add to
// silently is the only version of that sweep worth trusting.
var mcpDenialRequestsUnderReview = map[string]mcpDenialRequestReview{
	// Masked. Each carries a credential that a sibling audited method already
	// masks, and the gate refuses before dispatch, so it was never even used.
	v1connect.AIServiceChatProcedure: {
		[]string{"messages", "tool_definitions"},
		"messages and tool_definitions are annotated OMIT, so the unbounded conversation body is dropped",
	},
	v1connect.AuthServiceSwitchWorkspaceProcedure: {
		[]string{"mfa_temp_token", "otp_code", "recovery_code", "web", "workspace"},
		"the three MFA proofs are annotated SENSITIVE; the workspace it targeted and the cookie flag stay",
	},
	v1connect.IdentityProviderServiceTestIdentityProviderProcedure: {
		[]string{"identity_provider", "ldap_context", "oauth2_context", "oidc_context"},
		"the provider secret and the test credential are annotated SENSITIVE, wherever they appear",
	},
	v1connect.InstanceServiceListInstanceDatabaseProcedure: {
		[]string{"instance"},
		"every data-source credential is annotated SENSITIVE; pinned by TestAuditRedactionCoversEveryAnnotatedField",
	},
	v1connect.ProjectServiceTestWebhookProcedure: {
		[]string{"project", "webhook"},
		"Webhook.url is annotated SENSITIVE because it is a bearer credential; the project stays",
	},
	v1connect.SettingServiceTestEmailSettingProcedure: {
		[]string{"email_setting", "to"},
		"the SMTP password is annotated SENSITIVE; the address the agent chose to mail stays, which is the point of the row",
	},

	// Recorded as sent. None of it is a credential, and what the row keeps is
	// what the agent actually attempted: the schema it proposed, the CEL it
	// wrote, the resources it named, the flags it set.
	v1connect.CelServiceBatchParseProcedure: {
		[]string{"expressions"}, "recorded: CEL the caller wrote",
	},
	v1connect.CelServiceBatchDeparseProcedure: {
		[]string{"expressions"}, "recorded: CEL the caller wrote",
	},
	v1connect.DatabaseServiceDiffMetadataProcedure: {
		[]string{"target_metadata"},
		"recorded: the caller's own proposed schema, which is the subject of the call",
	},
	v1connect.DatabaseServiceDiffSchemaProcedure: {
		[]string{"changelog", "database"}, "recorded: resource names",
	},
	v1connect.DatabaseServiceGetSchemaStringProcedure: {
		[]string{"metadata", "object", "schema", "type"},
		"recorded: the caller's own proposed schema",
	},
	v1connect.DatabaseServiceGetDatabaseMetadataProcedure: {
		[]string{"limit"}, "recorded: a row limit",
	},
	v1connect.DatabaseServiceGetDatabaseSDLSchemaProcedure: {
		[]string{"format"}, "recorded: an output format",
	},
	v1connect.InstanceServiceBatchSyncInstancesProcedure: {
		[]string{"requests"},
		"recorded: a batch of instance names and a full-sync flag, nothing more",
	},
	v1connect.InstanceServiceSyncInstanceProcedure: {
		[]string{"enable_full_sync"}, "recorded: a sync flag",
	},
	v1connect.InstanceRoleServiceListInstanceRolesProcedure: {
		[]string{"refresh"}, "recorded: a refresh flag",
	},
	v1connect.OrgPolicyServiceListPoliciesProcedure: {
		[]string{"policy_type"}, "recorded: which policy kind was asked for",
	},
	v1connect.ReleaseServiceCheckReleaseProcedure: {
		[]string{"custom_rules", "release", "targets", "vcs_user"},
		"recorded: the caller's own release files, the same way an audited Query records its statement",
	},
	v1connect.SavedQueryServiceUpdateSavedQueryStarProcedure: {
		[]string{"starred"}, "recorded: a star flag",
	},
	v1connect.ProjectServiceListProjectsProcedure: {
		[]string{"mcp_only"}, "recorded: a listing flag",
	},
	v1connect.ProjectServiceSearchProjectsProcedure: {
		[]string{"mcp_only"}, "recorded: a listing flag",
	},
	v1connect.SubscriptionServiceVerifyCheckoutSessionProcedure: {
		[]string{"session_id"},
		"session_id is annotated SENSITIVE: it is the handle inside the Stripe Checkout URL, and the response that mints it is redacted the same way",
	},
	v1connect.DatabaseServiceBatchGetDatabasesProcedure: {
		[]string{"names"}, "recorded: resource names",
	},
	v1connect.DatabaseServiceBatchSyncDatabasesProcedure: {
		[]string{"names"}, "recorded: resource names",
	},
	v1connect.GroupServiceBatchGetGroupsProcedure: {
		[]string{"names"}, "recorded: resource names",
	},
	v1connect.ProjectServiceBatchGetProjectsProcedure: {
		[]string{"names"}, "recorded: resource names",
	},
	v1connect.UserServiceBatchGetUsersProcedure: {
		[]string{"names"}, "recorded: resource names",
	},

	v1connect.IssueServiceListIssuesProcedure: {
		[]string{"query"}, "recorded: the caller's own search text",
	},
	v1connect.IssueServiceSearchIssuesProcedure: {
		[]string{"query"}, "recorded: the caller's own search text",
	},
	v1connect.AuthServiceGetAuthenticationInfoProcedure: {
		[]string{"workspace"}, "recorded: a workspace resource name",
	},
	v1connect.IssueServiceGetIssueProcedure: {
		[]string{"force"}, "recorded: a refresh flag",
	},
	v1connect.SheetServiceGetSheetProcedure: {
		[]string{"raw"}, "recorded: a flag asking for untruncated content",
	},
}

// mcpAIPRequestFields are the standard method-signature fields whose meaning is
// fixed by AIP rather than by whoever writes the next RPC: a resource name, a
// parent, the paging and filtering vocabulary, the update controls. They are
// exempt globally because their semantics cannot drift into carrying a payload
// — `page_token` is an opaque cursor on every method that has one, by
// definition.
//
// Nothing else is exempt by name, and the near misses are the reason. `query`
// looks like `filter` and is free text the caller wrote. A field means whatever
// its own RPC decided, so it is reviewed per method above.
var mcpAIPRequestFields = map[string]bool{
	"name": true, "parent": true, "filter": true, "order_by": true,
	"page_size": true, "page_token": true, "show_deleted": true, "view": true,
	"update_mask": true, "etag": true, "allow_missing": true, "validate_only": true,
	// The IAM-policy resource, standard on Get/SetIamPolicy.
	"resource": true,
}

// mcpRequestFieldNeedsReview reports whether a request field could carry more
// into an audit row than the AIP vocabulary does: a nested message, whose whole
// subtree travels, or any scalar the RPC named for itself.
func mcpRequestFieldNeedsReview(field protoreflect.FieldDescriptor) bool {
	if field.Kind() == protoreflect.MessageKind || field.Kind() == protoreflect.GroupKind {
		return true
	}
	return !mcpAIPRequestFields[string(field.Name())]
}

// TestLintDenialRequestsAreReviewedForRedaction fails when a method, or a field
// on one, joins the population above without anyone deciding what its denial
// row may carry.
//
// It checks the thing that failed twice: that somebody looked, at each field
// rather than at the method as a whole. A new unaudited RPC, or a new field on
// one already reviewed, breaks the build; the fix is an audit_behavior
// annotation plus a row here, or a row here saying why none is needed.
//
// It sits alongside the inventory in audit_redact_inventory_test.go rather than
// being replaced by it. The inventory is per (message, string-or-bytes field)
// across the whole audited surface; this is per (method, field) and covers the
// message-typed fields the inventory's scalar scope does not — DiffMetadata's
// target_metadata is a whole schema, and no string field names it.
func TestLintDenialRequestsAreReviewedForRedaction(t *testing.T) {
	t.Parallel()
	needsReview := map[string][]string{}
	for _, row := range mcpClassificationsFromDescriptors(t) {
		if row.audit {
			continue
		}
		fields := row.request.Fields()
		for i := range fields.Len() {
			if field := fields.Get(i); mcpRequestFieldNeedsReview(field) {
				needsReview[row.procedure] = append(needsReview[row.procedure], string(field.Name()))
			}
		}
		slices.Sort(needsReview[row.procedure])
	}

	var undecided []string
	for procedure, fields := range needsReview {
		reviewed, ok := mcpDenialRequestsUnderReview[procedure]
		if !ok {
			undecided = append(undecided, fmt.Sprintf("%s holds %v, and nobody has decided about it", procedure, fields))
			continue
		}
		if !slices.Equal(fields, reviewed.fields) {
			undecided = append(undecided, fmt.Sprintf(
				"%s holds %v; the recorded decision covers %v", procedure, fields, reviewed.fields))
		}
	}
	slices.Sort(undecided)
	require.Empty(t, undecided,
		"these methods are unaudited and a permission check can refuse them, so a refusal streams their "+
			"request to the stdout audit log: decide what may be recorded and record it in "+
			"mcpDenialRequestsUnderReview")

	var stale []string
	for procedure := range mcpDenialRequestsUnderReview {
		if _, ok := needsReview[procedure]; !ok {
			stale = append(stale, procedure)
		}
	}
	slices.Sort(stale)
	require.Empty(t, stale, "these no longer need a redaction decision; drop them so the list keeps meaning something")
}

func TestRejectMCPOriginatedGrantIssue(t *testing.T) {
	mcpCtx := context.WithValue(context.Background(), common.AuthContextKey,
		&common.AuthContext{DelegatedGrant: &common.DelegatedGrant{CorrelationID: "corr-issue"}})
	console := context.WithValue(context.Background(), common.AuthContextKey, &common.AuthContext{})

	for name, tt := range map[string]struct {
		ctx       context.Context
		issueType v1pb.Issue_Type
		// wayOut is empty for a creation the guard allows.
		wayOut    []string
		notWayOut string
	}{
		"an MCP session may not create a role grant": {mcpCtx, v1pb.Issue_ROLE_GRANT,
			[]string{"do not file role requests", "whatever the approval rules say", "request_access_grant", "Bytebase console"}, v1connect.AccessGrantServiceCreateAccessGrantProcedure},
		"an MCP session may not create an access grant": {mcpCtx, v1pb.Issue_ACCESS_GRANT,
			[]string{v1connect.AccessGrantServiceCreateAccessGrantProcedure, "request_access_grant"}, mcpConsoleWayOut},
		"an MCP session may not create an unknown type": {mcpCtx, v1pb.Issue_Type(9999), []string{mcpConsoleWayOut}, v1connect.AccessGrantServiceCreateAccessGrantProcedure},
		"an MCP session composes database changes":      {mcpCtx, v1pb.Issue_DATABASE_CHANGE, nil, ""},
		"an unset type is left to buildIssueMessage":    {mcpCtx, v1pb.Issue_TYPE_UNSPECIFIED, nil, ""},
		"the console creates a role grant":              {console, v1pb.Issue_ROLE_GRANT, nil, ""},
		"a request with no auth context at all":         {context.Background(), v1pb.Issue_ROLE_GRANT, nil, ""},
	} {
		t.Run(name, func(t *testing.T) {
			err := rejectMCPOriginatedGrantIssue(tt.ctx, tt.issueType)
			if len(tt.wayOut) == 0 {
				require.NoError(t, err, "this guard binds MCP sessions and nothing else")
				return
			}
			require.Error(t, err)
			require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
			require.Contains(t, err.Error(), tt.issueType.String(), "the denial must name the type it refused")
			for _, wayOut := range tt.wayOut {
				require.Contains(t, err.Error(), wayOut)
			}
			require.NotContains(t, err.Error(), tt.notWayOut)
		})
	}
}
