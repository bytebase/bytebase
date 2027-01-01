package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"

	"connectrpc.com/connect/v2"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/pkg/errors"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"

	"github.com/bytebase/bytebase/backend/api/auth"
	"github.com/bytebase/bytebase/backend/common"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
)

// administrationChange is any operation the agent wrote. The server decides
// whether it asks and what the form says.
type administrationChange struct {
	procedure string
	request   proto.Message
	// resource is set when a tool's own form handed the request over after it read
	// what is stored. What is stored then decides which form asks, so both sign the
	// same resource and each reads an answer to the other's form.
	resource string
	// step is set for a call that reads something before the server sees the
	// request. The server's answer then says nothing about the read's row, and it
	// cannot be asked at all about a request that a failed read leaves unbuilt.
	step auth.MCPStep
}

func (c *administrationChange) confirmedProcedure() string { return c.procedure }

// confirmedResource may be empty: the digest covers the whole request, and with
// it every resource a batch names.
func (c *administrationChange) confirmedResource() string { return c.resource }

func (c *administrationChange) confirmedRequest() proto.Message { return c.request }

// actions is empty but for a catalog, which the tool reads first: only the server
// knows what the request does, and it checks those rows before it asks.
func (c *administrationChange) actions() []auth.MCPAction {
	if _, ok := c.request.(*v1pb.UpdateDatabaseCatalogRequest); ok {
		return []auth.MCPAction{auth.MCPActionManageDataPolicies}
	}
	return nil
}

func (c *administrationChange) auditedResource() string {
	if catalog, ok := c.request.(*v1pb.UpdateDatabaseCatalogRequest); ok {
		return catalog.GetCatalog().GetName()
	}
	return c.resource
}

var administrationSubject = creationSubject{nothing: "nothing changed"}

// errGeneralForm is returned for a request that an operation's own form does not
// cover, which the general form then asks about.
var errGeneralForm = errors.New("the general form asks about this request")

// administerUncovered refuses with err, or asks with the general form. resource
// is what the operation's own form signs, if it had read what is stored.
func (s *Server) administerUncovered(ctx context.Context, req *mcp.CallToolRequest, procedure, resource string, input AdministerWorkspaceInput, err error) (*mcp.CallToolResult, any, error) {
	if errors.Is(err, errGeneralForm) {
		return s.administerChange(ctx, req, procedure, resource, input)
	}
	return formatToolError(err), nil, nil
}

// administerChange makes any change MCP serves. It sends the request first to
// learn whether it asks: one that does not ask has then run, and one that does
// comes back with what the form shows.
func (s *Server) administerChange(ctx context.Context, req *mcp.CallToolRequest, procedure, resource string, input AdministerWorkspaceInput) (*mcp.CallToolResult, any, error) {
	input.Body = withNewProjectSettings(procedure, input.Body)
	request, err := decodeOperation(procedure, input.Body)
	if err != nil {
		return formatToolError(err), nil, nil
	}
	change := &administrationChange{procedure: procedure, request: request, resource: resource}
	load := func() error { return nil }
	catalog, ok := request.(*v1pb.UpdateDatabaseCatalogRequest)
	if ok || resource != "" {
		change.step, _ = auth.MCPConfirmingStep(procedure, request)
	}
	if ok {
		load = func() error {
			merged, err := s.mergedCatalogRequest(ctx, catalog, input.Body)
			if err == nil {
				change.request = merged
			}
			return err
		}
	}
	validated := false
	if field := request.ProtoReflect().Descriptor().Fields().ByName("validate_only"); field != nil {
		validated = request.ProtoReflect().Get(field).Bool()
	}
	unasked := unaskedWrite{
		tool:      "administer_workspace",
		notDone:   "nothing changed",
		inConsole: "make the change signed in to the Bytebase console: " + s.consoleLink(ctx, ""),
	}
	resp, asked, ended, err := s.sendAsking(ctx, req, change, load, administrationSubject, unasked)
	if err != nil {
		return formatToolError(err), nil, nil
	}
	if ended != nil {
		return ended, nil, nil
	}
	if _, ok := request.(*v1pb.UpdateDatabaseCatalogRequest); ok && resp.Status < http.StatusBadRequest {
		// The answer is the whole catalog, however few columns changed.
		resp.Body = json.RawMessage("{}")
	}
	return administered(input, resp, asked, validated, unasked)
}

