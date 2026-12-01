package mcp

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/labstack/echo/v5"
	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/pkg/errors"
	"github.com/stretchr/testify/require"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/component/config"
)

const alice = "alice@example.com"

// cardClient is a client that draws MCP Apps views and shows no form, as
// Claude's apps declare themselves.
func cardClient() *mcp.ClientOptions {
	return &mcp.ClientOptions{Capabilities: declaresViews(viewMIMEType)}
}

func declaresViews(mimeTypes ...any) *mcp.ClientCapabilities {
	return &mcp.ClientCapabilities{
		Extensions: map[string]any{viewsExtension: map[string]any{"mimeTypes": mimeTypes}},
	}
}

// newCardServer is a server of a build that serves the confirmation card.
func newCardServer(t *testing.T, internalAPI http.Handler) *Server {
	t.Helper()
	return newCardServerWithSecret(t, internalAPI, revalidationSecret)
}

func newCardServerWithSecret(t *testing.T, internalAPI http.Handler, secret string) *Server {
	t.Helper()
	profile := &config.Profile{Mode: common.ReleaseModeDev, ExternalURL: "https://bb.example.com", MCPConfirmationCard: true}
	s, err := newServerWithStore(newTestServerStore(), profile, secret, internalAPI)
	require.NoError(t, err)
	return s
}

// serveMCP serves s on the production /mcp route and returns its address.
func serveMCP(t *testing.T, s *Server) string {
	t.Helper()
	e := echo.New()
	s.RegisterRoutes(e)
	ts := httptest.NewServer(e)
	t.Cleanup(ts.Close)
	return ts.URL + mcpResourcePath
}

// connectAs opens a read-write session for email through OAuth client client-A.
func connectAs(t *testing.T, endpoint, email string, opts *mcp.ClientOptions) *mcp.ClientSession {
	t.Helper()
	return connectLegacy(t, endpoint, mintMCPToken(t, email, "client-A", "ws-test", "mcp:read-write", time.Hour), opts)
}

func callerContext(workspace, email, client string) context.Context {
	return withOAuth2ClientID(withUserEmail(withWorkspaceID(context.Background(), workspace), email), client)
}

// cardKey is the key the page of email's card carries in a connectAs session.
func cardKey(s *Server, email string) string {
	return s.confirmationCardKey(callerContext("ws-test", email, "client-A"))
}

func answerCard(t *testing.T, session *mcp.ClientSession, id, key string, answer *mcp.ElicitResult) *mcp.CallToolResult {
	t.Helper()
	arguments := map[string]any{"id": id, "key": key, "action": answer.Action}
	if answer.Content != nil {
		arguments["content"] = answer.Content
	}
	return callNamedTool(t, session, answerConfirmationCardTool, arguments)
}

var shownCardID = regexp.MustCompile(`show_confirmation_card with id "([0-9A-Z]+)"`)

// keptID returns the id a result tells the agent to show the card with.
func keptID(t *testing.T, res *mcp.CallToolResult) string {
	t.Helper()
	require.False(t, res.IsError, resultText(t, res))
	match := shownCardID.FindStringSubmatch(resultText(t, res))
	require.NotNil(t, match, "the result must tell the agent to show the card: %s", resultText(t, res))
	return match[1]
}

// shownForm returns the form show_confirmation_card hands the card, as JSON.
func shownForm(t *testing.T, session *mcp.ClientSession, id string) string {
	t.Helper()
	shown := callNamedTool(t, session, showConfirmationCardTool, map[string]any{"id": id})
	require.False(t, shown.IsError, resultText(t, shown))
	var output struct {
		Form    json.RawMessage `json:"bytebaseForm"`
		Message string          `json:"message"`
	}
	structured, err := json.Marshal(shown.StructuredContent)
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(structured, &output))
	require.Equal(t, resultText(t, shown), output.Message, "a client that hands the model the structured result alone must still tell it to wait")
	return string(output.Form)
}

