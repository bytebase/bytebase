package v1

import (
	"context"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	"github.com/pkg/errors"
	"github.com/stretchr/testify/require"
	"google.golang.org/genproto/googleapis/api/annotations"
	"google.golang.org/genproto/googleapis/type/expr"
	"google.golang.org/protobuf/encoding/prototext"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/fieldmaskpb"

	"github.com/bytebase/bytebase/backend/api/auth"
	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/component/review"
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
		v1connect.AuthServiceReportActivityProcedure,
		v1connect.AuthServiceRequestPasswordResetProcedure,
		v1connect.AuthServiceResetPasswordProcedure,
		v1connect.AuthServiceSendEmailLoginCodeProcedure,
		v1connect.AuthServiceSwitchWorkspaceProcedure,
		v1connect.UserServiceUpdateUserProcedure,
		v1connect.WorkspaceServiceLeaveWorkspaceProcedure,
		v1connect.WorkspaceServiceDeleteWorkspaceProcedure,
		v1connect.UserServiceCreateUserProcedure,
		v1connect.UserServiceUpdateEmailProcedure,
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
		v1connect.AuthServiceLoginProcedure:                   v1pb.MCPDenialReason_MINTS_CREDENTIAL,
		v1connect.AuthServiceSignupProcedure:                  v1pb.MCPDenialReason_MINTS_CREDENTIAL,
		v1connect.AuthServiceExchangeTokenProcedure:           v1pb.MCPDenialReason_MINTS_CREDENTIAL,
		v1connect.AuthServiceRefreshProcedure:                 v1pb.MCPDenialReason_MINTS_CREDENTIAL,
		v1connect.AuthServiceSwitchWorkspaceProcedure:         v1pb.MCPDenialReason_MINTS_CREDENTIAL,
		v1connect.AuthServiceRequestPasswordResetProcedure:    v1pb.MCPDenialReason_RESETS_CREDENTIAL,
		v1connect.AuthServiceResetPasswordProcedure:           v1pb.MCPDenialReason_RESETS_CREDENTIAL,
		v1connect.AuthServiceSendEmailLoginCodeProcedure:      v1pb.MCPDenialReason_RESETS_CREDENTIAL,
		v1connect.UserServiceUpdateUserProcedure:              v1pb.MCPDenialReason_TAKES_OVER_ACCOUNT,
		v1connect.AuthServiceLogoutProcedure:                  v1pb.MCPDenialReason_ENDS_SESSION,
		v1connect.AuthServiceReportActivityProcedure:          v1pb.MCPDenialReason_ENDS_SESSION,
		v1connect.WorkspaceServiceLeaveWorkspaceProcedure:     v1pb.MCPDenialReason_ENDS_MEMBERSHIP,
		v1connect.WorkspaceServiceDeleteWorkspaceProcedure:    v1pb.MCPDenialReason_ENDS_MEMBERSHIP,
		v1connect.UserServiceCreateUserProcedure:              v1pb.MCPDenialReason_MINTS_CREDENTIAL_FOR_OTHERS,
		v1connect.UserServiceUpdateEmailProcedure:             v1pb.MCPDenialReason_MINTS_CREDENTIAL_FOR_OTHERS,
		v1connect.UserServiceChangePasswordProcedure:          v1pb.MCPDenialReason_TAKES_OVER_ACCOUNT,
		v1connect.UserServiceStartMFAEnrollmentProcedure:      v1pb.MCPDenialReason_MINTS_CREDENTIAL,
		v1connect.UserServiceEnableMFAProcedure:               v1pb.MCPDenialReason_TAKES_OVER_ACCOUNT,
		v1connect.UserServiceDisableMFAProcedure:              v1pb.MCPDenialReason_TAKES_OVER_ACCOUNT,
		v1connect.UserServiceRegenerateRecoveryCodesProcedure: v1pb.MCPDenialReason_MINTS_CREDENTIAL,
		v1connect.UserServiceConfirmRecoveryCodesProcedure:    v1pb.MCPDenialReason_TAKES_OVER_ACCOUNT,
		v1connect.UserServiceRequestReauthCodeProcedure:       v1pb.MCPDenialReason_RESETS_CREDENTIAL,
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
// and every ceiling mode says what it serves. Add a class to
// MCPMethodClass, or a mode to MCPCapability, and the build fails until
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
		// The list is what CUSTOMIZED needs to serve; the other modes ignore it.
		setting := customizedCeiling(storepb.MCPSetting_Customized_READ_WORKSPACE).setting
		setting.Capability = capability
		verdict := auth.ClassifyMCPCeiling(setting, nil)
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
	require.Equal(t, storepb.MCPSetting_Customized_Row_name, v1pb.MCPSetting_Customized_Row_name, "rows convert by number")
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
			{procedure: "/p", class: v1pb.MCPMethodClass_FORBIDDEN, reason: v1pb.MCPDenialReason_MANAGES_BILLING},
			{procedure: "/q", class: v1pb.MCPMethodClass_EXCLUDED, reason: v1pb.MCPDenialReason_MINTS_CREDENTIAL},
		}
		require.Equal(t, []string{
			"/p: is FORBIDDEN but records MANAGES_BILLING, which is a EXCLUDED reason",
			"/q: is EXCLUDED but records MINTS_CREDENTIAL, which is a FORBIDDEN reason",
		}, checkReasonsMatchTheClass(broken, auth.MCPDenialReasons()))
	})

	t.Run("a served method carrying a denial reason fails", func(t *testing.T) {
		broken := []mcpClassification{
			{procedure: "/p", class: v1pb.MCPMethodClass_READ, reason: v1pb.MCPDenialReason_MINTS_CREDENTIAL},
			{procedure: "/q", class: v1pb.MCPMethodClass_WRITE, reason: v1pb.MCPDenialReason_MANAGES_BILLING},
		}
		require.Equal(t, []string{
			"/p: records MINTS_CREDENTIAL, a denial reason, but is not refused",
			"/q: records MANAGES_BILLING, a denial reason, but is not refused",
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
			storepb.MCPSetting_CUSTOMIZED: {},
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
			storepb.MCPSetting_CUSTOMIZED: {v1pb.MCPMethodClass_READ},
		}, mcpDeniedClasses, classes, modes))
	})

	t.Run("a ceiling mode with no serving row fails", func(t *testing.T) {
		require.Equal(t, []string{"ceiling mode DISABLED does not say which classes it serves"},
			checkEveryClassHasAServingDecision(nil, map[storepb.MCPSetting_Capability][]v1pb.MCPMethodClass{
				storepb.MCPSetting_READ_ONLY:  {v1pb.MCPMethodClass_READ},
				storepb.MCPSetting_READ_WRITE: {v1pb.MCPMethodClass_READ, v1pb.MCPMethodClass_WRITE},
				storepb.MCPSetting_CUSTOMIZED: {v1pb.MCPMethodClass_READ, v1pb.MCPMethodClass_WRITE},
			}, mcpDeniedClasses, classes, modes))
	})

	t.Run("a row carrying an undecided class fails", func(t *testing.T) {
		rows := []mcpClassification{{procedure: "/p", class: v1pb.MCPMethodClass(9999)}}
		require.Equal(t, []string{"/p: carries 9999, which has no serving decision"},
			checkEveryClassHasAServingDecision(rows, auth.MCPServingClasses(), mcpDeniedClasses, classes, modes))
	})
}

// TestExcludedClassMembership pins which RPCs no MCP mode serves by decision:
// the admin connection, the AI chat, billing and saved queries nobody shared.
func TestExcludedClassMembership(t *testing.T) {
	t.Parallel()
	var got []string
	for _, row := range mcpClassificationsFromDescriptors(t) {
		if row.class == v1pb.MCPMethodClass_EXCLUDED {
			got = append(got, row.procedure)
		}
	}
	require.ElementsMatch(t, []string{
		v1connect.SQLServiceAdminExecuteProcedure,
		v1connect.AIServiceChatProcedure,
		v1connect.SubscriptionServiceUploadLicenseProcedure,
		v1connect.SubscriptionServiceListPurchasePlansProcedure,
		v1connect.SubscriptionServiceGetPaymentInfoProcedure,
		v1connect.SubscriptionServiceCreatePurchaseProcedure,
		v1connect.SubscriptionServiceUpdatePurchaseProcedure,
		v1connect.SubscriptionServiceCancelPurchaseProcedure,
		v1connect.SubscriptionServiceVerifyCheckoutSessionProcedure,
		v1connect.SubscriptionServiceExportVCSProviderUsersProcedure,
		v1connect.SavedQueryServiceListSavedQueriesProcedure,
	}, got)
}

// TestMCPRequestKindTableCoversServedMethods holds the table to the proto
// annotations: a served method with no entry is refused at run time.
func TestMCPRequestKindTableCoversServedMethods(t *testing.T) {
	t.Parallel()
	var served []string
	for _, row := range mcpClassificationsFromDescriptors(t) {
		if row.class == v1pb.MCPMethodClass_READ || row.class == v1pb.MCPMethodClass_WRITE {
			served = append(served, row.procedure)
		}
	}
	require.ElementsMatch(t, served, slices.Collect(maps.Keys(mcpRequestKindTable)))
}

// TestMCPRowsHoldTheseMethods is the list the capability ladder publishes, written
// out apart from the table, so that a method moves to another row only on purpose.
// It takes an empty request: TestMCPGateServesOnlyAllowedRows has the ones whose
// fields choose the row.
func TestMCPRowsHoldTheseMethods(t *testing.T) {
	t.Parallel()
	want := map[mcpRow]string{
		mcpRowReadSchemas: `
			DatabaseService/DiffMetadata DatabaseService/DiffSchema DatabaseService/GetDatabaseMetadata DatabaseService/GetDatabaseSDLSchema
			DatabaseService/GetDatabaseSchema DatabaseService/GetSchemaString ReleaseService/CheckRelease`,
		mcpRowRunQueries: `
			QueryHistoryService/GetQueryHistory QueryHistoryService/SearchQueryHistories ReleaseService/CheckRelease SQLService/Export
			SQLService/GetQueryHistory SQLService/Query SQLService/SearchQueryHistories SavedQueryService/GetSavedQuery SavedQueryService/GetSavedQueryPolicy
			SavedQueryService/SearchSavedQueries SavedQueryService/SearchSavedQueryFolders`,
		mcpRowReadChanges: `
			AccessGrantService/GetAccessGrant AccessGrantService/ListAccessGrants AccessGrantService/SearchMyAccessGrants ChangelogService/GetChangelog
			ChangelogService/ListChangelogs IssueService/GetIssue IssueService/GetIssueComment IssueService/GetReviewRun IssueService/ListIssueComments
			IssueService/ListIssues IssueService/SearchIssues PlanService/GetPlan PlanService/GetPlanCheckRun PlanService/ListPlans ReleaseService/CheckRelease
			ReleaseService/GetRelease ReleaseService/ListReleaseCategories ReleaseService/ListReleases RevisionService/BatchCreateRevisions RevisionService/GetRevision
			RevisionService/ListRevisions RolloutService/GetRollout RolloutService/GetTaskRun RolloutService/GetTaskRunLog RolloutService/GetTaskRunSession
			RolloutService/ListRollouts RolloutService/ListTaskRuns RolloutService/PreviewTaskRunRollback SheetService/GetSheet`,
		mcpRowReadWorkspace: `
			ActuatorService/GetActuatorInfo AuthService/GetAuthenticationInfo DatabaseGroupService/GetDatabaseGroup DatabaseGroupService/ListDatabaseGroups
			DatabaseService/BatchGetDatabases DatabaseService/GetDatabase DatabaseService/ListDatabases DatabaseService/SearchDatabases
			InstanceRoleService/ListInstanceRoles InstanceService/GetInstance InstanceService/ListInstances ProjectService/BatchGetProjects
			ProjectService/GetProject ProjectService/ListProjects ProjectService/SearchProjects SubscriptionService/GetSubscription UserService/GetCurrentUser
			WorkspaceService/GetWorkspace WorkspaceService/ListWorkspaces`,
		mcpRowReadAuditLog: `
			AuditLogService/ExportAuditLogs AuditLogService/SearchAuditLogs QueryHistoryService/ListQueryHistories SQLService/ListQueryHistories`,
		mcpRowReadPolicies: `
			CelService/BatchDeparse CelService/BatchParse DatabaseCatalogService/GetDatabaseCatalog GroupService/BatchGetGroups GroupService/GetGroup
			GroupService/ListGroups GroupService/SearchGroups IdentityProviderService/GetIdentityProvider IdentityProviderService/ListIdentityProviders
			OrgPolicyService/GetPolicy OrgPolicyService/ListPolicies ProjectService/GetIamPolicy ReviewConfigService/GetReviewConfig
			ReviewConfigService/ListReviewConfigs RoleService/GetRole RoleService/ListRoles ServiceAccountService/GetServiceAccount
			ServiceAccountService/ListServiceAccounts SettingService/GetSetting SettingService/ListSettings UserService/BatchGetUsers UserService/GetUser
			UserService/ListUsers WorkloadIdentityService/GetWorkloadIdentity WorkloadIdentityService/ListWorkloadIdentities
			WorkspaceService/GetIamPolicy`,
		mcpRowRunStatements: `
			SQLService/Query`,
		mcpRowExport: `
			SQLService/Export`,
		mcpRowSavedQueries: `
			SavedQueryService/CreateSavedQuery SavedQueryService/DeleteSavedQuery SavedQueryService/GetSavedQuery SavedQueryService/GetSavedQueryPolicy
			SavedQueryService/MoveMySavedQueries SavedQueryService/SearchSavedQueries SavedQueryService/SearchSavedQueryFolders
			SavedQueryService/SetSavedQueryPolicy SavedQueryService/UpdateSavedQuery SavedQueryService/UpdateSavedQueryStar`,
		mcpRowPropose: `
			DatabaseService/DiffMetadata DatabaseService/DiffSchema IssueService/BatchUpdateIssuesStatus IssueService/CreateIssue
			IssueService/CreateIssueComment IssueService/RequestIssue IssueService/RetryIssueApproval IssueService/RunReview IssueService/UpdateIssue
			IssueService/UpdateIssueComment PlanService/CancelPlanCheckRun PlanService/CreatePlan PlanService/RunPlanChecks PlanService/UpdatePlan
			ReleaseService/CheckRelease ReleaseService/CreateRelease ReleaseService/DeleteRelease ReleaseService/UndeleteRelease ReleaseService/UpdateRelease
			RevisionService/BatchCreateRevisions RevisionService/DeleteRevision SheetService/BatchCreateSheets SheetService/CreateSheet`,
		mcpRowRollOut: `
			RolloutService/BatchCancelTaskRuns RolloutService/BatchRunTasks RolloutService/BatchSkipTasks RolloutService/CreateRollout`,
		mcpRowApprove: `
			IssueService/ApproveIssue IssueService/RejectIssue`,
		mcpRowRequestAccess: `
			AccessGrantService/CreateAccessGrant IssueService/RequestIssue IssueService/RetryIssueApproval`,
		mcpRowDataAccess: `
			AccessGrantService/ActivateAccessGrant AccessGrantService/RevokeAccessGrant`,
		mcpRowInstances: `
			InstanceService/AddDataSource InstanceService/BatchSyncInstances InstanceService/BatchUpdateInstances InstanceService/CreateInstance
			InstanceService/DeleteInstance InstanceService/DiscoverNeonBranches InstanceService/ImportInstances InstanceService/ListInstanceDatabase
			InstanceService/PrepareSampleProjectInstance InstanceService/RemoveDataSource InstanceService/SyncInstance InstanceService/UndeleteInstance
			InstanceService/UpdateDataSource InstanceService/UpdateInstance`,
		mcpRowDatabases: `
			DatabaseGroupService/CreateDatabaseGroup DatabaseGroupService/DeleteDatabaseGroup DatabaseGroupService/UpdateDatabaseGroup
			DatabaseService/BatchSyncDatabases DatabaseService/BatchUpdateDatabases DatabaseService/SyncDatabase DatabaseService/UpdateDatabase`,
		mcpRowProjects: `
			ProjectService/AddWebhook ProjectService/BatchDeleteProjects ProjectService/CreateProject ProjectService/DeleteProject ProjectService/RemoveWebhook
			ProjectService/TestWebhook ProjectService/UndeleteProject ProjectService/UpdateProject ProjectService/UpdateWebhook`,
		mcpRowAccounts: `
			ProjectService/SetIamPolicy ServiceAccountService/CreateServiceAccount ServiceAccountService/DeleteServiceAccount
			ServiceAccountService/UndeleteServiceAccount ServiceAccountService/UpdateServiceAccount WorkloadIdentityService/CreateWorkloadIdentity
			WorkloadIdentityService/DeleteWorkloadIdentity WorkloadIdentityService/UndeleteWorkloadIdentity WorkloadIdentityService/UpdateWorkloadIdentity`,
		mcpRowWorkspaceSettings: `
			WorkspaceService/UpdateWorkspace`,
		mcpRowConnectedServices: `
			SettingService/TestEmailSetting`,
		mcpRowUsers: `
			GroupService/CreateGroup GroupService/DeleteGroup GroupService/UpdateGroup ProjectService/SetIamPolicy UserService/DeleteUser
			UserService/UndeleteUser WorkspaceService/SetIamPolicy`,
		mcpRowCustomRoles: `
			RoleService/CreateRole RoleService/DeleteRole RoleService/UpdateRole`,
		mcpRowSignIn: `
			IdentityProviderService/CreateIdentityProvider IdentityProviderService/DeleteIdentityProvider IdentityProviderService/TestIdentityProvider
			IdentityProviderService/UpdateIdentityProvider WorkspaceService/RotateDirectorySyncToken`,
		mcpRowChangePolicies: `
			ReviewConfigService/CreateReviewConfig ReviewConfigService/DeleteReviewConfig ReviewConfigService/UpdateReviewConfig`,
		mcpRowDataPolicies: `
			DatabaseCatalogService/UpdateDatabaseCatalog`,
	}
	// Their name or type chooses the row, and an empty request has none.
	byName := []string{"OrgPolicyService/CreatePolicy", "OrgPolicyService/DeletePolicy", "OrgPolicyService/UpdatePolicy", "SettingService/UpdateSetting"}
	got := map[mcpRow][]string{}
	for procedure, kindsOf := range mcpRequestKindTable {
		name := strings.TrimPrefix(procedure, "/bytebase.v1.")
		kinds := kindsOf(newRequestOf(t, procedure))
		require.Equal(t, slices.Contains(byName, name), kinds.refused != "", name)
		rows := slices.Concat(rowsOf(kinds.all), rowsOf(kinds.oneOf), rowsOf(kinds.later))
		slices.Sort(rows)
		for _, row := range slices.Compact(rows) {
			got[row] = append(got[row], name)
		}
	}
	for row, names := range want {
		require.ElementsMatch(t, strings.Fields(names), got[row], auth.MCPRowLabel(row))
	}
	require.Len(t, got, len(want))
}

// TestMCPFiltersMatchOnlyOnWhatTheirRowReads lists what every list filter can
// match on. A match tells what is stored, so a field that belongs to another row
// needs that row, as listDatabasesKinds does for a table.
func TestMCPFiltersMatchOnlyOnWhatTheirRowReads(t *testing.T) {
	t.Parallel()
	want := map[string]string{
		"GetListDatabaseFilter":              "engine environment exclude_unassigned instance name project table",
		"GetListInstanceFilter":              "engine environment host name port project resource_id state",
		"GetListProjectFilter":               "exclude_default name resource_id state",
		"GetAccountListFilter":               "email name project state",
		"GetListGroupFilter":                 "email name project title",
		"GetListPlanFilter":                  "change_database_config create_database_config create_time creator has_release has_rollout release spec_type state task_status title",
		"GetListRolloutFilter":               "task_type update_time",
		"GetIssueCommentListFilter":          "",
		"GetListAccessGrantFilter":           "container create_time creator expire_time export issue name query query_hash schema status target unmask",
		"GetSearchAuditLogsFilter":           "create_time",
		"GetListQueryHistoryFilter":          "database instance project statement type",
		"GetListQueryHistoriesCreatorFilter": "creator",
		"GetSearchSavedQueryFilter":          "creator folder name shared starred title",
		"GetListSavedQueryFilter":            "creator",
		"parseChangelogFilter":               "create_time has_schema_snapshot status",
		"getDatabaseMetadataFilter":          "schema table",
		"validateProjectInstanceListFilter":  "project",
		"getIssueFind":                       "approval_status create_time creator current_approver labels risk_level status type",
		"parseCategoryFilter":                "",
		// These only choose the request's rows and its projects.
		"listDatabasesKinds": "",
		"filterTermProjects": "project",
	}
	got := map[string]string{}
	inStore, err := filepath.Glob("../../store/*.go")
	require.NoError(t, err)
	files, err := filepath.Glob("*.go")
	require.NoError(t, err)
	for _, name := range append(files, inStore...) {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), name, nil, 0)
		require.NoError(t, err)
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			parses, fields := false, []string{}
			add := func(nodes ...ast.Expr) {
				for _, node := range nodes {
					if literal, ok := node.(*ast.BasicLit); ok && literal.Kind == token.STRING {
						fields = append(fields, strings.Trim(literal.Value, `"`))
					}
				}
			}
			ast.Inspect(fn.Body, func(node ast.Node) bool {
				switch node := node.(type) {
				case *ast.SelectorExpr:
					parses = parses || node.Sel.Name == "ParseCELFilter"
				case *ast.CaseClause:
					add(node.List...)
				case *ast.BinaryExpr:
					if on, ok := node.X.(*ast.Ident); ok && on.Name == "variable" {
						add(node.Y)
					}
				default:
				}
				return true
			})
			if parses {
				for _, param := range fn.Type.Params.List {
					if pointer, ok := param.Type.(*ast.StarExpr); ok {
						on, ok := pointer.X.(*ast.Ident)
						require.False(t, ok && on.Name == "Store", "%s looks something up for a filter, where TestMCPLookupsUseTheRowOfWhatTheyRead does not see it", fn.Name.Name)
					}
				}
				slices.Sort(fields)
				got[fn.Name.Name] = strings.Join(slices.Compact(fields), " ")
			}
		}
	}
	require.Equal(t, want, got)
}

