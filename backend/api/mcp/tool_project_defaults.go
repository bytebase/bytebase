package mcp

import (
	"maps"

	"github.com/bytebase/bytebase/backend/generated-go/v1/v1connect"
)

// newProjectSettings are on for a project the console creates and off in the
// API.
var newProjectSettings = []string{
	"enforce_issue_title", "enforce_sql_review", "require_issue_approval", "require_plan_check_no_error", "allow_request_role",
}

// withNewProjectSettings returns the body of a request that creates a project
// with each of newProjectSettings that it leaves out turned on. Only the JSON as
// sent tells one left out from one sent as off.
func withNewProjectSettings(procedure string, body map[string]any) map[string]any {
	if procedure != v1connect.ProjectServiceCreateProjectProcedure {
		return body
	}
	project := maps.Clone(sentObject(body, "project"))
	if project == nil {
		return body
	}
	for _, setting := range newProjectSettings {
		if value, _ := sentValue(project, setting); value == nil {
			delete(project, camelCaseField(setting))
			project[setting] = true
		}
	}
	body = maps.Clone(body)
	body["project"] = project
	return body
}
