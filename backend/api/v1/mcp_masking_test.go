package v1

import (
	"context"
	"maps"
	"slices"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/component/masker"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/generated-go/v1/v1connect"
)

func mcpSessionContext() context.Context {
	return withMCPSettings(
		contextWithAuth(&common.AuthContext{DelegatedGrant: &common.DelegatedGrant{}}),
		&storepb.MCPSetting{Capability: storepb.MCPSetting_READ_WRITE})
}

const cleanMaskedWriteSQL = "UPDATE employee SET name = 'Bytebase' WHERE id = 1"

type maskedWriteDoor struct {
	name        string
	procedure   string
	methodClass v1pb.MCPMethodClass
	refuse      func(context.Context, any) string
	request     func(sql string) connect.AnyRequest
}

var maskedWriteDoors = []maskedWriteDoor{
	{
		name: "CreateSheet", procedure: v1connect.SheetServiceCreateSheetProcedure, methodClass: v1pb.MCPMethodClass_WRITE,
		refuse: refuseMaskedWriteSheet,
		request: func(sql string) connect.AnyRequest {
			return connect.NewRequest(&v1pb.CreateSheetRequest{Sheet: &v1pb.Sheet{Content: []byte(sql)}})
		},
	},
	{
		name: "BatchCreateSheets", procedure: v1connect.SheetServiceBatchCreateSheetsProcedure, methodClass: v1pb.MCPMethodClass_WRITE,
		refuse: refuseMaskedWriteSheetBatch,
		request: func(sql string) connect.AnyRequest {
			return connect.NewRequest(&v1pb.BatchCreateSheetsRequest{Requests: []*v1pb.CreateSheetRequest{
				{Sheet: &v1pb.Sheet{Content: []byte(cleanMaskedWriteSQL)}},
				{Sheet: &v1pb.Sheet{Content: []byte(sql)}},
			}})
		},
	},
	{
		name: "CreateRelease", procedure: v1connect.ReleaseServiceCreateReleaseProcedure, methodClass: v1pb.MCPMethodClass_WRITE,
		refuse: refuseMaskedWriteRelease,
		request: func(sql string) connect.AnyRequest {
			return connect.NewRequest(&v1pb.CreateReleaseRequest{Release: &v1pb.Release{Files: []*v1pb.Release_File{{Statement: []byte(sql)}}}})
		},
	},
	{
		name: "Query", procedure: v1connect.SQLServiceQueryProcedure, methodClass: v1pb.MCPMethodClass_READ,
		refuse:  refuseMaskedWriteQuery,
		request: func(sql string) connect.AnyRequest { return connect.NewRequest(&v1pb.QueryRequest{Statement: sql}) },
	},
	{
		name: "Export", procedure: v1connect.SQLServiceExportProcedure, methodClass: v1pb.MCPMethodClass_WRITE,
		refuse:  refuseMaskedWriteExport,
		request: func(sql string) connect.AnyRequest { return connect.NewRequest(&v1pb.ExportRequest{Statement: sql}) },
	},
	{
		name: "CreateSavedQuery", procedure: v1connect.SavedQueryServiceCreateSavedQueryProcedure, methodClass: v1pb.MCPMethodClass_WRITE,
		refuse: refuseMaskedWriteSavedQuery,
		request: func(sql string) connect.AnyRequest {
			return connect.NewRequest(&v1pb.CreateSavedQueryRequest{SavedQuery: &v1pb.SavedQuery{Content: []byte(sql)}})
		},
	},
	{
		name: "UpdateSavedQuery", procedure: v1connect.SavedQueryServiceUpdateSavedQueryProcedure, methodClass: v1pb.MCPMethodClass_WRITE,
		refuse: refuseMaskedWriteSavedQueryUpdate,
		request: func(sql string) connect.AnyRequest {
			return connect.NewRequest(&v1pb.UpdateSavedQueryRequest{SavedQuery: &v1pb.SavedQuery{Content: []byte(sql)}})
		},
	},
}

