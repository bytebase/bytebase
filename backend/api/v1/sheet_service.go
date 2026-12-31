package v1

import (
	"context"

	"connectrpc.com/connect/v2"

	"github.com/bytebase/bytebase/backend/common"

	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/generated-go/v1/v1connect"
	"github.com/bytebase/bytebase/backend/store"
)

// SheetService implements the sheet service.
type SheetService struct {
	v1connect.UnimplementedSheetServiceHandler
	store *store.Store
}

// NewSheetService creates a new SheetService.
func NewSheetService(store *store.Store) *SheetService {
	return &SheetService{
		store: store,
	}
}

// CreateSheet creates a new sheet.
func (s *SheetService) CreateSheet(ctx context.Context, request *v1pb.CreateSheetRequest) (*v1pb.Sheet, error) {
	if request.Sheet == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, "sheet must be set")
	}

	projectResourceID, err := common.GetProjectID(request.Parent)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}
	project, err := s.store.GetProject(ctx, &store.FindProjectMessage{
		Workspace:  common.GetWorkspaceIDFromContext(ctx),
		ResourceID: &projectResourceID,
	})
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to get project with resource id %q: %v", projectResourceID, err).WithCause(err)
	}
	if project == nil {
		return nil, connect.Errorf(connect.CodeNotFound, "project with resource id %q not found", projectResourceID)
	}
	if project.Deleted {
		return nil, connect.Errorf(connect.CodeNotFound, "project with resource id %q had deleted", projectResourceID)
	}

	storeSheetCreate := convertToStoreSheetMessage(request.Sheet)
	sheets, err := s.store.CreateSheets(ctx, project.ResourceID, storeSheetCreate)
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to create sheet: %v", err).WithCause(err)
	}
	sheet := sheets[0]
	v1pbSheet := convertToAPISheetMessage(project.ResourceID, sheet)
	return v1pbSheet, nil
}

func (s *SheetService) BatchCreateSheets(ctx context.Context, request *v1pb.BatchCreateSheetsRequest) (*v1pb.BatchCreateSheetsResponse, error) {
	if len(request.Requests) == 0 {
		return nil, connect.NewError(connect.CodeInvalidArgument, "requests must be set")
	}

	projectResourceID, err := common.GetProjectID(request.Parent)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}
	project, err := s.store.GetProject(ctx, &store.FindProjectMessage{
		Workspace:  common.GetWorkspaceIDFromContext(ctx),
		ResourceID: &projectResourceID,
	})
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to get project with resource id %q: %v", projectResourceID, err).WithCause(err)
	}
	if project == nil {
		return nil, connect.Errorf(connect.CodeNotFound, "project with resource id %q not found", projectResourceID)
	}
	if project.Deleted {
		return nil, connect.Errorf(connect.CodeNotFound, "project with resource id %q had deleted", projectResourceID)
	}

	var sheetCreates []*store.SheetMessage
	for _, r := range request.Requests {
		if r.Parent != "" && r.Parent != request.Parent {
			return nil, connect.Errorf(connect.CodeInvalidArgument, "Sheet Parent %q does not match BatchCreateSheetsRequest.Parent %q", r.Parent, request.Parent)
		}

		storeSheetCreate := convertToStoreSheetMessage(r.Sheet)

		sheetCreates = append(sheetCreates, storeSheetCreate)
	}

	sheets, err := s.store.CreateSheets(ctx, project.ResourceID, sheetCreates...)
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to create sheet: %v", err).WithCause(err)
	}
	response := &v1pb.BatchCreateSheetsResponse{}
	for _, sheet := range sheets {
		v1pbSheet := convertToAPISheetMessage(project.ResourceID, sheet)
		response.Sheets = append(response.Sheets, v1pbSheet)
	}
	return response, nil
}

// GetSheet returns the requested sheet, cutoff the content if the content is too long and the `raw` flag in request is false.
func (s *SheetService) GetSheet(ctx context.Context, request *v1pb.GetSheetRequest) (*v1pb.Sheet, error) {
	projectResourceID, sheetSha256, err := common.GetProjectResourceIDSheetSha256(request.Name)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}
	if sheetSha256 == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, "invalid sheet sha256, must be non-empty")
	}

	project, err := s.store.GetProject(ctx, &store.FindProjectMessage{
		Workspace:  common.GetWorkspaceIDFromContext(ctx),
		ResourceID: &projectResourceID,
	})
	if err != nil {
		return nil, connect.Errorf(connect.CodeNotFound, "project with resource id %s not found", projectResourceID)
	}
	if project == nil {
		return nil, connect.Errorf(connect.CodeNotFound, "project with resource id %s not found", projectResourceID)
	}
	if project.Deleted {
		return nil, connect.Errorf(connect.CodeNotFound, "project with resource id %q had deleted", projectResourceID)
	}

	sheet, err := s.store.GetSheetForProject(ctx, project.ResourceID, sheetSha256, request.Raw)
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to get sheet: %v", err).WithCause(err)
	}
	if sheet == nil {
		return nil, connect.NewError(connect.CodeNotFound, "cannot find the sheet")
	}

	v1pbSheet := convertToAPISheetMessage(project.ResourceID, sheet)
	return v1pbSheet, nil
}

func convertToAPISheetMessage(projectID string, sheet *store.SheetMessage) *v1pb.Sheet {
	return &v1pb.Sheet{
		Name:        common.FormatSheet(projectID, sheet.Sha256),
		Content:     []byte(sheet.Statement),
		ContentSize: sheet.Size,
	}
}

func convertToStoreSheetMessage(sheet *v1pb.Sheet) *store.SheetMessage {
	sheetMessage := &store.SheetMessage{
		Statement: string(sheet.Content),
	}

	return sheetMessage
}
