package advisor

import (
	"context"
	"log/slog"
	"slices"

	"github.com/bytebase/bytebase/backend/common/log"
)

// databaseExists reports whether the reviewed instance has database.
func databaseExists(ctx context.Context, checkCtx Context, database string) bool {
	if checkCtx.ListDatabaseNamesFunc == nil {
		return false
	}

	names, err := checkCtx.ListDatabaseNamesFunc(ctx, checkCtx.InstanceID)
	if err != nil {
		slog.Debug("failed to list databases", slog.String("instance", checkCtx.InstanceID), log.BBError(err))
		return false
	}

	return slices.Contains(names, database)
}