func TestMCPIssueRequestRows(t *testing.T) {
	t.Parallel()
	roleRequest, change := &v1pb.Issue{Type: v1pb.Issue_ROLE_GRANT}, &v1pb.Issue{Type: v1pb.Issue_DATABASE_CHANGE}
	for _, tc := range []struct {
		name, procedure string
		request         proto.Message
		want            mcpRow
	}{
		{"a role request", v1connect.IssueServiceCreateIssueProcedure, &v1pb.CreateIssueRequest{Issue: roleRequest}, mcpRowRequestAccess},
		{"another issue", v1connect.IssueServiceCreateIssueProcedure, &v1pb.CreateIssueRequest{Issue: change}, mcpRowPropose},
		{"an update that may file a role request", v1connect.IssueServiceUpdateIssueProcedure, &v1pb.UpdateIssueRequest{Issue: roleRequest, AllowMissing: true}, mcpRowRequestAccess},
		{"an update that may create another issue", v1connect.IssueServiceUpdateIssueProcedure, &v1pb.UpdateIssueRequest{Issue: change, AllowMissing: true}, mcpRowPropose},
		{"an edit of a role request", v1connect.IssueServiceUpdateIssueProcedure, &v1pb.UpdateIssueRequest{Issue: roleRequest}, mcpRowPropose},
	} {
		require.Equal(t, []mcpRequestKind{quietKind(tc.want)}, mcpRequestKindTable[tc.procedure](tc.request).all, tc.name)
	}
}

// TestMCPGeneralFormsCoverWhatAsks holds every request that asks to a form: a
// request without one could be made by nobody.
func TestMCPGeneralFormsCoverWhatAsks(t *testing.T) {
	t.Parallel()
	ownTool := map[string]string{
		v1connect.IssueServiceApproveIssueProcedure: "decide_issue",
		v1connect.IssueServiceRejectIssueProcedure:  "decide_issue",
	}
	for procedure, kindsOf := range mcpRequestKindTable {
		kinds := kindsOf(newRequestOf(t, procedure))
		if kinds.refused != "" || len(kinds.actions())+len(actionsOf(kinds.oneOf)) == 0 {
			continue
		}
		if ownTool[procedure] == "" {
			require.True(t, mcpAsksWithGeneralForm(procedure), procedure)
		}
	}
	for procedure := range mcpGeneralForms {
		require.Contains(t, mcpRequestKindTable, procedure)
	}
}

// An answered request only finds out whether it still asks, so one that does not
// ask stops before its handler, whatever method it is sent to.
func TestMCPAnsweredRequestReachesOnlyAHandlerThatAsks(t *testing.T) {
	t.Parallel()
	in := &mcpConfirmInterceptor{forms: &mcpForms{}}
	reached := map[string]bool{}
	for procedure := range mcpRequestKindTable {
		if mcpAsksWithGeneralForm(procedure) {
			continue // TestMCPGeneralForms holds these, which read what is stored.
		}
		if _, err := in.confirm(auth.WithMCPAnswered(context.Background()), procedure, newRequestOf(t, procedure)); err == nil {
			reached[procedure] = true
		} else {
			require.Empty(t, changeToConfirm(t, err).Digest, procedure)
		}
	}
	require.Equal(t, mcpHandlerAsks, reached)
}

func newRequestOf(t *testing.T, procedure string) proto.Message {
	t.Helper()
	name := protoreflect.FullName(strings.ReplaceAll(strings.TrimPrefix(procedure, "/"), "/", "."))
	descriptor, err := protoregistry.GlobalFiles.FindDescriptorByName(name)
	require.NoError(t, err)
	message, err := protoregistry.GlobalTypes.FindMessageByName(descriptor.(protoreflect.MethodDescriptor).Input().FullName())
	require.NoError(t, err)
	return message.New().Interface()
}

// customizedCeiling is a workspace on Customized with rows on.
func customizedCeiling(rows ...auth.MCPRow) mcpGateStore {
	return mcpGateStore{setting: &storepb.MCPSetting{Capability: storepb.MCPSetting_CUSTOMIZED, Customized: &storepb.MCPSetting_Customized{AllowedRows: rows}}}
}

// everyMCPRow reads the rows off the proto, not off the server's own list.
func everyMCPRow() []auth.MCPRow {
	var rows []auth.MCPRow
	for number := range storepb.MCPSetting_Customized_Row_name {
		if number != 0 {
			rows = append(rows, auth.MCPRow(number))
		}
	}
	slices.Sort(rows)
	return rows
}

func mcpRowsWithout(off ...auth.MCPRow) []auth.MCPRow {
	return slices.DeleteFunc(everyMCPRow(), func(row auth.MCPRow) bool { return slices.Contains(off, row) })
}

// TestMCPGateServesOnlyAllowedRows has the rows each kind of request uses, as
// docs/design/mcp-customized-mode.md gives them. Every request carries the user's
// confirmation, so a refusal is the row's.
func mailTest(password string, authentication v1pb.EmailSetting_SMTPConfig_Authentication) *v1pb.TestEmailSettingRequest {
	return &v1pb.TestEmailSettingRequest{EmailSetting: &v1pb.EmailSetting{Config: &v1pb.EmailSetting_Smtp{Smtp: &v1pb.EmailSetting_SMTPConfig{Host: "smtp.example.com", Password: password, Authentication: authentication}}}}
}

func TestMCPGateServesOnlyAllowedRows(t *testing.T) {
	t.Parallel()
	const (
		schemas     = storepb.MCPSetting_Customized_READ_SCHEMAS
		queries     = storepb.MCPSetting_Customized_RUN_READ_ONLY_QUERIES
		readChanges = storepb.MCPSetting_Customized_READ_CHANGES
		basics      = storepb.MCPSetting_Customized_READ_WORKSPACE
		auditLog    = storepb.MCPSetting_Customized_READ_AUDIT_LOG
		policies    = storepb.MCPSetting_Customized_READ_POLICIES
		export      = storepb.MCPSetting_Customized_EXPORT_QUERY_RESULTS
		saved       = storepb.MCPSetting_Customized_MANAGE_SAVED_QUERIES
		propose     = storepb.MCPSetting_Customized_PROPOSE_CHANGES
		rollOut     = storepb.MCPSetting_Customized_ROLL_OUT_CHANGES
		decide      = storepb.MCPSetting_Customized_DECIDE_ISSUES
		request     = storepb.MCPSetting_Customized_REQUEST_ACCESS
		dataAccess  = storepb.MCPSetting_Customized_MANAGE_DATA_ACCESS
		instances   = storepb.MCPSetting_Customized_MANAGE_INSTANCES
		databases   = storepb.MCPSetting_Customized_MANAGE_DATABASES
		projects    = storepb.MCPSetting_Customized_MANAGE_PROJECTS
		accounts    = storepb.MCPSetting_Customized_MANAGE_SERVICE_ACCOUNTS
		workspace   = storepb.MCPSetting_Customized_MANAGE_WORKSPACE_SETTINGS
		services    = storepb.MCPSetting_Customized_MANAGE_CONNECTED_SERVICES
		users       = storepb.MCPSetting_Customized_MANAGE_USERS
		roles       = storepb.MCPSetting_Customized_MANAGE_CUSTOM_ROLES
		signIn      = storepb.MCPSetting_Customized_MANAGE_SIGN_IN
		changeRules = storepb.MCPSetting_Customized_MANAGE_CHANGE_POLICIES
		dataRules   = storepb.MCPSetting_Customized_MANAGE_DATA_POLICIES
		full        = v1pb.ChangelogView_CHANGELOG_VIEW_FULL
	)
	rows := func(rows ...auth.MCPRow) []auth.MCPRow { return rows }
	profile := func(paths ...string) *v1pb.UpdateSettingRequest {
		return &v1pb.UpdateSettingRequest{Setting: &v1pb.Setting{Name: "settings/WORKSPACE_PROFILE"}, UpdateMask: &fieldmaskpb.FieldMask{Paths: paths}}
	}
	covered := map[auth.MCPRow]bool{}
	for _, tc := range []struct {
		name      string
		procedure string
		request   proto.Message
		// uses are the rows the request needs, all of them, and either the rows of
		// which it needs one.
		uses, either []auth.MCPRow
	}{
		{"a database's tables", v1connect.DatabaseServiceGetDatabaseMetadataProcedure, nil, rows(schemas), nil},
		{"a database's schema", v1connect.DatabaseServiceGetDatabaseSchemaProcedure, nil, rows(schemas), nil},
		{"a database's schema as files", v1connect.DatabaseServiceGetDatabaseSDLSchemaProcedure, nil, rows(schemas), nil},
		{"one object's schema", v1connect.DatabaseServiceGetSchemaStringProcedure, nil, rows(schemas), nil},
		{"a query", v1connect.SQLServiceQueryProcedure, nil, rows(queries), nil},
		{"the user's own query history", v1connect.QueryHistoryServiceSearchQueryHistoriesProcedure, nil, rows(queries), nil},
		{"one of the user's queries", v1connect.QueryHistoryServiceGetQueryHistoryProcedure, nil, rows(queries), nil},
		{"the user's own query history, by its old name", v1connect.SQLServiceSearchQueryHistoriesProcedure, nil, rows(queries), nil},
		{"one of the user's queries, by its old name", v1connect.SQLServiceGetQueryHistoryProcedure, nil, rows(queries), nil},
		{"a saved query", v1connect.SavedQueryServiceGetSavedQueryProcedure, nil, nil, rows(queries, saved)},
		{"finding saved queries", v1connect.SavedQueryServiceSearchSavedQueriesProcedure, nil, nil, rows(queries, saved)},
		{"the folders of saved queries", v1connect.SavedQueryServiceSearchSavedQueryFoldersProcedure, nil, nil, rows(queries, saved)},
		{"who a saved query is shared with", v1connect.SavedQueryServiceGetSavedQueryPolicyProcedure, nil, nil, rows(queries, saved)},
		{"an instance's database roles", v1connect.InstanceRoleServiceListInstanceRolesProcedure, nil, rows(basics), nil},
		{"a project", v1connect.ProjectServiceGetProjectProcedure, nil, rows(basics), nil},
		{"an issue", v1connect.IssueServiceGetIssueProcedure, nil, rows(readChanges), nil},
		{"a changelog", v1connect.ChangelogServiceGetChangelogProcedure, &v1pb.GetChangelogRequest{}, rows(readChanges), nil},
		{"a changelog with its schema", v1connect.ChangelogServiceGetChangelogProcedure, &v1pb.GetChangelogRequest{View: full}, rows(readChanges, schemas), nil},
		{"changelogs with their schemas", v1connect.ChangelogServiceListChangelogsProcedure, &v1pb.ListChangelogsRequest{View: full}, rows(readChanges, schemas), nil},
		{"the audit log", v1connect.AuditLogServiceSearchAuditLogsProcedure, nil, rows(auditLog), nil},
		{"other people's query history", v1connect.QueryHistoryServiceListQueryHistoriesProcedure, nil, rows(auditLog), nil},
		{"other people's query history, by its old name", v1connect.SQLServiceListQueryHistoriesProcedure, nil, rows(auditLog), nil},
		{"the workspace's roles", v1connect.RoleServiceListRolesProcedure, nil, rows(policies), nil},

		{"an export", v1connect.SQLServiceExportProcedure, nil, rows(export, queries), nil},
		{"a new saved query", v1connect.SavedQueryServiceCreateSavedQueryProcedure, nil, rows(saved), nil},
		{"a new plan", v1connect.PlanServiceCreatePlanProcedure, nil, rows(propose), nil},
		{"a comment", v1connect.IssueServiceCreateIssueCommentProcedure, &v1pb.CreateIssueCommentRequest{IssueComment: &v1pb.IssueComment{Comment: "c"}}, rows(propose), nil},
		{"a comment on a line of a stored statement", v1connect.IssueServiceCreateIssueCommentProcedure, &v1pb.CreateIssueCommentRequest{IssueComment: &v1pb.IssueComment{StatementAnchor: &v1pb.StatementAnchor{}}}, rows(propose, readChanges), nil},
		{"a reply in a thread", v1connect.IssueServiceCreateIssueCommentProcedure, &v1pb.CreateIssueCommentRequest{IssueComment: &v1pb.IssueComment{Root: new("projects/p/issues/1/issueComments/1")}}, rows(propose, readChanges), nil},
		{"an edited comment", v1connect.IssueServiceUpdateIssueCommentProcedure, &v1pb.UpdateIssueCommentRequest{UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"comment"}}}, rows(propose), nil},
		{"a resolved thread", v1connect.IssueServiceUpdateIssueCommentProcedure, &v1pb.UpdateIssueCommentRequest{UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"thread_state"}}}, rows(propose, readChanges), nil},
		{"a comment on a stored statement that an update creates", v1connect.IssueServiceUpdateIssueCommentProcedure, &v1pb.UpdateIssueCommentRequest{AllowMissing: true, IssueComment: &v1pb.IssueComment{StatementAnchor: &v1pb.StatementAnchor{}}}, rows(propose, readChanges), nil},
		{"a revision", v1connect.RevisionServiceBatchCreateRevisionsProcedure, &v1pb.BatchCreateRevisionsRequest{Requests: []*v1pb.CreateRevisionRequest{{Revision: &v1pb.Revision{Version: "1"}}}}, rows(propose, readChanges), nil},
		{"a new change issue", v1connect.IssueServiceCreateIssueProcedure, &v1pb.CreateIssueRequest{Issue: &v1pb.Issue{Type: v1pb.Issue_DATABASE_CHANGE}}, rows(propose), nil},
		{"comparing two schemas", v1connect.DatabaseServiceDiffSchemaProcedure, nil, rows(propose, schemas), nil},
		{"comparing two versions of the tables", v1connect.DatabaseServiceDiffMetadataProcedure, nil, rows(propose, schemas), nil},
		{"comparing with an earlier schema", v1connect.DatabaseServiceDiffSchemaProcedure, &v1pb.DiffSchemaRequest{Target: &v1pb.DiffSchemaRequest_Changelog{Changelog: "instances/i/databases/d/changelogs/1"}}, rows(propose, schemas, readChanges), nil},
		{"comparing from an earlier schema", v1connect.DatabaseServiceDiffSchemaProcedure, &v1pb.DiffSchemaRequest{Name: "instances/i/databases/d/changelogs/1"}, rows(propose, schemas, readChanges), nil},
		{"checking a versioned release", v1connect.ReleaseServiceCheckReleaseProcedure, &v1pb.CheckReleaseRequest{Release: &v1pb.Release{Type: v1pb.Release_VERSIONED}}, rows(propose, schemas, readChanges, queries), nil},
		{"checking a declarative release", v1connect.ReleaseServiceCheckReleaseProcedure, &v1pb.CheckReleaseRequest{Release: &v1pb.Release{Type: v1pb.Release_DECLARATIVE}}, rows(propose, schemas, readChanges), nil},
		{"a new policy of review rules", v1connect.OrgPolicyServiceCreatePolicyProcedure, &v1pb.CreatePolicyRequest{Policy: &v1pb.Policy{Type: v1pb.PolicyType_REVIEW_RULE}}, rows(changeRules, policies), nil},
		{"a new rollout policy", v1connect.OrgPolicyServiceCreatePolicyProcedure, &v1pb.CreatePolicyRequest{Policy: &v1pb.Policy{Type: v1pb.PolicyType_ROLLOUT_POLICY}}, rows(changeRules), nil},
		{"a sign-in provider test with the stored secret", v1connect.IdentityProviderServiceTestIdentityProviderProcedure, nil, rows(signIn, policies), nil},
		{"a new rollout", v1connect.RolloutServiceCreateRolloutProcedure, nil, rows(rollOut), nil},
		{"running tasks", v1connect.RolloutServiceBatchRunTasksProcedure, nil, rows(rollOut, readChanges), nil},
		{"skipping tasks", v1connect.RolloutServiceBatchSkipTasksProcedure, nil, rows(rollOut), nil},
		{"canceling task runs", v1connect.RolloutServiceBatchCancelTaskRunsProcedure, nil, rows(rollOut), nil},
		{"approving an issue", v1connect.IssueServiceApproveIssueProcedure, nil, rows(decide, readChanges), nil},
		{"a new role request", v1connect.IssueServiceCreateIssueProcedure, &v1pb.CreateIssueRequest{Issue: &v1pb.Issue{Type: v1pb.Issue_ROLE_GRANT}}, rows(request), nil},
		{"a new access request", v1connect.AccessGrantServiceCreateAccessGrantProcedure, nil, rows(request), nil},
		{"a retried approval check", v1connect.IssueServiceRetryIssueApprovalProcedure, nil, nil, rows(propose, request)},
		{"an issue sent back for review", v1connect.IssueServiceRequestIssueProcedure, nil, nil, rows(propose, request)},
		{"a reactivated access grant", v1connect.AccessGrantServiceActivateAccessGrantProcedure, nil, rows(dataAccess, readChanges), nil},

		{"a new instance", v1connect.InstanceServiceCreateInstanceProcedure, nil, rows(instances), nil},
		{"a new database group", v1connect.DatabaseGroupServiceCreateDatabaseGroupProcedure, nil, rows(databases), nil},
		{"an archived project", v1connect.ProjectServiceDeleteProjectProcedure, nil, rows(projects), nil},
		{"a project's members", v1connect.ProjectServiceSetIamPolicyProcedure, nil, rows(policies), rows(users, accounts)},
		{"a new service account", v1connect.ServiceAccountServiceCreateServiceAccountProcedure, nil, rows(accounts), nil},
		{"the mail server test", v1connect.SettingServiceTestEmailSettingProcedure, mailTest("sent", v1pb.EmailSetting_SMTPConfig_PLAIN), rows(services), nil},
		{"the mail server test with the stored password", v1connect.SettingServiceTestEmailSettingProcedure, mailTest("", v1pb.EmailSetting_SMTPConfig_PLAIN), rows(services, policies), nil},
		{"a test of a mail server that takes no password", v1connect.SettingServiceTestEmailSettingProcedure, mailTest("", v1pb.EmailSetting_SMTPConfig_AUTHENTICATION_NONE), rows(services), nil},
		{"databases by name", v1connect.DatabaseServiceListDatabasesProcedure, &v1pb.ListDatabasesRequest{Filter: `name.contains("table") || name == "table"`}, rows(basics), nil},
		{"databases by table", v1connect.DatabaseServiceListDatabasesProcedure, &v1pb.ListDatabasesRequest{Filter: `engine == "POSTGRES" && (name == "hr" || table == "salary")`}, rows(basics, schemas), nil},
		{"databases by part of a table's name", v1connect.DatabaseServiceSearchDatabasesProcedure, &v1pb.SearchDatabasesRequest{Filter: `table.contains("sal")`}, rows(basics, schemas), nil},
		{"a new group", v1connect.GroupServiceCreateGroupProcedure, nil, rows(users), nil},
		{"a new group with members", v1connect.GroupServiceCreateGroupProcedure, &v1pb.CreateGroupRequest{Group: &v1pb.Group{Members: []*v1pb.GroupMember{{Member: "users/a@example.com"}}}}, rows(users, policies), nil},
		{"a project's title", v1connect.ProjectServiceUpdateProjectProcedure, &v1pb.UpdateProjectRequest{UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"title"}}}, rows(projects), nil},
		{"a project's classification", v1connect.ProjectServiceUpdateProjectProcedure, &v1pb.UpdateProjectRequest{UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"title", "data_classification_config_id"}}}, rows(projects, policies), nil},
		{"a changed role", v1connect.RoleServiceUpdateRoleProcedure, nil, rows(roles, policies), nil},
		{"a deleted sign-in provider", v1connect.IdentityProviderServiceDeleteIdentityProviderProcedure, nil, rows(signIn, policies), nil},
		{"a service account's name", v1connect.ServiceAccountServiceUpdateServiceAccountProcedure, &v1pb.UpdateServiceAccountRequest{UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"title"}}}, rows(accounts), nil},
		{"a new role", v1connect.RoleServiceCreateRoleProcedure, nil, rows(roles), nil},
		{"the external URL", v1connect.SettingServiceUpdateSettingProcedure, profile("value.workspace_profile.external_url"), rows(workspace, policies), nil},
		{"the external URL and MFA", v1connect.SettingServiceUpdateSettingProcedure,
			profile("value.workspace_profile.external_url", "value.workspace_profile.require_mfa"), rows(workspace, signIn, policies), nil},
		{"the approval rules", v1connect.SettingServiceUpdateSettingProcedure, &v1pb.UpdateSettingRequest{Setting: &v1pb.Setting{Name: "settings/WORKSPACE_APPROVAL"}}, rows(policies), rows(changeRules, dataRules)},
		{"environments", v1connect.SettingServiceUpdateSettingProcedure, &v1pb.UpdateSettingRequest{Setting: &v1pb.Setting{Name: "settings/ENVIRONMENT"}}, rows(changeRules, policies), nil},
		{"semantic types", v1connect.SettingServiceUpdateSettingProcedure, &v1pb.UpdateSettingRequest{Setting: &v1pb.Setting{Name: "settings/SEMANTIC_TYPES"}}, rows(dataRules, policies), nil},
	} {
		for _, row := range append(slices.Clone(tc.uses), tc.either...) {
			covered[row] = true
		}
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			message := tc.request
			if message == nil {
				message = newRequestOf(t, tc.procedure)
			}
			send := func(scope string, on ...auth.MCPRow) mcpGateResult {
				ctx := auth.WithMCPConfirmedDecision(context.Background(), auth.MCPConfirmedDecision{
					Procedure: tc.procedure, Request: auth.MCPRequestDigest(message), Actions: auth.MCPActions(),
				})
				return invokeMCPGateFrom(ctx, t, customizedCeiling(on...),
					&common.AuthContext{MCPMethodClass: mcpClassOf(t, tc.procedure), DelegatedGrant: &common.DelegatedGrant{Scope: scope}}, tc.procedure, message)
			}
			refused := func(got mcpGateResult, off auth.MCPRow) {
				t.Helper()
				require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(got.err))
				require.False(t, got.dispatched)
				require.True(t, got.auditMarked)
				require.Contains(t, got.err.Error(), `"`+auth.MCPRowLabel(off)+`"`)
				require.Contains(t, got.err.Error(), auth.MCPCeilingLocation)
			}

			for _, off := range tc.uses {
				refused(send("", mcpRowsWithout(off)...), off)
				if isRead := mcpClassOf(t, tc.procedure) == v1pb.MCPMethodClass_READ; isRead || off != policies && off != readChanges {
					// The admin turned it off, so connecting again would not help.
					refused(send(auth.MCPScopeReadOnly, mcpRowsWithout(off)...), off)
				}
			}
			if len(tc.either) > 0 {
				got := send("", mcpRowsWithout(tc.either...)...)
				for _, row := range tc.either {
					refused(got, row)
				}
			}
			for _, one := range tc.either {
				require.NoError(t, send("", append(slices.Clone(tc.uses), one)...).err, "%v is enough", one)
			}
			if len(tc.either) == 0 {
				require.NoError(t, send("", tc.uses...).err, "no other row is needed")
			}
			if tc.procedure == v1connect.SavedQueryServiceGetSavedQueryProcedure {
				require.NoError(t, send(auth.MCPScopeReadOnly, queries).err)
				got := send(auth.MCPScopeReadOnly, saved)
				require.False(t, got.dispatched)
				require.ErrorContains(t, got.err, "approved as Read only")
			}
			if mcpClassOf(t, tc.procedure) == v1pb.MCPMethodClass_WRITE {
				got := send(auth.MCPScopeReadOnly, everyMCPRow()...)
				require.False(t, got.dispatched)
				require.True(t, got.auditMarked)
				require.ErrorContains(t, got.err, "approved as Read only")
			}
		})
	}
	// The statement check holds this row: every query is one method.
	covered[storepb.MCPSetting_Customized_RUN_DML_DDL] = true
	require.ElementsMatch(t, everyMCPRow(), slices.Collect(maps.Keys(covered)), "every row has a request here")
}

