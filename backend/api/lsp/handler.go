package lsp

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"sync"
	"time"

	lsp "github.com/bytebase/lsp-protocol"
	"github.com/pkg/errors"
	"github.com/sourcegraph/jsonrpc2"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/log"
	"github.com/bytebase/bytebase/backend/common/permission"
	"github.com/bytebase/bytebase/backend/component/iam"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/store"
)

type Method string

const (
	LSPMethodPing           Method = "$ping"
	LSPMethodInitialize     Method = "initialize"
	LSPMethodInitialized    Method = "initialized"
	LSPMethodShutdown       Method = "shutdown"
	LSPMethodExit           Method = "exit"
	LSPMethodCancelRequest  Method = "$/cancelRequest"
	LSPMethodSetTrace       Method = "$/setTrace"
	LSPMethodExecuteCommand Method = "workspace/executeCommand"
	LSPMethodCompletion     Method = "textDocument/completion"

	LSPMethodTextDocumentDidOpen   Method = "textDocument/didOpen"
	LSPMethodTextDocumentDidChange Method = "textDocument/didChange"
	LSPMethodTextDocumentDidClose  Method = "textDocument/didClose"
	LSPMethodTextDocumentDidSave   Method = "textDocument/didSave"

	// See https://microsoft.github.io/language-server-protocol/specifications/lsp/3.17/specification/#textDocument_publishDiagnostics.
	LSPMethodPublishDiagnostics Method = "textDocument/publishDiagnostics"

	// Custom Methods.
	// See dollar request: https://microsoft.github.io/language-server-protocol/specifications/lsp/3.17/specification/#dollarRequests.
	LSPCustomMethodSQLStatementRanges Method = "$/textDocument/statementRanges"
)

// userCheckInterval bounds how long a connection outlives its user or session. The
// editor sends a request on nearly every keystroke, too often to check each one.
const userCheckInterval = time.Minute

func newHandler(s *store.Store, iamManager *iam.Manager, tokenExpiry time.Time, checkUser func(context.Context) error) jsonrpc2.Handler {
	handler := &Handler{
		store:                s,
		tokenExpiry:          tokenExpiry,
		checkUser:            checkUser,
		lastUserCheck:        time.Now(),
		iamManager:           iamManager,
		diagnosticsDebouncer: diagnosticsDebouncer{timers: map[lsp.DocumentURI]*time.Timer{}},
	}
	return lspHandler{Handler: jsonrpc2.HandlerWithError(handler.handle)}
}

type lspHandler struct {
	jsonrpc2.Handler
}

func (h lspHandler) Handle(ctx context.Context, conn *jsonrpc2.Conn, req *jsonrpc2.Request) {
	if isFileSystemRequest(req.Method) {
		h.Handler.Handle(ctx, conn, req)
		return
	}
	go h.Handler.Handle(ctx, conn, req)
}

// Handler handles Language Server Protocol requests.
type Handler struct {
	mu       sync.Mutex
	fs       *MemFS
	init     *lsp.InitializeParams // set by LSPMethodInitialize request
	metadata *SetMetadataCommandArguments
	store    *store.Store

	// Auth-related fields
	tokenExpiry   time.Time
	checkUser     func(context.Context) error
	lastUserCheck time.Time
	iamManager    *iam.Manager

	shutDown bool
	cancelF  sync.Map // map[jsonrpc2.ID]context.CancelFunc

	diagnosticsDebouncer diagnosticsDebouncer
}

// ShutDown shuts down the handler.
func (h *Handler) ShutDown() {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.shutDown {
		slog.Warn("server received a shutdown request after it was already shut down.")
	}
	h.shutDown = true
	h.fs = nil
}

func (h *Handler) setMetadata(arg SetMetadataCommandArguments) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.metadata = new(arg)
}

func (h *Handler) getDefaultDatabase() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.metadata == nil {
		return ""
	}
	return h.metadata.DatabaseName
}

func (h *Handler) getDefaultSchema() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.metadata == nil {
		return ""
	}
	return h.metadata.Schema
}

func (h *Handler) getInstanceID() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.metadata == nil {
		return ""
	}
	_, id, err := common.GetInstanceResourceName(h.metadata.InstanceID)
	if err != nil {
		return ""
	}
	return id
}

// isQueryScene reports whether the editor runs only statements that read.
func (h *Handler) isQueryScene() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.metadata != nil && h.metadata.Scene == "query"
}

func (h *Handler) getEngineType(ctx context.Context) storepb.Engine {
	h.mu.Lock()
	if h.metadata == nil {
		h.mu.Unlock()
		return storepb.Engine_ENGINE_UNSPECIFIED
	}
	instanceName := h.metadata.InstanceID
	h.mu.Unlock()

	instance, err := h.getMetadataInstance(ctx, instanceName)
	if err != nil {
		slog.Error("Failed to get instance", log.BBError(err))
		return storepb.Engine_ENGINE_UNSPECIFIED
	}
	if instance == nil {
		slog.Error("Instance not found", slog.String("instance", instanceName))
		return storepb.Engine_ENGINE_UNSPECIFIED
	}
	return instance.Metadata.GetEngine()
}