// sendAsking sends change's request, and asks the user first when the server
// wants it confirmed. It returns the server's answer and what the user confirmed,
// if anything, or the result that ends the call. load completes change's request
// with what it reads.
func (s *Server) sendAsking(ctx context.Context, req *mcp.CallToolRequest, change *administrationChange, load func() error, subject creationSubject, unasked unaskedWrite) (*apiResponse, *auth.MCPChange, *mcp.CallToolResult, error) {
	answer := s.adminAnswer(ctx, change, subject, unasked)
	if len(change.actions()) == 0 {
		// The server refuses the request itself, and its audit line holds all of it.
		answer.admit = nil
	}
	answer.load = load
	answer.check = func() error { return s.checkAnsweredChange(ctx, change, unasked) }
	reply, ended, err := s.readAnswer(ctx, req, change, answer)
	if err != nil || ended != nil {
		return nil, nil, ended, err
	}
	resp, asked, ended, err := s.settleChange(ctx, req, change, reply, answer, subject)
	if err != nil && reply != nil {
		err = notSaved(err, unasked)
	}
	if err != nil || ended != nil || asked == nil {
		return resp, nil, ended, err
	}
	confirmed := auth.WithMCPConfirmedDecision(ctx, auth.MCPConfirmedDecision{
		Procedure: change.procedure,
		Request:   auth.MCPRequestDigest(change.request),
		Actions:   asked.Actions,
		Digest:    asked.Digest,
	})
	resp, err = s.sendChange(confirmed, change)
	if err != nil {
		return nil, nil, nil, err
	}
	if resp.Status >= http.StatusBadRequest && auth.MCPChangeFromErrorInfo(confirmationInfoIn(resp.Body)) != nil {
		return nil, nil, nil, staleConfirmation("what this changes is no longer what the user was asked about", subject)
	}
	return resp, asked, nil, nil
}

// settleChange does everything that comes before the confirmed write. It returns
// what the user confirmed, or else the server's answer to a request that needs no
// confirmation, or the result that ends the call. With a reply it saves nothing.
func (s *Server) settleChange(ctx context.Context, req *mcp.CallToolRequest, change *administrationChange, reply *confirmationReply, answer answerReader, subject creationSubject) (*apiResponse, *auth.MCPChange, *mcp.CallToolResult, error) {
	preview := auth.WithMCPFormPreview(ctx)
	if reply != nil {
		// What asked before may not ask now, and would then be made.
		preview = auth.WithMCPAnswered(preview)
	}
	resp, err := s.sendChange(preview, change)
	if err != nil {
		return nil, nil, nil, err
	}
	asked := auth.MCPChangeFromErrorInfo(confirmationInfoIn(resp.Body))
	if asked == nil {
		if reply != nil && resp.Status >= http.StatusBadRequest {
			return nil, nil, nil, failedUnsaved(resp, answer.unasked)
		}
		return resp, nil, nil, nil
	}
	// The server checked the policy, the limit and the permission before it asked.
	if !canShowConfirmation(req) {
		return nil, nil, nil, &toolError{
			Code:       "CONFIRMATION_UNAVAILABLE",
			Message:    fmt.Sprintf("this MCP client cannot show the confirmation form %s needs, so %s", answer.unasked.tool, answer.unasked.notDone),
			Suggestion: answer.unasked.inConsole,
		}
	}
	form, err := changeForm(ctx, asked)
	if err != nil {
		return nil, nil, nil, err
	}
	subject.verb = asked.Verb
	if result := s.confirmAdminChange(ctx, reply, answer, change, asked.Digest, form, subject, "this request and what it changes"); result != nil {
		return nil, nil, result, nil
	}
	if err := s.testConnections(ctx, change.procedure, change.request, asked.Actions, answer.unasked); err != nil {
		return nil, nil, nil, err
	}
	return nil, asked, nil, nil
}

func (s *Server) sendChange(ctx context.Context, change *administrationChange) (*apiResponse, error) {
	body, err := protojson.Marshal(change.request)
	if err != nil {
		return nil, errors.Wrap(err, "failed to build the request")
	}
	return s.apiRequest(ctx, change.procedure, json.RawMessage(body))
}

