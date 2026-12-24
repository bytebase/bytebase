package tests

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
)

func TestCollisionMetricsLicenseSeats(t *testing.T) {
	t.Parallel()
	a := require.New(t)
	ctx := context.Background()
	ctl, ctx := startWorkspace(ctx, t)

	actuator, err := ctl.actuatorServiceClient.GetActuatorInfo(ctx, &v1pb.GetActuatorInfoRequest{})
	a.NoError(err)
	base := actuator.UserCountInIam
	a.Greater(base, int32(0), "workspace seat count precondition")

	projectOnly, err := ctl.userServiceClient.CreateUser(ctx, &v1pb.CreateUserRequest{
		User: &v1pb.User{
			Title:    "project-only",
			Email:    "project-only@bytebase.com",
			Password: "1024bytebase",
		},
	})
	a.NoError(err)

	policyResp, err := ctl.projectServiceClient.GetIamPolicy(ctx, &v1pb.GetIamPolicyRequest{
		Resource: ctl.project.Name,
	})
	a.NoError(err)
	member := fmt.Sprintf("user:%s", projectOnly.Email)
	policyResp.Bindings = append(policyResp.Bindings, &v1pb.Binding{
		Role:    "roles/projectDeveloper",
		Members: []string{member},
	})
	_, err = ctl.projectServiceClient.SetIamPolicy(ctx, &v1pb.SetIamPolicyRequest{
		Resource: ctl.project.Name,
		Policy:   policyResp,
	})
	a.NoError(err)

	readback, err := ctl.projectServiceClient.GetIamPolicy(ctx, &v1pb.GetIamPolicyRequest{
		Resource: ctl.project.Name,
	})
	a.NoError(err)
	found := false
	for _, binding := range readback.Bindings {
		if binding.Role == "roles/projectDeveloper" {
			found = found || slices.Contains(binding.Members, member)
		}
	}
	a.True(found, "project IAM collision precondition")

	actuator, err = ctl.actuatorServiceClient.GetActuatorInfo(ctx, &v1pb.GetActuatorInfoRequest{})
	a.NoError(err)
	a.Equal(base, actuator.UserCountInIam, "project IAM member must not occupy a workspace seat")

	resp, err := ctl.client.Get(ctl.rootURL + "/metrics")
	a.NoError(err)
	defer resp.Body.Close()
	a.Equal(http.StatusOK, resp.StatusCode)
	body, err := io.ReadAll(resp.Body)
	a.NoError(err)
	a.Regexp(regexp.MustCompile(fmt.Sprintf(`(?m)^bytebase_license_seats_used %d$`, base)), string(body))
}