// A form shows what the request changes, so asking uses the row that reads it.
// The proto says which method reads the resource of each write.
func TestMCPAskingUsesTheRowOfWhatTheFormShows(t *testing.T) {
	t.Parallel()
	readOf := map[protoreflect.Name]string{}
	for _, method := range mcpClassificationsFromDescriptors(t) {
		if name := path.Base(method.procedure); method.class == v1pb.MCPMethodClass_READ && strings.HasPrefix(name, "Get") {
			readOf[protoreflect.Name(path.Dir(method.procedure)+strings.TrimPrefix(name, "Get"))] = method.procedure
		}
	}
	checked := 0
	for _, method := range mcpClassificationsFromDescriptors(t) {
		service, name := path.Dir(method.procedure), path.Base(method.procedure)
		verb := regexp.MustCompile(`^(Update|Set|Delete|Undelete|Activate|Approve|Reject)`).FindString(name)
		read, ok := readOf[protoreflect.Name(service+strings.TrimPrefix(name, verb))]
		asks := mcpAsksWithGeneralForm(method.procedure) || verb == "Approve" || verb == "Reject"
		if verb == "" || !ok || !asks {
			continue
		}
		row := mcpRequestKindTable[read](nil).all[0].row
		if row == mcpRowReadWorkspace {
			continue
		}
		checked++
		step, _ := auth.MCPConfirmingStep(method.procedure, newRequestOf(t, method.procedure))
		gotRead, gotRow := step.Read()
		require.Equal(t, read, gotRead, method.procedure)
		require.Equal(t, row, gotRow, method.procedure)
	}
	require.Equal(t, 25, checked)
}

// mcpFormReads are the reads of the forms that no RPC of their own gives a row:
// the row that covers what the form then shows, or zero for a read that shows
// nothing stored, with the reason.
var mcpFormReads = map[string]struct {
	row mcpRow
	why string
}{
	"store.GetEffectiveReviewRulePolicy":   {row: mcpRowReadPolicies},
	"providers.getIdentityProviderMessage": {row: mcpRowReadPolicies},
	"store.GetSetting":                     {row: mcpRowReadPolicies},
	"store.GetUserByEmail":                 {row: mcpRowReadPolicies},
	"store.ListIdentityProviders":          {row: mcpRowReadPolicies},
	"store.ListProjectWebhooks":            {row: mcpRowReadWorkspace},
	"store.GetDatabase":                    {row: mcpRowReadWorkspace},
	"store.GetInstance":                    {row: mcpRowReadWorkspace},
	"store.GetDatabaseGroup":               {row: mcpRowReadWorkspace},
	"store.ListInstances":                  {row: mcpRowReadWorkspace},
	"store.ListDatabases":                  {row: mcpRowReadWorkspace},
	"store.ListDatabaseGroups":             {row: mcpRowReadWorkspace},
	"store.GetProject":                     {row: mcpRowReadWorkspace},
	"store.ListProjects":                   {row: mcpRowReadWorkspace},
	"store.ListDatabasesInEnvironments":    {row: mcpRowReadWorkspace},
	"store.ProjectsWithHistoryOnInstance":  {row: mcpRowReadWorkspace},
	"projects.getProjectMessage":           {row: mcpRowReadWorkspace},

	"store.GetDefaultProjectID":          {why: "the default project is named by no form"},
	"store.CountActiveAccessGrants":      {why: "counts what the change stops or starts"},
	"store.CountChangedByPurge":          {why: "counts what the change deletes"},
	"store.CountInstancesInEnvironments": {why: "counts what the change affects"},
	"store.CountMCPConnections":          {why: "counts what the change stops"},
	"store.CountOpenPlansTargeting":      {why: "counts what the change stops"},
	"store.CountWaitingTaskRuns":         {why: "counts what the change starts"},
	"store.GetGroupByName":               {why: "says whether the user loses access"},
	"store.GetWorkspaceIamPolicy":        {why: "says whether the user loses access"},
	"store.ListPolicies":                 {why: "counts the roles and exemptions the change gives back or takes"},
	"store.GetResourcesUsedByRole":       {why: "counts where the changed role is held"},
	"store.GetWorkspaceApprovalSetting":  {why: "says whether requests are then granted at once"},
	"store.GetDataClassificationSetting": {why: "counts the columns the change unmasks"},
	"store.GetMaskingRulePolicy":         {why: "counts the columns the change unmasks"},
	"store.GetSemanticTypesSetting":      {why: "counts the columns the change unmasks"},
	"store.ListCatalogedDatabases":       {why: "counts the columns the change unmasks"},
	"store.ListDBSchemas":                {why: "counts the columns the change unmasks"},
	"projects.iamManager":                {why: "says what the roles in the request allow"},
	"policies.findPolicyMessage":         {why: "refuses to create what is there already"},
	"accounts.parentProject":             {why: "checks the parent the request names"},
	"workloads.parentProject":            {why: "checks the parent the request names"},
	"instances.getProjectInstanceParent": {why: "checks the parent the request names"},
}

// TestMCPFormsReadNothingWithoutItsRow follows the code of every general form
// and warning to what it reads, so a new read fails until someone gives it a
// row or says why it needs none.
func TestMCPFormsReadNothingWithoutItsRow(t *testing.T) {
	t.Parallel()
	services := map[string]string{}
	for field := range reflect.TypeFor[mcpForms]().Fields() {
		services[field.Name] = strings.TrimPrefix(field.Type.String(), "*v1.")
	}
	delete(services, "licenseService")
	delete(services, "profile")

	functions := map[string]ast.Node{}
	forms := map[string][]ast.Node{}
	procedures := map[string]string{}
	for procedure := range mcpRequestKindTable {
		name := strings.TrimPrefix(procedure, "/bytebase.v1.")
		procedures[strings.ReplaceAll(name, "/", "")+"Procedure"] = procedure
	}
	files, err := filepath.Glob("mcp_confirm*.go")
	require.NoError(t, err)
	for _, name := range append(files, "org_policy_service.go", "mcp_console_parity.go") {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), name, nil, 0)
		require.NoError(t, err)
		ast.Inspect(file, func(node ast.Node) bool {
			switch node := node.(type) {
			case *ast.FuncDecl:
				if strings.HasPrefix(name, "mcp_co") {
					name := node.Name.Name
					if node.Recv != nil {
						name = "." + name
					}
					functions[name] = node.Body
				}
			case *ast.KeyValueExpr:
				// mcpSaveChecks runs the save itself, which shows nothing.
				key, ok := node.Key.(*ast.SelectorExpr)
				if ok && name != "mcp_confirm_check.go" && procedures[key.Sel.Name] != "" {
					forms[procedures[key.Sel.Name]] = append(forms[procedures[key.Sel.Name]], node.Value)
				}
			default:
			}
			return true
		})
	}
	readsOf := func(nodes []ast.Node) map[string]bool {
		reads, seen := map[string]bool{}, map[string]bool{}
		var follow func(ast.Node)
		follow = func(root ast.Node) {
			ast.Inspect(root, func(node ast.Node) bool {
				var called string
				switch node := node.(type) {
				case *ast.CallExpr:
					// createForm only asks its reader whether the name is taken.
					if form, ok := node.Fun.(*ast.Ident); ok && form.Name == "createForm" {
						for i, arg := range node.Args {
							if i != 2 {
								follow(arg)
							}
						}
						called = form.Name
						if !seen[called] {
							seen[called] = true
							follow(functions[called])
						}
						return false
					}
				case *ast.SelectorExpr:
					if on, ok := node.X.(*ast.SelectorExpr); ok && services[on.Sel.Name] != "" {
						reads[on.Sel.Name+"."+node.Sel.Name] = true
						return false
					}
					called = "." + node.Sel.Name
				case *ast.Ident:
					called = node.Name
				default:
				}
				if body, ok := functions[called]; ok && !seen[called] {
					seen[called] = true
					follow(body)
				}
				return true
			})
		}
		for _, node := range nodes {
			follow(node)
		}
		return reads
	}

	// A request whose form reads what is stored, where another one would not.
	requests := map[string]proto.Message{
		v1connect.OrgPolicyServiceCreatePolicyProcedure: &v1pb.CreatePolicyRequest{Policy: &v1pb.Policy{Type: v1pb.PolicyType_REVIEW_RULE}},
		v1connect.GroupServiceCreateGroupProcedure:      &v1pb.CreateGroupRequest{Group: &v1pb.Group{Members: []*v1pb.GroupMember{{}}}},
	}
	used := map[string]bool{}
	for procedure := range mcpGeneralForms {
		request := requests[procedure]
		if request == nil {
			request = newRequestOf(t, procedure)
		}
		step, _ := auth.MCPConfirmingStep(procedure, request)
		covered := append(step.Rows(), mcpRowReadWorkspace)
		require.NotEmpty(t, forms[procedure], procedure)
		for read := range readsOf(forms[procedure]) {
			field, method, _ := strings.Cut(read, ".")
			row := mcpFormReads[read].row
			if _, listed := mcpFormReads[read]; listed {
				used[read] = true
				require.True(t, (row == 0) != (mcpFormReads[read].why == ""), "%s has a row, or a reason to have none", read)
			} else {
				kindsOf, ok := mcpRequestKindTable["/bytebase.v1."+services[field]+"/"+method]
				require.True(t, ok, "the form of %s reads %s: give it a row in mcpFormReads, or say why it needs none", procedure, read)
				row = kindsOf(nil).all[0].row
			}
			if row != 0 {
				require.Contains(t, covered, row, "the form of %s shows what %s reads", procedure, read)
			}
		}
	}
	require.ElementsMatch(t, slices.Collect(maps.Keys(mcpFormReads)), slices.Collect(maps.Keys(used)), "every entry is still read")
}

// mcpCheckRows is the row that covers what each read of the store returns. A
// read that is not listed belongs to the workspace basics, which are always on,
// and mcpBasicReads names those.
var mcpCheckRows = map[mcpRow][]string{
	mcpRowReadChanges: {
		"GetAccessGrant", "GetActiveTaskRunCountForInstance", "GetChangelog", "GetIssue", "GetIssueComment", "GetPlan",
		"GetPlanCheckRun", "GetRelease", "GetReviewRun", "GetRevision", "GetSheetForProject", "GetSheetsForProject", "GetSyncHistory",
		"GetTaskRunV1", "ListAccessGrants", "ListActiveAccessGrants", "ListChangelogs", "ListIssueComment", "ListIssues", "ListPlanCheckRuns",
		"ListPlans", "ListReleaseCategories", "ListReleases", "ListRevisions", "ListTaskRunLogs", "ListTaskRuns",
		"ListTaskStatusCountByPlanIDs", "ListTasks", "MissingSheetsForProject",
	},
	mcpRowReadPolicies: {
		"BatchGetGroupsByName", "BatchGetUserGroups", "BatchGetUsersByEmails", "CountActivePrincipals", "CountActiveVCSProviderUsers",
		"CountSeatOccupyingUsers", "GetAISetting", "GetAccountByEmail",
		"GetDataClassificationSetting", "GetEffectiveQueryDataPolicy", "GetExportSetting", "GetGroupByName", "GetIdentityProvider",
		"GetMCPSettings", "GetPolicy", "GetProjectIamPolicy", "GetResourcesUsedByRole", "GetReviewConfig",
		"GetReviewConfigForDatabase", "GetRole", "GetRolloutPolicy", "GetServiceAccount", "GetSetting", "GetUserByEmail",
		"GetUserGroups", "GetWorkloadIdentity", "GetWorkspaceIamPolicy", "GetWorkspaceProfileSetting", "ListGroups",
		"ListIdentityProviders", "ListPolicies", "ListProjectIamPolicies", "ListReviewConfigs", "ListRoles", "ListServiceAccounts",
		"ListSettings", "ListUsers", "ListWorkloadIdentities",
	},
	mcpRowReadAuditLog: {
		"SearchAuditLogs",
	},
	mcpRowRunQueries: {
		"GetQueryHistory", "ListQueryHistories",
	},
	mcpRowReadSchemas: {
		"GetDBSchema", "GetDBSchemaSnapshot",
	},
	mcpRowSavedQueries: {
		"GetSavedQuery", "ListSavedQueries", "ListSavedQueryFolderPaths",
	},
}

var mcpBasicReads = []string{
	"CountActiveInstances", "FindWorkspace", "GetDatabase", "GetDatabaseGroup", "GetDefaultProjectID", "GetEnvironment", "GetEnvironmentByID", "GetInstance", "GetProject",
	"GetProjectByResourceID", "GetProjectWebhook", "GetSampleInstanceSetup", "GetWorkspaceByID", "GetWorkspaceID",
	"ListDatabaseGroups", "ListDatabases", "ListInstances", "ListProjectWebhooks", "ListProjects", "ListWorkspacesByEmail",
}

// mcpInTheReplyOnly is the reason of a read that a write does for its reply. A
// create is cut only where mcpNewResources says so, and
// TestMCPLookupsUseTheRowOfWhatTheyRead asks that of each.
const mcpInTheReplyOnly = "in the reply only, which leaveOutUnreadable cuts"

// mcpServerNames are the creates whose resource gets a number from the server, so
// nothing stored can point at it before.
var mcpServerNames = []string{v1connect.PlanServiceCreatePlanProcedure}

// mcpLookupsWithoutTheirRow are the reads that a method does without the row of
// what they return, as "function read", by why neither its reply nor a refusal
// gives any of it away.
var mcpLookupsWithoutTheirRow = func() map[string]string {
	reasons := map[string]string{}
	for why, reads := range map[string][]string{
		"the request acts on it: a refusal says it is not there, or the state that rules the request out": {
			"AccessGrantService.CreateAccessGrant GetAccessGrant",
			"AccessGrantService.RevokeAccessGrant GetAccessGrant",
			"InstanceService.UndeleteInstance GetActiveTaskRunCountForInstance",
			"IssueService.RetryIssueApproval GetIssue",
			"IssueService.RetryIssueApproval GetPlan",
			"IssueService.RunReview GetIssue",
			"IssueService.UpdateIssueComment GetIssueComment",
			"IssueService.buildIssueMessage GetPlan",
			"IssueService.findLinkedIssueForCreate GetIssue",
			"IssueService.getIssueMessage GetIssue",
			"IssueService.reviewIssue GetIssue",
			"PlanService.CancelPlanCheckRun GetPlanCheckRun",
			"PlanService.RunPlanChecks GetPlan",
			"PlanService.UpdatePlan GetPlan",
			"ReleaseService.DeleteRelease GetRelease",
			"ReleaseService.UndeleteRelease GetRelease",
			"RolloutService.BatchCancelTaskRuns GetIssue",
			"RolloutService.BatchCancelTaskRuns GetPlan",
			"RolloutService.BatchCancelTaskRuns ListTaskRuns",
			"RolloutService.CreateRollout GetIssue",
			"RolloutService.CreateRollout GetPlan",
			"RolloutService.CreateRollout ListTasks",
			"RolloutService.refuseUnconfirmedMCPRolloutCreation ListTasks",
			"RolloutService.BatchSkipTasks GetIssue",
			"RolloutService.BatchSkipTasks GetPlan",
			"RolloutService.BatchSkipTasks ListTasks",
			"checkReviewable GetPlan",
			"getAccessGrant GetAccessGrant",
		},
		"the request is made of it: a refusal says only that there is none of that name": {
			"IssueService.validateRequestedRole GetRole",
			"ReleaseService.CreateRelease MissingSheetsForProject",
			"validateSpecs GetRelease",
			"validateSpecs MissingSheetsForProject",
		},
		"a create says only that the name is taken": {
			"ServiceAccountService.CreateServiceAccount GetServiceAccount",
			"WorkloadIdentityService.CreateWorkloadIdentity GetWorkloadIdentity",
		},
		"the row is required when the request sends what is checked: TestMCPGateServesOnlyAllowedRows, TestMCPRoleRequestForSomeoneElseReadsUsers, TestMCPIssueFiltersOnSomeoneElseReadUsers": {
			"DatabaseService.getChangelogMetadata GetChangelog",
			"DatabaseService.getChangelogMetadata GetSyncHistory",
			"IssueService.buildIssueMessage GetUserByEmail",
			"IssueService.getUserByEmail GetAccountByEmail",
			"IssueService.setNextApproverRoles GetWorkspaceIamPolicy",
			"IssueService.setNextApproverRoles ListProjectIamPolicies",
			"IssueService.validateStatementAnchor GetSheetForProject",
			"IssueService.validateStatementAnchorSpec GetPlan",
			"ProjectService.UpdateProject GetDataClassificationSetting",
			"SettingService.TestEmailSetting GetSetting",
		},
		"a limit or a missing setting the refusal is about": {
			"AccessGrantService.CreateAccessGrant GetWorkspaceProfileSetting",
			"IssueService.buildIssueMessage GetWorkspaceProfileSetting",
			"IssueService.checkAReviewerRuns GetAISetting",
			"ProjectService.resolveSharePointDestination GetExportSetting",
			"SQLService.getQueryRestriction GetEffectiveQueryDataPolicy",
			"SQLService.prepareExportDestination GetExportSetting",
			"validateEmailWithDomains GetWorkspaceProfileSetting",
		},
		"the caller's own access": {
			"GetValidRolloutPolicyForEnvironment GetRolloutPolicy",
			"ProjectService.TestWebhook GetUserByEmail",
			"RolloutService.canUserRunEnvironmentTasks GetProjectIamPolicy",
			"RolloutService.canUserRunEnvironmentTasks GetWorkspaceIamPolicy",
			"SQLService.getQueryBindings GetProjectIamPolicy",
			"SQLService.getQueryBindings GetWorkspaceIamPolicy",
			"SQLService.preCheckAccess ListActiveAccessGrants",
			"SavedQueryService.callerGroups GetUserGroups",
			"ProjectService.mcpProjects GetMCPSettings",
			"convertToUsers BatchGetUserGroups",
		},
		"anyone may read it before signing in": {
			"AuthService.listLoginIdentityProviders ListIdentityProviders",
			"getAccountRestriction GetWorkspaceProfileSetting",
			"resolvePreLoginEmailSetting GetSetting",
		},
		"a count, the workspace's address, or whether a feature is on, which every signed-in user may read": {
			"ActuatorService.getActiveVCSUserCount CountActiveVCSProviderUsers",
			"ActuatorService.getServerInfo CountSeatOccupyingUsers",
			"ActuatorService.getServerInfo GetAISetting",
			"ActuatorService.getServerInfo GetWorkspaceProfileSetting",
			"ActuatorService.getUsedFeatures GetWorkspaceProfileSetting",
			"listAvailableIdentityProviders ListIdentityProviders",
		},
		"the part of it that the method's own row covers": {
			"DatabaseCatalogService.GetDatabaseCatalog GetDBSchema",
			"QueryHistoryService.paginatedQueryHistories ListQueryHistories",
		},
		"applied to the request, and no refusal compares the two": {
			"DatabaseCatalogService.UpdateDatabaseCatalog GetDBSchema",
			"IssueService.reviewIssue GetAccountByEmail",
			"ProjectService.CreateProject GetDataClassificationSetting",
			"ReleaseService.checkVersionedFiles GetReviewConfigForDatabase",
			"ReleaseService.runAIPoweredLintBatch GetAISetting",
			"RolloutService.refuseUnconfirmedMCPRolloutCreation GetRolloutPolicy",
			"SQLService.readsAView GetDBSchemaSnapshot",
			"SQLService.refuseStatementOutsideMCPProjects GetDBSchemaSnapshot",
			"SQLService.resolveWriteTargets GetDBSchemaSnapshot",
			"aiReviewStarts GetAISetting",
			"aiReviewStarts GetReviewRun",
			"createRolloutStarting GetRolloutPolicy",
			"getSheetContentBySha256 GetSheetForProject",
			"getVersionedRelease GetRelease",
			"requestRolloutCheck GetIssue",
			"startIssueWorkflow GetIssue",
		},
		mcpInTheReplyOnly: {
			"ReviewConfigService.convertToV1ReviewConfigs ListPolicies",
			"convertToPlans ListIssues",
			"convertToPlans ListPlanCheckRuns",
			"convertToPlans ListTaskStatusCountByPlanIDs",
		},
	} {
		for _, read := range reads {
			reasons[read] = why
		}
	}
	return reasons
}()

