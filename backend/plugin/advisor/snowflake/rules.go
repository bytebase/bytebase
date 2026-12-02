// Package snowflake implements the SQL advisor rules for Snowflake.
package snowflake

import (
	snowflakev1review "github.com/bytebase/omni/snowflake/v1review"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/advisor"
	snowsqlparser "github.com/bytebase/bytebase/backend/plugin/parser/snowflake"
)

func init() {
	advisor.RegisterV1(storepb.Engine_SNOWFLAKE, snowsqlparser.GetNode, snowflakev1review.Engine)
}
