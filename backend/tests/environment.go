package tests

import (
	"context"

	"connectrpc.com/connect"
	"github.com/pkg/errors"

	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
)

// getEnvironment gets the environments.
func (ctl *controller) getEnvironment(ctx context.Context, id string) (*v1pb.EnvironmentSetting_Environment, error) {
	resp, err := ctl.settingServiceClient.GetSetting(ctx,
		connect.NewRequest(&v1pb.GetSettingRequest{
			Name: "settings/" + v1pb.Setting_ENVIRONMENT.String(),
		}))
	if err != nil {
		return nil, err
	}
	for _, environment := range resp.Msg.Value.GetEnvironment().GetEnvironments() {
		if environment.Id == id {
			return environment, nil
		}
	}

	return nil, errors.Errorf("environment %q not found", id)
}
