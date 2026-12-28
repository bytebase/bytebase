package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/pkg/errors"

	"github.com/bytebase/bytebase/backend/api/auth"
	"github.com/bytebase/bytebase/backend/common"
)

const resolveTimeout = 30 * time.Second

// Candidate represents a database match for ambiguous resolution.
type Candidate struct {
	Database string `json:"database"`
	Instance string `json:"instance"`
	Project  string `json:"project"`
	Engine   string `json:"engine"`
}

// resolvedDatabase holds the result of database resolution.
type resolvedDatabase struct {
	resourceName string
	dataSourceID string
	engine       string
	project      string // "projects/{id}" from databaseEntry.Project
	ambiguous    bool
	// excludedMatch reports that a database of a project kept out of MCP
	// matched as well as the candidates did.
	excludedMatch bool
	// excludedBy is what keeps that project out.
	excludedBy auth.MCPProjectLimitCause
	// excludedNames are the resource names of the databases excludedMatch is
	// about. The agent is told one only when the user has picked it.
	excludedNames []string
	candidates    []Candidate
	// Per-candidate lookups, filled for every match count. A unique match keeps
	// them so an elicited answer can be reconciled against what matches now.
	dataSourceIDs map[string]string // resourceName -> dataSourceID
	engines       map[string]string // resourceName -> engine
	projects      map[string]string // resourceName -> project
}

// listDatabasesResponse is the typed response from ListDatabases and SearchDatabases.
type listDatabasesResponse struct {
	Databases     []databaseEntry `json:"databases"`
	NextPageToken string          `json:"nextPageToken,omitempty"`
}

// databaseEntry represents a database in a ListDatabases or SearchDatabases response.
type databaseEntry struct {
	Name             string           `json:"name"`
	Project          string           `json:"project"`
	InstanceResource instanceResource `json:"instanceResource"`
	// excluded marks a database of a project kept out of MCP. Only its name is
	// known.
	excluded bool
	// excludedBy is what keeps its project out.
	excludedBy auth.MCPProjectLimitCause
}

// instanceResource holds instance details including data sources.
type instanceResource struct {
	Name        string       `json:"name"`
	Engine      string       `json:"engine"`
	DataSources []dataSource `json:"dataSources"`
}

// dataSource represents a database data source.
type dataSource struct {
	ID   string `json:"id"`
	Type string `json:"type"`
}

// buildDatabaseFilter builds a CEL filter expression for the database lookup.
// The full name of a database also names its instance.
func buildDatabaseFilter(database, instance string) string {
	if parent, name, ok := splitDatabaseName(database); ok {
		database, instance = name, parent
	}
	// name.contains does substring matching server-side.
	filter := fmt.Sprintf("name.contains(%q)", database)
	if instance != "" {
		filter += fmt.Sprintf(" && instance == %q", formatInstanceFilter(instance))
	}
	return filter
}

// splitDatabaseName splits the full name of a database into its instance's full
// name and its own plain one. It reports false for a plain name.
func splitDatabaseName(database string) (instance, name string, ok bool) {
	project, instanceID, name, err := common.GetDatabaseResourceName(database)
	if err != nil {
		return "", "", false
	}
	if project != nil {
		return common.FormatProjectInstance(*project, instanceID), name, true
	}
	return common.FormatInstance(instanceID), name, true
}

// formatInstanceFilter preserves a canonical instance resource name. A bare ID
// remains the workspace-instance shorthand for backwards compatibility; it
// must not be used to address a project instance.
func formatInstanceFilter(instance string) string {
	if _, _, err := common.GetInstanceResourceName(instance); err == nil {
		return instance
	}
	return common.FormatInstance(instance)
}

func formatProjectName(project string) string {
	if _, err := common.GetProjectID(project); err == nil {
		return project
	}
	return common.FormatProject(project)
}