func toolNames(t *testing.T, session *mcp.ClientSession) map[string]*mcp.Tool {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	listed, err := session.ListTools(ctx, nil)
	require.NoError(t, err)
	tools := map[string]*mcp.Tool{}
	for _, tool := range listed.Tools {
		tools[tool.Name] = tool
	}
	return tools
}

// requireNotAnswered asserts res is a click the card layer refused, with the
// mark that keeps the page from telling the agent the user answered.
func requireNotAnswered(t *testing.T, res *mcp.CallToolResult, why string, msgAndArgs ...any) {
	t.Helper()
	require.True(t, res.IsError, msgAndArgs...)
	require.Contains(t, resultText(t, res), why, msgAndArgs...)
	marked, err := json.Marshal(res.StructuredContent)
	require.NoError(t, err)
	require.JSONEq(t, `{"`+cardNotAnsweredKey+`":true}`, string(marked), msgAndArgs...)
}

// requireUnknownTool asserts the server answers a call of name as it answers a
// call of a tool it does not have.
func requireUnknownTool(t *testing.T, session *mcp.ClientSession, name string, arguments map[string]any, msgAndArgs ...any) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	_, missing := session.CallTool(ctx, &mcp.CallToolParams{Name: "no_such_tool"})
	var want *jsonrpc.Error
	require.True(t, errors.As(missing, &want), "%v", missing)
	_, refused := session.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: arguments})
	var got *jsonrpc.Error
	require.True(t, errors.As(refused, &got), "%v: %v", msgAndArgs, refused)
	require.Equal(t, want.Code, got.Code, msgAndArgs...)
	require.Equal(t, strings.ReplaceAll(want.Message, "no_such_tool", name), got.Message, msgAndArgs...)
}

func TestACardSessionConfirmsInTheCard(t *testing.T) {
	mock := &projectMock{}
	s := newCardServer(t, mock)
	session := connectAs(t, serveMCP(t, s), alice, cardClient())

	id := keptID(t, callSetJustInTimeAccess(t, session, true))
	require.Empty(t, mock.calls(), "nothing may change before the card answers")
	require.JSONEq(t, `{"id":"`+id+`",
		"message":"Turn on just-in-time access, as alice@example.com?\nProject \"hr\"\nActive grants that have not expired apply again at once.",
		"requestedSchema":{"type":"object","required":["choice"],"properties":{"choice":{"type":"string","title":"Action",
			"oneOf":[{"const":"apply","title":"Turn on"},{"const":"change","title":"Change it in chat"}],"default":"apply"}}}}`,
		shownForm(t, session, id), "the card gets the form the tool built")

	done := answerCard(t, session, id, cardKey(s, alice), confirmAnswer(confirmChoiceApply))
	require.False(t, done.IsError, resultText(t, done))
	require.Contains(t, resultText(t, done), "Turned on just-in-time access in projects/hr.")
	calls := mock.calls()
	require.Len(t, calls, 1)
	require.NotNil(t, calls[0].confirmed, "the update must carry the confirmation the gate admits it on")

	again := answerCard(t, session, id, cardKey(s, alice), confirmAnswer(confirmChoiceApply))
	requireNotAnswered(t, again, closedConfirmation, "an answer is acted on once")
	require.Len(t, mock.calls(), 1)

	shown := callNamedTool(t, session, showConfirmationCardTool, map[string]any{"id": id})
	require.True(t, shown.IsError)
	require.Contains(t, resultText(t, shown), "CONFIRMATION_CLOSED")
	require.Nil(t, shown.StructuredContent, "a closed confirmation must hand the card no form")
}

