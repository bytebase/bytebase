package lsp

import (
	"cmp"
	"context"
	"fmt"
	"log/slog"
	"os"
	"slices"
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
	completer, ok := parserbase.Capability[omnianalysis.Completer](engine)
	if !ok {
		slog.Debug("Engine is not supported", slog.String("engine", engine.String()))
		return newEmptyCompletionList(), nil
	}
	candidates := editorCandidates(completer.Complete(ctx, omnianalysis.CompletionRequest{
		ReadOnly:        h.isQueryScene(),
		DefaultDatabase: defaultDatabase,
		DefaultSchema:   h.getDefaultSchema(),
		Catalog: omnianalysis.Catalog{
			GetDatabase: func(ctx context.Context, name string) (*omnianalysis.Database, error) {
				return h.getDatabase(ctx, instanceID, name)
			},
			ListDatabaseNames: parsercontext.BuildListDatabaseNamesFunc(h.store, instanceID),
		},
	}, string(content), int(params.Position.Line)+1, int(params.Position.Character)))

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
				Detail:      fmt.Sprintf("(%s)", candidate.editorType),
				Description: candidate.Definition,
			},
			Kind: convertLSPCompletionItemKind(candidate.editorType),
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

// candidateTypes names the omni candidate types the editor shows; it shows no
// candidate of any other type.
var candidateTypes = map[omnianalysis.CandidateType]string{
	omnianalysis.CandidateKeyword:          "KEYWORD",
	omnianalysis.CandidateType_:            "KEYWORD",
	omnianalysis.CandidateShowTarget:       "KEYWORD",
	omnianalysis.CandidateCatalog:          "DATABASE",
	omnianalysis.CandidateDatabase:         "DATABASE",
	omnianalysis.CandidateSchema:           "SCHEMA",
	omnianalysis.CandidateTable:            "TABLE",
	omnianalysis.CandidateSynonym:          "TABLE",
	omnianalysis.CandidateCollection:       "TABLE",
	omnianalysis.CandidateView:             "VIEW",
	omnianalysis.CandidateMaterializedView: "MATERIALIZEDVIEW",
	omnianalysis.CandidateColumn:           "COLUMN",
	omnianalysis.CandidateFunction:         "FUNCTION",
	omnianalysis.CandidateMethod:           "FUNCTION",
	omnianalysis.CandidateCursorMethod:     "FUNCTION",
	omnianalysis.CandidateAggStage:         "FUNCTION",
	omnianalysis.CandidateQueryOperator:    "FUNCTION",
	omnianalysis.CandidateBSONHelper:       "FUNCTION",
	omnianalysis.CandidateDbMethod:         "FUNCTION",
	omnianalysis.CandidateRsMethod:         "FUNCTION",
	omnianalysis.CandidateShMethod:         "FUNCTION",
	omnianalysis.CandidateSequence:         "SEQUENCE",
	omnianalysis.CandidateProcedure:        "ROUTINE",
	omnianalysis.CandidateIndex:            "INDEX",
	omnianalysis.CandidateTrigger:          "TRIGGER",
	omnianalysis.CandidateEvent:            "EVENT",
	omnianalysis.CandidateVariable:         "SYSTEMVAR",
	omnianalysis.CandidateUserVariable:     "USERVAR",
	omnianalysis.CandidateCharset:          "CHARSET",
	omnianalysis.CandidateEngine:           "ENGINE",
}

type editorCandidate struct {
	omnianalysis.Candidate
	editorType string
}

// editorCandidates sorts the candidates of a type the editor shows. Of
// duplicates, the first stays.
func editorCandidates(candidates []omnianalysis.Candidate) []editorCandidate {
	result := make([]editorCandidate, 0, len(candidates))
	seen := make(map[string]bool, len(candidates))
	for _, c := range candidates {
		candidate := editorCandidate{Candidate: c, editorType: candidateTypes[c.Type]}
		key := fmt.Sprintf("%s (%s) %s", c.Text, candidate.editorType, c.Definition)
		if candidate.editorType == "" || seen[key] {
			continue
		}
		seen[key] = true
		result = append(result, candidate)
	}
	slices.SortFunc(result, func(a, b editorCandidate) int {
		return cmp.Or(
			cmp.Compare(a.editorType, b.editorType),
			cmp.Compare(a.Text, b.Text),
			cmp.Compare(a.Definition, b.Definition),
			cmp.Compare(a.Comment, b.Comment),
		)
	})
	return result
}

func generateSortText(candidate editorCandidate) string {
	text := "0." + candidate.Text
	switch candidate.editorType {
	case "COLUMN":
		return "01" + text
	case "SCHEMA":
		return "02" + text
	case "TABLE":
		return "03" + text
	case "VIEW", "MATERIALIZEDVIEW", "SEQUENCE":
		return "04" + text
	case "FUNCTION":
		return "05" + text
	case "KEYWORD":
		switch candidate.Text {
		case "SELECT", "SHOW", "SET", "FROM", "WHERE":
			return "09" + text
		default:
			return "10" + text
		}
	default:
		return "10" + candidate.editorType + text
	}
}

func convertLSPCompletionItemKind(editorType string) lsp.CompletionItemKind {
	switch editorType {
	case "SCHEMA":
		return lsp.ModuleCompletion
	case "DATABASE":
		return lsp.ClassCompletion
	case "TABLE":
		return lsp.FieldCompletion
	case "COLUMN":
		return lsp.InterfaceCompletion
	case "FUNCTION":
		return lsp.FunctionCompletion
	case "VIEW", "MATERIALIZEDVIEW":
		return lsp.VariableCompletion
	case "SEQUENCE":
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