// checkAnsweredChange refuses a new call of change that would not get to ask. The
// server knows the rows of its request. It makes no change.
func (s *Server) checkAnsweredChange(ctx context.Context, change *administrationChange, unasked unaskedWrite) error {
	if err := s.checkStep(ctx, change.procedure, change.step); err != nil {
		return notSaved(err, unasked)
	}
	if change.request == nil {
		return nil
	}
	resp, err := s.sendChange(auth.WithMCPAnswered(auth.WithMCPFormPreview(ctx)), change)
	if err != nil {
		return notSaved(err, unasked)
	}
	return neverReached(resp.refused(), unasked.failed(resp), unasked)
}

// failed says that nothing was done, and what the server answered.
func (u unaskedWrite) failed(resp *apiResponse) string {
	return fmt.Sprintf("%s: HTTP %d: %s", u.notDone, resp.Status, parseError(resp.Body))
}

// failedUnsaved reports a request that failed before the user's answer was acted
// on. The server runs no answered request unconfirmed, so nothing was saved,
// unlike after a failed write.
func failedUnsaved(resp *apiResponse, unasked unaskedWrite) error {
	message := unasked.failed(resp)
	if stopped := neverReached(resp.refused(), message, unasked); stopped != nil {
		return stopped
	}
	return &toolError{Code: "CHANGE_REFUSED", Message: message}
}

// stoppedWrite is neverReached for a write that would run once it arrived. A
// handler's own failure can follow a write that was saved, so only one marked as
// not run counts. The refusal's own words say what helps, since the console may
// refuse the write too.
func stoppedWrite(resp *apiResponse, unasked unaskedWrite) error {
	unasked.inConsole = ""
	if resp.Status >= http.StatusInternalServerError && !resp.notRun() {
		return nil
	}
	return neverReached(resp.refused(), unasked.failed(resp), unasked)
}

// failedWrite reports a confirmed write that the server answered with an error.
// what names the write that failed.
func failedWrite(resp *apiResponse, what string, unasked unaskedWrite) error {
	if stopped := stoppedWrite(resp, unasked); stopped != nil {
		return stopped
	}
	message := fmt.Sprintf("%s: HTTP %d: %s", what, resp.Status, parseError(resp.Body))
	if resp.Status >= http.StatusInternalServerError {
		message = "the server failed and may have saved this, " + checkSaved + ": " + message
	}
	return errors.New(message)
}

// neverReached returns the error for a request stopped before the server looked
// at what it asks for, or nil: the server failed before its handler, or the
// caller may not send it.
func neverReached(refused *apiRefusal, message string, unasked unaskedWrite) error {
	switch {
	case refused.notRun || refused.status == http.StatusServiceUnavailable:
		return &toolError{Code: "CEILING_UNAVAILABLE", Message: message}
	case refused.status == http.StatusForbidden || refused.status == http.StatusUnauthorized:
		return &toolError{Code: "PERMISSION_DENIED", Message: message, Suggestion: unasked.inConsole}
	default:
		return nil
	}
}

// checkSaved holds for every session, since only some may read what was saved.
const checkSaved = "so read it again where the MCP access policy allows it, or have the user check it in the Bytebase console, before you retry"

// administered reports a request the server answered. validated is set for one
// that only checked the change.
func administered(input AdministerWorkspaceInput, resp *apiResponse, asked *auth.MCPChange, validated bool, unasked unaskedWrite) (*mcp.CallToolResult, any, error) {
	if resp.Status >= http.StatusBadRequest {
		done := resp.Headers.Get(auth.MCPPartlyDoneHeader)
		if stopped := stoppedWrite(resp, unasked); stopped != nil && done == "" {
			return formatToolError(stopped), nil, nil
		}
		code := "CHANGE_REFUSED"
		if connectCodeOf(resp.Body) == connect.CodePermissionDenied {
			code = "PERMISSION_DENIED"
		}
		outcome := unasked.notDone
		// A failure, unlike a refusal, can follow a write that was saved.
		failed := resp.Status >= http.StatusInternalServerError && !validated
		if failed {
			outcome = "the server failed and may have saved some of this, " + checkSaved
		}
		if done != "" {
			outcome = "the batch did not finish, but " + done
			if failed {
				outcome += ", and may have saved more, " + checkSaved
			}
		}
		return formatToolError(&toolError{Code: code, Message: fmt.Sprintf("%s: HTTP %d: %s", outcome, resp.Status, parseError(resp.Body))}), nil, nil
	}
	var response any
	if err := json.Unmarshal(resp.Body, &response); err != nil {
		response = string(resp.Body)
	}
	text := fmt.Sprintf("Done: %s.", input.OperationID)
	if asked != nil {
		// The agent never sees the form, and needs what it said to tell the user.
		text += " The user confirmed: " + asked.Title
		for _, fact := range asked.Facts {
			text += "\n- " + fact.Text
		}
	}
	if validated {
		text = fmt.Sprintf("Checked: %s would succeed, and nothing changed.", input.OperationID)
	}
	if note := resp.Headers.Get(auth.MCPLeftOutNoteHeader); note != "" {
		text += "\n" + note
	}
	shown, err := json.MarshalIndent(response, "", "  ")
	if err != nil {
		return nil, nil, errors.Wrap(err, "failed to show the response")
	}
	return textResult(text + "\n" + string(shown)), &AdministerWorkspaceOutput{OperationID: input.OperationID, Changed: !validated, Message: text, Response: response}, nil
}