func TestACardSessionConfirmsAWriteInTheCard(t *testing.T) {
	mock := newConfirmingQueryMock(employeeDatabase())
	s := newCardServer(t, mock)
	session := connectAs(t, serveMCP(t, s), alice, cardClient())

	id := keptID(t, callQuery(t, session, queryParams("INSERT INTO employee VALUES (1)")))
	unconfirmed := []queryCall{{Statement: "INSERT INTO employee VALUES (1)"}}
	require.Equal(t, unconfirmed, mock.calls(), "only the request Bytebase refuses for its missing confirmation may be sent before the card answers")
	require.Contains(t, shownForm(t, session, id), `"oneOf":[{"const":"run","title":"Run now"},{"const":"issue","title":"Create an issue titled \"Add an employee\""},{"const":"change","title":"Change it in chat"}]`)

	done := answerCard(t, session, id, cardKey(s, alice), runAnswer(runChoiceRun))
	require.False(t, done.IsError, resultText(t, done))
	require.Equal(t, append(unconfirmed, queryCall{Statement: "INSERT INTO employee VALUES (1)", Confirmed: true}), mock.calls())
}

func TestACardSessionDeclinesAWriteInTheCard(t *testing.T) {
	mock := newConfirmingQueryMock(employeeDatabase())
	s := newCardServer(t, mock)
	session := connectAs(t, serveMCP(t, s), alice, cardClient())

	id := keptID(t, callQuery(t, session, queryParams("INSERT INTO employee VALUES (1)")))
	asked := mock.calls()
	done := answerCard(t, session, id, cardKey(s, alice), &mcp.ElicitResult{Action: "decline"})
	require.Contains(t, resultText(t, done), "Not run: the user declined")
	require.Equal(t, asked, mock.calls(), "a declined statement must not run")
}

func TestASessionWithNoCardCannotAnswerOne(t *testing.T) {
	mock := newConfirmingQueryMock(employeeDatabase())
	s := newCardServer(t, mock)
	endpoint := serveMCP(t, s)
	card := connectAs(t, endpoint, alice, cardClient())
	id := keptID(t, callQuery(t, card, queryParams("INSERT INTO employee VALUES (1)")))
	asked := mock.calls()

	user := &asker{answer: runAnswer(runChoiceRun)}
	for name, opts := range map[string]*mcp.ClientOptions{
		"a client that shows nothing":             nil,
		"a client that shows forms and views too": {ElicitationHandler: user.handle, Capabilities: declaresViews(viewMIMEType)},
	} {
		session := connectAs(t, endpoint, alice, opts)
		requireUnknownTool(t, session, answerConfirmationCardTool, map[string]any{"id": id, "key": cardKey(s, alice), "action": "decline"}, name)
		requireUnknownTool(t, session, showConfirmationCardTool, map[string]any{"id": id}, name)
		require.Equal(t, asked, mock.calls(), "%s: the statement must not run", name)
	}

	done := answerCard(t, card, id, cardKey(s, alice), runAnswer(runChoiceRun))
	require.False(t, done.IsError, "a refused answer must leave the confirmation open: %s", resultText(t, done))
	require.Len(t, mock.calls(), len(asked)+1)
}

// The database choice carries no confirmation, and a client with no form
// already gets the candidates to show in chat.
func TestACardSessionPicksItsDatabaseInChat(t *testing.T) {
	s := newCardServer(t, mockQueryServer(ambiguousDatabases(), makeQueryResponse([]string{"id"}, []string{"int4"}, [][]any{{"1"}}, "0.001s")))
	session := connectAs(t, serveMCP(t, s), alice, cardClient())

	res, err := queryAmbiguous(t, session)
	require.NoError(t, err)
	require.NotContains(t, resultText(t, res), showConfirmationCardTool)
	require.Contains(t, resultText(t, res), "instances/staging-pg/databases/employee_db", "the candidates go to the agent, as for any client with no form")
	require.Empty(t, s.confirmations.byID)
}