func (h *Handler) getMetadataInstance(ctx context.Context, instanceName string) (*store.InstanceMessage, error) {
	projectID, instanceID, err := common.GetInstanceResourceName(instanceName)
	if err != nil {
		return nil, err
	}
	instance, err := h.store.GetInstance(ctx, &store.FindInstanceMessage{
		Workspace:     common.GetWorkspaceIDFromContext(ctx),
		ProjectID:     projectID,
		WorkspaceOnly: projectID == nil,
		ResourceID:    &instanceID,
	})
	if err != nil {
		return nil, errors.Wrap(err, "failed to get instance")
	}
	if instance == nil {
		return nil, errors.Errorf("instance %q not found", instanceName)
	}
	if instance.ProjectID == nil {
		return instance, nil
	}
	project, err := h.store.GetProject(ctx, &store.FindProjectMessage{
		Workspace:  common.GetWorkspaceIDFromContext(ctx),
		ResourceID: instance.ProjectID,
	})
	if err != nil {
		return nil, errors.Wrap(err, "failed to get instance project")
	}
	if project == nil || project.Deleted {
		return nil, errors.Errorf("project %q not found", *instance.ProjectID)
	}
	return instance, nil
}

func (h *Handler) checkInitialized(req *jsonrpc2.Request) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if Method(req.Method) != LSPMethodInitialize && h.init == nil {
		return errors.New("server must be initialized first")
	}
	return nil
}

func (h *Handler) checkReady() error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.shutDown {
		return errors.New("server is shutting down")
	}
	return nil
}

// checkSession checks the token expiry on every request, and the user and the browser
// session once per userCheckInterval.
func (h *Handler) checkSession(ctx context.Context) error {
	now := time.Now()
	if !h.tokenExpiry.IsZero() && now.After(h.tokenExpiry) {
		return errors.New("access token expired, please reconnect")
	}
	h.mu.Lock()
	due := now.Sub(h.lastUserCheck) >= userCheckInterval
	if due {
		h.lastUserCheck = now
	}
	h.mu.Unlock()
	if !due {
		return nil
	}
	return h.checkUser(ctx)
}

func (h *Handler) checkMetadataPermissions(ctx context.Context, metadata SetMetadataCommandArguments) error {
	user, ok := ctx.Value(common.UserContextKey).(*store.UserMessage)
	if !ok || user == nil {
		return errors.New("user not authenticated")
	}

	workspaceID := common.GetWorkspaceIDFromContext(ctx)

	if metadata.InstanceID == "" {
		return nil
	}
	instance, err := h.getMetadataInstance(ctx, metadata.InstanceID)
	if err != nil {
		return err
	}

	// If database is specified, check database schema permission.
	if metadata.DatabaseName != "" {
		database, err := h.store.GetDatabase(ctx, &store.FindDatabaseMessage{
			Workspace:    workspaceID,
			InstanceID:   &instance.ResourceID,
			DatabaseName: &metadata.DatabaseName,
		})
		if err != nil {
			return errors.Wrap(err, "failed to get database")
		}
		if database == nil {
			return errors.Errorf("database %q not found", metadata.DatabaseName)
		}

		// Check bb.databases.getSchema permission
		ok, err := h.iamManager.CheckPermission(ctx, permission.DatabasesGetSchema, user, workspaceID, database.ProjectID)
		if err != nil {
			return errors.Wrap(err, "failed to check permission")
		}
		if !ok {
			return errors.Errorf("no permission to access database %q", metadata.DatabaseName)
		}
	} else {
		// If only instance is specified, check instance get permission in its scope.
		var permissionProjectIDs []string
		if instance.ProjectID != nil {
			permissionProjectIDs = append(permissionProjectIDs, *instance.ProjectID)
		}
		ok, err := h.iamManager.CheckPermission(ctx, permission.InstancesGet, user, workspaceID, permissionProjectIDs...)
		if err != nil {
			return errors.Wrap(err, "failed to check permission")
		}
		if !ok {
			return errors.Errorf("no permission to access instance %q", metadata.InstanceID)
		}
	}

	return nil
}

func (h *Handler) initialize(params *lsp.InitializeParams) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.init = params
	h.fs = NewMemFS()
}

