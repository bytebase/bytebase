// Package oceanbase implements the SQL advisor rules for OceanBase.
package oceanbase

import (
	oceanbasev1review "github.com/bytebase/omni/oceanbase/v1review"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/advisor"
	oceanbaseparser "github.com/bytebase/bytebase/backend/plugin/parser/oceanbase"
)

func init() {
	advisor.RegisterV1(storepb.Engine_OCEANBASE, oceanbaseparser.GetNode, oceanbasev1review.Engine)
}
