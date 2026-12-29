package mcp

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"testing"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"
	"google.golang.org/protobuf/types/known/durationpb"

	"github.com/bytebase/bytebase/backend/api/auth"
	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/component/config"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
)

func TestSearchAPIListServices(t *testing.T) {
	profile := &config.Profile{Mode: common.ReleaseModeDev}
	s, err := newServerWithStore(newTestServerStore(), profile, "test-secret", nil)
	require.NoError(t, err)

	// Test listing all services (no parameters)
	result, _, err := s.handleSearchAPI(context.Background(), nil, SearchInput{})
	require.NoError(t, err)
	require.NotNil(t, result)
	require.Len(t, result.Content, 1)

	text := result.Content[0].(*mcpsdk.TextContent).Text
	require.Contains(t, text, "Available Services")
	require.Contains(t, text, "call ActuatorService/GetActuatorInfo and read mcpSetting.customized.allowedRows")
	require.Contains(t, text, "READ_WORKSPACE covers projects, instances and databases, not changes, users or the audit log")
	require.Contains(t, text, "A connection approved as Read only gets the read capabilities alone")
	require.Contains(t, text, "SQLService")
	require.Contains(t, text, "DatabaseService")
	available, unavailable, ok := strings.Cut(text, "## Not available over MCP")
	require.True(t, ok, "the list names what MCP cannot do")
	// A service the MCP ceiling serves nothing of is not on the menu, only on
	// the list of what MCP cannot do. AIService is the clearest
	// case: its writes choose what will later be trusted to mint a credential
	// and its reads are workspace administration, so every one of its methods
	// is refused.
	require.NotContains(t, available, "AIService")
	require.Contains(t, unavailable, "**AIService**")
	// ProjectService is the mixed case, on the menu with only its reads: an
	// agent that cannot name a project cannot reach a database at all.
	require.Contains(t, available, "ProjectService")
}

func TestSearchAPIByService(t *testing.T) {
	profile := &config.Profile{Mode: common.ReleaseModeDev}
	s, err := newServerWithStore(newTestServerStore(), profile, "test-secret", nil)
	require.NoError(t, err)

	// Test browsing a specific service
	result, _, err := s.handleSearchAPI(context.Background(), nil, SearchInput{
		Service: "SQLService",
	})
	require.NoError(t, err)
	require.NotNil(t, result)
	require.Len(t, result.Content, 1)

	text := result.Content[0].(*mcpsdk.TextContent).Text
	require.Contains(t, text, "SQLService/")
	require.Contains(t, text, "endpoints")
	// Browse mode should not include schema
	require.NotContains(t, text, "Request Body")
}

func TestSearchAPIByServiceNotFound(t *testing.T) {
	profile := &config.Profile{Mode: common.ReleaseModeDev}
	s, err := newServerWithStore(newTestServerStore(), profile, "test-secret", nil)
	require.NoError(t, err)

	// Test browsing a non-existent service
	result, _, err := s.handleSearchAPI(context.Background(), nil, SearchInput{
		Service: "NonExistentService",
	})
	require.NoError(t, err)
	require.NotNil(t, result)
	require.Len(t, result.Content, 1)

	text := result.Content[0].(*mcpsdk.TextContent).Text
	require.Contains(t, text, "Unknown service: NonExistentService")
	require.Contains(t, text, "Available Services")
}

func TestSearchAPIDetailMode(t *testing.T) {
	profile := &config.Profile{Mode: common.ReleaseModeDev}
	s, err := newServerWithStore(newTestServerStore(), profile, "test-secret", nil)
	require.NoError(t, err)

	// Test detail mode with full operationId
	result, _, err := s.handleSearchAPI(context.Background(), nil, SearchInput{
		OperationID: "bytebase.v1.SQLService.Query",
	})
	require.NoError(t, err)
	require.NotNil(t, result)
	require.Len(t, result.Content, 1)

	text := result.Content[0].(*mcpsdk.TextContent).Text
	require.Contains(t, text, "SQLService/Query")
	require.Contains(t, text, "Request Body")
	require.Contains(t, text, "```json")
}

