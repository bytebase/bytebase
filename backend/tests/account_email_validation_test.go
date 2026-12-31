package tests

import (
	"context"
	"testing"

	"connectrpc.com/connect/v2"
	"github.com/stretchr/testify/require"

	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
)

func getCurrentWorkspace(ctx context.Context, t *testing.T, ctl *controller) string {
	t.Helper()

	userResp, err := ctl.userServiceClient.GetUser(ctx, &v1pb.GetUserRequest{
		Name: ctl.principalName,
	})
	require.NoError(t, err)

	return userResp.Workspace
}

func TestServiceAccountEmailValidation(t *testing.T) {
	t.Parallel()
	t.Run("create rejects invalid generated email", func(t *testing.T) {
		t.Parallel()
		a := require.New(t)
		ctx := context.Background()
		ctl, ctx := startProject(ctx, t)

		workspace := getCurrentWorkspace(ctx, t, ctl)
		_, err := ctl.serviceAccountServiceClient.CreateServiceAccount(ctx, &v1pb.CreateServiceAccountRequest{
			Parent:           workspace,
			ServiceAccountId: "Bot",
			ServiceAccount: &v1pb.ServiceAccount{
				Title: "bot",
			},
		})
		a.Error(err)
		a.Equal(connect.CodeInvalidArgument, connect.CodeOf(err))
	})

	t.Run("get rejects malformed resource email", func(t *testing.T) {
		t.Parallel()
		a := require.New(t)
		ctx := context.Background()
		ctl, ctx := startProject(ctx, t)

		_, err := ctl.serviceAccountServiceClient.GetServiceAccount(ctx, &v1pb.GetServiceAccountRequest{
			Name: "serviceAccounts/Bad@service.bytebase.com",
		})
		a.Error(err)
		a.Equal(connect.CodeInvalidArgument, connect.CodeOf(err))
	})
}

func TestWorkloadIdentityEmailValidation(t *testing.T) {
	t.Parallel()
	t.Run("create rejects invalid generated email", func(t *testing.T) {
		t.Parallel()
		a := require.New(t)
		ctx := context.Background()
		ctl, ctx := startProject(ctx, t)

		workspace := getCurrentWorkspace(ctx, t, ctl)
		_, err := ctl.workloadIdentityServiceClient.CreateWorkloadIdentity(ctx, &v1pb.CreateWorkloadIdentityRequest{
			Parent:             workspace,
			WorkloadIdentityId: "Bot",
			WorkloadIdentity: &v1pb.WorkloadIdentity{
				Title: "bot",
			},
		})
		a.Error(err)
		a.Equal(connect.CodeInvalidArgument, connect.CodeOf(err))
	})

	t.Run("get rejects malformed resource email", func(t *testing.T) {
		t.Parallel()
		a := require.New(t)
		ctx := context.Background()
		ctl, ctx := startProject(ctx, t)

		_, err := ctl.workloadIdentityServiceClient.GetWorkloadIdentity(ctx, &v1pb.GetWorkloadIdentityRequest{
			Name: "workloadIdentities/Bad@workload.bytebase.com",
		})
		a.Error(err)
		a.Equal(connect.CodeInvalidArgument, connect.CodeOf(err))
	})
}