func TestMaskedWriteGuardRefusesTheSentinel(t *testing.T) {
	t.Parallel()
	masked := "UPDATE employee SET name = '" + masker.DefaultFullMaskSubstitution + "' WHERE id = 1"

	for _, door := range maskedWriteDoors {
		t.Run(door.name, func(t *testing.T) {
			t.Parallel()
			session := mcpSessionContext()

			reason := door.refuse(session, door.request(masked).Any())
			require.Contains(t, reason, masker.DefaultFullMaskSubstitution)
			require.Empty(t, door.refuse(session, door.request(cleanMaskedWriteSQL).Any()))

			unstamped := contextWithAuth(&common.AuthContext{DelegatedGrant: &common.DelegatedGrant{}})
			require.NotEmpty(t, door.refuse(unstamped, door.request(masked).Any()))

			human := contextWithAuth(&common.AuthContext{})
			require.Empty(t, door.refuse(human, door.request(masked).Any()))

			// Wiring mismatch fails closed with the expected message prefix.
			wantPrefix := "its request could not be read as a "
			if door.name == "Export" {
				wantPrefix = "its request could not be read as an export "
			}
			require.Contains(t, door.refuse(session, &v1pb.GetUserRequest{}), wantPrefix)
		})
	}
}

func TestMaskedWriteGuardIsWiredIntoTheGate(t *testing.T) {
	t.Parallel()
	masked := "INSERT INTO employee VALUES (2, '" + masker.DefaultFullMaskSubstitution + "')"

	notDoors := []string{
		v1connect.IssueServiceCreateIssueProcedure,
		v1connect.IssueServiceApproveIssueProcedure,
		v1connect.IssueServiceRejectIssueProcedure,
		v1connect.ProjectServiceUpdateProjectProcedure,
		v1connect.OrgPolicyServiceUpdatePolicyProcedure,
		v1connect.SettingServiceGetSettingProcedure,
		v1connect.SettingServiceUpdateSettingProcedure,
		v1connect.InstanceServiceCreateInstanceProcedure,
		v1connect.WorkloadIdentityServiceCreateWorkloadIdentityProcedure,
		v1connect.ProjectServiceSetIamPolicyProcedure,
	}
	listed := slices.Clone(notDoors)
	for _, door := range maskedWriteDoors {
		listed = append(listed, door.procedure)
	}
	require.ElementsMatch(t, slices.Collect(maps.Keys(mcpRequestShapeRefusals)), listed)

	for _, door := range maskedWriteDoors {
		t.Run(door.procedure, func(t *testing.T) {
			t.Parallel()
			got := invokeMCPGate(t,
				readWriteCeiling(),
				&common.AuthContext{
					MCPMethodClass: door.methodClass,
					DelegatedGrant: &common.DelegatedGrant{},
				},
				door.procedure,
				door.request(masked))

			require.Error(t, got.err)
			require.False(t, got.dispatched)
			require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(got.err))
			require.Contains(t, got.err.Error(), masker.DefaultFullMaskSubstitution)
			require.Contains(t, got.err.Error(), mcpConsoleWayOut)
			require.True(t, got.auditMarked)
		})
	}
}

func TestMaskPlaceholderMatchIsDeliberatelyBroad(t *testing.T) {
	t.Parallel()
	mcpCtx := contextWithAuth(&common.AuthContext{DelegatedGrant: &common.DelegatedGrant{}})
	for _, row := range []struct {
		statement string
		refused   bool
	}{
		{statement: "UPDATE t SET c = '******'", refused: true},
		{statement: "SELECT * FROM t WHERE c = '******'", refused: true},
		{statement: "UPDATE t SET c = '******/2024'", refused: true},
		{statement: "UPDATE t SET c = '************'", refused: true},
		{statement: "/****** Script for SelectTopNRows command ******/ SELECT 1", refused: true},
		{statement: "SELECT '*****'"},
		{statement: "SELECT 1"},
	} {
		t.Run(row.statement, func(t *testing.T) {
			t.Parallel()
			reason := maskedWriteRefusal(mcpCtx, []byte(row.statement))
			require.Equal(t, row.refused, reason != "", reason)
		})
	}
}
