// Package tidb implements the SQL advisor rules for TiDB.
package tidb

import (
	tidbv1review "github.com/bytebase/omni/tidb/v1review"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/advisor"
	tidbparser "github.com/bytebase/bytebase/backend/plugin/parser/tidb"
)

func init() {
	advisor.RegisterV1(storepb.Engine_TIDB, tidbparser.GetNode, tidbv1review.Engine)
}
