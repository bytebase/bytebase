// Package pg implements the SQL advisor rules for PostgreSQL.
package pg

import (
	pgv1review "github.com/bytebase/omni/pg/v1review"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/advisor"
	pgparser "github.com/bytebase/bytebase/backend/plugin/parser/pg"
)

func init() {
	advisor.RegisterV1(storepb.Engine_POSTGRES, pgparser.GetNode, pgv1review.Engine)
}
