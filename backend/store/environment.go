package store

import (
	"context"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
)

func (s *Store) GetEnvironmentByID(ctx context.Context, workspaceID string, id string) (*storepb.EnvironmentSetting_Environment, error) {
	environments, err := s.GetEnvironment(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	for _, environment := range environments.GetEnvironments() {
		if environment.Id == id {
			return environment, nil
		}
	}
	return nil, nil
}