func TestADeclinedCardChangesNothing(t *testing.T) {
	mock := &projectMock{}
	s := newCardServer(t, mock)
	session := connectAs(t, serveMCP(t, s), alice, cardClient())

	id := keptID(t, callSetJustInTimeAccess(t, session, true))
	done := answerCard(t, session, id, cardKey(s, alice), &mcp.ElicitResult{Action: "decline", Content: map[string]any{confirmChoiceField: confirmChoiceApply}})
	require.Contains(t, resultText(t, done), "was not turned on: the user declined, so nothing changed")
	require.Empty(t, mock.calls())
}

func TestOnlyTheCardsKeyAnswers(t *testing.T) {
	mock := &projectMock{}
	s := newCardServer(t, mock)
	session := connectAs(t, serveMCP(t, s), alice, cardClient())
	id := keptID(t, callSetJustInTimeAccess(t, session, true))

	for name, key := range map[string]string{
		"no key":                     "",
		"another account's key":      s.confirmationCardKey(callerContext("ws-test", "bob@example.com", "client-A")),
		"another workspace's key":    s.confirmationCardKey(callerContext("ws-other", alice, "client-A")),
		"another OAuth client's key": s.confirmationCardKey(callerContext("ws-test", alice, "client-B")),
		"another server's key":       cardKey(newCardServerWithSecret(t, mock, "another-secret"), alice),
	} {
		refused := answerCard(t, session, id, key, confirmAnswer(confirmChoiceApply))
		requireNotAnswered(t, refused, "only Bytebase's confirmation card answers a confirmation", name)
	}
	unreadable := callNamedTool(t, session, answerConfirmationCardTool, map[string]any{"id": 7, "key": cardKey(s, alice), "action": "accept"})
	requireNotAnswered(t, unreadable, "the card's answer could not be read")
	require.Empty(t, mock.calls())

	done := answerCard(t, session, id, cardKey(s, alice), confirmAnswer(confirmChoiceApply))
	require.Contains(t, resultText(t, done), "Turned on just-in-time access", "a refused answer must leave the confirmation open")
}

func TestAKeptConfirmationBelongsToItsCaller(t *testing.T) {
	mock := &projectMock{}
	s := newCardServer(t, mock)
	endpoint := serveMCP(t, s)
	session := connectAs(t, endpoint, alice, cardClient())
	bob := connectAs(t, endpoint, "bob@example.com", cardClient())
	id := keptID(t, callSetJustInTimeAccess(t, session, true))

	require.True(t, callNamedTool(t, bob, showConfirmationCardTool, map[string]any{"id": id}).IsError, "another account must not read the form")
	requireNotAnswered(t, answerCard(t, bob, id, cardKey(s, "bob@example.com"), confirmAnswer(confirmChoiceApply)), closedConfirmation)
	require.Empty(t, mock.calls())
	for name, other := range map[string]context.Context{
		"another workspace":    callerContext("ws-other", alice, "client-A"),
		"another OAuth client": callerContext("ws-test", alice, "client-B"),
	} {
		_, found := s.confirmations.find(other, id, true)
		require.False(t, found, name)
	}

	// A client may send the card's answer on another session than the agent's call.
	elsewhere := connectAs(t, endpoint, alice, cardClient())
	done := answerCard(t, elsewhere, id, cardKey(s, alice), confirmAnswer(confirmChoiceApply))
	require.Contains(t, resultText(t, done), "Turned on just-in-time access")
}

func TestAKeptConfirmationExpires(t *testing.T) {
	mock := &projectMock{}
	profile := &config.Profile{Mode: common.ReleaseModeDev, ExternalURL: "https://bb.example.com", MCPConfirmationCard: true}
	s, err := newServerWithTimeouts(newTestServerStore(), profile, revalidationSecret, mock,
		sessionTimeouts{idle: mcpSessionIdleTimeout, formAnswer: 200 * time.Millisecond})
	require.NoError(t, err)
	session := connectAs(t, serveMCP(t, s), alice, cardClient())

	id := keptID(t, callSetJustInTimeAccess(t, session, true))
	time.Sleep(400 * time.Millisecond)
	require.True(t, callNamedTool(t, session, showConfirmationCardTool, map[string]any{"id": id}).IsError)
	requireNotAnswered(t, answerCard(t, session, id, cardKey(s, alice), confirmAnswer(confirmChoiceApply)), closedConfirmation)
	require.Empty(t, mock.calls())
}