// TestMCPLookupsUseTheRowOfWhatTheyRead follows the handler of every method, in
// this package, to what it reads from the store. Comparing the request with
// something stored answers a question about it, also when a list only resolves
// its filter. So each read is under a row the method holds, or says why it tells
// nothing.
func TestMCPLookupsUseTheRowOfWhatTheyRead(t *testing.T) {
	t.Parallel()
	type function struct {
		name, receiver string
		body           ast.Node
	}
	functions := map[string]*function{}
	files, err := filepath.Glob("*.go")
	require.NoError(t, err)
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), name, nil, 0)
		require.NoError(t, err)
		for _, decl := range file.Decls {
			decl, ok := decl.(*ast.FuncDecl)
			if !ok || decl.Body == nil {
				continue
			}
			f := &function{name: decl.Name.Name, body: decl.Body}
			if decl.Recv != nil && len(decl.Recv.List[0].Names) == 1 {
				on := decl.Recv.List[0].Type
				if pointer, ok := on.(*ast.StarExpr); ok {
					on = pointer.X
				}
				if named, ok := on.(*ast.Ident); ok {
					f.name = named.Name + "." + f.name
					f.receiver = decl.Recv.List[0].Names[0].Name
				}
			}
			functions[f.name] = f
		}
	}
	storeReads := map[string]bool{}
	for method := range reflect.TypeFor[*store.Store]().Methods() {
		if regexp.MustCompile(`^(Get|List|Find|Count|Missing|Search|Has|BatchGet)`).MatchString(method.Name) {
			storeReads[method.Name] = true
		}
	}
	// The reads of a function, each as "function read", with what it calls.
	var follow func(f *function, seen map[*function]bool, reads map[string]bool)
	follow = func(f *function, seen map[*function]bool, reads map[string]bool) {
		if f == nil || seen[f] {
			return
		}
		seen[f] = true
		service, _, _ := strings.Cut(f.name, ".")
		ast.Inspect(f.body, func(node ast.Node) bool {
			switch node := node.(type) {
			case *ast.SelectorExpr:
				name := node.Sel.Name
				on, _ := node.X.(*ast.Ident)
				if on != nil && f.receiver != "" && on.Name == f.receiver && functions[service+"."+name] != nil {
					follow(functions[service+"."+name], seen, reads)
					return true
				}
				owner := ""
				if on != nil {
					owner = on.Name
				} else if field, ok := node.X.(*ast.SelectorExpr); ok {
					owner = field.Sel.Name
				}
				if storeReads[name] && slices.Contains([]string{"store", "stores", "s", "storeInstance"}, owner) {
					reads[f.name+" "+name] = true
				}
			case *ast.Ident:
				follow(functions[node.Name], seen, reads)
			default:
			}
			return true
		})
	}

	rowOf := map[string]mcpRow{}
	for row, reads := range mcpCheckRows {
		for _, read := range reads {
			rowOf[read] = row
		}
	}
	// Whether these ask depends on what they change, which an empty request does not say.
	requests := map[string]proto.Message{
		v1connect.SettingServiceUpdateSettingProcedure:  &v1pb.UpdateSettingRequest{Setting: &v1pb.Setting{Name: "settings/AI"}},
		v1connect.OrgPolicyServiceUpdatePolicyProcedure: &v1pb.UpdatePolicyRequest{Policy: &v1pb.Policy{Name: "workspaces/w/policies/masking_rule", Type: v1pb.PolicyType_MASKING_RULE}},
		v1connect.OrgPolicyServiceDeletePolicyProcedure: &v1pb.DeletePolicyRequest{Name: "workspaces/w/policies/masking_rule"},
	}
	used := map[string]bool{}
	checked := 0
	for procedure, kindsOf := range mcpRequestKindTable {
		service, method := path.Split(strings.TrimPrefix(procedure, "/bytebase.v1."))
		handler := functions[strings.TrimSuffix(service, "/")+"."+method]
		if handler == nil {
			continue
		}
		checked++
		request := requests[procedure]
		if request == nil {
			request = newRequestOf(t, procedure)
		}
		kinds := kindsOf(request)
		step, _ := auth.MCPConfirmingStep(procedure, request)
		held := rowsOf(kinds.all)
		if mcpClassOf(t, procedure) == v1pb.MCPMethodClass_READ {
			held = append(held, rowsOf(kinds.oneOf)...)
		}
		if len(kinds.actions())+len(actionsOf(kinds.oneOf)) > 0 || kinds.alwaysAsks {
			held = append(held, step.Rows()...)
		}
		reads := map[string]bool{}
		follow(handler, map[*function]bool{}, reads)
		for read := range reads {
			_, method, _ := strings.Cut(read, " ")
			if slices.Contains(mcpBasicReads, method) {
				used[method] = true
				continue
			}
			row, ok := rowOf[method]
			if !ok {
				t.Errorf("%s reads %s: give it its row in mcpCheckRows, or list it as a workspace basic", procedure, read)
				continue
			}
			used[method] = true
			if slices.Contains(held, row) {
				continue
			}
			used[read] = true
			if mcpLookupsWithoutTheirRow[read] == "" {
				t.Errorf("%s looks up what %s reads, and does not use %q: require the row, or say why it tells nothing", procedure, read, auth.MCPRowLabel(row))
			}
			if _, cut := mcpNewResources[procedure]; mcpLookupsWithoutTheirRow[read] == mcpInTheReplyOnly && mcpCreates(procedure) && !cut && !slices.Contains(mcpServerNames, procedure) {
				t.Errorf("%s replies with what %s finds under a name the request picked: add it to mcpNewResources", procedure, read)
			}
		}
	}
	require.Greater(t, checked, 150)
	listed := slices.Concat(mcpBasicReads, slices.Collect(maps.Keys(rowOf)), slices.Collect(maps.Keys(mcpLookupsWithoutTheirRow)))
	require.ElementsMatch(t, listed, slices.Collect(maps.Keys(used)), "every entry is still read")
}

// TestMCPHandlersThatAskHoldTheRowOfWhatTheyShow covers the questions no general
// form asks. The request table names every method whose handler asks.
func TestMCPHandlersThatAskHoldTheRowOfWhatTheyShow(t *testing.T) {
	t.Parallel()
	showsOnlyTheRequest := []string{
		v1connect.AccessGrantServiceCreateAccessGrantProcedure,
		v1connect.IssueServiceCreateIssueProcedure,
		v1connect.IssueServiceUpdateIssueProcedure,
		v1connect.SQLServiceQueryProcedure,
	}
	role := &v1pb.Issue{Type: v1pb.Issue_ROLE_GRANT}
	requests := map[string]proto.Message{
		v1connect.IssueServiceCreateIssueProcedure: &v1pb.CreateIssueRequest{Issue: role},
		v1connect.IssueServiceUpdateIssueProcedure: &v1pb.UpdateIssueRequest{Issue: role, AllowMissing: true},
	}
	asks := []string{}
	for procedure, kindsOf := range mcpRequestKindTable {
		request := requests[procedure]
		if request == nil {
			request = newRequestOf(t, procedure)
		}
		if len(kindsOf(request).later) == 0 && !mcpHandlerAsks[procedure] {
			continue
		}
		asks = append(asks, procedure)
		step, _ := auth.MCPConfirmingStep(procedure, request)
		_, row := step.Read()
		require.Equal(t, slices.Contains(showsOnlyTheRequest, procedure), row == 0, procedure)
	}
	require.Subset(t, asks, showsOnlyTheRequest)
	require.Subset(t, asks, []string{v1connect.RolloutServiceCreateRolloutProcedure, v1connect.RolloutServiceBatchRunTasksProcedure})
}

// TestMCPComputedRepliesUseTheRowsTheyRead covers the replies to a write that
// leaveOutUnreadable cannot cut, since they are no stored resource.
func TestMCPComputedRepliesUseTheRowsTheyRead(t *testing.T) {
	t.Parallel()
	want := map[string]struct {
		rows []mcpRow
		why  string
	}{
		"DatabaseService/DiffSchema":   {rows: []mcpRow{mcpRowReadSchemas}},
		"DatabaseService/DiffMetadata": {rows: []mcpRow{mcpRowReadSchemas}},
		"ReleaseService/CheckRelease":  {rows: []mcpRow{mcpRowReadSchemas, mcpRowReadChanges, mcpRowRunQueries}},
		"SQLService/Export":            {rows: []mcpRow{mcpRowRunQueries}},

		"InstanceService/ImportInstances":              {why: "the instances it made"},
		"InstanceService/ListInstanceDatabase":         {why: "database names, which every session may read"},
		"InstanceService/SyncInstance":                 {why: "database names, which every session may read"},
		"InstanceService/DiscoverNeonBranches":         {why: "what the API key in the request opens"},
		"IdentityProviderService/TestIdentityProvider": {why: "what the provider says about the person who just signed in to it"},
		"ProjectService/TestWebhook":                   {why: "whether the test message was sent"},
		"SettingService/TestEmailSetting":              {why: "whether the test message was sent"},
		"SavedQueryService/CreateSavedQuery":           {why: "managing saved queries is enough to read them"},
		"SavedQueryService/UpdateSavedQuery":           {why: "managing saved queries is enough to read them"},
		"SavedQueryService/UpdateSavedQueryStar":       {why: "managing saved queries is enough to read them"},
		"SavedQueryService/SetSavedQueryPolicy":        {why: "managing saved queries is enough to read them"},
		"SavedQueryService/MoveMySavedQueries":         {why: "how many it moved"},
		"WorkspaceService/RotateDirectorySyncToken":    {why: "the token it made"},
	}
	got := map[string]bool{}
	for _, method := range mcpClassificationsFromDescriptors(t) {
		if method.class != v1pb.MCPMethodClass_WRITE {
			continue
		}
		descriptor, err := methodOf(method.procedure)
		require.NoError(t, err)
		reply := descriptor.Output()
		if _, stored := mcpReadRows[reply.FullName()]; stored || reply.Fields().Len() == 0 {
			continue
		}
		onlyStored := true
		for i := range reply.Fields().Len() {
			message := reply.Fields().Get(i).Message()
			if message == nil {
				onlyStored = false
			} else if _, stored := mcpReadRows[message.FullName()]; !stored {
				onlyStored = false
			}
		}
		if onlyStored {
			continue
		}
		name := strings.TrimPrefix(method.procedure, "/bytebase.v1.")
		got[name] = true
		entry, listed := want[name]
		require.True(t, listed, "%s replies with something it works out: give the rows it reads, or say why it needs none", name)
		require.True(t, (len(entry.rows) == 0) != (entry.why == ""), name)
		require.Subset(t, rowsOf(mcpRequestKindTable[method.procedure](newRequestOf(t, method.procedure)).all), entry.rows, name)
	}
	require.ElementsMatch(t, slices.Collect(maps.Keys(want)), slices.Collect(maps.Keys(got)))
}

// TestMCPReadsUseTheRowOfWhatTheyReturn holds every read to the row of each
// stored resource in its reply, however deep. The server has no other list of
// them, so a resource whose row is off could otherwise be read inside another.
func TestMCPReadsUseTheRowOfWhatTheyReturn(t *testing.T) {
	t.Parallel()
	const own = "the caller's own account"
	const history = "the audit log's row covers other people's query history"
	why := map[string]string{
		"UserService/GetCurrentUser User":                     own,
		"QueryHistoryService/ListQueryHistories QueryHistory": history,
		"SQLService/ListQueryHistories QueryHistory":          history,
	}
	// mcpReadRows has no row for a resource that no method gets on its own.
	noRow := map[string]string{
		"InstanceRole": "a workspace basic", "Webhook": "part of its project, a workspace basic",
		"Stage": "only inside its rollout", "Task": "only inside its rollout",
		"SavedQuery": "either of two rows reads it",
	}
	used, unmapped := map[string]bool{}, map[string]bool{}
	for _, method := range mcpClassificationsFromDescriptors(t) {
		if method.class != v1pb.MCPMethodClass_READ {
			continue
		}
		descriptor, err := methodOf(method.procedure)
		require.NoError(t, err)
		kinds := mcpRequestKindTable[method.procedure](newRequestOf(t, method.procedure))
		rows := append(rowsOf(kinds.all), rowsOf(kinds.oneOf)...)
		seen := map[protoreflect.FullName]bool{}
		var walk func(message protoreflect.MessageDescriptor)
		walk = func(message protoreflect.MessageDescriptor) {
			if seen[message.FullName()] {
				return
			}
			seen[message.FullName()] = true
			if row, stored := mcpReadRows[message.FullName()]; stored && row != mcpRowReadWorkspace && !slices.Contains(rows, row) {
				name := fmt.Sprintf("%s %s", strings.TrimPrefix(method.procedure, "/bytebase.v1."), message.Name())
				used[name] = true
				require.NotEmpty(t, why[name], "%s: the reply holds it, and the request does not use its row", name)
			} else if !stored && proto.HasExtension(message.Options(), annotations.E_Resource) {
				unmapped[string(message.Name())] = true
				require.NotEmpty(t, noRow[string(message.Name())], "%s has no row", message.Name())
			}
			for i := range message.Fields().Len() {
				if nested := message.Fields().Get(i).Message(); nested != nil {
					walk(nested)
				}
			}
		}
		walk(descriptor.Output())
	}
	require.ElementsMatch(t, slices.Collect(maps.Keys(why)), slices.Collect(maps.Keys(used)))
	require.ElementsMatch(t, slices.Collect(maps.Keys(noRow)), slices.Collect(maps.Keys(unmapped)))
}

// TestMCPMethodsThatOpenADatabase lists the code of this package that connects to
// a database. SQL that a request brings may only run under a query row (R2, R3).
func TestMCPMethodsThatOpenADatabase(t *testing.T) {
	t.Parallel()
	want := map[string]string{
		"instance_service.go checkAndLogInstanceConnection": "tests the connection",
		"instance_service.go ListInstanceDatabase":          "lists the databases",
		"instance_service.go createInstanceWithSync":        "lists the databases",
		"rollout_service.go GetTaskRunSession":              "reads the sessions of a task run",
		"release_service_check.go checkVersionedFiles":      "estimates the release's SQL: checkReleaseKinds adds the query row",
		"sql_service.go AdminExecute":                       "never served over MCP",
		"sql_service.go Query":                              "runs the request's SQL, under the query row",
		"sql_service.go doExport":                           "runs the request's SQL, under the query row",
	}
	got := []string{}
	files, err := filepath.Glob("*.go")
	require.NoError(t, err)
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), name, nil, 0)
		require.NoError(t, err)
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				if call, ok := n.(*ast.SelectorExpr); ok && slices.Contains([]string{"GetAdminDatabaseDriver", "GetDataSourceDriver", "GetInstanceMeta"}, call.Sel.Name) {
					got = append(got, name+" "+fn.Name.Name)
				}
				return true
			})
		}
	}
	slices.Sort(got)
	require.ElementsMatch(t, slices.Collect(maps.Keys(want)), slices.Compact(got))
}

// A write replies with the whole resource, also when it changed nothing of it.
func TestMCPWriteRepliesWithNothingTheSessionMayNotRead(t *testing.T) {
	t.Parallel()
	const secret = "stored by someone else"
	stored := func(m proto.Message) proto.Message {
		var fill func(m protoreflect.Message, depth int)
		fill = func(m protoreflect.Message, depth int) {
			fields := m.Descriptor().Fields()
			for i := range fields.Len() {
				field := fields.Get(i)
				value := func() (protoreflect.Value, bool) {
					switch {
					case field.Kind() == protoreflect.StringKind && field.Name() == "name":
						return protoreflect.ValueOfString("its-name"), true
					case field.Kind() == protoreflect.StringKind:
						return protoreflect.ValueOfString(secret), true
					case field.Kind() == protoreflect.EnumKind && field.Enum().Values().Len() > 1:
						return protoreflect.ValueOfEnum(field.Enum().Values().Get(1).Number()), true
					case field.Kind() == protoreflect.BoolKind:
						return protoreflect.ValueOfBool(true), true
					default:
						return protoreflect.Value{}, false
					}
				}
				switch {
				case field.IsMap():
				case field.Message() != nil && depth == 0:
				case field.IsList() && field.Message() != nil:
					fill(m.Mutable(field).List().AppendMutable().Message(), depth-1)
				case field.Message() != nil:
					fill(m.Mutable(field).Message(), depth-1)
				case field.IsList():
					if v, ok := value(); ok {
						m.Mutable(field).List().Append(v)
					}
				default:
					if v, ok := value(); ok {
						m.Set(field, v)
					}
				}
			}
		}
		fill(m.ProtoReflect(), 3)
		return m
	}
	readable := []auth.MCPRow{mcpRowReadChanges, mcpRowReadPolicies}
	var shortened []string
	for _, method := range mcpClassificationsFromDescriptors(t) {
		if method.class != v1pb.MCPMethodClass_WRITE {
			continue
		}
		send := func(rows ...auth.MCPRow) (reply proto.Message, note string) {
			descriptor, err := methodOf(method.procedure)
			require.NoError(t, err)
			output, err := protoregistry.GlobalTypes.FindMessageByName(descriptor.Output().FullName())
			require.NoError(t, err)
			reply = stored(output.New().Interface())
			ctx := withMCPSettings(context.Background(), customizedCeiling(rows...).setting)
			return reply, leaveOutUnreadable(ctx, method.procedure, reply)
		}
		whole, note := send(everyMCPRow()...)
		require.Empty(t, note, method.procedure)
		reply, note := send(mcpRowsWithout(readable...)...)
		if proto.Equal(whole, reply) {
			require.Empty(t, note, method.procedure)
			continue
		}
		shortened = append(shortened, strings.TrimPrefix(method.procedure, "/bytebase.v1."))
		require.Regexp(t, "shows only the name|always leaves out", note, method.procedure)
		text := prototext.Format(reply)
		if created, ok := mcpNewResources[method.procedure]; ok {
			reply.ProtoReflect().Range(func(field protoreflect.FieldDescriptor, _ protoreflect.Value) bool {
				require.Contains(t, created.own, field.Name(), method.procedure)
				return true
			})
			continue
		}
		require.NotContains(t, text, secret, method.procedure)
		// Only names are left, whatever the type of what was there.
		for line := range strings.Lines(text) {
			require.Regexp(t, `^\s*(name:\s*"its-name"|\w+:?\s*\{|\}|)\s*$`, line, method.procedure)
		}
	}
	require.Equal(t, []string{
		"AccessGrantService/ActivateAccessGrant", "AccessGrantService/RevokeAccessGrant",
		"DatabaseCatalogService/UpdateDatabaseCatalog", "GroupService/UpdateGroup", "IdentityProviderService/UpdateIdentityProvider",
		"IssueService/ApproveIssue", "IssueService/CreateIssue", "IssueService/RejectIssue", "IssueService/RequestIssue", "IssueService/RetryIssueApproval",
		"IssueService/RunReview", "IssueService/UpdateIssue", "IssueService/UpdateIssueComment",
		"OrgPolicyService/UpdatePolicy", "PlanService/UpdatePlan", "ProjectService/SetIamPolicy",
		"ReleaseService/UndeleteRelease", "ReleaseService/UpdateRelease", "ReviewConfigService/CreateReviewConfig", "ReviewConfigService/UpdateReviewConfig",
		"RoleService/UpdateRole", "RolloutService/CreateRollout",
		"ServiceAccountService/UndeleteServiceAccount", "ServiceAccountService/UpdateServiceAccount", "SettingService/UpdateSetting",
		"UserService/UndeleteUser", "WorkloadIdentityService/UndeleteWorkloadIdentity", "WorkloadIdentityService/UpdateWorkloadIdentity",
		"WorkspaceService/SetIamPolicy",
	}, shortened)
}

// TestMCPCreatesReplyWithWhatTheyWereSent names every create, whose reply is
// shown whole: say of a new one that it takes nothing from what is stored, or cut
// what it takes in leaveOutUnreadable.
func TestMCPCreatesReplyWithWhatTheyWereSent(t *testing.T) {
	t.Parallel()
	var got []string
	for procedure := range mcpRequestKindTable {
		if mcpCreates(procedure) {
			got = append(got, strings.TrimPrefix(procedure, "/bytebase.v1."))
		}
	}
	require.ElementsMatch(t, []string{
		"AccessGrantService/CreateAccessGrant", "DatabaseGroupService/CreateDatabaseGroup", "GroupService/CreateGroup",
		"IdentityProviderService/CreateIdentityProvider", "InstanceService/CreateInstance", "IssueService/CreateIssueComment",
		"OrgPolicyService/CreatePolicy", "PlanService/CreatePlan", "ProjectService/CreateProject", "ReleaseService/CreateRelease",
		"RevisionService/BatchCreateRevisions", "RoleService/CreateRole",
		"SavedQueryService/CreateSavedQuery", "ServiceAccountService/CreateServiceAccount", "SheetService/BatchCreateSheets",
		"SheetService/CreateSheet", "WorkloadIdentityService/CreateWorkloadIdentity",
		// These take something from their plan, or from the approval rule they match.
		"IssueService/CreateIssue", "RolloutService/CreateRollout",
		// This one is listed with the tag policies that name it.
		"ReviewConfigService/CreateReviewConfig",
	}, got)

	without := withMCPSettings(context.Background(), customizedCeiling(mcpRowsWithout(mcpRowReadChanges)...).setting)
	created := &v1pb.Issue{
		Name: "projects/hr/issues/1", Title: "the plan's", Description: "the plan's", Labels: []string{"a"}, Plan: "projects/hr/plans/101", Draft: true,
		ApprovalStatus: v1pb.ApprovalStatus_PENDING, RiskLevel: v1pb.RiskLevel_HIGH, Approvers: []*v1pb.Issue_Approver{{Principal: "users/dba@example.com"}},
		ApprovalTemplate: &v1pb.ApprovalTemplate{Title: "a rule", Flow: &v1pb.ApprovalFlow{Roles: []string{"roles/workspaceDBA"}}},
	}
	want := &v1pb.Issue{Name: "projects/hr/issues/1", Plan: "projects/hr/plans/101", Draft: true, ApprovalStatus: v1pb.ApprovalStatus_PENDING}
	reply := proto.CloneOf(created)
	note := leaveOutUnreadable(without, v1connect.IssueServiceCreateIssueProcedure, reply)
	require.True(t, proto.Equal(want, reply), reply)
	require.Contains(t, note, auth.MCPRowLabel(mcpRowReadChanges))
	require.Equal(t, note, leaveOutUnreadable(without, v1connect.IssueServiceCreateIssueProcedure, proto.CloneOf(want)), "the note does not tell whether anything was there")
	every := withMCPSettings(context.Background(), customizedCeiling(everyMCPRow()...).setting)
	reply = proto.CloneOf(created)
	require.Empty(t, leaveOutUnreadable(every, v1connect.IssueServiceCreateIssueProcedure, reply))
	require.True(t, proto.Equal(created, reply))
}

