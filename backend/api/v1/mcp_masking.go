package v1

import (
	"bytes"
	"context"
	"fmt"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/component/masker"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
)

// mcpSession reports whether the request arrived over MCP, keyed on grant presence
// because legacy or scope-omitting sessions can leave every field empty.
func mcpSession(ctx context.Context) bool {
	authCtx, ok := common.GetAuthContextFromContext(ctx)
	return ok && authCtx.DelegatedGrant != nil
}

// maskedWriteRefusal returns the reason to refuse MCP SQL carrying the fixed mask
// sentinel, or "" to allow. The raw substring scan deliberately errs toward refusal
// so agents cannot silently overwrite real data with a placeholder they read.
func maskedWriteRefusal(ctx context.Context, statement []byte) string {
	if !mcpSession(ctx) || !bytes.Contains(statement, []byte(masker.DefaultFullMaskSubstitution)) {
		return ""
	}
	return fmt.Sprintf(
		"its SQL contains %q, the placeholder Bytebase substitutes for a masked value rather than "+
			"a value anything holds. Writing it back would replace the real data with it, and "+
			"matching on it would match nothing. Remove the literal, whatever the statement does "+
			"with it", masker.DefaultFullMaskSubstitution)
}

func refuseMaskedStatement[T any](kind string, extract func(T) []byte) func(context.Context, any) string {
	return func(ctx context.Context, msg any) string {
		req, ok := msg.(T)
		if !ok {
			return fmt.Sprintf("its request could not be read as %s (%T)", kind, msg)
		}
		return maskedWriteRefusal(ctx, extract(req))
	}
}

func refuseMaskedStatements[T, E any](kind string, items func(T) []E, extract func(E) []byte) func(context.Context, any) string {
	return func(ctx context.Context, msg any) string {
		req, ok := msg.(T)
		if !ok {
			return fmt.Sprintf("its request could not be read as %s (%T)", kind, msg)
		}
		for _, item := range items(req) {
			if reason := maskedWriteRefusal(ctx, extract(item)); reason != "" {
				return reason
			}
		}
		return ""
	}
}

var (
	refuseMaskedWriteSheet = refuseMaskedStatement("a sheet", func(r *v1pb.CreateSheetRequest) []byte {
		return r.GetSheet().GetContent()
	})
	refuseMaskedWriteSheetBatch = refuseMaskedStatements("a sheet batch", (*v1pb.BatchCreateSheetsRequest).GetRequests, func(r *v1pb.CreateSheetRequest) []byte {
		return r.GetSheet().GetContent()
	})
	refuseMaskedWriteQuery = refuseMaskedStatement("a query", func(r *v1pb.QueryRequest) []byte {
		return []byte(r.GetStatement())
	})
	refuseMaskedWriteExport = refuseMaskedStatement("an export", func(r *v1pb.ExportRequest) []byte {
		return []byte(r.GetStatement())
	})
	// Referenced sheets are not re-read: MCP-authored sheets are scanned at creation and immutable (BOT-98).
	refuseMaskedWriteRelease = refuseMaskedStatements("a release", func(r *v1pb.CreateReleaseRequest) []*v1pb.Release_File {
		return r.GetRelease().GetFiles()
	}, (*v1pb.Release_File).GetStatement)
	refuseMaskedWriteSavedQuery = refuseMaskedStatement("a saved query", func(r *v1pb.CreateSavedQueryRequest) []byte {
		return r.GetSavedQuery().GetContent()
	})
	// Scans content regardless of update_mask so the guard does not depend on handler mask handling.
	refuseMaskedWriteSavedQueryUpdate = refuseMaskedStatement("a saved query update", func(r *v1pb.UpdateSavedQueryRequest) []byte {
		return r.GetSavedQuery().GetContent()
	})
)