func TestKeepingAConfirmationDropsTheExpired(t *testing.T) {
	kept := &keptConfirmations{byID: map[string]*keptConfirmation{}, lifetime: 20 * time.Millisecond}
	call := &mcp.CallToolRequest{Params: &mcp.CallToolParamsRaw{Name: "query_database"}}

	kept.keep(callerContext("ws-test", "bob@example.com", "client-A"), call, confirmDecisionRequestID, &mcp.ElicitParams{}, "")
	time.Sleep(40 * time.Millisecond)
	id := kept.keep(callerContext("ws-test", alice, "client-A"), call, confirmDecisionRequestID, &mcp.ElicitParams{}, "")
	require.Len(t, kept.byID, 1, "a caller who never returns must not leave an entry behind")
	require.Contains(t, kept.byID, id)
}

// heldAPI passes requests on to next. Once hold is set it keeps them until
// release is closed, and closes arrived at the first one it keeps.
type heldAPI struct {
	next    http.Handler
	hold    atomic.Bool
	first   sync.Once
	arrived chan struct{}
	release chan struct{}
}

func (h *heldAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if h.hold.Load() {
		h.first.Do(func() { close(h.arrived) })
		<-h.release
	}
	h.next.ServeHTTP(w, r)
}

func TestASecondAnswerFindsTheCardClosedWhileTheFirstStillRuns(t *testing.T) {
	mock := &projectMock{}
	api := &heldAPI{next: mock, arrived: make(chan struct{}), release: make(chan struct{})}
	s := newCardServer(t, api)
	session := connectAs(t, serveMCP(t, s), alice, cardClient())
	id := keptID(t, callSetJustInTimeAccess(t, session, true))
	arguments := map[string]any{"id": id, "key": cardKey(s, alice), "action": "accept", "content": confirmAnswer(confirmChoiceApply).Content}

	api.hold.Store(true)
	type answered struct {
		res *mcp.CallToolResult
		err error
	}
	first := make(chan answered, 1)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		res, err := session.CallTool(ctx, &mcp.CallToolParams{Name: answerConfirmationCardTool, Arguments: arguments})
		first <- answered{res, err}
	}()
	select {
	case <-api.arrived:
	case <-time.After(10 * time.Second):
		require.FailNow(t, "the first answer never reached the tool")
	}
	requireNotAnswered(t, callNamedTool(t, session, answerConfirmationCardTool, arguments), closedConfirmation)

	close(api.release)
	done := <-first
	require.NoError(t, done.err)
	require.Contains(t, resultText(t, done.res), "Turned on just-in-time access")
	require.Len(t, mock.calls(), 1)
}

func TestOnlyACardSessionListsTheCardsTools(t *testing.T) {
	endpoint := serveMCP(t, newCardServer(t, &projectMock{}))

	card := toolNames(t, connectAs(t, endpoint, alice, cardClient()))
	require.Contains(t, card, showConfirmationCardTool)
	require.Contains(t, card, answerConfirmationCardTool)
	visibility, err := json.Marshal(card[answerConfirmationCardTool].Meta["ui"])
	require.NoError(t, err)
	require.JSONEq(t, `{"visibility":["app"]}`, string(visibility), "only a view may call the answer tool")

	user := &asker{answer: confirmAnswer(confirmChoiceApply)}
	for name, opts := range map[string]*mcp.ClientOptions{
		"a client that shows nothing":             nil,
		"a client that shows forms and views too": {ElicitationHandler: user.handle, Capabilities: declaresViews(viewMIMEType)},
	} {
		tools := toolNames(t, connectAs(t, endpoint, alice, opts))
		require.NotContains(t, tools, showConfirmationCardTool, name)
		require.NotContains(t, tools, answerConfirmationCardTool, name)
		require.Contains(t, tools, "set_just_in_time_access", name)
	}
}

