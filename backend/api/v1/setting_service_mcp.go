package v1

import (
	"context"
	"log/slog"
	"slices"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/types/known/anypb"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/log"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/store"
)

// mcpSettingChange is what an UpdateSetting request asks of the MCP setting:
// only the fields its update mask names.
type mcpSettingChange struct {
	mode     *storepb.MCPSetting_Capability
	rows     []storepb.MCPSetting_Customized_Row
	rowsSet  bool
	scopeSet bool
	selected bool
	listSet  bool
	projects []string
}

// updateMCPSetting merges the update mask onto the locked MCP setting row, so
// saving one field does not erase another, and checks the projects in the
// same transaction.
func (s *SettingService) updateMCPSetting(ctx context.Context, request *v1pb.UpdateSettingRequest, workspaceID string) (*v1pb.Setting, error) {
	if request.UpdateMask == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, "update mask is required")
	}
	payload := request.Setting.Value.GetMcp()
	if payload == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, "mcp setting is required")
	}
	change, err := parseMCPSettingChange(payload, request.UpdateMask.Paths)
	if err != nil {
		return nil, err
	}

	var saved *storepb.MCPSetting
	if request.ValidateOnly {
		current, err := s.store.GetMCPSettings(ctx, workspaceID)
		if err != nil {
			return nil, connect.Errorf(connect.CodeInternal, "failed to read the MCP setting: %v", err).WithCause(err)
		}
		active, err := s.store.ActiveProjectIDs(ctx, workspaceID, change.projects)
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, err.Error()).WithCause(err)
		}
		if saved, err = mergeMCPSetting(current, change, active); err != nil {
			return nil, err
		}
	} else {
		var mergeErr error
		var lockedBefore *storepb.MCPSetting
		setting, err := s.store.SaveMCPSetting(ctx, workspaceID, change.projects, func(current *storepb.MCPSetting, existed bool, active map[string]bool) (*storepb.MCPSetting, error) {
			if existed {
				lockedBefore = current
			}
			merged, err := mergeMCPSetting(current, change, active)
			mergeErr = err
			return merged, err
		})
		// The audit's before-image is the locked row the merge ran against, not
		// UpdateSetting's earlier read, so a concurrent save is not attributed to
		// this one.
		if setServiceData, ok := getSetServiceDataFromContext(ctx); ok && lockedBefore != nil {
			before, err := convertToSettingMessage(&store.SettingMessage{Name: storepb.SettingName_MCP, Workspace: workspaceID, Value: lockedBefore})
			if err != nil {
				slog.Warn("audit: failed to convert to v1.Setting", log.BBError(err))
			} else if p, err := anypb.New(before); err != nil {
				slog.Warn("audit: failed to convert to anypb.Any", log.BBError(err))
			} else {
				setServiceData(p)
			}
		}
		if mergeErr != nil {
			return nil, mergeErr
		}
		if err != nil {
			return nil, connect.Errorf(connect.CodeInternal, "failed to save the MCP setting: %v", err).WithCause(err)
		}
		var ok bool
		if saved, ok = setting.Value.(*storepb.MCPSetting); !ok {
			return nil, connect.Errorf(connect.CodeInternal, "invalid MCP setting value %T", setting.Value)
		}
	}
	return &v1pb.Setting{
		Name:  request.Setting.Name,
		Value: &v1pb.SettingValue{Value: &v1pb.SettingValue_Mcp{Mcp: convertToMCPSetting(saved)}},
	}, nil
}

func parseMCPSettingChange(payload *v1pb.MCPSetting, paths []string) (mcpSettingChange, error) {
	var change mcpSettingChange
	if len(paths) == 0 {
		return change, connect.NewError(connect.CodeInvalidArgument, "update mask must name capability, customized, project_scope or allowed_projects")
	}
	for _, path := range paths {
		switch path {
		case "value.mcp.capability":
			mode := convertToStoreMCPCapability(payload.Capability)
			if mode == storepb.MCPSetting_CAPABILITY_UNSPECIFIED {
				return change, connect.NewError(connect.CodeInvalidArgument, "capability must be DISABLED, READ_ONLY, READ_WRITE or CUSTOMIZED")
			}
			change.mode = &mode
		case "value.mcp.customized":
			rows, err := convertToStoreMCPRows(payload.GetCustomized().GetAllowedRows())
			if err != nil {
				return change, err
			}
			change.rows, change.rowsSet = rows, true
		case "value.mcp.project_scope":
			switch payload.ProjectScope {
			case v1pb.MCPSetting_ALL_PROJECTS:
			case v1pb.MCPSetting_SELECTED_PROJECTS:
				change.selected = true
			default:
				return change, connect.NewError(connect.CodeInvalidArgument, "project_scope must be ALL_PROJECTS or SELECTED_PROJECTS")
			}
			change.scopeSet = true
		case "value.mcp.allowed_projects":
			change.listSet = true
			for _, name := range payload.AllowedProjects {
				id, err := common.GetProjectID(name)
				if err != nil {
					return change, connect.Errorf(connect.CodeInvalidArgument, "invalid allowed project %q: %v", name, err).WithCause(err)
				}
				if !slices.Contains(change.projects, id) {
					change.projects = append(change.projects, id)
				}
			}
		default:
			return change, connect.Errorf(connect.CodeInvalidArgument, "invalid update mask path %q: the paths are value.mcp.capability, value.mcp.customized, value.mcp.project_scope and value.mcp.allowed_projects", path)
		}
	}
	return change, nil
}

