package ghost

import (
	"context"
	"fmt"
	"strings"

	omnidriver "github.com/bytebase/omni/driver"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/db"
)

// SupportsEngine reports whether gh-ost can drive the engine. gh-ost needs MySQL
// replication, which only MySQL and MariaDB provide; the frontend offers the
// ghost directive for these engines only.
func SupportsEngine(engine storepb.Engine) bool {
	return engine == storepb.Engine_MYSQL || engine == storepb.Engine_MARIADB
}

// ValidateBinlogAccess returns why gh-ost cannot read the binary log as the
// driver's account, or "" when it can.
func ValidateBinlogAccess(ctx context.Context, driver db.Driver) string {
	reader, ok := db.As[omnidriver.BinlogReader](driver)
	if !ok {
		return "Validation failed: the driver cannot report binary log access"
	}
	access, err := reader.BinlogAccess(ctx)
	switch {
	case err != nil:
		return fmt.Sprintf("Validation failed: %v", err)
	case !access.Enabled:
		return "Binary logging is not enabled on this MySQL instance."
	case !access.Listable:
		return "Cannot access binary log status. Ensure the Bytebase admin user has REPLICATION CLIENT privilege."
	case !access.Granted:
		return "Database user is missing required privilege: REPLICATION SLAVE\n" +
			"Please grant REPLICATION SLAVE or an equivalent replication privilege to the Bytebase admin user."
	case strings.EqualFold(access.Format, "STATEMENT"):
		return fmt.Sprintf("Current binlog_format is %s, but gh-ost requires ROW or MIXED format.\n", access.Format) +
			"Please change it with:\n" +
			"SET GLOBAL binlog_format='ROW'"
	default:
		return ""
	}
}
