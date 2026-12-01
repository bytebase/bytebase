package mcp

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/pkg/errors"
)

// The MCP Apps extension (SEP-1865) and the one content type it defines:
// https://github.com/modelcontextprotocol/ext-apps/blob/main/specification/2026-01-26/apps.mdx
const (
	viewsExtension = "io.modelcontextprotocol/ui"
	viewMIMEType   = "text/html;profile=mcp-app"
)

const (
	showConfirmationCardTool   = "show_confirmation_card"
	answerConfirmationCardTool = "answer_confirmation_card"
)

const confirmationCardKeyPurpose = "bb.mcp.confirmation_card.key"

// confirmationCardPage is the card: one page that loads nothing from outside,
// which a view's default content security policy requires.
//
//go:embed confirmation_card.html
var confirmationCardPage string

const confirmationCardKeyPlaceholder = "__BYTEBASE_CARD_KEY__"

// confirmationCardURIPrefix starts the page's address in every build. A client
// asks for the address in the tool list it holds, which an earlier build may
// have sent, so the template serves any address under it.
const (
	confirmationCardURIPrefix   = "ui://bytebase/confirmation-card-"
	confirmationCardURITemplate = confirmationCardURIPrefix + "{build}.html"
)

// confirmationCardURI is the page's address. A client caches a view by its
// address, so the address changes with the page.
var confirmationCardURI = func() string {
	sum := sha256.Sum256([]byte(confirmationCardPage))
	return confirmationCardURIPrefix + hex.EncodeToString(sum[:6]) + ".html"
}()

// servesCard reports whether a session's confirmations go to the card: the
// client declared MCP Apps views and no form. One that declares both keeps its form.
func (s *Server) servesCard(params *mcp.InitializeParams) bool {
	if !s.profile.MCPConfirmationCard || params == nil || params.Capabilities == nil || declaresFormElicitation(params) {
		return false
	}
	views, ok := params.Capabilities.Extensions[viewsExtension].(map[string]any)
	if !ok {
		return false
	}
	types, ok := views["mimeTypes"].([]any)
	return ok && slices.Contains(types, any(viewMIMEType))
}

// keptConfirmation is a form a tool returned to a card session, with what
// calling that tool again takes.
type keptConfirmation struct {
	caller    string
	tool      string
	arguments json.RawMessage
	// requestID is the ID the tool filed its form under; its answer goes back under it.
	requestID string
	form      *mcp.ElicitParams
	state     string
	keptAt    time.Time
}

// keptConfirmations holds the forms that wait for a card's answer. They live
// in this process, as the sessions that asked do.
type keptConfirmations struct {
	mu   sync.Mutex
	byID map[string]*keptConfirmation
	// lifetime is how long an entry is kept: as long as a form may wait.
	lifetime time.Duration
}

func (k *keptConfirmations) keep(ctx context.Context, req *mcp.CallToolRequest, requestID string, form *mcp.ElicitParams, state string) string {
	id := rand.Text()
	k.mu.Lock()
	defer k.mu.Unlock()
	// Dropped here and not on a timer: a caller who never answers leaves
	// nothing behind once anyone is asked again.
	for other, kept := range k.byID {
		if time.Since(kept.keptAt) > k.lifetime {
			delete(k.byID, other)
		}
	}
	k.byID[id] = &keptConfirmation{
		caller:    confirmationCaller(ctx),
		tool:      req.Params.Name,
		arguments: req.Params.Arguments,
		requestID: requestID,
		form:      form,
		state:     state,
		keptAt:    time.Now(),
	}
	return id
}

// find returns the caller's kept confirmation, and removes it when take is
// set, so an answer is acted on once.
func (k *keptConfirmations) find(ctx context.Context, id string, take bool) (*keptConfirmation, bool) {
	k.mu.Lock()
	defer k.mu.Unlock()
	kept, ok := k.byID[id]
	if !ok || kept.caller != confirmationCaller(ctx) || time.Since(kept.keptAt) > k.lifetime {
		return nil, false
	}
	if take {
		delete(k.byID, id)
	}
	return kept, true
}