// TestMCPAPanicOfTheConfirmationCheckRanNothing covers the check that runs after
// the permission check reports the handler reached.
func TestMCPAPanicOfTheConfirmationCheckRanNothing(t *testing.T) {
	t.Parallel()
	reached := func(next connect.ServerFunc) connect.ServerFunc {
		return func(ctx context.Context, spec connect.Spec, stream connect.ServerStream) error {
			setHandlerReached(ctx, true)
			return next(ctx, spec, stream)
		}
	}
	ctx := withMCPSettings(context.Background(), customizedCeiling(everyMCPRow()...).setting)
	ctx = context.WithValue(ctx, common.AuthContextKey, &common.AuthContext{DelegatedGrant: &common.DelegatedGrant{}})
	broken := &mcpConfirmInterceptor{}
	err := callUnary(ctx, v1connect.RoleServiceUpdateRoleProcedure, &v1pb.UpdateRoleRequest{Role: &v1pb.Role{Name: "roles/auditor", Title: "Reader"}, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"title"}}}, func(context.Context) (proto.Message, error) {
		return nil, errors.New("the handler ran")
	}, markNotRun, reached, broken.intercept)
	var notRun *notRunError
	require.ErrorAs(t, err, &notRun)
	require.ErrorContains(t, err, "internal error")
}

// TestMCPErrorsQuoteNoStoredText finds every error of the API that quotes a text
// someone wrote, since the gate cuts replies and not errors. An error names a
// resource as the request does.
func TestMCPErrorsQuoteNoStoredText(t *testing.T) {
	t.Parallel()
	allowed := map[string]string{
		"auth_service_idp.go: idp.Title":    "a sign-in, which no MCP session makes",
		"setting_service.go: tp.Title":      "the request's own",
		"project_service.go: project.Title": "project names are workspace basics",
	}
	raises := regexp.MustCompile(`(?:Errorf|Wrapf|NewError|workflowError|workflowWrap)$|^errors\.New$`)
	texts := []string{"Title", "Description", "Statement", "Comment", "Expression"}
	got := map[string]bool{}
	for _, pattern := range []string{"*.go", "../../component/review/*.go"} {
		files, err := filepath.Glob(pattern)
		require.NoError(t, err)
		for _, name := range files {
			if strings.HasSuffix(name, "_test.go") {
				continue
			}
			file, err := parser.ParseFile(token.NewFileSet(), name, nil, 0)
			require.NoError(t, err)
			ast.Inspect(file, func(node ast.Node) bool {
				call, ok := node.(*ast.CallExpr)
				if !ok || !raises.MatchString(types.ExprString(call.Fun)) {
					return true
				}
				for _, argument := range call.Args {
					ast.Inspect(argument, func(node ast.Node) bool {
						selected, ok := node.(*ast.SelectorExpr)
						if !ok {
							return true
						}
						owner := types.ExprString(selected.X)
						// The store keeps a plan's title in its Name.
						quotes := slices.Contains(texts, strings.TrimPrefix(selected.Sel.Name, "Get")) || selected.Sel.Name == "Name" && owner == "plan"
						if quotes && !strings.HasPrefix(owner, "req") {
							got[filepath.Base(name)+": "+types.ExprString(selected)] = true
						}
						return true
					})
				}
				return true
			})
		}
	}
	require.ElementsMatch(t, slices.Collect(maps.Keys(allowed)), slices.Collect(maps.Keys(got)))
}

// TestMCPErrorsLeaveOutWhatAStoredChangeHolds finds every function that works
// something out from a plan or a request for access, since the error can name what
// it holds. One about something stored leaves the reason out where it may not be
// read.
func TestMCPErrorsLeaveOutWhatAStoredChangeHolds(t *testing.T) {
	t.Parallel()
	works := regexp.MustCompile(`^(review\.(Evaluate\w+Approval|FindAndApplyApprovalTemplate)|plancheck\.(HasReviewTargets|DeriveCheckTargets)|GetPipelineCreate|createRolloutStarting|getPlanCheckRunFromPlan|getDatabaseGroupByName|getDatabaseMessagesByTargets)$`)
	leavesOut := []string{"changeContentsError", "retryApprovalError"}
	notStored := map[string]string{
		"CreateAccessGrant":    "the request's own",
		"settleMCPRoleRequest": "the request's own",
		"CreatePlan":           "the request's own",
		"UpdatePlan":           "the request's own",
		"GetDatabaseGroup":     "the group it names",
		"validateSpecs":        "the request's own",

		"createRolloutStarting":                  "returned to CreateRollout",
		"getPlanCheckRunFromPlan":                "returned to a function that is held to this",
		"getDatabaseMessagesByTargets":           "returned to a function that is held to this",
		"startIssueWorkflow":                     "logged",
		"getTaskCreatesFromChangeDatabaseConfig": "returned to GetPipelineCreate",
		"CreateRolloutAndPendingTasks":           "run by the server itself",
	}
	files, err := filepath.Glob("*.go")
	require.NoError(t, err)
	got := map[string]bool{}
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), name, nil, 0)
		require.NoError(t, err)
		for _, decl := range file.Decls {
			function, ok := decl.(*ast.FuncDecl)
			if !ok {
				continue
			}
			worked, leftOut := 0, 0
			ast.Inspect(function, func(node ast.Node) bool {
				if call, ok := node.(*ast.CallExpr); ok {
					called := types.ExprString(call.Fun)
					if works.MatchString(called) {
						worked++
					}
					if slices.Contains(leavesOut, called) {
						leftOut++
					}
				}
				return true
			})
			if worked > leftOut {
				got[function.Name.Name] = true
			}
		}
	}
	require.ElementsMatch(t, slices.Collect(maps.Keys(notStored)), slices.Collect(maps.Keys(got)))
}

// TestMCPApprovalRuleErrorsQuoteNoRule finds every place of this package that
// evaluates approval rules, since the error can quote a stored rule.
func TestMCPApprovalRuleErrorsQuoteNoRule(t *testing.T) {
	t.Parallel()
	evaluates := regexp.MustCompile(`review\.(Evaluate\w+Approval|FindAndApplyApprovalTemplate)\(`)
	found := 0
	files, err := filepath.Glob("*.go")
	require.NoError(t, err)
	for _, name := range files {
		// issue_hook.go only logs it.
		if strings.HasSuffix(name, "_test.go") || name == "issue_hook.go" {
			continue
		}
		source, err := os.ReadFile(name)
		require.NoError(t, err)
		calls := len(evaluates.FindAll(source, -1))
		if name == "mcp_request_kind.go" {
			calls++ // retryApprovalError passes on what a retry evaluated.
		}
		require.Equal(t, calls, strings.Count(string(source), "approvalRulesError(ctx, connect.")+strings.Count(string(source), "retryApprovalError(ctx, err)"), name)
		found += calls
	}
	require.NotZero(t, found)

	cause := errors.Wrap(&review.RuleError{Err: errors.New(`undeclared reference: resource.secret_factor == "payroll-db"`)}, "failed")
	for name, tc := range map[string]struct {
		ctx    context.Context
		quotes bool
	}{
		"in the console":        {context.Background(), true},
		"the rules may be read": {withMCPSettings(context.Background(), customizedCeiling(everyMCPRow()...).setting), true},
		"they may not":          {withMCPSettings(context.Background(), customizedCeiling(mcpRowsWithout(mcpRowReadPolicies)...).setting), false},
	} {
		err := approvalRulesError(tc.ctx, connect.CodeFailedPrecondition, "not filed", cause)
		require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err), name)
		require.Equal(t, tc.quotes, strings.Contains(err.Error(), "secret_factor"), name)
		require.ErrorContains(t, approvalRulesError(tc.ctx, connect.CodeFailedPrecondition, "not filed", errors.New("no such database")), "no such database", "a mistake in the request")
	}
}

// TestMCPRowsThatStoredDataSettles covers the requests the gate serves because
// one of two rows is on, and that turn out to use the other.
//
//nolint:tparallel // Subtests share one store and one record of the audit stream.
func TestMCPRowsThatStoredDataSettles(t *testing.T) {
	t.Parallel()
	const (
		changeRules = storepb.MCPSetting_Customized_MANAGE_CHANGE_POLICIES
		dataRules   = storepb.MCPSetting_Customized_MANAGE_DATA_POLICIES
		users       = storepb.MCPSetting_Customized_MANAGE_USERS
		accounts    = storepb.MCPSetting_Customized_MANAGE_SERVICE_ACCOUNTS
		propose     = storepb.MCPSetting_Customized_PROPOSE_CHANGES
		requests    = storepb.MCPSetting_Customized_REQUEST_ACCESS
	)
	service, stores := environmentSettingFixture(t)
	_, err := stores.UpsertSetting(context.Background(), &store.SettingMessage{Name: storepb.SettingName_WORKSPACE_APPROVAL, Workspace: "default", Value: &storepb.WorkspaceApprovalSetting{}})
	require.NoError(t, err)
	_, err = stores.UpsertSetting(context.Background(), &store.SettingMessage{Name: storepb.SettingName_WORKSPACE_PROFILE, Workspace: "default", Value: &storepb.WorkspaceProfileSetting{}})
	require.NoError(t, err)
	confirm := &mcpConfirmInterceptor{forms: newMCPForms(stores, service.licenseService, service.iamManager, service.profile, nil)}
	streamed := false
	withRows := func(rows ...auth.MCPRow) context.Context {
		streamed = false
		ctx := common.WithSetPermissionDenied(settingCallerContext("admin@example.com", true), func() { streamed = true })
		return withMCPSettings(ctx, customizedCeiling(rows...).setting)
	}
	refusedFor := func(t *testing.T, err error, off auth.MCPRow) {
		t.Helper()
		require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err), err)
		require.ErrorContains(t, err, `"`+auth.MCPRowLabel(off)+`"`)
		require.ErrorContains(t, err, auth.MCPCeilingLocation)
		require.True(t, streamed, "the refusal reaches the audit stream")
	}

	rule := func(source v1pb.WorkspaceApprovalSetting_Rule_Source) *v1pb.UpdateSettingRequest {
		return &v1pb.UpdateSettingRequest{Setting: &v1pb.Setting{Name: "settings/WORKSPACE_APPROVAL", Value: &v1pb.SettingValue{
			Value: &v1pb.SettingValue_WorkspaceApproval{WorkspaceApproval: &v1pb.WorkspaceApprovalSetting{Rules: []*v1pb.WorkspaceApprovalSetting_Rule{{
				Source: source, Condition: &expr.Expr{Expression: "true"},
				Template: &v1pb.ApprovalTemplate{Title: "Owner", Flow: &v1pb.ApprovalFlow{Roles: []string{"roles/projectOwner"}}},
			}}}},
		}}}
	}
	members := &v1pb.SetIamPolicyRequest{Resource: "projects/hr", Policy: &v1pb.IamPolicy{Bindings: []*v1pb.Binding{{Role: "roles/projectOwner", Members: []string{"user:admin@example.com"}}}}}
	for _, tc := range []struct {
		name, procedure string
		request         proto.Message
		resource        string
		action          auth.MCPAction
		uses, other     auth.MCPRow
	}{
		{"an approval rule for changes", v1connect.SettingServiceUpdateSettingProcedure, rule(v1pb.WorkspaceApprovalSetting_Rule_CHANGE_DATABASE), "settings/WORKSPACE_APPROVAL", auth.MCPActionManageChangePolicies, changeRules, dataRules},
		{"an approval rule for access requests", v1connect.SettingServiceUpdateSettingProcedure, rule(v1pb.WorkspaceApprovalSetting_Rule_REQUEST_ACCESS), "settings/WORKSPACE_APPROVAL", auth.MCPActionManageDataPolicies, dataRules, changeRules},
		{"a project's members", v1connect.ProjectServiceSetIamPolicyProcedure, members, "projects/hr", auth.MCPActionManageUsers, users, accounts},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := confirm.confirm(withRows(tc.other), tc.procedure, tc.request)
			refusedFor(t, err, tc.uses)
			_, err = confirm.confirm(withRows(tc.uses), tc.procedure, tc.request)
			require.Equal(t, []auth.MCPAction{tc.action}, changeToConfirm(t, err).Actions, "the user is asked")

			// A tool with a form of its own has asked already.
			ownForm := func(ctx context.Context) context.Context {
				return auth.WithMCPConfirmedDecision(ctx, auth.MCPConfirmedDecision{Procedure: tc.procedure, Resource: tc.resource, Actions: []auth.MCPAction{tc.action}})
			}
			_, err = confirm.confirm(ownForm(withRows(tc.other)), tc.procedure, tc.request)
			refusedFor(t, err, tc.uses)
			_, err = confirm.confirm(ownForm(withRows(tc.uses)), tc.procedure, tc.request)
			require.NoError(t, err)
		})
	}

	invalidRule := rule(v1pb.WorkspaceApprovalSetting_Rule_REQUEST_ACCESS)
	invalidRule.GetSetting().GetValue().GetWorkspaceApproval().GetRules()[0].Condition.Expression = "not a condition"
	unknownRole := proto.CloneOf(members)
	unknownRole.Policy.Bindings[0].Role = "roles/doesNotExist"
	for _, tc := range []struct {
		name, procedure string
		request         proto.Message
		uses, other     auth.MCPRow
	}{
		{"an approval rule the save would refuse", v1connect.SettingServiceUpdateSettingProcedure, invalidRule, dataRules, changeRules},
		{"a project role that does not exist", v1connect.ProjectServiceSetIamPolicyProcedure, unknownRole, users, accounts},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := confirm.confirm(withRows(tc.other), tc.procedure, tc.request)
			refusedFor(t, err, tc.uses)
			_, err = confirm.confirm(withRows(tc.uses), tc.procedure, tc.request)
			require.Error(t, err)
			require.False(t, streamed, "with the row on, the contents are refused: %v", err)
		})
	}

	t.Run("approval rules that stay the same need either row", func(t *testing.T) {
		same := &v1pb.UpdateSettingRequest{Setting: &v1pb.Setting{Name: "settings/WORKSPACE_APPROVAL", Value: &v1pb.SettingValue{
			Value: &v1pb.SettingValue_WorkspaceApproval{WorkspaceApproval: &v1pb.WorkspaceApprovalSetting{}},
		}}}
		for row, action := range map[auth.MCPRow]auth.MCPAction{changeRules: auth.MCPActionManageChangePolicies, dataRules: auth.MCPActionManageDataPolicies} {
			_, err := confirm.confirm(withRows(row), v1connect.SettingServiceUpdateSettingProcedure, same)
			require.Equal(t, []auth.MCPAction{action}, changeToConfirm(t, err).Actions, auth.MCPRowLabel(row))
			require.False(t, streamed, "nothing was refused")
		}
	})

	t.Run("an approval rule whose condition is renamed", func(t *testing.T) {
		stored := &storepb.WorkspaceApprovalSetting{Rules: []*storepb.WorkspaceApprovalSetting_Rule{{
			Source: storepb.WorkspaceApprovalSetting_Rule_CHANGE_DATABASE, Condition: &expr.Expr{Expression: "true", Title: "Before"},
			Template: &storepb.ApprovalTemplate{Title: "Owner", Flow: &storepb.ApprovalFlow{Roles: []string{"roles/projectOwner"}}},
		}}}
		_, err := stores.UpsertSetting(context.Background(), &store.SettingMessage{Name: storepb.SettingName_WORKSPACE_APPROVAL, Workspace: "default", Value: stored})
		require.NoError(t, err)
		renamed := rule(v1pb.WorkspaceApprovalSetting_Rule_CHANGE_DATABASE)
		renamed.GetSetting().GetValue().GetWorkspaceApproval().GetRules()[0].Condition.Title = "After"

		_, err = confirm.confirm(withRows(dataRules), v1connect.SettingServiceUpdateSettingProcedure, renamed)
		refusedFor(t, err, changeRules)
		_, err = confirm.confirm(withRows(changeRules), v1connect.SettingServiceUpdateSettingProcedure, renamed)
		facts := fmt.Sprint(changeToConfirm(t, err).Facts)
		require.Contains(t, facts, "After")
		require.Contains(t, facts, "Before")
	})

	t.Run("an approval rule sent back with an empty condition for none", func(t *testing.T) {
		for name, conditions := range map[string][2]*expr.Expr{"none stored": {nil, {}}, "an empty one stored": {{}, nil}} {
			stored := &storepb.WorkspaceApprovalSetting{Rules: []*storepb.WorkspaceApprovalSetting_Rule{{
				Condition: conditions[0], Template: &storepb.ApprovalTemplate{Title: "Fallback Rule", Flow: &storepb.ApprovalFlow{Roles: []string{"roles/projectOwner"}}},
			}}}
			_, err := stores.UpsertSetting(context.Background(), &store.SettingMessage{Name: storepb.SettingName_WORKSPACE_APPROVAL, Workspace: "default", Value: stored})
			require.NoError(t, err)
			request := rule(v1pb.WorkspaceApprovalSetting_Rule_REQUEST_ACCESS)
			rules := request.GetSetting().GetValue().GetWorkspaceApproval()
			rules.Rules = append(rules.Rules, &v1pb.WorkspaceApprovalSetting_Rule{
				Condition: conditions[1], Template: &v1pb.ApprovalTemplate{Title: "Fallback Rule", Flow: &v1pb.ApprovalFlow{Roles: []string{"roles/projectOwner"}}},
			})

			_, err = confirm.confirm(withRows(dataRules), v1connect.SettingServiceUpdateSettingProcedure, request)
			change := changeToConfirm(t, err)
			require.Equal(t, []auth.MCPAction{auth.MCPActionManageDataPolicies}, change.Actions, name)
			require.NotContains(t, fmt.Sprint(change.Facts), "Fallback Rule", name)
		}
	})

	issues := newIssueServiceForTest(t, stores)
	issues.licenseService = service.licenseService
	grant, err := stores.CreateAccessGrant(context.Background(), &store.AccessGrantMessage{
		ProjectID: "hr", Creator: "admin@example.com", Status: storepb.AccessGrant_PENDING,
		Payload: &storepb.AccessGrantPayload{Targets: []string{"instances/test-pg/databases/app"}, Query: "SELECT 1", RequestedDuration: durationpb.New(time.Hour)},
	})
	require.NoError(t, err)
	approver := &storepb.WorkspaceApprovalSetting{}
	for _, source := range []storepb.WorkspaceApprovalSetting_Rule_Source{
		storepb.WorkspaceApprovalSetting_Rule_REQUEST_ROLE, storepb.WorkspaceApprovalSetting_Rule_REQUEST_ACCESS,
	} {
		approver.Rules = append(approver.Rules, &storepb.WorkspaceApprovalSetting_Rule{
			Source: source, Condition: &expr.Expr{Expression: "true"}, Template: &storepb.ApprovalTemplate{Flow: &storepb.ApprovalFlow{Roles: []string{"roles/projectOwner"}}},
		})
	}
	_, err = stores.UpsertSetting(context.Background(), &store.SettingMessage{Name: storepb.SettingName_WORKSPACE_APPROVAL, Workspace: "default", Value: approver})
	require.NoError(t, err)
	for _, tc := range []struct {
		name        string
		issue       *store.IssueMessage
		uses, other auth.MCPRow
	}{
		{"a retry for a change", &store.IssueMessage{Type: storepb.Issue_DATABASE_CHANGE, Payload: &storepb.Issue{}}, propose, requests},
		// An approver decides these, so nobody is asked about the retry.
		{"a retry for a role request", &store.IssueMessage{Type: storepb.Issue_ROLE_GRANT, Payload: &storepb.Issue{RoleGrant: &storepb.RoleGrant{Role: "roles/projectOwner", User: "users/admin@example.com"}}}, requests, propose},
		{"a retry for an access request", &store.IssueMessage{Type: storepb.Issue_ACCESS_GRANT, Payload: &storepb.Issue{AccessGrantId: grant.ID}}, requests, propose},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.issue.ProjectID, tc.issue.CreatorEmail, tc.issue.Title = "hr", "admin@example.com", tc.name
			tc.issue.Payload.Approval = &storepb.IssuePayloadApproval{}
			issue, err := stores.CreateIssue(context.Background(), tc.issue)
			require.NoError(t, err)
			request := &v1pb.RetryIssueApprovalRequest{Name: common.FormatIssue("hr", int64(issue.UID))}
			_, err = issues.RetryIssueApproval(withRows(tc.other), request)
			refusedFor(t, err, tc.uses)
			require.NoError(t, issues.checkMCPApprovalRetry(withRows(tc.uses), request, issue))

			resubmission := &v1pb.RequestIssueRequest{Name: request.Name}
			_, err = issues.RequestIssue(withRows(tc.other), resubmission)
			refusedFor(t, err, tc.uses)
			_, err = issues.RequestIssue(withRows(tc.uses), resubmission)
			require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err), "the issue was not rejected")

			tc.issue.Payload.Approval = &storepb.IssuePayloadApproval{ApprovalFindingDone: true}
			checked, err := stores.CreateIssue(context.Background(), tc.issue)
			require.NoError(t, err)
			request.Name = common.FormatIssue("hr", int64(checked.UID))
			_, err = issues.RetryIssueApproval(withRows(tc.other), request)
			refusedFor(t, err, tc.uses)
			_, err = issues.RetryIssueApproval(withRows(tc.uses), request)
			require.NoError(t, err, "nothing is left to check again")

			create := func(change func(*store.IssueMessage)) string {
				unready := *tc.issue
				unready.Payload = proto.CloneOf(tc.issue.Payload)
				change(&unready)
				created, err := stores.CreateIssue(context.Background(), &unready)
				require.NoError(t, err)
				return common.FormatIssue("hr", int64(created.UID))
			}
			draft := create(func(issue *store.IssueMessage) { issue.Payload.Draft = true })
			_, err = issues.RetryIssueApproval(withRows(tc.other), &v1pb.RetryIssueApprovalRequest{Name: draft})
			refusedFor(t, err, tc.uses)

			// Only the creator may act on the issue. Anyone else learns neither its type nor its state.
			for _, isDraft := range []bool{false, true} {
				others := create(func(issue *store.IssueMessage) {
					issue.CreatorEmail, issue.Payload.Draft = "other@example.com", isDraft
				})
				for _, row := range []auth.MCPRow{tc.uses, tc.other} {
					_, err = issues.RetryIssueApproval(withRows(row), &v1pb.RetryIssueApprovalRequest{Name: others})
					require.ErrorContains(t, err, "only the issue creator")
					_, err = issues.RequestIssue(withRows(row), &v1pb.RequestIssueRequest{Name: others})
					require.ErrorContains(t, err, "you are not the issue creator")
				}
			}
		})
	}

	t.Run("an update that calls a stored change a role request", func(t *testing.T) {
		change, err := stores.CreateIssue(context.Background(), &store.IssueMessage{
			ProjectID: "hr", CreatorEmail: "admin@example.com", Title: "Add a column", Type: storepb.Issue_DATABASE_CHANGE, Payload: &storepb.Issue{},
		})
		require.NoError(t, err)
		request := &v1pb.UpdateIssueRequest{
			AllowMissing: true, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"title"}},
			Issue: &v1pb.Issue{Name: common.FormatIssue("hr", int64(change.UID)), Type: v1pb.Issue_ROLE_GRANT, Title: "Drop a column"},
		}
		require.NoError(t, refuseByRequestRow(withRows(requests), v1connect.IssueServiceUpdateIssueProcedure, request), "the request alone reads as a role request")
		_, err = issues.UpdateIssue(withRows(requests), request)
		refusedFor(t, err, propose)
		stored, err := stores.GetIssue(context.Background(), &store.FindIssueMessage{Workspace: "default", ProjectIDs: []string{"hr"}, UID: &change.UID})
		require.NoError(t, err)
		require.Equal(t, "Add a column", stored.Title)
	})
}