// decodeOperation reads body as procedure's request.
func decodeOperation(procedure string, body map[string]any) (proto.Message, error) {
	service, method, _ := strings.Cut(strings.TrimPrefix(procedure, "/"), "/")
	descriptor, err := protoregistry.GlobalFiles.FindDescriptorByName(protoreflect.FullName(service + "." + method))
	if err != nil {
		return nil, errors.Wrapf(err, "cannot find %s", procedure)
	}
	rpc, ok := descriptor.(protoreflect.MethodDescriptor)
	if !ok {
		return nil, errors.Errorf("%s is not a method", procedure)
	}
	input, err := protoregistry.GlobalTypes.FindMessageByName(rpc.Input().FullName())
	if err != nil {
		return nil, errors.Wrapf(err, "cannot find the request of %s", procedure)
	}
	encoded, err := json.Marshal(camelCaseMasks(body))
	if err != nil {
		return nil, &toolError{Code: "INVALID_REQUEST", Message: "the request body could not be read: " + err.Error()}
	}
	request := input.New().Interface()
	if err := common.ProtojsonUnmarshaler.Unmarshal(encoded, request); err != nil {
		return nil, &toolError{
			Code:       "INVALID_REQUEST",
			Message:    fmt.Sprintf("the request body is not a %s: %s", rpc.Input().Name(), err),
			Suggestion: "send the operation's body as search_api describes it",
		}
	}
	return request, nil
}

// camelCaseMasks returns body with its update masks in the case JSON needs. The
// docs name a mask's paths as the proto does, so agents send either.
func camelCaseMasks(body map[string]any) map[string]any {
	masked := make(map[string]any, len(body))
	for key, value := range body {
		switch paths := value.(type) {
		case string:
			if key == "updateMask" || key == "update_mask" {
				value = snakeCaseWord.ReplaceAllStringFunc(paths, func(word string) string { return strings.ToUpper(word[1:]) })
			}
		case []any:
			if key == "requests" {
				items := make([]any, len(paths))
				for i, item := range paths {
					items[i] = item
					if request, ok := item.(map[string]any); ok {
						items[i] = camelCaseMasks(request)
					}
				}
				value = items
			}
		default:
		}
		masked[key] = value
	}
	return masked
}

var snakeCaseWord = regexp.MustCompile(`_[a-z0-9]`)

// shareRows joins neighboring rows while they fit one. The rows of a wrapped
// line stay as they are.
func shareRows(rows []string) []string {
	var shared []string
	wrapped := false
	for i, row := range rows {
		continues := i+1 < len(rows) && strings.HasPrefix(rows[i+1], continuedLine)
		alone := continues || strings.HasPrefix(row, continuedLine)
		if last := len(shared) - 1; last >= 0 && !alone && !wrapped && rowColumns(shared[last]+"; "+row) <= descriptionLineWidth {
			shared[last] += "; " + row
			continue
		}
		shared, wrapped = append(shared, row), alone
	}
	return shared
}