func TestSearchAPIDetailModeShortFormat(t *testing.T) {
	profile := &config.Profile{Mode: common.ReleaseModeDev}
	s, err := newServerWithStore(newTestServerStore(), profile, "test-secret", nil)
	require.NoError(t, err)

	// Test detail mode with short operationId format (Service/Method)
	result, _, err := s.handleSearchAPI(context.Background(), nil, SearchInput{
		OperationID: "SQLService/Query",
	})
	require.NoError(t, err)
	require.NotNil(t, result)
	require.Len(t, result.Content, 1)

	text := result.Content[0].(*mcpsdk.TextContent).Text
	require.Contains(t, text, "SQLService/Query")
	require.Contains(t, text, "Request Body")
	require.Contains(t, text, "```json")
}

func TestSearchAPIDetailModeWithResponse(t *testing.T) {
	profile := &config.Profile{Mode: common.ReleaseModeDev}
	s, err := newServerWithStore(newTestServerStore(), profile, "test-secret", nil)
	require.NoError(t, err)

	// Test detail mode shows response schema
	result, _, err := s.handleSearchAPI(context.Background(), nil, SearchInput{
		OperationID: "bytebase.v1.DatabaseService.ListDatabases",
	})
	require.NoError(t, err)
	require.NotNil(t, result)
	require.Len(t, result.Content, 1)

	text := result.Content[0].(*mcpsdk.TextContent).Text
	require.Contains(t, text, "Response Body")
}

func TestSearchAPIDetailModeNotFound(t *testing.T) {
	profile := &config.Profile{Mode: common.ReleaseModeDev}
	s, err := newServerWithStore(newTestServerStore(), profile, "test-secret", nil)
	require.NoError(t, err)

	// Test detail mode with unknown operationId
	result, _, err := s.handleSearchAPI(context.Background(), nil, SearchInput{
		OperationID: "unknown.operation.id",
	})
	require.NoError(t, err)
	require.NotNil(t, result)
	require.Len(t, result.Content, 1)

	text := result.Content[0].(*mcpsdk.TextContent).Text
	require.Contains(t, text, "Unknown operationId: unknown.operation.id")
}

func TestSearchAPIServiceShowsAll(t *testing.T) {
	profile := &config.Profile{Mode: common.ReleaseModeDev}
	s, err := newServerWithStore(newTestServerStore(), profile, "test-secret", nil)
	require.NoError(t, err)

	// Test browsing a service shows all endpoints (no limit)
	result, _, err := s.handleSearchAPI(context.Background(), nil, SearchInput{
		Service: "DatabaseService",
	})
	require.NoError(t, err)
	require.NotNil(t, result)
	require.Len(t, result.Content, 1)

	text := result.Content[0].(*mcpsdk.TextContent).Text
	// Should show "Found X endpoints" not "Showing X of Y"
	require.Contains(t, text, "Found")
	require.NotContains(t, text, "Showing")
}

func TestSearchAPISchemaLookup(t *testing.T) {
	profile := &config.Profile{Mode: common.ReleaseModeDev}
	s, err := newServerWithStore(newTestServerStore(), profile, "test-secret", nil)
	require.NoError(t, err)

	// Test schema lookup with full name
	result, _, err := s.handleSearchAPI(context.Background(), nil, SearchInput{
		Schema: "bytebase.v1.Instance",
	})
	require.NoError(t, err)
	require.NotNil(t, result)
	require.Len(t, result.Content, 1)

	text := result.Content[0].(*mcpsdk.TextContent).Text
	require.Contains(t, text, "bytebase.v1.Instance")
	require.Contains(t, text, "\"name\":")
	require.Contains(t, text, "\"engine\":")
}

func TestSearchAPISchemaLookupShortName(t *testing.T) {
	profile := &config.Profile{Mode: common.ReleaseModeDev}
	s, err := newServerWithStore(newTestServerStore(), profile, "test-secret", nil)
	require.NoError(t, err)

	// Test schema lookup with short name
	result, _, err := s.handleSearchAPI(context.Background(), nil, SearchInput{
		Schema: "Instance",
	})
	require.NoError(t, err)
	require.NotNil(t, result)
	require.Len(t, result.Content, 1)

	text := result.Content[0].(*mcpsdk.TextContent).Text
	require.Contains(t, text, "bytebase.v1.Instance")
	require.Contains(t, text, "\"name\":")
}