// convertToStoreMCPRows returns the rows to store: each once, in the enum's order.
func convertToStoreMCPRows(rows []v1pb.MCPSetting_Customized_Row) ([]storepb.MCPSetting_Customized_Row, error) {
	var stored []storepb.MCPSetting_Customized_Row
	for _, row := range rows {
		if _, known := storepb.MCPSetting_Customized_Row_name[int32(row)]; !known || row == v1pb.MCPSetting_Customized_ROW_UNSPECIFIED {
			return nil, connect.Errorf(connect.CodeInvalidArgument, "customized.allowed_rows has %v, which is not a capability row", row)
		}
		stored = append(stored, storepb.MCPSetting_Customized_Row(row))
	}
	slices.Sort(stored)
	return slices.Compact(stored), nil
}

// mergeMCPSetting applies a change to the setting in force. active says which
// of the change's projects are active projects of the workspace. The list is
// checked only when the change names the scope or the list, so saving the mode
// alone keeps a list whose projects were archived or purged since.
func mergeMCPSetting(current *storepb.MCPSetting, change mcpSettingChange, active map[string]bool) (*storepb.MCPSetting, error) {
	mode := store.MCPMode(current)
	stored, limited := store.MCPAllowedProjects(current)
	projects := slices.Clone(stored)
	if change.mode != nil {
		mode = *change.mode
	}
	switch mode {
	case storepb.MCPSetting_DISABLED, storepb.MCPSetting_READ_ONLY, storepb.MCPSetting_READ_WRITE, storepb.MCPSetting_CUSTOMIZED:
	default:
		return nil, connect.NewError(connect.CodeInvalidArgument, "capability must be specified")
	}
	rows, err := mergeMCPRows(current, change, mode)
	if err != nil {
		return nil, err
	}
	if change.scopeSet {
		limited = change.selected
		if !limited {
			projects = nil
		}
	}
	if change.listSet {
		if !limited && len(change.projects) > 0 {
			return nil, connect.NewError(connect.CodeInvalidArgument, "allowed_projects must be empty when project_scope is ALL_PROJECTS")
		}
		projects = change.projects
	}
	if limited && (change.scopeSet || change.listSet) {
		if len(projects) == 0 {
			return nil, connect.NewError(connect.CodeInvalidArgument, "select at least one project; to block every project, set the capability to DISABLED")
		}
		for _, id := range projects {
			if !slices.Contains(stored, id) && !active[id] {
				return nil, connect.Errorf(connect.CodeInvalidArgument, "project %q is not an active project of this workspace", common.FormatProject(id))
			}
		}
	}
	merged := store.NewMCPSetting(mode, projects, limited)
	if len(rows) > 0 {
		merged.Customized = &storepb.MCPSetting_Customized{AllowedRows: rows}
	}
	return merged, nil
}

// mergeMCPRows returns the rows to store under mode. Another mode than
// CUSTOMIZED keeps the stored ones, so that coming back does not start over.
func mergeMCPRows(current *storepb.MCPSetting, change mcpSettingChange, mode storepb.MCPSetting_Capability) ([]storepb.MCPSetting_Customized_Row, error) {
	if !change.rowsSet {
		rows := store.MCPCustomizedRows(current)
		if mode == storepb.MCPSetting_CUSTOMIZED && len(rows) == 0 {
			return nil, connect.NewError(connect.CodeInvalidArgument, "CUSTOMIZED needs a list of capability rows, and none is stored: send customized.allowed_rows, with value.mcp.customized in the update mask")
		}
		return rows, nil
	}
	if mode != storepb.MCPSetting_CUSTOMIZED {
		return nil, connect.Errorf(connect.CodeInvalidArgument, "customized is saved only when the capability is CUSTOMIZED, not %v", mode)
	}
	if !slices.Contains(change.rows, storepb.MCPSetting_Customized_READ_WORKSPACE) {
		return nil, connect.NewError(connect.CodeInvalidArgument, "customized.allowed_rows must have READ_WORKSPACE; to allow nothing, set the capability to DISABLED")
	}
	return change.rows, nil
}