// changeForm states every fact in the message when they fit, then every fact
// with the names it counts under the choice, which some clients cut. With no
// room for that either, only the facts that lead stay in the message, with the
// number of the rest unless those are all minor and it does not fit.
func changeForm(ctx context.Context, change *auth.MCPChange) (*adminForm, error) {
	var all, heads, leads []formChange
	var lists, under []auth.MCPFact
	moved := 0
	for _, fact := range change.Facts {
		all = append(all, formChange{text: fact.Line()})
		head := formChange{text: fact.Text}
		if len(fact.Items) > 0 {
			head.text += "."
			lists = append(lists, fact)
		}
		heads = append(heads, head)
		if fact.Leads {
			leads = append(leads, head)
		} else {
			moved++
		}
		if !fact.Leads || len(fact.Items) > 0 {
			under = append(under, fact)
		}
	}
	if form, _ := fitLayout(ctx, formLayout{question: change.Title, changes: all}); form != nil {
		return form, nil
	}
	listed := func(facts []auth.MCPFact, stated ...formChange) *adminForm {
		rows := factRows(facts)
		if len(rows) == 0 {
			return nil
		}
		form, _ := fitLayout(ctx, formLayout{question: change.Title, changes: stated, description: strings.Join(rows, "\n")})
		return form
	}
	const restUnder = "The rest is listed under the choice."
	if form := listed(lists, append(slices.Clone(heads), formChange{text: restUnder})...); form != nil {
		return form, nil
	}
	if form := listed(lists, heads...); form != nil {
		return form, nil
	}
	more := countNoun(moved, "more change") + " are listed under the choice."
	switch {
	case moved == 0:
		more = restUnder
	case moved == 1 && len(leads) == 0:
		more = "1 change is listed under the choice."
	case moved == 1:
		more = "1 more change is listed under the choice."
	case len(leads) == 0:
		more = countNoun(moved, "change") + " are listed under the choice."
	default:
	}
	if form := listed(under, append(slices.Clone(leads), formChange{text: more})...); form != nil {
		return form, nil
	}
	if !slices.ContainsFunc(under, func(fact auth.MCPFact) bool { return !fact.Minor }) {
		if form := listed(under, leads...); form != nil {
			return form, nil
		}
	}
	return nil, &toolError{
		Code:       "CHANGE_TOO_LONG",
		Message:    "the confirmation form has no room to show everything this changes, so nothing changed",
		Suggestion: "send the change in parts, with fewer resources or fields in each. Each part is a form of its own and applies when the user accepts it, so tell the user the change comes in parts. Make one that cannot be split signed in to the Bytebase console",
	}
}

// factRows lays out facts in the rows under the choice, or returns nil when
// they do not fit. Lists that may be cut share evenly the rows the others leave.
func factRows(facts []auth.MCPFact) []string {
	for most := descriptionLines; most > 0; most-- {
		var rows []string
		for _, fact := range facts {
			if fact.MayCut {
				rows = append(rows, cutRows(fact, most)...)
			} else {
				rows = append(rows, itemRows(fact.Text, fact.Items)...)
			}
		}
		if len(rows) <= descriptionLines {
			return rows
		}
		if shared := shareRows(rows); len(shared) <= descriptionLines {
			return shared
		}
	}
	return nil
}

// cutRows is a fact in at most the given rows, with as many of its items as fit
// and the number of the rest.
func cutRows(fact auth.MCPFact, most int) []string {
	rows := itemRows(fact.Text, fact.Items)
	if len(rows) <= most || len(fact.Items) == 0 {
		return rows
	}
	rows = wrapLine(fact.Text, descriptionLineWidth)
	for n := 1; n < len(fact.Items); n++ {
		listed := append(slices.Clone(fact.Items[:n]), fmt.Sprintf("and %d more", len(fact.Items)-n))
		wrapped := itemRows(fact.Text, listed)
		if len(wrapped) > most {
			break
		}
		rows = wrapped
	}
	return rows
}

// itemRows lists items after text and starts a row between two items, so that
// a name is broken only when it is longer than a row.
func itemRows(text string, items []string) []string {
	if len(items) == 0 {
		return wrapLine(text, descriptionLineWidth)
	}
	var rows []string
	row := text + ":"
	for i, item := range items {
		if i < len(items)-1 {
			item += ","
		}
		if rowColumns(row+" "+item) > descriptionLineWidth {
			rows = append(rows, wrapLine(row, descriptionLineWidth)...)
			row = continuedLine
		}
		row += " " + item
	}
	return append(rows, wrapLine(row, descriptionLineWidth)...)
}