// listDatabases lists the databases matching filter in the named project, or
// in every project where the caller holds bb.databases.get when none is named.
//
// It never lists under the workspace parent: that needs bb.databases.list at
// the workspace, which project roles lack, and with stdout audit logging on,
// each refusal there would stream a permission denial on every resolve.
//
// The databases of projects kept out of MCP come too, marked excluded, so that
// a name one of them matches is not settled on another database.
func (s *Server) listDatabases(ctx context.Context, filter, project string) ([]databaseEntry, error) {
	var databases []databaseEntry
	path, required := "/bytebase.v1.DatabaseService/SearchDatabases", "bb.databases.get"
	body := map[string]any{
		"filter":   filter,
		"pageSize": 1000,
	}
	if project != "" {
		path, required = "/bytebase.v1.DatabaseService/ListDatabases", "bb.databases.list"
		body["parent"] = formatProjectName(project)
	}

	for {
		resp, err := s.apiRequest(ctx, path, body)
		if err != nil {
			return nil, errors.Wrap(err, "failed to list databases")
		}
		if err := checkAPIResponse(resp, "list databases", required); err != nil {
			return nil, err
		}

		var listResp listDatabasesResponse
		if err := json.Unmarshal(resp.Body, &listResp); err != nil {
			return nil, errors.Wrap(err, "failed to parse database list")
		}
		databases = append(databases, listResp.Databases...)
		for _, name := range hiddenNames(resp) {
			databases = append(databases, databaseEntry{Name: name, excluded: true, excludedBy: hiddenBy(resp)})
		}

		if listResp.NextPageToken == "" {
			break
		}
		body["pageToken"] = listResp.NextPageToken
	}
	return databases, nil
}

// matchDatabases applies tiered matching (exact > case-insensitive > substring) and
// returns the resolved result, an ambiguous result, or a not-found error. A full
// name matches that database only, so a call that repeats one from a listing
// never falls back to a similar name.
func matchDatabases(databases []databaseEntry, database, instance, project string) (*resolvedDatabase, error) {
	var matches []databaseEntry
	parent, _, fullName := splitDatabaseName(database)
	if fullName {
		sameInstance := instance == "" || instance == parent || instance == extractShortName(parent)
		matches = slices.DeleteFunc(slices.Clone(databases), func(db databaseEntry) bool { return db.Name != database || !sameInstance })
	} else {
		matches = matchExact(databases, database)
		if len(matches) == 0 {
			matches = matchCaseInsensitive(databases, database)
		}
		if len(matches) == 0 {
			matches = matchSubstring(databases, database)
		}
	}

	if len(matches) == 0 {
		suggestion := "check the database name or use search_api to list available databases"
		if instance != "" || project != "" {
			suggestion = "try without instance/project filters, or use search_api to list available databases"
		}
		if fullName {
			suggestion = "tell the user, and do not use another database in its place"
		}
		// Only the search skips projects silently; ListDatabases refuses a named project the caller cannot list.
		if project == "" {
			suggestion += ". Databases in archived projects, or in projects where you lack bb.databases.get, are not listed"
		}
		return nil, &noMatchError{resolved: &resolvedDatabase{}, toolError: &toolError{
			Code:       "DATABASE_NOT_FOUND",
			Message:    fmt.Sprintf("no database matching %q", database),
			Suggestion: suggestion,
		}}
	}

	reachable := slices.DeleteFunc(slices.Clone(matches), func(db databaseEntry) bool { return db.excluded })
	resolved := candidateView(reachable)
	for _, db := range matches {
		if db.excluded {
			resolved.excludedMatch = true
			resolved.excludedBy = db.excludedBy
			resolved.excludedNames = append(resolved.excludedNames, db.Name)
		}
	}
	if len(reachable) == 0 {
		return nil, &noMatchError{resolved: resolved, toolError: &toolError{
			Code:       "PERMISSION_DENIED",
			Message:    fmt.Sprintf("the database matching %q is in a project %s", database, resolved.excludedBy.KeptOut()),
			Suggestion: "tell the user, and do not use another database in its place. " + resolved.excludedBy.WayOut(),
		}}
	}
	if len(matches) > 1 {
		resolved.ambiguous = true
		return resolved, nil
	}

	db := reachable[0]
	resolved.resourceName = db.Name
	resolved.dataSourceID = selectDataSource(db.InstanceResource.DataSources)
	resolved.engine = db.InstanceResource.Engine
	resolved.project = db.Project
	return resolved, nil
}

// noMatchError is a lookup that worked and found no database the tool may use.
type noMatchError struct {
	*toolError
	// resolved has no candidates, only what is known of excluded matches.
	resolved *resolvedDatabase
}

func (e *noMatchError) Unwrap() error { return e.toolError }

