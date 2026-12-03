package lsp

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"strings"

	lsp "github.com/bytebase/lsp-protocol"
	omnianalysis "github.com/bytebase/omni/analysis"
	"github.com/pkg/errors"
	"github.com/sourcegraph/jsonrpc2"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/component/parsercontext"
	parserbase "github.com/bytebase/bytebase/backend/plugin/parser/base"
)

const (
	// 1MB.
	contentLengthLimit = 1024 * 1024
)

func newEmptyCompletionList() *lsp.CompletionList {
	return &lsp.CompletionList{
		IsIncomplete: false,
		Items:        []lsp.CompletionItem{},
	}
}

func (h *Handler) handleTextDocumentCompletion(ctx context.Context, params lsp.CompletionParams) (*lsp.CompletionList, error) {
	if !IsURI(params.TextDocument.URI) {
		return nil, &jsonrpc2.Error{
			Code:    jsonrpc2.CodeInvalidParams,
			Message: fmt.Sprintf("textDocument/completion not yet supported for out-of-workspace URI (%q)", params.TextDocument.URI),
		}
	}
	content, found := h.getFS().get(params.TextDocument.URI)
	if !found {
		return nil, &os.PathError{Op: "Open", Path: string(params.TextDocument.URI), Err: os.ErrNotExist}
	}
	if len(content) > contentLengthLimit {
		// We don't want to parse a huge file.
		return newEmptyCompletionList(), nil
	}
	if _, err := offsetForPosition(content, params.Position); err != nil {
		return nil, errors.Wrapf(err, "invalid position %d:%d", params.Position.Line, params.Position.Character)
	}

	defaultDatabase := h.getDefaultDatabase()
	instanceID := h.getInstanceID()
	engine := h.getEngineType(ctx)
	if !parserbase.HasCompleter(engine) {
		slog.Debug("Engine is not supported", slog.String("engine", engine.String()))
		return newEmptyCompletionList(), nil
	}
	candidates, err := parserbase.Completion(ctx, engine, omnianalysis.CompletionRequest{
		ReadOnly:        h.isQueryScene(),
		DefaultDatabase: defaultDatabase,
		DefaultSchema:   h.getDefaultSchema(),
		Catalog: omnianalysis.Catalog{
			GetDatabase: func(ctx context.Context, name string) (*omnianalysis.Database, error) {
				return h.getDatabase(ctx, instanceID, name)
			},
			ListDatabaseNames: parsercontext.BuildListDatabaseNamesFunc(h.store, instanceID),
		},
	}, string(content), int(params.Position.Line)+1, int(params.Position.Character))
	if err != nil {
		// return errors will close the websocket connection, so we just log the error and return empty completion list.
		slog.Error("Failed to get completion candidates", "err", err)
		return newEmptyCompletionList(), nil
	}

	items := []lsp.CompletionItem{}
	for _, candidate := range candidates {
		label := candidate.Text
		// Remove quotes or brackets from label.
		if len(label) > 1 && (label[0] == '"' && label[len(label)-1] == '"' || label[0] == '`' && label[len(label)-1] == '`' || label[0] == '[' && label[len(label)-1] == ']') {
			label = label[1 : len(label)-1]
			label = strings.ReplaceAll(label, `""`, `"`)
		}
		completionItem := lsp.CompletionItem{
			Label: label,
			LabelDetails: &lsp.CompletionItemLabelDetails{
				Detail:      fmt.Sprintf("(%s)", string(candidate.Type)),
				Description: candidate.Definition,
			},
			Kind: convertLSPCompletionItemKind(candidate.Type),
			Documentation: &lsp.Or_CompletionItem_documentation{
				Value: candidate.Comment,
			},
			SortText:   generateSortText(candidate),
			InsertText: candidate.Text,
		}
		items = append(items, completionItem)
	}

	return &lsp.CompletionList{
		IsIncomplete: false,
		Items:        items,
	}, nil
}

func generateSortText(candidate parserbase.Candidate) string {
	text := "0." + candidate.Text
	switch candidate.Type {
	case parserbase.CandidateTypeColumn:
		return "01" + text
	case parserbase.CandidateTypeSchema:
		return "02" + text
	case parserbase.CandidateTypeTable:
		return "03" + text
	case parserbase.CandidateTypeView, parserbase.CandidateTypeMaterializedView, parserbase.CandidateTypeSequence:
		return "04" + text
	case parserbase.CandidateTypeFunction:
		return "05" + text
	case parserbase.CandidateTypeKeyword:
		switch candidate.Text {
		case "SELECT", "SHOW", "SET", "FROM", "WHERE":
			return "09" + text
		default:
			return "10" + text
		}
	default:
		return "10" + string(candidate.Type) + text
	}
}

func convertLSPCompletionItemKind(tp parserbase.CandidateType) lsp.CompletionItemKind {
	switch tp {
	case parserbase.CandidateTypeSchema:
		return lsp.ModuleCompletion
	case parserbase.CandidateTypeDatabase:
		return lsp.ClassCompletion
	case parserbase.CandidateTypeTable:
		return lsp.FieldCompletion
	case parserbase.CandidateTypeColumn:
		return lsp.InterfaceCompletion
	case parserbase.CandidateTypeFunction:
		return lsp.FunctionCompletion
	case parserbase.CandidateTypeView, parserbase.CandidateTypeMaterializedView:
		return lsp.VariableCompletion
	case parserbase.CandidateTypeSequence:
		return lsp.ConstantCompletion
	default:
		return lsp.TextCompletion
	}
}

func (h *Handler) getDatabase(ctx context.Context, instanceID, databaseName string) (*omnianalysis.Database, error) {
	metadata, err := h.store.GetDBSchemaSnapshot(ctx, common.GetWorkspaceIDFromContext(ctx), instanceID, databaseName)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get database schema")
	}
	if metadata == nil {
		return nil, errors.Errorf("database %s schema for instance %s not found", databaseName, instanceID)
	}
	database := metadata.Omni()
	database.Name = databaseName
	return database, nil
}