// registerTool registers a tool whose form goes to the confirmation card in a
// card session. Every tool is registered through it: the SDK sends a form a
// handler returns straight to the client (serverMultiRoundTripMiddleware runs
// inside Bytebase's middleware), which a card session's client cannot show.
func registerTool[In, Out any](s *Server, tool *mcp.Tool, handler mcp.ToolHandlerFor[In, Out]) {
	//nolint:forbidigo
	mcp.AddTool(s.mcpServer, tool, func(ctx context.Context, req *mcp.CallToolRequest, input In) (*mcp.CallToolResult, Out, error) {
		result, output, err := handler(ctx, req, input)
		requestID, form := askedForm(result)
		if err != nil || form == nil || !s.servesCard(req.Session.InitializeParams()) {
			return result, output, err
		}
		id := s.confirmations.keep(ctx, req, requestID, form, result.RequestState)
		var none Out
		return textResult(fmt.Sprintf(
			"Not done: Bytebase asks the user first. Call %s with id %q now: it shows the user the question as a card, and they answer in the card. "+
				"Do not ask the user in chat, and do not call this tool again for the same request.",
			showConfirmationCardTool, id)), none, nil
	})
}

func askedForm(result *mcp.CallToolResult) (string, *mcp.ElicitParams) {
	if result == nil {
		return "", nil
	}
	for requestID, request := range result.InputRequests {
		if form, ok := request.(*mcp.ElicitParams); ok {
			return requestID, form
		}
	}
	return "", nil
}

// ShowConfirmationCardInput is show_confirmation_card's input.
type ShowConfirmationCardInput struct {
	ID string `json:"id" jsonschema:"The confirmation's id, from the result that asked for the card."`
}

// ShowConfirmationCardOutput carries the form to the card. Message repeats the
// result's text: Claude Code hands the model only the structured result when a
// result has one (BOT-165).
type ShowConfirmationCardOutput struct {
	Form    confirmationCardForm `json:"bytebaseForm"`
	Message string               `json:"message"`
}

type confirmationCardForm struct {
	ID              string `json:"id"`
	Message         string `json:"message"`
	RequestedSchema any    `json:"requestedSchema"`
}

const showConfirmationCardDescription = `Show the user a Bytebase confirmation as a card.

Call it only when another Bytebase tool's result tells you to, with the id from that result. The user answers in the card; you cannot answer for them. Their next message says what they chose.`

const closedConfirmation = "This card is no longer open, so this click changed nothing."

// cardNotAnsweredKey marks a click the card layer refused itself. A client can
// draw a card again after its confirmation was acted on, so the page must not
// tell the agent that such a click was the user's answer.
const cardNotAnsweredKey = "bytebaseCardNotAnswered"

func notAnswered(why string) *mcp.CallToolResult {
	return &mcp.CallToolResult{
		IsError:           true,
		Content:           []mcp.Content{&mcp.TextContent{Text: why}},
		StructuredContent: map[string]any{cardNotAnsweredKey: true},
	}
}

// confirmationCardMeta names the page a client draws for a result of
// show_confirmation_card. The flat key is the extension's earlier spelling,
// which some clients still read.
func confirmationCardMeta() mcp.Meta {
	return mcp.Meta{"ui": map[string]any{"resourceUri": confirmationCardURI}, "ui/resourceUri": confirmationCardURI}
}