// candidateView fills the candidate list and the per-candidate lookups for a
// match set. It is built for a unique match too: an answered elicitation is
// reconciled against it, and a stale answer has to be recognized as naming
// something else rather than silently replaced by what this resolve found.
func candidateView(matches []databaseEntry) *resolvedDatabase {
	candidates := make([]Candidate, 0, len(matches))
	dsIDs := make(map[string]string, len(matches))
	engines := make(map[string]string, len(matches))
	projects := make(map[string]string, len(matches))
	for _, db := range matches {
		candidates = append(candidates, Candidate{
			Database: db.Name,
			Instance: extractShortName(db.InstanceResource.Name),
			Project:  extractShortName(db.Project),
			Engine:   db.InstanceResource.Engine,
		})
		dsIDs[db.Name] = selectDataSource(db.InstanceResource.DataSources)
		engines[db.Name] = db.InstanceResource.Engine
		projects[db.Name] = db.Project
	}
	return &resolvedDatabase{
		candidates:    candidates,
		dataSourceIDs: dsIDs,
		engines:       engines,
		projects:      projects,
	}
}

// resolveDatabase resolves a database name to a unique resource using tiered matching.
func (s *Server) resolveDatabase(ctx context.Context, database, instance, project string) (*resolvedDatabase, error) {
	databases, err := s.listDatabases(ctx, buildDatabaseFilter(database, instance), project)
	if err != nil {
		return nil, err
	}
	return matchDatabases(databases, database, instance, project)
}

// resolveTarget resolves the database a tool was asked for and settles any
// elicitation it needs.
//
// Every tool that names a database goes through here. The answer has to be
// consulted even when this resolve is unique, and a call site that re-derived
// that condition and got it wrong would run against a database the caller never
// chose. Returns either a resolved database or the result to return unchanged.
//
// procedure is what the tool goes on to call and row the capability it uses:
// nobody is asked to choose a database for a call that is refused.
func (s *Server) resolveTarget(ctx context.Context, req *mcp.CallToolRequest, database, instance, project, procedure string, row auth.MCPRow) (*resolvedDatabase, *mcp.CallToolResult) {
	resolveCtx, resolveCancel := context.WithTimeout(ctx, resolveTimeout)
	defer resolveCancel()

	resolved, err := s.resolveDatabase(resolveCtx, database, instance, project)
	response, answered := elicitedDatabaseChoice(req)
	if err != nil {
		// An answer stands when nothing matches any more, and one without a pick
		// also when the lookup fails.
		var noMatch *noMatchError
		_, notPicked := databaseAnswer(response)
		switch {
		case answered && errors.As(err, &noMatch):
			resolved = noMatch.resolved
		case answered && notPicked != "":
			resolved = &resolvedDatabase{}
		default:
			return nil, formatToolError(err)
		}
	}
	if !resolved.ambiguous && !answered {
		return resolved, nil
	}
	chosen, result := s.elicitDatabaseChoice(req, resolved, database)
	if result != nil && len(result.InputRequests) > 0 {
		if err := s.checkRow(ctx, procedure, row); err != nil {
			return nil, formatToolError(err)
		}
	}
	return chosen, result
}

// databaseChoiceRequestID is the ID the ambiguous-database elicitation is filed
// under, and databaseChoiceField the form field it asks for. The client echoes
// both back, so the two halves of one tool call must agree on them.
const (
	databaseChoiceRequestID = "database"
	databaseChoiceField     = "database"
)

// elicitDatabaseChoice picks one database out of an ambiguous match.
//
// It returns either a resolved database or a result the caller must return
// unchanged, never both: an input request, the AMBIGUOUS_TARGET listing when no
// one can be asked, or what the user did instead of picking one of the matches.
//
// One shape serves both client generations (SEP-2322). A client on the
// 2026-07-28 protocol answers the input request itself; for an older one the
// SDK's middleware answers it by eliciting and re-invoking this handler.
func (*Server) elicitDatabaseChoice(req *mcp.CallToolRequest, resolved *resolvedDatabase, database string) (*resolvedDatabase, *mcp.CallToolResult) {
	if req == nil || req.Session == nil {
		return nil, formatAmbiguousResult(database, resolved)
	}
	enumValues, resourceByLabel := candidateLabels(resolved.candidates)

	// Read the answer before asking again: on the retry the SDK re-invokes this
	// handler, which resolves a second time, so resourceByLabel holds whatever
	// matches now. An answer naming something else finds no entry and is stale.
	// It is read even when this resolve is no longer ambiguous, because dropping
	// it there would run the statement against a database nobody chose.
	if response, answered := elicitedDatabaseChoice(req); answered {
		selected, notPicked := databaseAnswer(response)
		if notPicked != "" {
			return nil, formatNotChosenResult(database, notPicked, resolved)
		}
		resourceName, current := resourceByLabel[selected]
		if !current {
			return nil, formatStaleChoiceResult(database, selected, resolved)
		}
		return &resolvedDatabase{
			resourceName: resourceName,
			dataSourceID: resolved.dataSourceIDs[resourceName],
			engine:       resolved.engines[resourceName],
			project:      resolved.projects[resourceName],
		}, nil
	}

	// For an older client the SDK answers the input request itself, and an error
	// there fails the whole tool call instead of returning something the model
	// can act on. So a client that cannot answer a form gets the listing.
	//
	// DEFER: only what the client declared up front is caught; an elicitation
	// that fails once under way still fails the call. Upgrade when the SDK lets
	// a handler see that error.
	if !clientSupportsElicitation(req.Session) {
		return nil, formatAmbiguousResult(database, resolved)
	}

	message := "Multiple databases match. Which one do you want to query?"
	if resolved.excludedMatch {
		message = fmt.Sprintf("Another match is in a project %s. Use one of these instead?", resolved.excludedBy.KeptOut())
	}
	return nil, &mcp.CallToolResult{
		InputRequests: mcp.InputRequestMap{
			databaseChoiceRequestID: &mcp.ElicitParams{
				Mode:    "form",
				Message: message,
				RequestedSchema: map[string]any{
					"type": "object",
					"properties": map[string]any{
						databaseChoiceField: map[string]any{
							"type":        "string",
							"enum":        enumValues,
							"description": "Select the target database",
						},
					},
					"required": []string{databaseChoiceField},
				},
			},
		},
	}
}