func TestSearchAPISchemaLookupNotFound(t *testing.T) {
	profile := &config.Profile{Mode: common.ReleaseModeDev}
	s, err := newServerWithStore(newTestServerStore(), profile, "test-secret", nil)
	require.NoError(t, err)

	// Test schema lookup with unknown name
	result, _, err := s.handleSearchAPI(context.Background(), nil, SearchInput{
		Schema: "NonExistentSchema",
	})
	require.NoError(t, err)
	require.NotNil(t, result)
	require.Len(t, result.Content, 1)

	text := result.Content[0].(*mcpsdk.TextContent).Text
	require.Contains(t, text, "Unknown schema")
}

func TestSearchAPISchemaLookupEnum(t *testing.T) {
	profile := &config.Profile{Mode: common.ReleaseModeDev}
	s, err := newServerWithStore(newTestServerStore(), profile, "test-secret", nil)
	require.NoError(t, err)

	// Test enum schema lookup
	result, _, err := s.handleSearchAPI(context.Background(), nil, SearchInput{
		Schema: "Engine",
	})
	require.NoError(t, err)
	require.NotNil(t, result)
	require.Len(t, result.Content, 1)

	text := result.Content[0].(*mcpsdk.TextContent).Text
	require.Contains(t, text, "Enum values:")
}

// Schema mode cuts each description to its first 97 characters, so the part
// of RolloutPolicy.roles that agents misread has to come first.
func TestSearchAPIRolloutPolicyNamesWhoApproves(t *testing.T) {
	profile := &config.Profile{Mode: common.ReleaseModeDev}
	s, err := newServerWithStore(newTestServerStore(), profile, "test-secret", nil)
	require.NoError(t, err)

	result, _, err := s.handleSearchAPI(context.Background(), nil, SearchInput{Schema: "RolloutPolicy"})
	require.NoError(t, err)
	text := result.Content[0].(*mcpsdk.TextContent).Text
	require.Contains(t, text, `"roles": array<string> // Who can run, skip or cancel the environment's rollout tasks; WORKSPACE_APPROVAL sets approvers.`)
}

func TestSearchAPIProtobufDescriptionTruncation(t *testing.T) {
	profile := &config.Profile{Mode: common.ReleaseModeDev}
	s, err := newServerWithStore(newTestServerStore(), profile, "test-secret", nil)
	require.NoError(t, err)

	// Test that protobuf types have short descriptions
	result, _, err := s.handleSearchAPI(context.Background(), nil, SearchInput{
		OperationID: "InstanceService/CreateInstance",
	})
	require.NoError(t, err)
	require.NotNil(t, result)

	text := result.Content[0].(*mcpsdk.TextContent).Text

	// Should NOT contain verbose protobuf documentation
	require.NotContains(t, text, "A Timestamp represents a point in time")
	require.NotContains(t, text, "A Duration represents a signed")

	// Should contain short description if there's a timestamp field
	if strings.Contains(text, "google.protobuf.Timestamp") {
		require.Contains(t, text, "ISO 8601")
	}
}

func newSearchServer(t *testing.T) *Server {
	t.Helper()
	s, err := newServerWithStore(newTestServerStore(), &config.Profile{Mode: common.ReleaseModeDev}, "test-secret", nil)
	require.NoError(t, err)
	return s
}

func searchText(t *testing.T, s *Server, input SearchInput) string {
	t.Helper()
	result, _, err := s.handleSearchAPI(context.Background(), nil, input)
	require.NoError(t, err)
	require.Len(t, result.Content, 1)
	return result.Content[0].(*mcpsdk.TextContent).Text
}

