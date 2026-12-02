// Package redshift implements the SQL advisor rules for Redshift.
package redshift

import (
	redshiftv1review "github.com/bytebase/omni/redshift/v1review"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/advisor"
	parserredshift "github.com/bytebase/bytebase/backend/plugin/parser/redshift"
)

func init() {
	advisor.RegisterV1(storepb.Engine_REDSHIFT, parserredshift.GetNode, redshiftv1review.Engine)
}
