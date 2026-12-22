package auth

import (
	"github.com/golang-jwt/jwt/v5"
)

// GrantProjectsClaim is the access token claim that carries the projects a
// connection was approved for.
const GrantProjectsClaim = "projects"

// GrantProjectsFromClaims returns the project IDs an access token holds its
// connection to, or nil for a connection held to none in particular. A claim
// this build cannot read reaches no project.
func GrantProjectsFromClaims(claims jwt.MapClaims) []string {
	claim, ok := claims[GrantProjectsClaim]
	if !ok {
		return nil
	}
	values, ok := claim.([]any)
	if !ok {
		return []string{}
	}
	projects := make([]string, 0, len(values))
	for _, value := range values {
		project, ok := value.(string)
		if !ok {
			return []string{}
		}
		projects = append(projects, project)
	}
	return projects
}

// MCPProjectLimitCause says what holds an MCP session to some projects, so that
// a refusal sends the person to whoever can change it.
type MCPProjectLimitCause int

const (
	// MCPProjectsLimitedByWorkspace is a list a workspace admin saved.
	MCPProjectsLimitedByWorkspace MCPProjectLimitCause = iota
	// MCPProjectsLimitedByGrant is the projects picked on the consent page.
	MCPProjectsLimitedByGrant
	// MCPProjectsLimitedByEither is both, or not known which.
	MCPProjectsLimitedByEither
)

// KeptOut completes "a project ...", for one the session may not reach.
func (c MCPProjectLimitCause) KeptOut() string {
	switch c {
	case MCPProjectsLimitedByGrant:
		return "this connection was not approved for"
	case MCPProjectsLimitedByEither:
		return "this workspace or this connection leaves out"
	default:
		return "this workspace keeps out of MCP"
	}
}

// Limits is a clause that says the session reaches only some projects.
func (c MCPProjectLimitCause) Limits() string {
	switch c {
	case MCPProjectsLimitedByGrant:
		return "this connection is limited to selected projects"
	case MCPProjectsLimitedByEither:
		return "this workspace or this connection is limited to selected projects"
	default:
		return "this workspace limits MCP to selected projects"
	}
}

// WayOut is a sentence, without its period, that says who can change the limit.
func (c MCPProjectLimitCause) WayOut() string {
	const (
		admin  = "A workspace admin chooses the projects MCP may reach under " + MCPCeilingLocation
		person = "To reach it, connect again and choose the project on the consent page"
	)
	switch c {
	case MCPProjectsLimitedByGrant:
		return person
	case MCPProjectsLimitedByEither:
		return person + " where it is offered. " + admin
	default:
		return admin
	}
}
