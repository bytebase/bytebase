// Package mariadb implements the SQL advisor rules for MariaDB.
package mariadb

import (
	mariadbv1review "github.com/bytebase/omni/mariadb/v1review"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/advisor"
	mariadbparser "github.com/bytebase/bytebase/backend/plugin/parser/mariadb"
)

func init() {
	advisor.RegisterV1(storepb.Engine_MARIADB, mariadbparser.GetNode, mariadbv1review.Engine)
}