func (s *Server) registerConfirmationCard() {
	s.mcpServer.AddResourceTemplate(&mcp.ResourceTemplate{
		URITemplate: confirmationCardURITemplate,
		Name:        "bytebase-confirmation-card",
		MIMEType:    viewMIMEType,
	}, s.readConfirmationCard)
	registerTool(s, &mcp.Tool{
		Name:        showConfirmationCardTool,
		Description: showConfirmationCardDescription,
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
		Meta:        confirmationCardMeta(),
	}, s.handleShowConfirmationCard)
	registerTool(s, &mcp.Tool{
		Name:        answerConfirmationCardTool,
		Description: "Called by Bytebase's confirmation card when the user answers it. Not for the model.",
		// Callable by views only: a client keeps such a tool out of the agent's list.
		Meta: mcp.Meta{"ui": map[string]any{"visibility": []string{"app"}}},
	}, answeredByMiddleware)
}

func (s *Server) handleShowConfirmationCard(ctx context.Context, _ *mcp.CallToolRequest, input ShowConfirmationCardInput) (*mcp.CallToolResult, any, error) {
	kept, ok := s.confirmations.find(ctx, input.ID, false)
	if !ok {
		return formatToolError(&toolError{
			Code:       "CONFIRMATION_CLOSED",
			Message:    fmt.Sprintf("no confirmation with id %q is open", input.ID),
			Suggestion: "if the user already answered this card, that answer stands; ask them before you call the tool again",
		}), nil, nil
	}
	const message = "Bytebase's question is showing as a card. The user answers in the card; you cannot answer for them. Nothing changed yet. " +
		"End your turn and wait: the user's next message says what they chose. " +
		"If they say no card appeared, this client could not draw it, and they can make the change in the Bytebase console."
	shown := textResult(message)
	shown.Meta = confirmationCardMeta()
	return shown, &ShowConfirmationCardOutput{
		Form:    confirmationCardForm{ID: input.ID, Message: kept.form.Message, RequestedSchema: kept.form.RequestedSchema},
		Message: message,
	}, nil
}

func (s *Server) readConfirmationCard(ctx context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
	return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{
		URI:      req.Params.URI,
		MIMEType: viewMIMEType,
		Text:     strings.Replace(confirmationCardPage, confirmationCardKeyPlaceholder, s.confirmationCardKey(ctx), 1),
		Meta: mcp.Meta{"ui": map[string]any{
			"csp":           map[string]any{"connectDomains": []string{}, "resourceDomains": []string{}},
			"prefersBorder": true,
		}},
	}}}, nil
}

type confirmationCardAnswer struct {
	ID      string         `json:"id"`
	Key     string         `json:"key"`
	Action  string         `json:"action" jsonschema:"accept or decline"`
	Content map[string]any `json:"content,omitempty"`
}

// answeredByMiddleware is the handler answer_confirmation_card is listed with.
// The confirmationCard middleware answers every call before one reaches it.
func answeredByMiddleware(context.Context, *mcp.CallToolRequest, confirmationCardAnswer) (*mcp.CallToolResult, any, error) {
	return nil, nil, errors.Errorf("%s reached its handler", answerConfirmationCardTool)
}

// confirmationCardKey is what the card's page carries and an answer must
// present. Keeping answerConfirmationCardTool from the agent is the client's
// job, so the key stops an agent that can call it from confirming its own
// request. It is derived, so a page a client cached stays valid.
func (s *Server) confirmationCardKey(ctx context.Context) string {
	mac := hmac.New(sha256.New, s.purposeKey(confirmationCardKeyPurpose))
	_, _ = mac.Write([]byte(confirmationCaller(ctx)))
	return hex.EncodeToString(mac.Sum(nil))
}

// declaredBy returns what the request's client declared at initialize. The
// initialize request carries it; the session records it only afterwards.
func declaredBy(req mcp.Request) *mcp.InitializeParams {
	if params, ok := req.GetParams().(*mcp.InitializeParams); ok {
		return params
	}
	if session, ok := req.GetSession().(*mcp.ServerSession); ok {
		return session.InitializeParams()
	}
	return nil
}