func TestAClientThatShowsFormsKeepsItsForm(t *testing.T) {
	mock := &projectMock{}
	user := &asker{answer: confirmAnswer(confirmChoiceApply)}
	session := connectAs(t, serveMCP(t, newCardServer(t, mock)), alice, &mcp.ClientOptions{ElicitationHandler: user.handle, Capabilities: declaresViews(viewMIMEType)})

	res := callSetJustInTimeAccess(t, session, true)
	require.Contains(t, resultText(t, res), "Turned on just-in-time access")
	require.Equal(t, int32(1), user.asked.Load(), "the client's own form asks")
}

func TestACardSessionIsNotToldToAskInChat(t *testing.T) {
	endpoint := serveMCP(t, newCardServer(t, &projectMock{}))
	require.NotContains(t, connectAs(t, endpoint, alice, cardClient()).InitializeResult().Instructions, askInChatInstructions)
	require.Contains(t, connectAs(t, endpoint, alice, nil).InitializeResult().Instructions, askInChatInstructions)
}

func TestViewsOfAnotherContentTypeGetNoCard(t *testing.T) {
	for name, declared := range map[string]*mcp.ClientCapabilities{
		"another content type": declaresViews("text/html"),
		"no content type":      declaresViews(),
	} {
		mock := &projectMock{}
		session := connectAs(t, serveMCP(t, newCardServer(t, mock)), alice, &mcp.ClientOptions{Capabilities: declared})
		require.Contains(t, session.InitializeResult().Instructions, askInChatInstructions, name)
		res := callSetJustInTimeAccess(t, session, true)
		require.True(t, res.IsError, name)
		require.Contains(t, resultText(t, res), "CONFIRMATION_UNAVAILABLE", name)
		require.Empty(t, mock.calls(), name)
	}
}

func TestABuildWithoutTheCardServesNone(t *testing.T) {
	mock := &projectMock{}
	session := connectAs(t, serveMCP(t, newProjectServer(t, mock)), alice, cardClient())

	require.Contains(t, session.InitializeResult().Instructions, askInChatInstructions)
	require.Nil(t, session.InitializeResult().Capabilities.Resources)
	tools := toolNames(t, session)
	require.NotContains(t, tools, showConfirmationCardTool)
	require.NotContains(t, tools, answerConfirmationCardTool)
	res := callSetJustInTimeAccess(t, session, true)
	require.True(t, res.IsError)
	require.Contains(t, resultText(t, res), "CONFIRMATION_UNAVAILABLE", "a client with no form is refused, as before")
	require.Empty(t, mock.calls())
}

var servedCardKey = regexp.MustCompile(`const CARD_KEY = "([0-9a-f]+)";`)