// elicitedDatabaseChoice returns the answer the client sent for the
// ambiguous-database elicitation, if this call carries one.
func elicitedDatabaseChoice(req *mcp.CallToolRequest) (mcp.InputResponse, bool) {
	if req == nil || req.Params == nil {
		return nil, false
	}
	response, answered := req.Params.InputResponses[databaseChoiceRequestID]
	return response, answered
}

// candidateLabels returns the enum values in candidate order and a lookup from
// label back to resource name.
func candidateLabels(candidates []Candidate) ([]any, map[string]string) {
	enumValues := make([]any, 0, len(candidates))
	resourceByLabel := make(map[string]string, len(candidates))
	for _, c := range candidates {
		label := fmt.Sprintf("%s (%s, %s)", c.Database, c.Instance, c.Engine)
		enumValues = append(enumValues, label)
		resourceByLabel[label] = c.Database
	}
	return enumValues, resourceByLabel
}

// databaseAnswer returns the label the user picked, or, when the answer carries
// no pick, what the user did instead.
func databaseAnswer(response mcp.InputResponse) (selected, notPicked string) {
	elicited, ok := response.(*mcp.ElicitResult)
	if !ok || elicited == nil {
		return "", "gave no usable answer"
	}
	switch elicited.Action {
	case "accept":
		if selected, ok := elicited.Content[databaseChoiceField].(string); ok && selected != "" {
			return selected, ""
		}
		return "", "gave no usable answer"
	case "decline":
		return "", "declined"
	case "cancel":
		return "", "cancelled"
	default:
		return "", "gave no usable answer"
	}
}

func clientSupportsElicitation(session *mcp.ServerSession) bool {
	return declaresFormElicitation(session.InitializeParams())
}

// declaresFormElicitation reports whether params declare the form elicitation
// a confirmation needs.
func declaresFormElicitation(params *mcp.InitializeParams) bool {
	if params == nil || params.Capabilities == nil || params.Capabilities.Elicitation == nil {
		return false
	}
	// The input request asks for a form, and the SDK refuses form mode to a
	// client that advertised URL elicitation without it. A client advertising
	// neither is assumed to support form, for clients older than the split.
	elicitation := params.Capabilities.Elicitation
	return elicitation.Form != nil || elicitation.URL == nil
}

// formatNotChosenResult answers a user who was asked which database to use and
// picked none.
func formatNotChosenResult(database, notPicked string, resolved *resolvedDatabase) *mcp.CallToolResult {
	var sb strings.Builder
	fmt.Fprintf(&sb, "Nothing was done: the user was asked which database %q means, and %s. Ask them which one they mean; do not choose for them.", database, notPicked)
	if len(resolved.candidates) > 0 || resolved.excludedMatch {
		sb.WriteString("\nMatches:")
	}
	for _, c := range resolved.candidates {
		fmt.Fprintf(&sb, "\n- database %q", c.Database)
	}
	if resolved.excludedMatch {
		fmt.Fprintf(&sb, "\n- another one, not accessible: it is in a project %s", resolved.excludedBy.KeptOut())
	}
	return textResult(sb.String())
}