func TestSearchAPINamesWhatMCPCannotDo(t *testing.T) {
	s := newSearchServer(t)
	billing := auth.MCPDenialSentence(v1pb.MCPMethodClass_EXCLUDED, v1pb.MCPDenialReason_MANAGES_BILLING)

	t.Run("the service list names each unavailable service, why, and the console", func(t *testing.T) {
		_, unavailable, ok := strings.Cut(searchText(t, s, SearchInput{}), "## Not available over MCP")
		require.True(t, ok)
		require.Contains(t, unavailable, "whatever the user's permissions")
		require.Contains(t, unavailable, "Bytebase console")
		require.NotContains(t, unavailable, "Request Body")
		require.Contains(t, unavailable, "- **AIService**")
		require.NotContains(t, unavailable, "- **ServiceAccountService**")
	})

	t.Run("a service MCP cannot call is not reported as missing", func(t *testing.T) {
		text := searchText(t, s, SearchInput{Service: "AIService"})
		require.Contains(t, text, "AIService is not available over MCP")
		require.Contains(t, text, "- AIService/Chat: refused because ")
		require.NotContains(t, text, "Unknown service")
		require.NotContains(t, text, "Request Body")
	})

	t.Run("a served service also names the operations MCP cannot call", func(t *testing.T) {
		text := searchText(t, s, SearchInput{Service: "SubscriptionService"})
		served, unavailable, ok := strings.Cut(text, "## Not available over MCP")
		require.True(t, ok)
		require.Contains(t, served, "SubscriptionService/GetSubscription")
		require.NotContains(t, served, "SubscriptionService/CancelPurchase")
		require.Contains(t, unavailable, "SubscriptionService/CancelPurchase")
		require.Equal(t, 1, strings.Count(unavailable, "refused because "+billing), "one line per reason")
	})

	t.Run("the workload identity create names the tool and its fields", func(t *testing.T) {
		text := searchText(t, s, SearchInput{OperationID: "WorkloadIdentityService/CreateWorkloadIdentity"})
		for _, want := range []string{
			"through the administer_workspace tool", "workloadIdentityId", "providerType GITHUB or GITLAB",
			`\"repo:{owner}/{repo}:*\"`, `\"project_path:{group}/{project}:*\"`, "without it or the repository's ID", "no approval rule holds them",
			"The pattern admits every job in the repository, which the GitOps workflows need", "say so when the user asked for one branch",
			"call_api is refused", "Request Body",
		} {
			require.Contains(t, text, strings.ReplaceAll(want, `\"`, `"`))
		}
	})

	t.Run("the issue create says how to request a role", func(t *testing.T) {
		text := searchText(t, s, SearchInput{OperationID: "IssueService/CreateIssue"})
		for _, want := range []string{"type ROLE_GRANT", "roles/{role}", "users/{email}", "604800s", "Send a role request through the administer_workspace tool, not call_api"} {
			require.Contains(t, text, want)
		}
	})

	t.Run("detail mode gives the refusal, not the schema", func(t *testing.T) {
		text := searchText(t, s, SearchInput{OperationID: "SubscriptionService/CancelPurchase"})
		require.Contains(t, text, "## SubscriptionService/CancelPurchase")
		require.Contains(t, text, "Not available over MCP")
		require.Contains(t, text, billing)
		require.Contains(t, text, "Bytebase console")
		require.NotContains(t, text, "Request Body")
		require.NotContains(t, text, "Response Body")
		require.NotContains(t, text, "Unknown operationId")
	})

	t.Run("a list the console does not have either is not sent there", func(t *testing.T) {
		for _, input := range []SearchInput{
			{OperationID: "SavedQueryService/ListSavedQueries"},
			{Service: "SavedQueryService"},
		} {
			text := searchText(t, s, input)
			require.Contains(t, text, "The console has no such list either")
			require.Contains(t, text, "where the MCP access policy allows them")
			require.Contains(t, text, "SearchSavedQueries")
			require.NotContains(t, text, mcpUnavailableWayOut)
		}
		require.NotContains(t, searchText(t, s, SearchInput{OperationID: "QueryHistoryService/ListQueryHistories"}), "Not available over MCP")
		require.Contains(t, searchText(t, s, SearchInput{Service: "SubscriptionService"}), billing+". "+mcpUnavailableWayOut)
	})

	t.Run("the setting read names the one setting it leaves out", func(t *testing.T) {
		detail := searchText(t, s, SearchInput{OperationID: "SettingService/GetSetting"})
		require.Contains(t, detail, "call ActuatorService/GetActuatorInfo and read mcpSetting.customized.allowedRows")
		require.Contains(t, detail, "every setting but the MCP access policy")
		require.Contains(t, detail, `where READ_POLICIES is allowed`)
		require.Contains(t, detail, "own Bytebase permissions still apply")
		require.Contains(t, detail, `returns "setting <NAME> not found"`)
		require.Contains(t, detail, "bb.default (full mask) and bb.default-partial (partial mask) always exist")
		require.Contains(t, detail, "Request Body")
	})

	t.Run("a write that replaces a whole value or asks says so", func(t *testing.T) {
		for operation, wants := range map[string][]string{
			"SettingService/UpdateSetting":                 {"administer_workspace", "every setting but the MCP access policy", "replaced whole", "roles/workspaceDBA"},
			"OrgPolicyService/UpdatePolicy":                {"administer_workspace", "grant_masking_exemption and revoke_masking_exemption", "replaced whole"},
			"InstanceService/CreateInstance":               {"administer_workspace", "tests the connection first", "leave parent out"},
			"ProjectService/SetIamPolicy":                  {"administer_workspace", "replaces the whole policy"},
			"WorkspaceService/SetIamPolicy":                {"administer_workspace", "replaces the whole policy"},
			"DatabaseCatalogService/UpdateDatabaseCatalog": {"administer_workspace", "keeps everything the request leaves out", `"bb.email" (Email)`, `"bb.default" (Default)`, "settings/SEMANTIC_TYPES"},
			"IssueService/ApproveIssue":                    {"decide_issue", "where the MCP access policy allows it"},
		} {
			detail := searchText(t, s, SearchInput{OperationID: operation})
			for _, want := range append(wants, "Request Body") {
				require.Contains(t, detail, want, operation)
			}
		}
	})
}