func TestTheCardsPageCarriesItsCallersKey(t *testing.T) {
	mock := &projectMock{}
	s := newCardServer(t, mock)
	session := connectAs(t, serveMCP(t, s), alice, cardClient())
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	sum := sha256.Sum256([]byte(confirmationCardPage))
	current := "ui://bytebase/confirmation-card-" + hex.EncodeToString(sum[:6]) + ".html"
	address, err := json.Marshal(toolNames(t, session)[showConfirmationCardTool].Meta)
	require.NoError(t, err)
	require.JSONEq(t, `{"ui":{"resourceUri":"`+current+`"},"ui/resourceUri":"`+current+`"}`, string(address), "a client caches a view by its address, so the address must change with the page")

	// A client asks for the address in the tool list it holds, which may be an earlier build's.
	for _, uri := range []string{current, "ui://bytebase/confirmation-card-000000000000.html"} {
		read, err := session.ReadResource(ctx, &mcp.ReadResourceParams{URI: uri})
		require.NoError(t, err, uri)
		require.Len(t, read.Contents, 1)
		page := read.Contents[0]
		require.Equal(t, uri, page.URI)
		require.Equal(t, viewMIMEType, page.MIMEType)
		require.NotContains(t, page.Text, confirmationCardKeyPlaceholder)
		require.Contains(t, page.Text, `const ANSWER_TOOL = "`+answerConfirmationCardTool+`";`, "the page must call the tool the server registered")
		require.Contains(t, page.Text, "structuredContent?."+cardNotAnsweredKey, "the page must read the mark of a click that did nothing")
		policy, err := json.Marshal(page.Meta["ui"])
		require.NoError(t, err)
		require.JSONEq(t, `{"csp":{"connectDomains":[],"resourceDomains":[]},"prefersBorder":true}`, string(policy))

		key := servedCardKey.FindStringSubmatch(page.Text)
		require.NotNil(t, key, "the page must carry a key")
		id := keptID(t, callSetJustInTimeAccess(t, session, true))
		done := answerCard(t, session, id, key[1], confirmAnswer(confirmChoiceApply))
		require.Contains(t, resultText(t, done), "Turned on just-in-time access", "the key the page carries must answer its caller's card")
	}

	templates, err := session.ListResourceTemplates(ctx, nil)
	require.NoError(t, err)
	require.Empty(t, templates.ResourceTemplates, "a listed page is one a user can attach to a chat, key and all")
	resources, err := session.ListResources(ctx, nil)
	require.NoError(t, err)
	require.Empty(t, resources.Resources)
}

func TestOnlyACardSessionIsServedThePage(t *testing.T) {
	for name, cardFirst := range map[string]bool{"a card session first": true, "a plain session first": false} {
		endpoint := serveMCP(t, newCardServer(t, &projectMock{}))
		for _, card := range []bool{cardFirst, !cardFirst, cardFirst} {
			var opts *mcp.ClientOptions
			if card {
				opts = cardClient()
			}
			session := connectAs(t, endpoint, alice, opts)
			declared := session.InitializeResult().Capabilities
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			_, readErr := session.ReadResource(ctx, &mcp.ReadResourceParams{URI: confirmationCardURI})
			_, missing := session.ReadResource(ctx, &mcp.ReadResourceParams{URI: "ui://bytebase/no-such-page.html"})
			cancel()
			if card {
				require.NotNil(t, declared.Resources, name)
				require.Contains(t, declared.Extensions, viewsExtension, name)
				require.NoError(t, readErr, name)
				continue
			}
			require.Nil(t, declared.Resources, "%s: the page must not turn on resources for a client that gets no card", name)
			require.NotContains(t, declared.Extensions, viewsExtension, name)
			var want, got *jsonrpc.Error
			require.True(t, errors.As(missing, &want), "%s: %v", name, missing)
			require.True(t, errors.As(readErr, &got), "%s: %v", name, readErr)
			require.Equal(t, want.Code, got.Code, name)
			require.Equal(t, want.Message, got.Message, name)
		}
	}
}

func TestTheShownCardNamesItsPage(t *testing.T) {
	s := newCardServer(t, &projectMock{})
	session := connectAs(t, serveMCP(t, s), alice, cardClient())
	id := keptID(t, callSetJustInTimeAccess(t, session, true))

	shown := callNamedTool(t, session, showConfirmationCardTool, map[string]any{"id": id})
	address, err := json.Marshal(shown.Meta)
	require.NoError(t, err)
	require.JSONEq(t, `{"ui":{"resourceUri":"`+confirmationCardURI+`"},"ui/resourceUri":"`+confirmationCardURI+`"}`, string(address))
}