// formatStaleChoiceResult answers a pick that no longer matches.
//
// It cannot reuse formatAmbiguousResult: the user has named a database, and one
// candidate is often all that is left, which is not the one they picked.
func formatStaleChoiceResult(database, selected string, resolved *resolvedDatabase) *mcp.CallToolResult {
	// A database name may hold " (" too, so only the last one ends the name.
	picked := selected
	if i := strings.LastIndex(selected, " ("); i >= 0 {
		picked = selected[:i]
	}
	reason := "no longer matches"
	otherExcluded := resolved.excludedMatch
	if slices.Contains(resolved.excludedNames, picked) {
		reason = "is in a project " + resolved.excludedBy.KeptOut()
		otherExcluded = len(resolved.excludedNames) > 1
	}

	next := "Ask them which one they mean; do not choose for them."
	if len(resolved.candidates) == 0 && !otherExcluded {
		next = "No other database matches. Ask them what to do."
	}
	if otherExcluded {
		next += fmt.Sprintf(" Another match is not accessible: it is in a project %s.", resolved.excludedBy.KeptOut())
	}
	return formatListing("STALE_TARGET", fmt.Sprintf("The database the user chose for %q (%s) %s, so nothing was done. %s",
		database, selected, reason, next), resolved.candidates)
}

// formatListing returns an error that lists candidates.
func formatListing(code, message string, candidates []Candidate) *mcp.CallToolResult {
	result := struct {
		Code       string      `json:"code"`
		Message    string      `json:"message"`
		Candidates []Candidate `json:"candidates"`
	}{
		Code:       code,
		Message:    message,
		Candidates: append([]Candidate{}, candidates...),
	}

	jsonBytes, _ := json.MarshalIndent(result, "", "  ")
	return &mcp.CallToolResult{
		Content: []mcp.Content{&mcp.TextContent{Text: string(jsonBytes)}},
		IsError: true,
	}
}

// matchExact returns databases whose short name exactly matches the input.
func matchExact(databases []databaseEntry, name string) []databaseEntry {
	var result []databaseEntry
	for _, db := range databases {
		if extractDatabaseName(db.Name) == name {
			result = append(result, db)
		}
	}
	return result
}

// matchCaseInsensitive returns databases whose short name matches case-insensitively.
func matchCaseInsensitive(databases []databaseEntry, name string) []databaseEntry {
	var result []databaseEntry
	lower := strings.ToLower(name)
	for _, db := range databases {
		if strings.ToLower(extractDatabaseName(db.Name)) == lower {
			result = append(result, db)
		}
	}
	return result
}

// matchSubstring returns databases whose short name contains the input as a substring.
func matchSubstring(databases []databaseEntry, name string) []databaseEntry {
	var result []databaseEntry
	lower := strings.ToLower(name)
	for _, db := range databases {
		if strings.Contains(strings.ToLower(extractDatabaseName(db.Name)), lower) {
			result = append(result, db)
		}
	}
	return result
}

// extractDatabaseName extracts the database ID from a canonical database resource name.
func extractDatabaseName(resourceName string) string {
	_, _, databaseName, err := common.GetDatabaseResourceName(resourceName)
	if err == nil {
		return databaseName
	}
	return resourceName
}

// extractShortName extracts the last segment from a resource name like "instances/prod-pg" or "projects/hr-system".
func extractShortName(resourceName string) string {
	parts := strings.Split(resourceName, "/")
	if len(parts) >= 2 {
		return parts[len(parts)-1]
	}
	return resourceName
}

// selectDataSource picks READ_ONLY if available, otherwise ADMIN.
func selectDataSource(dataSources []dataSource) string {
	var adminID string
	for _, ds := range dataSources {
		if ds.Type == "READ_ONLY" {
			return ds.ID
		}
		if ds.Type == "ADMIN" {
			adminID = ds.ID
		}
	}
	return adminID
}

// formatAmbiguousResult returns an MCP result for ambiguous database matches.
func formatAmbiguousResult(database string, resolved *resolvedDatabase) *mcp.CallToolResult {
	message := fmt.Sprintf("Multiple databases match %q. If the user has not said which one, ask them; do not choose one for them. Then call again with its database.", database)
	if resolved.excludedMatch {
		message = fmt.Sprintf("%q also matches a database in a project %s. "+
			"Ask the user which one they mean. For one listed here, call again with its database. "+
			"For the other: %s.", database, resolved.excludedBy.KeptOut(), resolved.excludedBy.WayOut())
	}
	return formatListing("AMBIGUOUS_TARGET", message, resolved.candidates)
}