// TestSearchAPINamesEveryRefusedMethod derives the refused methods from the
// annotations, so a method refused later is named with the gate's reason
// without anyone listing it here.
func TestSearchAPINamesEveryRefusedMethod(t *testing.T) {
	type refusedMethod struct {
		service, method, reason string
	}
	var refused []refusedMethod
	protoregistry.GlobalFiles.RangeFiles(func(fd protoreflect.FileDescriptor) bool {
		if fd.Package() != "bytebase.v1" {
			return true
		}
		for i := range fd.Services().Len() {
			sd := fd.Services().Get(i)
			for j := range sd.Methods().Len() {
				if md := sd.Methods().Get(j); md.IsStreamingClient() || md.IsStreamingServer() {
					// The spec has no path for a streaming RPC, so neither search nor
					// call_api can reach one.
					continue
				}
				procedure := fmt.Sprintf("/%s/%s", sd.FullName(), sd.Methods().Get(j).Name())
				class, reason, err := auth.MCPAnnotationsOfProcedure(procedure)
				require.NoError(t, err)
				if !auth.MCPClassIsRefused(class) {
					continue
				}
				refused = append(refused, refusedMethod{string(sd.Name()), string(sd.Methods().Get(j).Name()), auth.MCPDenialSentence(class, reason)})
			}
		}
		return true
	})
	require.NotEmpty(t, refused)

	s := newSearchServer(t)
	listings := map[string]string{}
	for _, m := range refused {
		if _, ok := listings[m.service]; !ok {
			listings[m.service] = searchText(t, s, SearchInput{Service: m.service})
		}
		require.Contains(t, listings[m.service], fmt.Sprintf("%s/%s", m.service, m.method))
		require.Contains(t, listings[m.service], "refused because "+m.reason)

		detail := searchText(t, s, SearchInput{OperationID: m.service + "/" + m.method})
		require.Contains(t, detail, m.reason, "%s/%s", m.service, m.method)
		require.NotContains(t, detail, "Request Body", "%s/%s", m.service, m.method)
	}
}

func TestSearchAPIShowsBytesAsBase64(t *testing.T) {
	s := newSearchServer(t)
	text := searchText(t, s, SearchInput{Schema: "Release.File"})
	require.Contains(t, text, `"statement": string (base64-encoded bytes)`)
	require.Contains(t, text, `"path": string //`, "other strings keep their plain type")
}