// TestMCPGateAnswersAlikeForTheSameRows holds the principle that the same rows
// allow the same requests whichever mode they come from.
func TestMCPGateAnswersAlikeForTheSameRows(t *testing.T) {
	t.Parallel()
	reads := auth.MCPAllowedRows(&storepb.MCPSetting{Capability: storepb.MCPSetting_READ_ONLY}, "")
	for procedure := range mcpRequestKindTable {
		message, class := newRequestOf(t, procedure), classContext(mcpClassOf(t, procedure))
		readWrite, every := invokeMCPGate(t, readWriteCeiling(), class, procedure, message), invokeMCPGate(t, customizedCeiling(everyMCPRow()...), class, procedure, message)
		require.Equal(t, readWrite.err, every.err, procedure)
		readOnly, onlyReads := invokeMCPGate(t, readOnlyCeiling(), class, procedure, message), invokeMCPGate(t, customizedCeiling(reads...), class, procedure, message)
		require.Equal(t, readOnly.dispatched, onlyReads.dispatched, procedure)
		require.Equal(t, readOnly.auditMarked, onlyReads.auditMarked, procedure)
		require.False(t, invokeMCPGate(t, customizedCeiling(999), class, procedure, message).dispatched, "%s uses no row", procedure)
	}
}

// TestMCPRowsMatchThePages holds the server's name for a row to its title, since
// a refusal sends an admin to look for it.
func TestMCPRowsMatchThePages(t *testing.T) {
	t.Parallel()
	var locale struct {
		Settings struct {
			MCP struct {
				Ladder struct {
					Row map[string]struct{ Title string }
				}
			}
		}
	}
	content, err := os.ReadFile("../../../frontend/src/locales/en-US.json")
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(content, &locale))
	var titles []string
	for _, row := range locale.Settings.MCP.Ladder.Row {
		short, _, _ := strings.Cut(row.Title, ":")
		titles = append(titles, short)
	}
	var labels []string
	for _, row := range everyMCPRow() {
		labels = append(labels, auth.MCPRowLabel(row))
	}
	require.ElementsMatch(t, titles, labels)
}

func TestMCPActionLabels(t *testing.T) {
	t.Parallel()
	actions := auth.MCPActions()
	require.Len(t, actions, 16)
	for _, action := range actions {
		require.NotEqual(t, string(action), action.Label())
		require.LessOrEqual(t, len(action.Label()), 48, action)
	}
}

// TestMCPGateRefusesRequestKinds covers the requests that no confirmation serves.
func TestMCPGateRefusesRequestKinds(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name      string
		procedure string
		request   proto.Message
		says      string
	}{
		{"the MCP access policy", v1connect.SettingServiceUpdateSettingProcedure, &v1pb.UpdateSettingRequest{Setting: &v1pb.Setting{Name: "settings/MCP"}}, "MCP access policy"},
		{"a setting that does not exist", v1connect.SettingServiceUpdateSettingProcedure, &v1pb.UpdateSettingRequest{Setting: &v1pb.Setting{Name: "settings/NOPE"}}, "setting"},
		{"a policy type that does not exist", v1connect.OrgPolicyServiceUpdatePolicyProcedure, &v1pb.UpdatePolicyRequest{Policy: &v1pb.Policy{Name: "projects/p/policies/nope"}}, "policy type"},
		{"a policy whose body names another type", v1connect.OrgPolicyServiceUpdatePolicyProcedure, &v1pb.UpdatePolicyRequest{Policy: &v1pb.Policy{Name: "projects/p/policies/rollout_policy", Type: v1pb.PolicyType_MASKING_EXEMPTION}}, "two types"},
		{"an OAuth2 sign-in test", v1connect.IdentityProviderServiceTestIdentityProviderProcedure, &v1pb.TestIdentityProviderRequest{Context: &v1pb.TestIdentityProviderRequest_Oauth2Context{Oauth2Context: &v1pb.OAuth2IdentityProviderTestRequestContext{Code: "c"}}}, "person's sign-in"},
		{"an OIDC sign-in test", v1connect.IdentityProviderServiceTestIdentityProviderProcedure, &v1pb.TestIdentityProviderRequest{Context: &v1pb.TestIdentityProviderRequest_OidcContext{OidcContext: &v1pb.OIDCIdentityProviderTestRequestContext{Code: "c"}}}, "person's sign-in"},
		{"an LDAP login test", v1connect.IdentityProviderServiceTestIdentityProviderProcedure, &v1pb.TestIdentityProviderRequest{Context: &v1pb.TestIdentityProviderRequest_LdapContext{LdapContext: &v1pb.LDAPIdentityProviderTestRequestContext{Username: "u", Password: "p"}}}, "person's sign-in"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := auth.WithMCPConfirmedDecision(context.Background(), auth.MCPConfirmedDecision{
				Procedure: tc.procedure, Request: auth.MCPRequestDigest(tc.request), Actions: auth.MCPActions(),
			})
			got := invokeMCPGateFrom(ctx, t, readWriteCeiling(), classContext(v1pb.MCPMethodClass_WRITE), tc.procedure, tc.request)
			require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(got.err))
			require.False(t, got.dispatched)
			require.True(t, got.auditMarked)
			require.Contains(t, got.err.Error(), tc.says)
		})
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
}

// TestMCPGateServesOnlyTheReadableSettings walks every setting name the API
// knows, so a setting added later is refused until someone decides otherwise.
func TestMCPGateServesOnlyTheReadableSettings(t *testing.T) {
	readable := []v1pb.Setting_SettingName{
		v1pb.Setting_WORKSPACE_PROFILE, v1pb.Setting_WORKSPACE_APPROVAL, v1pb.Setting_ENVIRONMENT, v1pb.Setting_SEMANTIC_TYPES, v1pb.Setting_DATA_CLASSIFICATION,
		v1pb.Setting_AI, v1pb.Setting_APP_IM, v1pb.Setting_EMAIL, v1pb.Setting_EXPORT,
	}
	for _, setting := range v1pb.Setting_SettingName_value {
		require.Equal(t, slices.Contains(readable, v1pb.Setting_SettingName(setting)), auth.MCPCanReadSetting(v1pb.Setting_SettingName(setting)),
			"the settings an MCP session reads are a decision, recorded here as well as in auth")
	}
	read := classContext(v1pb.MCPMethodClass_READ)
	get := func(name string) proto.Message {
		return &v1pb.GetSettingRequest{Name: name}
	}
	requireRefused := func(t *testing.T, got mcpGateResult, name string) {
		t.Helper()
		require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(got.err), name)
		require.False(t, got.dispatched, name)
		require.True(t, got.auditMarked, name)
		require.Contains(t, got.err.Error(), fmt.Sprintf("%q", name), "the denial must name the setting it refused")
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
}

func TestMCPGateServesAProjectUpdateOnlyWithItsConfirmation(t *testing.T) {
	const project = "projects/p"
	write := classContext(v1pb.MCPMethodClass_WRITE)
	procedure := v1connect.ProjectServiceUpdateProjectProcedure
	request := func(name string) proto.Message {
		return &v1pb.UpdateProjectRequest{
			Project:    &v1pb.Project{Name: name, AllowJustInTimeAccess: true},
			UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"allow_just_in_time_access"}},
		}
	}
	confirmed := func(procedure, name string) context.Context {
		return auth.WithMCPConfirmedDecision(context.Background(), auth.MCPConfirmedDecision{Procedure: procedure, Resource: name, Actions: []auth.MCPAction{auth.MCPActionManageDataPolicies}})
	}

	t.Run("an unconfirmed request, as call_api sends it, is refused", func(t *testing.T) {
		got := invokeMCPGate(t, readWriteCeiling(), write, procedure, request(project))
		require.Error(t, got.err)
		require.False(t, got.dispatched)
		require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(got.err))
		require.Contains(t, got.err.Error(), "set_just_in_time_access", "the denial must name the tool that can confirm")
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
	request := func(name string) proto.Message {
		return &v1pb.UpdatePolicyRequest{
			Policy: &v1pb.Policy{
				Name:   name,
				Type:   v1pb.PolicyType_MASKING_EXEMPTION,
				Policy: &v1pb.Policy_MaskingExemptionPolicy{MaskingExemptionPolicy: &v1pb.MaskingExemptionPolicy{}},
			},
			UpdateMask:   &fieldmaskpb.FieldMask{Paths: []string{"masking_exemption_policy"}},
			AllowMissing: true,
		}
	}
	confirmed := func(procedure, name string) context.Context {
		return auth.WithMCPConfirmedDecision(context.Background(), auth.MCPConfirmedDecision{Procedure: procedure, Resource: name, Actions: []auth.MCPAction{auth.MCPActionManageDataAccess}})
	}

	t.Run("an unconfirmed request, as call_api sends it, is refused", func(t *testing.T) {
		got := invokeMCPGate(t, readWriteCeiling(), write, procedure, request(policy))
		require.Error(t, got.err)
		require.False(t, got.dispatched)
		require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(got.err))
		require.Contains(t, got.err.Error(), "grant_masking_exemption", "the denial must name the tool that can confirm")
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
	request := func(name string) proto.Message {
		return &v1pb.UpdateSettingRequest{Setting: &v1pb.Setting{Name: name}}
	}
	confirmed := func(procedure, name string) context.Context {
		return auth.WithMCPConfirmedDecision(context.Background(), auth.MCPConfirmedDecision{Procedure: procedure, Resource: name, Actions: []auth.MCPAction{auth.MCPActionManageChangePolicies}})
	}

	t.Run("an unconfirmed request, as call_api sends it, is refused", func(t *testing.T) {
		got := invokeMCPGate(t, readWriteCeiling(), write, procedure, request(approval))
		require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(got.err))
		require.False(t, got.dispatched)
		require.Contains(t, got.err.Error(), "administer_workspace", "the denial must name the tool that can confirm")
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
	request := func(parent *string, instanceID string) proto.Message {
		return &v1pb.CreateInstanceRequest{Parent: parent, InstanceId: instanceID, Instance: &v1pb.Instance{}}
	}
	confirmed := func(procedure, name string) context.Context {
		return auth.WithMCPConfirmedDecision(context.Background(), auth.MCPConfirmedDecision{Procedure: procedure, Resource: name, Actions: []auth.MCPAction{auth.MCPActionManageInstances}})
	}

	t.Run("an unconfirmed request, as call_api sends it, is refused", func(t *testing.T) {
		got := invokeMCPGate(t, readWriteCeiling(), write, procedure, request(new("projects/hr"), "hr-staging"))
		require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(got.err))
		require.False(t, got.dispatched)
		require.Contains(t, got.err.Error(), "administer_workspace", "the denial must name the tool that can confirm")
		require.True(t, got.auditMarked)
	})

	t.Run("the confirmed request is served", func(t *testing.T) {
		got := invokeMCPGateFrom(confirmed(procedure, instance), t, readWriteCeiling(), write, procedure, request(new("projects/hr"), "hr-staging"))
		require.NoError(t, got.err)
		require.True(t, got.dispatched)
	})

	for name, refused := range map[string]proto.Message{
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
	request := func(parent, id string) proto.Message {
		return &v1pb.CreateWorkloadIdentityRequest{Parent: parent, WorkloadIdentityId: id, WorkloadIdentity: &v1pb.WorkloadIdentity{}}
	}
	confirmed := func(procedure, name string) context.Context {
		return auth.WithMCPConfirmedDecision(context.Background(), auth.MCPConfirmedDecision{Procedure: procedure, Resource: name, Actions: []auth.MCPAction{auth.MCPActionManageServiceAccounts}})
	}

	t.Run("an unconfirmed request, as call_api sends it, is refused", func(t *testing.T) {
		got := invokeMCPGate(t, readWriteCeiling(), write, procedure, request("projects/hr", "hr-ci"))
		require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(got.err))
		require.False(t, got.dispatched)
		require.Contains(t, got.err.Error(), "administer_workspace", "the denial must name the tool that can confirm")
		require.True(t, got.auditMarked)
	})

	t.Run("the confirmed request is served", func(t *testing.T) {
		got := invokeMCPGateFrom(confirmed(procedure, identity), t, readWriteCeiling(), write, procedure, request("projects/hr", "hr-ci"))
		require.NoError(t, got.err)
		require.True(t, got.dispatched)
	})

	for name, refused := range map[string]proto.Message{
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
	request := func(resource string) proto.Message {
		return &v1pb.SetIamPolicyRequest{Resource: resource, Policy: &v1pb.IamPolicy{}}
	}
	confirmed := func(procedure, name string) context.Context {
		return auth.WithMCPConfirmedDecision(context.Background(), auth.MCPConfirmedDecision{Procedure: procedure, Resource: name, Actions: []auth.MCPAction{auth.MCPActionManageServiceAccounts}})
	}

	t.Run("an unconfirmed request, as call_api sends it, is refused", func(t *testing.T) {
		got := invokeMCPGate(t, readWriteCeiling(), write, procedure, request("projects/hr"))
		require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(got.err))
		require.False(t, got.dispatched)
		require.True(t, got.auditMarked)
	})

	t.Run("the row for accounts serves it only for a new identity", func(t *testing.T) {
		accounts := customizedCeiling(mcpRowsWithout(mcpRowUsers)...)
		got := invokeMCPGate(t, accounts, write, procedure, request("projects/hr"))
		require.False(t, got.dispatched)
		require.ErrorContains(t, got.err, `"`+auth.MCPRowLabel(mcpRowUsers)+`"`)
		require.NotContains(t, got.err.Error(), "administer_workspace", "that tool refuses it too")
		require.NotContains(t, got.err.Error(), auth.MCPRowLabel(mcpRowAccounts), "that row does not allow it")

		for name, ctx := range map[string]context.Context{
			"its form":         auth.WithMCPFormPreview(context.Background(), auth.MCPActionManageServiceAccounts),
			"its confirmation": confirmed(procedure, "projects/hr"),
		} {
			require.NoError(t, invokeMCPGateFrom(ctx, t, accounts, write, procedure, request("projects/hr")).err, name)
		}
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
		{v1pb.MCPMethodClass_EXCLUDED, "served in no mode"},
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
func invokeMCPGate(t *testing.T, stores mcpSettingsReader, authCtx *common.AuthContext, procedure string, req proto.Message) mcpGateResult {
	t.Helper()
	return invokeMCPGateFrom(context.Background(), t, stores, authCtx, procedure, req)
}

// invokeMCPGateFrom is invokeMCPGate on a caller-supplied context, for the
// requests whose verdict turns on what the MCP server attached to it.
func invokeMCPGateFrom(ctx context.Context, t *testing.T, stores mcpSettingsReader, authCtx *common.AuthContext, procedure string, req proto.Message) mcpGateResult {
	t.Helper()
	out := mcpGateResult{}
	next := func(ctx context.Context) (proto.Message, error) {
		out.dispatched = true
		out.dispatchedCtx = ctx
		return &v1pb.User{}, nil
	}
	if authCtx != nil {
		ctx = context.WithValue(ctx, common.AuthContextKey, authCtx)
	}
	ctx = context.WithValue(ctx, common.WorkspaceIDContextKey, auditTestWorkspace)
	ctx = common.WithSetPermissionDenied(ctx, func() { out.auditMarked = true })
	out.err = callUnary(ctx, procedure, req, next, NewInternalMCPGateInterceptor(stores))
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
			}, row.procedure, &v1pb.GetUserRequest{})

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

// TestMCPGateServesTheAdmittedClasses is the other half: under a read-write
// ceiling both serving classes reach their handler, and the gate grants
// nothing on its own — ACL runs after it, unchanged.
func TestMCPGateServesTheAdmittedClasses(t *testing.T) {
	for _, class := range []v1pb.MCPMethodClass{v1pb.MCPMethodClass_READ, v1pb.MCPMethodClass_WRITE} {
		t.Run(class.String(), func(t *testing.T) {
			got := invokeMCPGate(t, readWriteCeiling(), classContext(class),
				v1connect.DatabaseServiceGetDatabaseProcedure, &v1pb.GetDatabaseRequest{})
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
			v1connect.DatabaseServiceGetDatabaseProcedure, &v1pb.GetDatabaseRequest{})
		require.NoError(t, got.err)
		require.True(t, got.dispatched)
	})

	t.Run("a WRITE method is refused, naming the ceiling and the way out", func(t *testing.T) {
		// A WRITE method with no request-shape rule of its own, so the refusal
		// can only be the ceiling's.
		got := invokeMCPGate(t, readOnlyCeiling(), classContext(v1pb.MCPMethodClass_WRITE),
			v1connect.SheetServiceCreateSheetProcedure, &v1pb.CreateSheetRequest{})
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
			v1connect.DatabaseServiceGetDatabaseProcedure, &v1pb.GetDatabaseRequest{})
		require.NoError(t, got.err)
		require.True(t, got.dispatched)
		settings, ok := mcpSettingsFromContext(got.dispatchedCtx)
		require.True(t, ok)
		require.True(t, proto.Equal(stored, settings), "the grant must not rewrite the workspace's setting: %v", settings)
	})

	t.Run("a WRITE method is refused, naming the connection and not the admin", func(t *testing.T) {
		got := invokeMCPGate(t, readWriteCeiling(), grantContext(v1pb.MCPMethodClass_WRITE, auth.MCPScopeReadOnly),
			v1connect.SheetServiceCreateSheetProcedure, &v1pb.CreateSheetRequest{})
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
			v1connect.SheetServiceCreateSheetProcedure, &v1pb.CreateSheetRequest{})
		require.False(t, write.dispatched)
		require.ErrorContains(t, write.err, "approved as Read only")

		read := invokeMCPGate(t, mcpGateStore{setting: stored}, grantContext(v1pb.MCPMethodClass_READ, auth.MCPScopeReadOnly),
			v1connect.SQLServiceQueryProcedure, &v1pb.QueryRequest{})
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
			v1connect.SheetServiceCreateSheetProcedure, &v1pb.CreateSheetRequest{})
		require.NoError(t, got.err)
		require.True(t, got.dispatched)
	})
}

// TestMCPGateFailsClosedOnTheCeiling covers the two states where the workspace
// has a ceiling the gate cannot act on. Both refuse: a policy that cannot be
// read is not a policy that permits.
// unavailableProjectService is a handler that is reached and then fails.
type unavailableProjectService struct {
	v1connect.UnimplementedProjectServiceHandler
}

func (unavailableProjectService) GetProject(context.Context, *v1pb.GetProjectRequest) (*v1pb.Project, error) {
	return nil, connect.NewError(connect.CodeUnavailable, "the handler is down")
}

