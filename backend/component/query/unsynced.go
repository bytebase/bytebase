package query

import (
	"context"
	"fmt"
	"regexp"
	"strconv"

	"github.com/bytebase/bytebase/backend/common"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/store"
)

// omniNotSynced is how omni's analysis reports a database whose schema it was
// not given, on the engines that cannot resolve a statement without it. omni
// has no error type for it.
var omniNotSynced = regexp.MustCompile(`database metadata for database ("(?:[^"\\]|\\.)*") not found \(database not synced\)$`)

type unsyncedDatabaseError struct {
	message string
}

func (e *unsyncedDatabaseError) Error() string { return e.message }

// UnsyncedDatabaseError tells a user why SQL cannot run on a database Bytebase
// holds no schema of, and what to do. Bytebase does not record that a sync is
// running, so the first message covers one that was lost too. The place, such as
// " in the Bytebase console", says where to sync for a caller that cannot.
func UnsyncedDatabaseError(database *store.DatabaseMessage, place string) error {
	if database.Metadata.GetSyncStatus() == storepb.SyncStatus_SYNC_STATUS_FAILED {
		return &unsyncedDatabaseError{message: fmt.Sprintf("Bytebase could not sync database %q, so it cannot run SQL on it. "+
			"The database page shows the error. Fix it, sync the database%s, and try again.", database.DatabaseName, place)}
	}
	return &unsyncedDatabaseError{message: fmt.Sprintf("Bytebase has not finished the first sync of database %q, so it cannot run SQL on it yet. "+
		"Try again in a moment. If it still fails, sync the database%s and try again.", database.DatabaseName, place)}
}

// explainUnsynced replaces omni's not-synced error with UnsyncedDatabaseError
// and returns any other error as it is.
func explainUnsynced(ctx context.Context, stores *store.Store, database *store.DatabaseMessage, spanErr error) error {
	match := omniNotSynced.FindStringSubmatch(spanErr.Error())
	if match == nil {
		return spanErr
	}
	name, err := strconv.Unquote(match[1])
	if err != nil {
		return spanErr
	}
	if name == database.DatabaseName {
		return UnsyncedDatabaseError(database, "")
	}
	other, err := stores.GetDatabase(ctx, &store.FindDatabaseMessage{
		Workspace:    common.GetWorkspaceIDFromContext(ctx),
		InstanceID:   &database.InstanceID,
		DatabaseName: &name,
	})
	if err != nil || other == nil {
		return spanErr
	}
	return UnsyncedDatabaseError(other, "")
}