func (h *Handler) handle(ctx context.Context, conn *jsonrpc2.Conn, req *jsonrpc2.Request) (any, error) {
	defer func() {
		if r := recover(); r != nil {
			err, ok := r.(error)
			if !ok {
				err = errors.Errorf("panic: %v", r)
			}
			slog.Error("Panic in LSP handler", log.BBError(err), slog.String("method", req.Method), log.BBStack("panic-stack"))
		}
	}()

	if err := h.checkSession(ctx); err != nil {
		conn.Close()
		return nil, err
	}

	// Handle ping request before checking if the server is initialized.
	if Method(req.Method) == LSPMethodPing {
		return PingResult{Result: "pong"}, nil
	}

	if err := h.checkInitialized(req); err != nil {
		return nil, err
	}
	if err := h.checkReady(); err != nil {
		return nil, err
	}

	switch Method(req.Method) {
	case LSPMethodInitialize:
		if h.init != nil {
			return nil, errors.New("server is already initialized")
		}
		if req.Params == nil {
			return nil, &jsonrpc2.Error{Code: jsonrpc2.CodeInvalidParams}
		}
		var params lsp.InitializeParams
		if err := json.Unmarshal(*req.Params, &params); err != nil {
			return nil, err
		}

		h.initialize(&params)
		return lsp.InitializeResult{
			Capabilities: lsp.ServerCapabilities{
				TextDocumentSync: lsp.Incremental,
				CompletionProvider: &lsp.CompletionOptions{
					TriggerCharacters: []string{".", " "},
				},
				ExecuteCommandProvider: &lsp.ExecuteCommandOptions{
					Commands: []string{string(CommandNameSetMetadata)},
				},
			},
		}, nil
	case LSPMethodInitialized:
		// A notification that the client is ready to receive requests. Ignore.
		return nil, nil
	case LSPMethodShutdown:
		h.ShutDown()
		return nil, nil
	case LSPMethodExit:
		conn.Close()
		h.ShutDown()
		return nil, nil
	case LSPMethodCancelRequest:
		var params lsp.CancelParams
		if err := json.Unmarshal(*req.Params, &params); err != nil {
			return nil, errors.Wrapf(err, "failed to unmarshal cancel request")
		}
		var id jsonrpc2.ID
		if v, ok := params.ID.(string); ok {
			id = jsonrpc2.ID{
				Str:      v,
				IsString: true,
			}
		} else if v, ok := params.ID.(float64); ok {
			// handle json number
			id = jsonrpc2.ID{
				Num: uint64(v),
			}
		}
		cancelFAny, loaded := h.cancelF.LoadAndDelete(id)
		if loaded {
			if cancelF, ok := cancelFAny.(context.CancelFunc); ok {
				cancelF()
			}
		}
		return nil, nil
	case LSPMethodSetTrace:
		// Do nothing for now.
		return nil, nil
	case LSPMethodExecuteCommand:
		if req.Params == nil {
			return nil, &jsonrpc2.Error{Code: jsonrpc2.CodeInvalidParams}
		}
		var params lsp.ExecuteCommandParams
		if err := json.Unmarshal(*req.Params, &params); err != nil {
			return nil, err
		}

		switch CommandName(params.Command) {
		case CommandNameSetMetadata:
			var setMetadataParams SetMetadataCommandParams
			if err := json.Unmarshal(*req.Params, &setMetadataParams); err != nil {
				return nil, err
			}
			if len(setMetadataParams.Arguments) != 1 {
				return nil, &jsonrpc2.Error{Code: jsonrpc2.CodeInvalidParams, Message: "expected exactly one argument"}
			}
			// Check RBAC permissions before setting metadata
			if err := h.checkMetadataPermissions(ctx, setMetadataParams.Arguments[0]); err != nil {
				return nil, &jsonrpc2.Error{
					Code:    jsonrpc2.CodeInvalidRequest,
					Message: fmt.Sprintf("permission denied: %v", err),
				}
			}
			args := setMetadataParams.Arguments[0]
			h.setMetadata(args)
			// Statement ranges (used by the active-statement highlight) need
			// the engine, which is derived from this metadata. Compute them for
			// the document that sent it, now that the engine is known — this is
			// what populates the highlight on first open and tab switch.
			// Scoped to args.DocumentURI: the metadata is connection-global, so
			// rescheduling other open documents would reparse them with this
			// document's engine.
			if uri := args.DocumentURI; uri != "" {
				if content, found := h.getFS().get(uri); found {
					h.scheduleDiagnostics(ctx, conn, uri, string(content))
				}
			}
			return nil, nil
		default:
			return nil, &jsonrpc2.Error{Code: jsonrpc2.CodeInvalidParams, Message: fmt.Sprintf("command not supported: %s", params.Command)}
		}
	case LSPMethodCompletion:
		if req.Params == nil {
			return nil, &jsonrpc2.Error{Code: jsonrpc2.CodeInvalidParams}
		}
		var params lsp.CompletionParams
		if err := json.Unmarshal(*req.Params, &params); err != nil {
			return nil, err
		}
		childCtx, cancel := context.WithCancel(ctx)
		h.cancelF.Store(req.ID, cancel)
		defer func() {
			cancel()
			h.cancelF.Delete(req.ID)
		}()
		return h.handleTextDocumentCompletion(childCtx, params)
	default:
		if isFileSystemRequest(req.Method) {
			return nil, h.handleFileSystemRequest(ctx, conn, req)
		}
		return nil, &jsonrpc2.Error{Code: jsonrpc2.CodeMethodNotFound, Message: fmt.Sprintf("method not supported: %s", req.Method)}
	}
}