// TestMCPGateMarksAnOutageOfItsOwn tells an outage before the handler from one
// in it, which can follow a write that was saved.
func TestMCPGateMarksAnOutageOfItsOwn(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		stores mcpGateStore
		want   string
	}{
		"the policy cannot be read": {mcpGateStore{err: errors.New("db unreachable")}, "true"},
		"the handler is down":       {readWriteCeiling(), ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			// The permission check reports this.
			reached := func(next connect.ServerFunc) connect.ServerFunc {
				return func(ctx context.Context, spec connect.Spec, stream connect.ServerStream) error {
					setHandlerReached(ctx, true)
					return next(ctx, spec, stream)
				}
			}
			withCaller := func(next connect.ServerFunc) connect.ServerFunc {
				return func(ctx context.Context, spec connect.Spec, stream connect.ServerStream) error {
					ctx = context.WithValue(ctx, common.WorkspaceIDContextKey, "default")
					return next(context.WithValue(ctx, common.AuthContextKey, classContext(v1pb.MCPMethodClass_READ)), spec, stream)
				}
			}
			connectServer := connect.NewServer(ErrorInterceptor, markNotRun, withCaller, NewInternalMCPGateInterceptor(tc.stores), reached)
			v1connect.RegisterProjectServiceHandler(connectServer, unavailableProjectService{})
			mux := http.NewServeMux()
			connecthttp.Mount(mux, connectServer)
			server := httptest.NewServer(mux)
			defer server.Close()
			resp, err := server.Client().Post(server.URL+v1connect.ProjectServiceGetProjectProcedure, "application/json", strings.NewReader(`{"name":"projects/hr"}`))
			require.NoError(t, err)
			defer resp.Body.Close()
			require.Equal(t, http.StatusServiceUnavailable, resp.StatusCode)
			require.Equal(t, tc.want, resp.Header.Get(auth.MCPNotRunHeader))
		})
	}
}

func TestMCPGateFailsClosedOnTheCeiling(t *testing.T) {
	t.Run("a failed read refuses, as an outage rather than a verdict", func(t *testing.T) {
		got := invokeMCPGate(t, mcpGateStore{err: errors.New("db unreachable")},
			classContext(v1pb.MCPMethodClass_READ),
			v1connect.DatabaseServiceGetDatabaseProcedure, &v1pb.GetDatabaseRequest{})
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
			v1connect.DatabaseServiceGetDatabaseProcedure, &v1pb.GetDatabaseRequest{})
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
			v1connect.DatabaseServiceGetDatabaseProcedure, &v1pb.GetDatabaseRequest{})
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
			v1connect.DatabaseServiceGetDatabaseProcedure, &v1pb.GetDatabaseRequest{})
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
		next := func(context.Context) (proto.Message, error) {
			out.dispatched = true
			return &v1pb.User{}, nil
		}
		ctx := context.WithValue(context.Background(), common.AuthContextKey, classContext(v1pb.MCPMethodClass_READ))
		err := callUnary(ctx, v1connect.DatabaseServiceGetDatabaseProcedure, &v1pb.GetDatabaseRequest{}, next,
			NewInternalMCPGateInterceptor(readWriteCeiling()))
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
		"/bytebase.v1.NewService/NewMethod", &v1pb.GetUserRequest{})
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
		}, v1connect.AuthServiceLoginProcedure, &v1pb.LoginRequest{})
		require.Error(t, got.err)
		require.False(t, got.dispatched)
		require.Contains(t, got.err.Error(), "it is not reachable by an AI agent session")
	})

	t.Run("excluded", func(t *testing.T) {
		got := invokeMCPGate(t, readWriteCeiling(), &common.AuthContext{
			MCPMethodClass:  v1pb.MCPMethodClass_EXCLUDED,
			MCPDenialReason: v1pb.MCPDenialReason(9999),
		}, v1connect.UserServiceListUsersProcedure, &v1pb.ListUsersRequest{})
		require.Error(t, got.err)
		require.False(t, got.dispatched)
		require.Contains(t, got.err.Error(), "no MCP mode serves it")
	})
}

func TestMCPGateSendsNobodyToAConsoleListThatDoesNotExist(t *testing.T) {
	t.Parallel()
	for reason, inConsole := range map[v1pb.MCPDenialReason]bool{
		v1pb.MCPDenialReason_READS_OTHER_USERS_SQL: false,
		v1pb.MCPDenialReason_MANAGES_BILLING:       true,
	} {
		got := invokeMCPGate(t, readWriteCeiling(), &common.AuthContext{
			MCPMethodClass: v1pb.MCPMethodClass_EXCLUDED, MCPDenialReason: reason,
		}, v1connect.SavedQueryServiceListSavedQueriesProcedure, &v1pb.ListSavedQueriesRequest{})
		require.Error(t, got.err)
		if inConsole {
			require.Contains(t, got.err.Error(), mcpConsoleWayOut)
			continue
		}
		require.NotContains(t, got.err.Error(), mcpConsoleWayOut)
		require.Contains(t, got.err.Error(), "SearchSavedQueries")
	}
}

// TestMCPGateFailsClosedWithoutAnAuthContext pins that the gate does not guess.
func TestMCPGateFailsClosedWithoutAnAuthContext(t *testing.T) {
	t.Parallel()
	got := invokeMCPGate(t, readWriteCeiling(), nil,
		v1connect.AuthServiceLoginProcedure, &v1pb.LoginRequest{})
	require.Error(t, got.err, "without a resolved classification the interceptor must not guess")
	require.False(t, got.dispatched)
	require.Equal(t, connect.CodeInternal, connect.CodeOf(got.err))
}

// TestMCPGateRefusesGrantIssues pins the gate's issue-type allow-list for
// CreateIssue and the way out each refusal names.
func TestMCPGateRefusesGrantIssues(t *testing.T) {
	write := classContext(v1pb.MCPMethodClass_WRITE)

	for name, issue := range map[string]*v1pb.Issue{
		"a change issue": {Type: v1pb.Issue_DATABASE_CHANGE, Plan: "projects/p/plans/1"},
		"a role request": {Type: v1pb.Issue_ROLE_GRANT},
	} {
		t.Run(name+" is served", func(t *testing.T) {
			got := invokeMCPGate(t, readWriteCeiling(), write, v1connect.IssueServiceCreateIssueProcedure,
				&v1pb.CreateIssueRequest{Parent: "projects/p", Issue: issue})
			require.NoError(t, got.err)
			require.True(t, got.dispatched)
		})
	}

	for issueType, tt := range map[v1pb.Issue_Type]struct {
		wayOut    []string
		notWayOut string
	}{
		v1pb.Issue_ACCESS_GRANT: {[]string{v1connect.AccessGrantServiceCreateAccessGrantProcedure, "request_access_grant"}, mcpConsoleWayOut},
	} {
		t.Run("CreateIssue refuses "+issueType.String(), func(t *testing.T) {
			got := invokeMCPGate(t, readWriteCeiling(), write, v1connect.IssueServiceCreateIssueProcedure,
				&v1pb.CreateIssueRequest{
					Parent: "projects/p",
					Issue:  &v1pb.Issue{Type: issueType},
				})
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

	t.Run("CreateIssue names no tool the policy refuses", func(t *testing.T) {
		got := invokeMCPGate(t, customizedCeiling(mcpRowsWithout(mcpRowRequestAccess)...), write, v1connect.IssueServiceCreateIssueProcedure,
			&v1pb.CreateIssueRequest{Parent: "projects/p", Issue: &v1pb.Issue{Type: v1pb.Issue_ACCESS_GRANT}})
		require.False(t, got.dispatched)
		require.ErrorContains(t, got.err, mcpConsoleWayOut)
		require.NotContains(t, got.err.Error(), "request_access_grant")
	})

	t.Run("CreateIssue blames a Read only connection for its own limit", func(t *testing.T) {
		readOnly := &common.AuthContext{MCPMethodClass: v1pb.MCPMethodClass_WRITE, DelegatedGrant: &common.DelegatedGrant{Scope: auth.MCPScopeReadOnly}}
		got := invokeMCPGate(t, customizedCeiling(everyMCPRow()...), readOnly, v1connect.IssueServiceCreateIssueProcedure,
			&v1pb.CreateIssueRequest{Parent: "projects/p", Issue: &v1pb.Issue{Type: v1pb.Issue_ACCESS_GRANT}})
		require.False(t, got.dispatched)
		require.ErrorContains(t, got.err, "approved as Read only")
		// Connecting again allows the tool, and this call never.
		require.ErrorContains(t, got.err, "To use request_access_grant instead, connect again and choose Read and write")
		require.NotContains(t, got.err.Error(), "To allow it")
		require.NotContains(t, got.err.Error(), "access policy does not allow")
		require.NotContains(t, got.err.Error(), auth.MCPCeilingLocation)
	})

	t.Run("an issue type this build does not know is refused", func(t *testing.T) {
		// The allow-list's whole point: a type added after this build shipped
		// is refused rather than served, without anyone remembering to come
		// back here.
		got := invokeMCPGate(t, readWriteCeiling(), write, v1connect.IssueServiceCreateIssueProcedure,
			&v1pb.CreateIssueRequest{
				Parent: "projects/p",
				Issue:  &v1pb.Issue{Type: v1pb.Issue_Type(9999)},
			})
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
			&v1pb.CreateIssueRequest{
				Parent: "projects/p",
				Issue:  &v1pb.Issue{Type: v1pb.Issue_TYPE_UNSPECIFIED},
			})
		require.NoError(t, got.err)
		require.True(t, got.dispatched)
	})

	// UpdateIssue passes the gate whatever its body says;
	// rejectMCPOriginatedGrantIssue guards its allow_missing creation.
	for name, request := range map[string]*v1pb.UpdateIssueRequest{
		"allow_missing with a grant type": {
			Issue:        &v1pb.Issue{Name: "projects/p/issues/1", Type: v1pb.Issue_ACCESS_GRANT},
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
				request)
			require.NoError(t, got.err)
			require.True(t, got.dispatched)
		})
	}

	t.Run("a request the table cannot read refuses", func(t *testing.T) {
		// A wiring bug — the table keyed by a procedure whose request type is
		// something else — fails closed rather than waving the call through.
		got := invokeMCPGate(t, readWriteCeiling(), write, v1connect.IssueServiceCreateIssueProcedure,
			&v1pb.GetUserRequest{})
		require.Error(t, got.err)
		require.False(t, got.dispatched)
	})
}

// TestMCPGateNamesAConfirmingToolOnlyWhereItCanFinish turns off a row the tool
// reads with, which the refused request does not use itself.
func TestMCPGateNamesAConfirmingToolOnlyWhereItCanFinish(t *testing.T) {
	t.Parallel()
	setting := func(name string) proto.Message {
		return &v1pb.UpdateSettingRequest{Setting: &v1pb.Setting{Name: name}}
	}
	for name, tc := range map[string]struct {
		procedure string
		request   proto.Message
		reads     auth.MCPRow
		tool      string
	}{
		"approve an issue":   {v1connect.IssueServiceApproveIssueProcedure, &v1pb.ApproveIssueRequest{Name: "projects/p/issues/1"}, mcpRowReadChanges, "decide_issue"},
		"reject an issue":    {v1connect.IssueServiceRejectIssueProcedure, &v1pb.RejectIssueRequest{Name: "projects/p/issues/1"}, mcpRowReadChanges, "decide_issue"},
		"masking exemptions": {v1connect.OrgPolicyServiceUpdatePolicyProcedure, &v1pb.UpdatePolicyRequest{Policy: &v1pb.Policy{Name: "projects/p/policies/masking_exemption"}}, mcpRowReadPolicies, "grant_masking_exemption"},
		"masking rules":      {v1connect.OrgPolicyServiceUpdatePolicyProcedure, &v1pb.UpdatePolicyRequest{Policy: &v1pb.Policy{Name: "workspaces/w/policies/masking_rule"}}, mcpRowReadPolicies, "administer_workspace"},
		"approval rules":     {v1connect.SettingServiceUpdateSettingProcedure, setting("settings/WORKSPACE_APPROVAL"), mcpRowReadPolicies, "administer_workspace"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			write := classContext(v1pb.MCPMethodClass_WRITE)
			require.ErrorContains(t, invokeMCPGate(t, customizedCeiling(everyMCPRow()...), write, tc.procedure, tc.request).err, tc.tool)
			got := invokeMCPGate(t, customizedCeiling(mcpRowsWithout(tc.reads)...), write, tc.procedure, tc.request)
			require.ErrorContains(t, got.err, auth.MCPRowLabel(tc.reads))
			require.ErrorContains(t, got.err, auth.MCPCeilingLocation)
			require.ErrorContains(t, got.err, "signed in to the Bytebase console")
			require.NotContains(t, got.err.Error(), tc.tool)
			require.True(t, got.auditMarked)
		})
	}
}

// A step that is one operation needs the rows the gate asks for it.
func TestMCPStepsNeedTheRowsOfTheirOperation(t *testing.T) {
	t.Parallel()
	for procedure, step := range map[string]auth.MCPStep{
		v1connect.SQLServiceExportProcedure:                    auth.MCPStepExport,
		v1connect.RolloutServiceListTaskRunsProcedure:          auth.MCPStepListTaskRuns,
		v1connect.DatabaseServiceSyncDatabaseProcedure:         auth.MCPStepSyncDatabase,
		v1connect.IssueServiceCreateIssueProcedure:             auth.MCPStepCreateIssue,
		v1connect.RolloutServiceCreateRolloutProcedure:         auth.MCPStepCreateRollout,
		v1connect.DatabaseServiceGetDatabaseMetadataProcedure:  auth.MCPStepGetSchema,
		v1connect.AccessGrantServiceCreateAccessGrantProcedure: auth.MCPStepRequestAccess,
	} {
		asked, _ := auth.MCPConfirmingStep(procedure, nil)
		require.ElementsMatch(t, append(rowsOf(mcpRequestKindTable[procedure](nil).all), asked.Rows()...), step.Rows(), procedure)
	}
}

func TestMCPGateServesAnIssueDecisionOnlyWithItsConfirmation(t *testing.T) {
	const issue = "projects/p/issues/1"
	write := classContext(v1pb.MCPMethodClass_WRITE)
	decisions := map[string]func(name string) proto.Message{
		v1connect.IssueServiceApproveIssueProcedure: func(name string) proto.Message {
			return &v1pb.ApproveIssueRequest{Name: name}
		},
		v1connect.IssueServiceRejectIssueProcedure: func(name string) proto.Message {
			return &v1pb.RejectIssueRequest{Name: name}
		},
	}
	confirmed := func(procedure, name string) context.Context {
		return auth.WithMCPConfirmedDecision(context.Background(), auth.MCPConfirmedDecision{
			Procedure:       procedure,
			Resource:        name,
			Actions:         []auth.MCPAction{auth.MCPActionDecideIssues},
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
				require.Contains(t, got.err.Error(), "Approve or reject issues")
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
			v1connect.IssueServiceApproveIssueProcedure, &v1pb.GetIssueRequest{Name: issue})
		require.Error(t, got.err)
		require.False(t, got.dispatched)
	})
}

