package v1

import (
	"context"
	"log/slog"
	"slices"

	"connectrpc.com/connect"
	"github.com/pkg/errors"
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
	scopeSet bool
	selected bool
	listSet  bool
	projects []string
}

// updateMCPSetting merges the update mask onto the locked MCP setting row, so
// saving one field does not erase another, and checks the projects in the
// same transaction.
func (s *SettingService) updateMCPSetting(ctx context.Context, request *connect.Request[v1pb.UpdateSettingRequest], workspaceID string) (*connect.Response[v1pb.Setting], error) {
	if request.Msg.UpdateMask == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.Errorf("update mask is required"))
	}
	payload := request.Msg.Setting.Value.GetMcp()
	if payload == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.Errorf("mcp setting is required"))
	}
	change, err := parseMCPSettingChange(payload, request.Msg.UpdateMask.Paths)
	if err != nil {
		return nil, err
	}

	var saved *storepb.MCPSetting
	if request.Msg.ValidateOnly {
		current, err := s.store.GetMCPSettingsUncached(ctx, workspaceID)
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to read the MCP setting"))
		}
		active, err := s.store.ActiveProjectIDs(ctx, workspaceID, change.projects)
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, err)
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
			return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to save the MCP setting"))
		}
		var ok bool
		if saved, ok = setting.Value.(*storepb.MCPSetting); !ok {
			return nil, connect.NewError(connect.CodeInternal, errors.Errorf("invalid MCP setting value %T", setting.Value))
		}
	}
	return connect.NewResponse(&v1pb.Setting{
		Name:  request.Msg.Setting.Name,
		Value: &v1pb.SettingValue{Value: &v1pb.SettingValue_Mcp{Mcp: convertToMCPSetting(saved)}},
	}), nil
}

func parseMCPSettingChange(payload *v1pb.MCPSetting, paths []string) (mcpSettingChange, error) {
	var change mcpSettingChange
	if len(paths) == 0 {
		return change, connect.NewError(connect.CodeInvalidArgument, errors.Errorf("update mask must name capability, project_scope or allowed_projects"))
	}
	for _, path := range paths {
		switch path {
		case "value.mcp.capability":
			mode := convertToStoreMCPCapability(payload.Capability)
			if mode == storepb.MCPSetting_CAPABILITY_UNSPECIFIED {
				return change, connect.NewError(connect.CodeInvalidArgument, errors.Errorf("capability must be DISABLED, READ_ONLY or READ_WRITE"))
			}
			change.mode = &mode
		case "value.mcp.project_scope":
			switch payload.ProjectScope {
			case v1pb.MCPSetting_ALL_PROJECTS:
			case v1pb.MCPSetting_SELECTED_PROJECTS:
				change.selected = true
			default:
				return change, connect.NewError(connect.CodeInvalidArgument, errors.Errorf("project_scope must be ALL_PROJECTS or SELECTED_PROJECTS"))
			}
			change.scopeSet = true
		case "value.mcp.allowed_projects":
			change.listSet = true
			for _, name := range payload.AllowedProjects {
				id, err := common.GetProjectID(name)
				if err != nil {
					return change, connect.NewError(connect.CodeInvalidArgument, errors.Wrapf(err, "invalid allowed project %q", name))
				}
				if !slices.Contains(change.projects, id) {
					change.projects = append(change.projects, id)
				}
			}
		default:
			return change, connect.NewError(connect.CodeInvalidArgument, errors.Errorf("invalid update mask path %q", path))
		}
	}
	return change, nil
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
	case storepb.MCPSetting_DISABLED, storepb.MCPSetting_READ_ONLY, storepb.MCPSetting_READ_WRITE:
	default:
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.Errorf("capability must be specified"))
	}
	if change.scopeSet {
		limited = change.selected
		if !limited {
			projects = nil
		}
	}
	if change.listSet {
		if !limited && len(change.projects) > 0 {
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.Errorf("allowed_projects must be empty when project_scope is ALL_PROJECTS"))
		}
		projects = change.projects
	}
	if limited && (change.scopeSet || change.listSet) {
		if len(projects) == 0 {
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.Errorf("select at least one project; to block every project, set the capability to DISABLED"))
		}
		for _, id := range projects {
			if !slices.Contains(stored, id) && !active[id] {
				return nil, connect.NewError(connect.CodeInvalidArgument, errors.Errorf("project %q is not an active project of this workspace", common.FormatProject(id)))
			}
		}
	}
	return store.NewMCPSetting(mode, projects, limited), nil
}
