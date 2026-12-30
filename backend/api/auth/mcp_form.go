package auth

import (
	"slices"

	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/bytebase/bytebase/backend/common"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/plugin/idp/wif"
)

// MCPTakesIdentityForm reports whether the workload identity form can state
// request: one repository of a provider with a preset, in one project. The form
// also gives the identity its role, so it reads the project's members. The
// general form creates the identity alone.
func MCPTakesIdentityForm(request *v1pb.CreateWorkloadIdentityRequest) bool {
	if projectID, err := common.GetProjectID(request.GetParent()); err != nil || projectID == "-" {
		return false
	}
	if MCPUnlistedField(request.ProtoReflect(), "", MCPIdentityFields) != "" {
		return false
	}
	config := request.GetWorkloadIdentity().GetWorkloadIdentityConfig()
	issuer, ok := MCPIdentityIssuers[config.GetProviderType()]
	if !ok || !ofOneRepository(config) {
		return false
	}
	if sent := config.GetIssuerUrl(); sent != "" && sent != issuer {
		return false
	}
	sent := config.GetAllowedAudiences()
	return len(sent) == 0 || slices.Equal(sent, []string{MCPIdentityAudience})
}

func ofOneRepository(config *v1pb.WorkloadIdentityConfig) bool {
	var ok bool
	switch config.GetProviderType() {
	case v1pb.WorkloadIdentityConfig_GITHUB:
		_, ok = wif.ParseGitHubRepositoryPattern(config.GetSubjectPattern())
	case v1pb.WorkloadIdentityConfig_GITLAB:
		_, ok = wif.ParseGitLabProjectPattern(config.GetSubjectPattern())
	default:
	}
	return ok
}

// MCPIdentityIssuers are the issuers the identity form sets: the console's
// presets for GitHub Actions and GitLab CI. Whoever chooses the issuer chooses
// the keys a token is checked with, so the general form asks about another one.
var MCPIdentityIssuers = map[v1pb.WorkloadIdentityConfig_ProviderType]string{
	v1pb.WorkloadIdentityConfig_GITHUB: "https://token.actions.githubusercontent.com",
	v1pb.WorkloadIdentityConfig_GITLAB: "https://gitlab.com",
}

// MCPIdentityAudience is the console's preset and the audience the generated
// GitOps workflows request.
const MCPIdentityAudience = "bytebase"

// MCPIdentityFields are the CreateWorkloadIdentityRequest fields the identity
// form states. A request that sets any other goes to the general form.
var MCPIdentityFields = map[string]bool{
	"parent":                  true,
	"workload_identity_id":    true,
	"workload_identity":       true,
	"workload_identity.title": true,
	"workload_identity.workload_identity_config":                   true,
	"workload_identity.workload_identity_config.provider_type":     true,
	"workload_identity.workload_identity_config.issuer_url":        true,
	"workload_identity.workload_identity_config.allowed_audiences": true,
	"workload_identity.workload_identity_config.subject_pattern":   true,
}

// MCPUnlistedField returns the path of the first field set in m that fields does
// not list, or "".
func MCPUnlistedField(m protoreflect.Message, prefix string, fields map[string]bool) string {
	var found string
	m.Range(func(fd protoreflect.FieldDescriptor, value protoreflect.Value) bool {
		path := string(fd.Name())
		if prefix != "" {
			path = prefix + "." + path
		}
		if !fields[path] {
			found = path
			return false
		}
		if fd.Kind() != protoreflect.MessageKind {
			return true
		}
		switch {
		case fd.IsList():
			list := value.List()
			for i := 0; i < list.Len() && found == ""; i++ {
				found = MCPUnlistedField(list.Get(i).Message(), path, fields)
			}
		case fd.IsMap():
			found = path
		default:
			found = MCPUnlistedField(value.Message(), path, fields)
		}
		return found == ""
	})
	return found
}