func TestSearchAPIShowsEveryFieldOfAOneof(t *testing.T) {
	s := newSearchServer(t)
	for _, tc := range []struct {
		schema string
		want   []string
	}{
		{"ImportInstancesRequest", []string{`"neonCredential": bytebase.v1.NeonCredential`, `"imports": array<bytebase.v1.InstanceImport> (required)`}},
		// These have no field outside the oneof.
		{"IdentityProviderConfig", []string{`"ldapConfig": bytebase.v1.LDAPIdentityProviderConfig`, `"oidcConfig": bytebase.v1.OIDCIdentityProviderConfig`, `"oauth2Config": bytebase.v1.OAuth2IdentityProviderConfig (oneof)`}},
		{"SettingValue", []string{`"semanticType": bytebase.v1.SemanticTypeSetting`, `"workspaceProfile": bytebase.v1.WorkspaceProfileSetting`}},
	} {
		text := searchText(t, s, SearchInput{Schema: tc.schema})
		for _, want := range tc.want {
			require.Contains(t, text, want, tc.schema)
		}
	}
	require.Contains(t, searchText(t, s, SearchInput{OperationID: "InstanceService/ImportInstances"}), `"neonCredential": bytebase.v1.NeonCredential`)
	require.Contains(t, searchText(t, s, SearchInput{Schema: "Instance"}), `"state": bytebase.v1.State`, "a field names its type")
}

func TestSearchAPIDescribesAFieldAndItsType(t *testing.T) {
	s := newSearchServer(t)
	for operation, wants := range map[string][]string{
		"ServiceAccountService/UpdateServiceAccount": {`"updateMask": google.protobuf.FieldMask`, "comma-separated", "service_key (triggers key rotation)"},
		"RolloutService/BatchRunTasks":               {`"runTime": google.protobuf.Timestamp`, "ISO 8601", "The task run should run after run_time."},
		"InstanceService/ListInstanceDatabase":       {`"instance": bytebase.v1.Instance`},
	} {
		text := searchText(t, s, SearchInput{OperationID: operation})
		for _, want := range wants {
			require.Contains(t, text, want, operation)
		}
	}
	require.Contains(t, searchText(t, s, SearchInput{Schema: "WorkspaceProfileSetting"}), "detected for the user. 0 means no limit.")
}

func TestSearchAPIDurationExamplesAreAccepted(t *testing.T) {
	description, ok := GetTypeDescription("google.protobuf.Duration")
	require.True(t, ok)
	examples := regexp.MustCompile(`"[^"]+"`).FindAllString(description, -1)
	require.NotEmpty(t, examples)
	for _, example := range examples {
		require.NoError(t, common.ProtojsonUnmarshaler.Unmarshal([]byte(example), &durationpb.Duration{}), example)
	}
}

// TestEndpointNotesNameAnotherRowsCallOnlyWhereThePolicyAllowsIt covers the
// notes, which are the same for every session.
func TestEndpointNotesNameAnotherRowsCallOnlyWhereThePolicyAllowsIt(t *testing.T) {
	index, err := embeddedOpenAPIIndex()
	require.NoError(t, err)
	named := 0
	for _, service := range append(index.Services(), index.UnavailableServices()...) {
		for _, endpoint := range append(index.GetServiceEndpoints(service), index.GetUnavailableEndpoints(service)...) {
			operation := endpoint.Service + "/" + endpoint.Method
			for sentence := range strings.SplitSeq(endpointNote(endpoint)+". "+endpoint.RefusalWayOut, ". ") {
				requireNamesThePolicy(t, operation, sentence, operation)
				if strings.Contains(sentence, "MCP access policy allows") {
					named++
				}
			}
		}
	}
	require.Greater(t, named, 5)
}

func TestSearchAPIDescriptionSendsNoRefusalToTheConsole(t *testing.T) {
	require.Contains(t, searchAPIDescription, "what no MCP session can do")
	require.NotContains(t, searchAPIDescription, "console")
}