// confirmationCard serves the card to card sessions alone. A session that
// gets no card is answered as by a build without it, so another client sees
// no tool or page it cannot use.
func (s *Server) confirmationCard(next mcp.MethodHandler) mcp.MethodHandler {
	return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
		card := s.servesCard(declaredBy(req))
		if !card {
			if err := notServedWithoutCard(req); err != nil {
				return nil, err
			}
		} else if call, ok := req.(*mcp.CallToolRequest); ok && call.Params.Name == answerConfirmationCardTool {
			return s.answerFromCard(ctx, method, call, next)
		}
		result, err := next(ctx, method, req)
		switch result := result.(type) {
		case *mcp.InitializeResult:
			if result == nil {
				break
			}
			if card {
				// Claude draws a view only for a server that declares the
				// extension back (reported on modelcontextprotocol/ext-apps#671).
				// The specification asks it of clients alone.
				result.Capabilities.AddExtension(viewsExtension, nil)
			} else {
				// The page is this server's only resource.
				result.Capabilities.Resources = nil
			}
		case *mcp.ListToolsResult:
			if result != nil && !card {
				result.Tools = slices.DeleteFunc(result.Tools, func(tool *mcp.Tool) bool {
					return tool.Name == showConfirmationCardTool || tool.Name == answerConfirmationCardTool
				})
			}
		case *mcp.ListResourceTemplatesResult:
			// A listed page is one a user can attach to a chat, key and all.
			if result != nil {
				result.ResourceTemplates = slices.DeleteFunc(result.ResourceTemplates, func(template *mcp.ResourceTemplate) bool {
					return template.URITemplate == confirmationCardURITemplate
				})
			}
		default:
		}
		return result, err
	}
}

// notServedWithoutCard refuses a request for a part of the card as the SDK
// refuses a tool or a resource the server does not have. The answer tool is the
// one that must be refused: a tool called for a session that can show no
// confirmation reads no answer, and query_database then runs a write unasked,
// so a decline passed on from such a session would run it.
func notServedWithoutCard(req mcp.Request) error {
	switch req := req.(type) {
	case *mcp.CallToolRequest:
		if name := req.Params.Name; name == showConfirmationCardTool || name == answerConfirmationCardTool {
			return &jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: fmt.Sprintf("unknown tool %q", name)}
		}
	case *mcp.ReadResourceRequest:
		if strings.HasPrefix(req.Params.URI, confirmationCardURIPrefix) {
			return mcp.ResourceNotFoundError(req.Params.URI)
		}
	default:
	}
	return nil
}

// answerFromCard calls the tool that asked again, with the card's answer and
// the state the tool signed. The tool checks the answer as it checks a form's.
func (s *Server) answerFromCard(ctx context.Context, method string, call *mcp.CallToolRequest, next mcp.MethodHandler) (mcp.Result, error) {
	var answer confirmationCardAnswer
	if err := json.Unmarshal(call.Params.Arguments, &answer); err != nil {
		return notAnswered(errors.Wrap(err, "the card's answer could not be read, so this click changed nothing").Error()), nil
	}
	if !hmac.Equal([]byte(answer.Key), []byte(s.confirmationCardKey(ctx))) {
		return notAnswered(fmt.Sprintf("only Bytebase's confirmation card answers a confirmation, so this click changed nothing; to show the card, call %s", showConfirmationCardTool)), nil
	}
	kept, ok := s.confirmations.find(ctx, answer.ID, true)
	if !ok {
		return notAnswered(closedConfirmation), nil
	}
	response := &mcp.ElicitResult{Action: "decline"}
	if answer.Action == "accept" {
		response = &mcp.ElicitResult{Action: "accept", Content: answer.Content}
	}
	return next(ctx, method, &mcp.CallToolRequest{
		Session: call.Session,
		Extra:   call.Extra,
		Params: &mcp.CallToolParamsRaw{
			Name:           kept.tool,
			Arguments:      kept.arguments,
			InputResponses: mcp.InputResponseMap{kept.requestID: response},
			RequestState:   kept.state,
		},
	})
}
