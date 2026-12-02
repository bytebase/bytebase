// Package mysql implements the SQL advisor rules for MySQL.
package mysql

import (
	mysqlv1review "github.com/bytebase/omni/mysql/v1review"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/advisor"
	mysqlparser "github.com/bytebase/bytebase/backend/plugin/parser/mysql"
)

func init() {
	advisor.RegisterV1(storepb.Engine_MYSQL, mysqlparser.GetNode, mysqlv1review.Engine)
}
