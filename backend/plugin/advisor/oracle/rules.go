// Package oracle implements the SQL advisor rules for Oracle.
package oracle

import (
	oraclev1review "github.com/bytebase/omni/oracle/v1review"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/advisor"
	oracleparser "github.com/bytebase/bytebase/backend/plugin/parser/oracle"
)

func init() {
	advisor.RegisterV1(storepb.Engine_ORACLE, oracleparser.GetNode, oraclev1review.Engine)
}