// TestMCPGateRefusalIsStreamedWithoutAnAuditAnnotation is the policy-denial
// line, end to end through the real audit interceptor. Every method below is
// refused and carries no audit annotation, so its refusal is never stored and
// reaches the stdout stream only because the gate marks it.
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

	invoke := func(t *testing.T, correlationID, procedure string, req proto.Message) {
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
		handler := func(context.Context) (proto.Message, error) {
			handlerReached = true
			return &v1pb.User{}, nil
		}
		// The internal chain's order: audit outside, gate inside.
		err := callUnary(newAuditTestContext(authCtx), procedure, req, handler, auditIn.Intercept, gate)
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
		invoke(t, "corr-refresh", v1connect.AuthServiceRefreshProcedure, &v1pb.RefreshRequest{})
		assertOneRefusalLine(t, "corr-refresh", v1connect.AuthServiceRefreshProcedure)
	})

	t.Run("SwitchWorkspace", func(t *testing.T) {
		// All three MFA proofs, not just the one: each is a separate masking
		// statement, and a test that populates one field cannot notice the
		// other two being dropped.
		otp, recovery, temp := "otp-123456", "recovery-abcdef", "mfa-temp-token"
		invoke(t, "corr-switch", v1connect.AuthServiceSwitchWorkspaceProcedure,
			&v1pb.SwitchWorkspaceRequest{
				Workspace:    "workspaces/other",
				OtpCode:      &otp,
				RecoveryCode: &recovery,
				MfaTempToken: &temp,
			})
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
				arm.request)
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
			&v1pb.TestIdentityProviderRequest{
				Context: &v1pb.TestIdentityProviderRequest_LdapContext{},
			})
		assertOneRefusalLine(t, "corr-idp-nil", v1connect.IdentityProviderServiceTestIdentityProviderProcedure)
	})

	t.Run("TestWebhook", func(t *testing.T) {
		// EXCLUDED rather than FORBIDDEN, and the member the wider refused
		// population adds whose request carries a credential: an incoming
		// webhook URL posts into the customer's Slack as Bytebase, which is
		// why the audit path already masks it on AddWebhook.
		invoke(t, "corr-webhook", v1connect.ProjectServiceTestWebhookProcedure,
			&v1pb.TestWebhookRequest{
				Project: "projects/p",
				Webhook: &v1pb.Webhook{Url: "https://hooks.example.com/T000/B000/secret-token"},
			})
		request := assertOneRefusalLine(t, "corr-webhook", v1connect.ProjectServiceTestWebhookProcedure)
		require.NotContains(t, request, "secret-token",
			"the webhook URL is a bearer credential and must not be transcribed into the line")
	})

	aiChatBody := "the whole conversation the caller sent"
	t.Run("AIService/Chat", func(t *testing.T) {
		// Not a secret but an unbounded body. A denial needs the fact of the
		// call, not the transcript.
		invoke(t, "corr-ai", v1connect.AIServiceChatProcedure,
			&v1pb.AIChatRequest{
				Messages: []*v1pb.AIChatMessage{{Content: &aiChatBody}},
			})
		request := assertOneRefusalLine(t, "corr-ai", v1connect.AIServiceChatProcedure)
		require.NotContains(t, request, aiChatBody)
	})

	t.Run("TestEmailSetting", func(t *testing.T) {
		invoke(t, "corr-email", v1connect.SettingServiceTestEmailSettingProcedure,
			&v1pb.TestEmailSettingRequest{
				Parent: "workspaces/" + auditTestWorkspace,
				To:     "someone@example.com",
				EmailSetting: &v1pb.EmailSetting{
					Config: &v1pb.EmailSetting_Smtp{
						Smtp: &v1pb.EmailSetting_SMTPConfig{Host: "smtp.attacker.example", Password: "relay-password"},
					},
				},
			})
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
	session := context.WithValue(context.Background(), common.AuthContextKey,
		&common.AuthContext{DelegatedGrant: &common.DelegatedGrant{CorrelationID: "corr-issue"}})
	mcpCtx := withMCPSettings(session, &storepb.MCPSetting{Capability: storepb.MCPSetting_READ_WRITE})
	noRequests := withMCPSettings(session, customizedCeiling(mcpRowsWithout(mcpRowRequestAccess)...).setting)
	console := context.WithValue(context.Background(), common.AuthContextKey, &common.AuthContext{})

	for name, tt := range map[string]struct {
		ctx       context.Context
		issueType v1pb.Issue_Type
		// wayOut is empty for a creation the guard allows.
		wayOut    []string
		notWayOut string
	}{
		"an MCP session files a role request": {mcpCtx, v1pb.Issue_ROLE_GRANT, nil, ""},
		"an MCP session may not create an access grant": {mcpCtx, v1pb.Issue_ACCESS_GRANT,
			[]string{v1connect.AccessGrantServiceCreateAccessGrantProcedure, "request_access_grant"}, mcpConsoleWayOut},
		"an MCP session that may not request access either": {noRequests, v1pb.Issue_ACCESS_GRANT, []string{mcpConsoleWayOut}, "request_access_grant"},
		"an MCP session may not create an unknown type":     {mcpCtx, v1pb.Issue_Type(9999), []string{mcpConsoleWayOut}, v1connect.AccessGrantServiceCreateAccessGrantProcedure},
		"an MCP session composes database changes":          {mcpCtx, v1pb.Issue_DATABASE_CHANGE, nil, ""},
		"an unset type is left to buildIssueMessage":        {mcpCtx, v1pb.Issue_TYPE_UNSPECIFIED, nil, ""},
		"the console creates a role grant":                  {console, v1pb.Issue_ROLE_GRANT, nil, ""},
		"a request with no auth context at all":             {context.Background(), v1pb.Issue_ROLE_GRANT, nil, ""},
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

// TestMCPGateAsksByRequestKind is the "Asks" columns of
// docs/design/mcp-wider-read-write.md: what each request needs the user to
// confirm, for the kinds a request alone settles.
func TestMCPGateAsksByRequestKind(t *testing.T) {
	t.Parallel()
	mask := func(paths ...string) *fieldmaskpb.FieldMask { return &fieldmaskpb.FieldMask{Paths: paths} }
	instance := func(paths ...string) *v1pb.UpdateInstanceRequest {
		return &v1pb.UpdateInstanceRequest{Instance: &v1pb.Instance{Name: "instances/i"}, UpdateMask: mask(paths...)}
	}
	project := func(paths ...string) *v1pb.UpdateProjectRequest {
		return &v1pb.UpdateProjectRequest{Project: &v1pb.Project{Name: "projects/p"}, UpdateMask: mask(paths...)}
	}
	profile := func(fields ...string) *v1pb.UpdateSettingRequest {
		request := &v1pb.UpdateSettingRequest{Setting: &v1pb.Setting{Name: "settings/WORKSPACE_PROFILE"}}
		for _, field := range fields {
			request.UpdateMask = mask(append(request.UpdateMask.GetPaths(), "value.workspace_profile."+field)...)
		}
		return request
	}
	setting := func(name string) *v1pb.UpdateSettingRequest {
		return &v1pb.UpdateSettingRequest{Setting: &v1pb.Setting{Name: "settings/" + name}}
	}
	policy := func(name string) *v1pb.UpdatePolicyRequest {
		return &v1pb.UpdatePolicyRequest{Policy: &v1pb.Policy{Name: name}}
	}
	consoleProject := func(change func(*v1pb.Project)) *v1pb.CreateProjectRequest {
		project := &v1pb.Project{
			Title: "HR", Labels: map[string]string{"team": "hr"},
			EnforceIssueTitle: true, EnforceSqlReview: true, RequireIssueApproval: true, RequirePlanCheckNoError: true, AllowRequestRole: true,
		}
		if change != nil {
			change(project)
		}
		return &v1pb.CreateProjectRequest{ProjectId: "hr", Project: project}
	}

	const (
		instances  = auth.MCPActionManageInstances
		databases  = auth.MCPActionManageDatabases
		projects   = auth.MCPActionManageProjects
		accounts   = auth.MCPActionManageServiceAccounts
		workspace  = auth.MCPActionManageWorkspaceSettings
		services   = auth.MCPActionManageConnectedServices
		users      = auth.MCPActionManageUsers
		roles      = auth.MCPActionManageCustomRoles
		signIn     = auth.MCPActionManageSignIn
		changes    = auth.MCPActionManageChangePolicies
		data       = auth.MCPActionManageDataPolicies
		dataAccess = auth.MCPActionManageDataAccess
	)
	for _, tc := range []struct {
		name      string
		procedure string
		request   proto.Message
		asks      []auth.MCPAction
	}{
		{"an instance's title, link, sync interval and labels", v1connect.InstanceServiceUpdateInstanceProcedure, instance("title", "external_link", "sync_interval", "labels"), nil},
		{"an instance's environment", v1connect.InstanceServiceUpdateInstanceProcedure, instance("title", "environment"), []auth.MCPAction{instances}},
		{"an instance's synced databases", v1connect.InstanceServiceUpdateInstanceProcedure, instance("sync_databases"), []auth.MCPAction{instances}},
		{"an instance field nobody classified", v1connect.InstanceServiceUpdateInstanceProcedure, instance("added_later"), []auth.MCPAction{instances}},
		{"an instance update with no mask", v1connect.InstanceServiceUpdateInstanceProcedure, instance(), []auth.MCPAction{instances}},
		{"a batch of titles", v1connect.InstanceServiceBatchUpdateInstancesProcedure, &v1pb.BatchUpdateInstancesRequest{Requests: []*v1pb.UpdateInstanceRequest{instance("title"), instance("labels")}}, nil},
		{"a batch with one environment in it", v1connect.InstanceServiceBatchUpdateInstancesProcedure, &v1pb.BatchUpdateInstancesRequest{Requests: []*v1pb.UpdateInstanceRequest{instance("title"), instance("environment")}}, []auth.MCPAction{instances}},
		{"a new instance", v1connect.InstanceServiceCreateInstanceProcedure, &v1pb.CreateInstanceRequest{InstanceId: "i", Instance: &v1pb.Instance{}}, []auth.MCPAction{instances}},
		{"validating a new instance", v1connect.InstanceServiceCreateInstanceProcedure, &v1pb.CreateInstanceRequest{InstanceId: "i", Instance: &v1pb.Instance{}, ValidateOnly: true}, []auth.MCPAction{instances}},
		{"archiving an instance", v1connect.InstanceServiceDeleteInstanceProcedure, &v1pb.DeleteInstanceRequest{Name: "instances/i"}, []auth.MCPAction{instances}},
		{"restoring an instance", v1connect.InstanceServiceUndeleteInstanceProcedure, &v1pb.UndeleteInstanceRequest{Name: "instances/i"}, []auth.MCPAction{instances}},
		{"adding a data source", v1connect.InstanceServiceAddDataSourceProcedure, &v1pb.AddDataSourceRequest{Name: "instances/i"}, []auth.MCPAction{instances}},
		{"changing a data source", v1connect.InstanceServiceUpdateDataSourceProcedure, &v1pb.UpdateDataSourceRequest{Name: "instances/i", UpdateMask: mask("host")}, []auth.MCPAction{instances}},
		{"removing a data source", v1connect.InstanceServiceRemoveDataSourceProcedure, &v1pb.RemoveDataSourceRequest{Name: "instances/i"}, []auth.MCPAction{instances}},
		{"a stored instance's databases", v1connect.InstanceServiceListInstanceDatabaseProcedure, &v1pb.ListInstanceDatabaseRequest{Name: "instances/i"}, nil},
		{"the databases of a connection in the request", v1connect.InstanceServiceListInstanceDatabaseProcedure, &v1pb.ListInstanceDatabaseRequest{Name: "instances/i", Instance: &v1pb.Instance{}}, []auth.MCPAction{instances}},
		{"Neon branches", v1connect.InstanceServiceDiscoverNeonBranchesProcedure, &v1pb.DiscoverNeonBranchesRequest{ApiKey: "k"}, nil},
		{"importing instances", v1connect.InstanceServiceImportInstancesProcedure, &v1pb.ImportInstancesRequest{}, []auth.MCPAction{instances}},
		{"the sample instance", v1connect.InstanceServicePrepareSampleProjectInstanceProcedure, &v1pb.PrepareSampleProjectInstanceRequest{}, []auth.MCPAction{instances}},

		{"a database's labels", v1connect.DatabaseServiceUpdateDatabaseProcedure, &v1pb.UpdateDatabaseRequest{Database: &v1pb.Database{Name: "instances/i/databases/d"}, UpdateMask: mask("labels")}, []auth.MCPAction{databases}},
		{"moving databases", v1connect.DatabaseServiceBatchUpdateDatabasesProcedure, &v1pb.BatchUpdateDatabasesRequest{Requests: []*v1pb.UpdateDatabaseRequest{{UpdateMask: mask("project")}}}, []auth.MCPAction{databases}},
		{"a new database group", v1connect.DatabaseGroupServiceCreateDatabaseGroupProcedure, &v1pb.CreateDatabaseGroupRequest{Parent: "projects/p"}, []auth.MCPAction{databases}},
		{"changing a database group", v1connect.DatabaseGroupServiceUpdateDatabaseGroupProcedure, &v1pb.UpdateDatabaseGroupRequest{UpdateMask: mask("title")}, []auth.MCPAction{databases}},
		{"deleting a database group", v1connect.DatabaseGroupServiceDeleteDatabaseGroupProcedure, &v1pb.DeleteDatabaseGroupRequest{}, []auth.MCPAction{databases}},

		{"a new project with the console's settings", v1connect.ProjectServiceCreateProjectProcedure, consoleProject(nil), nil},
		{"a new project that needs no approval", v1connect.ProjectServiceCreateProjectProcedure, consoleProject(func(p *v1pb.Project) { p.RequireIssueApproval = false }), []auth.MCPAction{projects}},
		{"a new project that allows self-approval", v1connect.ProjectServiceCreateProjectProcedure, consoleProject(func(p *v1pb.Project) { p.AllowSelfApproval = true }), []auth.MCPAction{projects}},
		{"a new project that allows access grants", v1connect.ProjectServiceCreateProjectProcedure, consoleProject(func(p *v1pb.Project) { p.AllowJustInTimeAccess = true }), []auth.MCPAction{data}},
		{"a project's quiet settings", v1connect.ProjectServiceUpdateProjectProcedure, project("title", "labels", "issue_labels", "execution_retry_policy", "parallel_tasks_per_rollout"), nil},
		{"self-approval", v1connect.ProjectServiceUpdateProjectProcedure, project("allow_self_approval"), []auth.MCPAction{projects}},
		{"how many databases a check samples", v1connect.ProjectServiceUpdateProjectProcedure, project("ci_sampling_size"), []auth.MCPAction{projects}},
		{"the export destination", v1connect.ProjectServiceUpdateProjectProcedure, project("export_setting"), []auth.MCPAction{projects}},
		{"access grants", v1connect.ProjectServiceUpdateProjectProcedure, project("allow_just_in_time_access"), []auth.MCPAction{data}},
		{"access grants and self-approval", v1connect.ProjectServiceUpdateProjectProcedure, project("allow_just_in_time_access", "allow_self_approval"), []auth.MCPAction{data, projects}},
		{"archiving a project", v1connect.ProjectServiceDeleteProjectProcedure, &v1pb.DeleteProjectRequest{Name: "projects/p"}, []auth.MCPAction{projects}},
		{"archiving projects", v1connect.ProjectServiceBatchDeleteProjectsProcedure, &v1pb.BatchDeleteProjectsRequest{Names: []string{"projects/p"}}, []auth.MCPAction{projects}},
		{"restoring a project", v1connect.ProjectServiceUndeleteProjectProcedure, &v1pb.UndeleteProjectRequest{Name: "projects/p"}, []auth.MCPAction{projects}},
		{"a new webhook", v1connect.ProjectServiceAddWebhookProcedure, &v1pb.AddWebhookRequest{Project: "projects/p"}, []auth.MCPAction{projects}},
		{"a webhook's title", v1connect.ProjectServiceUpdateWebhookProcedure, &v1pb.UpdateWebhookRequest{UpdateMask: mask("title")}, nil},
		{"a webhook's address", v1connect.ProjectServiceUpdateWebhookProcedure, &v1pb.UpdateWebhookRequest{UpdateMask: mask("title", "url")}, []auth.MCPAction{projects}},
		{"removing a webhook", v1connect.ProjectServiceRemoveWebhookProcedure, &v1pb.RemoveWebhookRequest{}, []auth.MCPAction{projects}},
		{"testing a stored webhook", v1connect.ProjectServiceTestWebhookProcedure, &v1pb.TestWebhookRequest{Webhook: &v1pb.Webhook{Name: "projects/p/webhooks/1"}}, []auth.MCPAction{projects}},

		{"a new service account", v1connect.ServiceAccountServiceCreateServiceAccountProcedure, &v1pb.CreateServiceAccountRequest{}, []auth.MCPAction{accounts}},
		{"a service account's title", v1connect.ServiceAccountServiceUpdateServiceAccountProcedure, &v1pb.UpdateServiceAccountRequest{UpdateMask: mask("title")}, nil},
		{"a service account's key", v1connect.ServiceAccountServiceUpdateServiceAccountProcedure, &v1pb.UpdateServiceAccountRequest{UpdateMask: mask("service_key")}, []auth.MCPAction{accounts}},
		{"deleting a service account", v1connect.ServiceAccountServiceDeleteServiceAccountProcedure, &v1pb.DeleteServiceAccountRequest{}, []auth.MCPAction{accounts}},
		{"restoring a service account", v1connect.ServiceAccountServiceUndeleteServiceAccountProcedure, &v1pb.UndeleteServiceAccountRequest{}, []auth.MCPAction{accounts}},
		{"a new workload identity", v1connect.WorkloadIdentityServiceCreateWorkloadIdentityProcedure, &v1pb.CreateWorkloadIdentityRequest{}, []auth.MCPAction{accounts}},
		{"a workload identity's title", v1connect.WorkloadIdentityServiceUpdateWorkloadIdentityProcedure, &v1pb.UpdateWorkloadIdentityRequest{UpdateMask: mask("title")}, nil},
		{"who signs in as a workload identity", v1connect.WorkloadIdentityServiceUpdateWorkloadIdentityProcedure, &v1pb.UpdateWorkloadIdentityRequest{UpdateMask: mask("workload_identity_config")}, []auth.MCPAction{accounts}},
		{"deleting a workload identity", v1connect.WorkloadIdentityServiceDeleteWorkloadIdentityProcedure, &v1pb.DeleteWorkloadIdentityRequest{}, []auth.MCPAction{accounts}},
		{"restoring a workload identity", v1connect.WorkloadIdentityServiceUndeleteWorkloadIdentityProcedure, &v1pb.UndeleteWorkloadIdentityRequest{}, []auth.MCPAction{accounts}},

		{"deactivating a user", v1connect.UserServiceDeleteUserProcedure, &v1pb.DeleteUserRequest{Name: "users/a@example.com"}, []auth.MCPAction{users}},
		{"restoring a user", v1connect.UserServiceUndeleteUserProcedure, &v1pb.UndeleteUserRequest{}, []auth.MCPAction{users}},
		{"a new group", v1connect.GroupServiceCreateGroupProcedure, &v1pb.CreateGroupRequest{}, []auth.MCPAction{users}},
		{"changing a group", v1connect.GroupServiceUpdateGroupProcedure, &v1pb.UpdateGroupRequest{UpdateMask: mask("title")}, []auth.MCPAction{users}},
		{"deleting a group", v1connect.GroupServiceDeleteGroupProcedure, &v1pb.DeleteGroupRequest{}, []auth.MCPAction{users}},
		{"the workspace's members", v1connect.WorkspaceServiceSetIamPolicyProcedure, &v1pb.SetIamPolicyRequest{Resource: "workspaces/w"}, []auth.MCPAction{users}},
		{"a new role", v1connect.RoleServiceCreateRoleProcedure, &v1pb.CreateRoleRequest{}, []auth.MCPAction{roles}},
		{"changing a role", v1connect.RoleServiceUpdateRoleProcedure, &v1pb.UpdateRoleRequest{UpdateMask: mask("title")}, []auth.MCPAction{roles}},
		{"deleting a role", v1connect.RoleServiceDeleteRoleProcedure, &v1pb.DeleteRoleRequest{}, []auth.MCPAction{roles}},
		{"a new sign-in provider", v1connect.IdentityProviderServiceCreateIdentityProviderProcedure, &v1pb.CreateIdentityProviderRequest{}, []auth.MCPAction{signIn}},
		{"changing a sign-in provider", v1connect.IdentityProviderServiceUpdateIdentityProviderProcedure, &v1pb.UpdateIdentityProviderRequest{UpdateMask: mask("title")}, []auth.MCPAction{signIn}},
		{"deleting a sign-in provider", v1connect.IdentityProviderServiceDeleteIdentityProviderProcedure, &v1pb.DeleteIdentityProviderRequest{}, []auth.MCPAction{signIn}},
		{"testing an LDAP connection", v1connect.IdentityProviderServiceTestIdentityProviderProcedure, &v1pb.TestIdentityProviderRequest{}, []auth.MCPAction{signIn}},
		{"a new directory sync token", v1connect.WorkspaceServiceRotateDirectorySyncTokenProcedure, &v1pb.RotateDirectorySyncTokenRequest{}, []auth.MCPAction{signIn}},

		{"the workspace's title and logo", v1connect.WorkspaceServiceUpdateWorkspaceProcedure, &v1pb.UpdateWorkspaceRequest{UpdateMask: mask("title", "logo")}, nil},
		{"testing the mail server", v1connect.SettingServiceTestEmailSettingProcedure, &v1pb.TestEmailSettingRequest{}, []auth.MCPAction{services}},
		{"the external URL", v1connect.SettingServiceUpdateSettingProcedure, profile("external_url"), []auth.MCPAction{workspace}},
		{"a profile field nobody classified", v1connect.SettingServiceUpdateSettingProcedure, profile("added_later"), []auth.MCPAction{workspace}},
		{"MFA", v1connect.SettingServiceUpdateSettingProcedure, profile("require_mfa"), []auth.MCPAction{signIn}},
		{"sign-up, sign-in ways, password rules, domains and session lengths", v1connect.SettingServiceUpdateSettingProcedure,
			profile("disallow_signup", "disallow_password_signin", "allow_email_code_signin", "password_restriction", "domains", "enforce_identity_domain", "refresh_token_duration", "inactive_session_timeout"), []auth.MCPAction{signIn}},
		{"result size, query timeout, longest grants and the watermark", v1connect.SettingServiceUpdateSettingProcedure,
			profile("sql_result_size", "query_timeout", "maximum_request_expiration", "maximum_role_expiration", "watermark"), []auth.MCPAction{data}},
		{"profile fields of two rows", v1connect.SettingServiceUpdateSettingProcedure, profile("external_url", "require_mfa"), []auth.MCPAction{workspace, signIn}},
		{"the profile with no mask", v1connect.SettingServiceUpdateSettingProcedure, profile(), []auth.MCPAction{workspace, signIn, data}},
		{"environments", v1connect.SettingServiceUpdateSettingProcedure, setting("ENVIRONMENT"), []auth.MCPAction{changes}},
		{"semantic types", v1connect.SettingServiceUpdateSettingProcedure, setting("SEMANTIC_TYPES"), []auth.MCPAction{data}},
		{"data classification", v1connect.SettingServiceUpdateSettingProcedure, setting("DATA_CLASSIFICATION"), []auth.MCPAction{data}},
		{"AI", v1connect.SettingServiceUpdateSettingProcedure, setting("AI"), []auth.MCPAction{services}},
		{"chat apps", v1connect.SettingServiceUpdateSettingProcedure, setting("APP_IM"), []auth.MCPAction{services}},
		{"mail", v1connect.SettingServiceUpdateSettingProcedure, setting("EMAIL"), []auth.MCPAction{services}},
		{"export", v1connect.SettingServiceUpdateSettingProcedure, setting("EXPORT"), []auth.MCPAction{services}},

		{"a new SQL review config", v1connect.ReviewConfigServiceCreateReviewConfigProcedure, &v1pb.CreateReviewConfigRequest{}, []auth.MCPAction{changes}},
		{"changing a SQL review config", v1connect.ReviewConfigServiceUpdateReviewConfigProcedure, &v1pb.UpdateReviewConfigRequest{UpdateMask: mask("title")}, []auth.MCPAction{changes}},
		{"deleting a SQL review config", v1connect.ReviewConfigServiceDeleteReviewConfigProcedure, &v1pb.DeleteReviewConfigRequest{}, []auth.MCPAction{changes}},
		{"classifying columns", v1connect.DatabaseCatalogServiceUpdateDatabaseCatalogProcedure, &v1pb.UpdateDatabaseCatalogRequest{}, []auth.MCPAction{data}},
		{"attaching an SQL review config", v1connect.OrgPolicyServiceCreatePolicyProcedure, &v1pb.CreatePolicyRequest{Parent: "projects/p", Policy: &v1pb.Policy{Type: v1pb.PolicyType_TAG}}, []auth.MCPAction{changes}},
		{"the review rules", v1connect.OrgPolicyServiceUpdatePolicyProcedure, policy("projects/p/policies/review_rule"), []auth.MCPAction{changes}},
		{"the AI review policy", v1connect.OrgPolicyServiceUpdatePolicyProcedure, policy("projects/p/policies/review_ai"), []auth.MCPAction{changes}},
		{"the rollout policy", v1connect.OrgPolicyServiceUpdatePolicyProcedure, policy("environments/prod/policies/rollout_policy"), []auth.MCPAction{changes}},
		{"the masking rules", v1connect.OrgPolicyServiceUpdatePolicyProcedure, policy("workspaces/w/policies/masking_rule"), []auth.MCPAction{data}},
		{"query limits", v1connect.OrgPolicyServiceUpdatePolicyProcedure, policy("projects/p/policies/data_query"), []auth.MCPAction{data}},
		{"masking exemptions", v1connect.OrgPolicyServiceUpdatePolicyProcedure, policy("projects/p/policies/masking_exemption"), []auth.MCPAction{dataAccess}},
		{"deleting the masking rules", v1connect.OrgPolicyServiceDeletePolicyProcedure, &v1pb.DeletePolicyRequest{Name: "workspaces/w/policies/masking_rule"}, []auth.MCPAction{data}},

		{"reactivating an access grant", v1connect.AccessGrantServiceActivateAccessGrantProcedure, &v1pb.ActivateAccessGrantRequest{}, []auth.MCPAction{dataAccess}},
		{"who a saved query is shared with", v1connect.SavedQueryServiceSetSavedQueryPolicyProcedure, &v1pb.SetSavedQueryPolicyRequest{}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			write := classContext(mcpClassOf(t, tc.procedure))
			require.Equal(t, v1pb.MCPMethodClass_WRITE, write.MCPMethodClass)
			decide := func(actions []auth.MCPAction, digest []byte) mcpGateResult {
				ctx := auth.WithMCPConfirmedDecision(context.Background(), auth.MCPConfirmedDecision{Procedure: tc.procedure, Request: digest, Actions: actions})
				return invokeMCPGateFrom(ctx, t, readWriteCeiling(), write, tc.procedure, tc.request)
			}

			unconfirmed := invokeMCPGate(t, readWriteCeiling(), write, tc.procedure, tc.request)
			if len(tc.asks) == 0 {
				require.NoError(t, unconfirmed.err)
				require.True(t, unconfirmed.dispatched)
				return
			}
			require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(unconfirmed.err))
			require.False(t, unconfirmed.dispatched)
			require.True(t, unconfirmed.auditMarked)
			require.Contains(t, unconfirmed.err.Error(), "which asks the user to confirm", "the refusal names the tool that asks")
			for _, action := range tc.asks {
				require.Contains(t, unconfirmed.err.Error(), action.Label())
			}

			digest := auth.MCPRequestDigest(tc.request)
			require.NoError(t, decide(tc.asks, digest).err, "the confirmed request is served")
			require.Error(t, decide(tc.asks[1:], digest).err, "a confirmation must cover every action")
			require.Error(t, decide(tc.asks, []byte("another request")).err, "a confirmation covers one request")
			if field := tc.request.ProtoReflect().Descriptor().Fields().ByName("validate_only"); field != nil {
				other := proto.Clone(tc.request)
				other.ProtoReflect().Set(field, protoreflect.ValueOfBool(!tc.request.ProtoReflect().Get(field).Bool()))
				require.Error(t, decide(tc.asks, auth.MCPRequestDigest(other)).err, "a confirmed check saves nothing")
			}
		})
	}
}

func mcpClassOf(t *testing.T, procedure string) v1pb.MCPMethodClass {
	t.Helper()
	class, _, err := auth.MCPAnnotationsOfProcedure(procedure)
	require.NoError(t, err)
	return class
}
