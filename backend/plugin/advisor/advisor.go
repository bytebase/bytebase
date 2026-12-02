// Package advisor defines the interface for analyzing sql statements.
// The advisor could be syntax checker, index suggestion etc.
package advisor

import (
	"context"
	"log/slog"

	metadatapb "github.com/bytebase/omni/metadata"
	"github.com/pkg/errors"

	"github.com/bytebase/bytebase/backend/common/log"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/db"
	"github.com/bytebase/bytebase/backend/plugin/parser/base"
	"github.com/bytebase/bytebase/backend/store/model"
)

// NewStatusBySQLReviewRuleLevel returns status by SQLReviewRuleLevel.
func NewStatusBySQLReviewRuleLevel(level storepb.SQLReviewRule_Level) (storepb.Advice_Status, error) {
	switch level {
	case storepb.SQLReviewRule_ERROR:
		return storepb.Advice_ERROR, nil
	case storepb.SQLReviewRule_WARNING:
		return storepb.Advice_WARNING, nil
	default:
		return storepb.Advice_STATUS_UNSPECIFIED, errors.Errorf("unexpected rule level type: %s", level)
	}
}

// Context is the context for advisor.
type Context struct {
	DBSchema              *metadatapb.DatabaseSchemaMetadata
	EnablePriorBackup     bool
	EnableGhost           bool
	ListDatabaseNamesFunc base.ListDatabaseNamesFunc
	InstanceID            string
	IsObjectCaseSensitive bool

	// SQL review rule special fields.
	Rule             *storepb.SQLReviewRule
	OriginalMetadata *model.DatabaseMetadata
	FinalMetadata    *model.DatabaseMetadata
	// Prober runs the live probes the rules need. Nil means the review has no
	// live connection; a rule that needs one reports that it was not checked
	// (omni's v1review.UnsupportedError) rather than returning no advice.
	Prober db.Prober
	// ParsedStatements contains complete per-statement info including text.
	ParsedStatements []base.ParsedStatement

	// CurrentDatabase is the current database.
	CurrentDatabase string
	// StatementsTotalSize is the total size of all statements in bytes.
	// Used for size limit checks without needing the full statement text.
	StatementsTotalSize int
	// TenantMode indicates whether to use database owner role for PostgreSQL tenant mode.
	// The probe's role switch belongs to the driver, which reads its own connection
	// context, so a caller that opens the driver for a review must pass this same value to
	// it (db.ConnectionContext.TenantMode); this field only decides whether a rule probes
	// as the owner or trusts the synced schema's owner.
	TenantMode bool

	// SQL review level fields.
	DBType      storepb.Engine
	SessionUser string

	// Used for test only.
	NoAppendBuiltin bool

	// memo holds the statements v1Statements extracted, for the rules of one
	// SQLReviewCheck, which run in sequence. Nil memoizes nothing.
	memo *any
}

// Func is a rule's check.
type Func func(ctx context.Context, checkCtx Context) ([]*storepb.Advice, error)

// advisors holds each engine's rules, set on init.
var advisors = make(map[storepb.Engine]map[storepb.SQLReviewRule_Type]Func)

// IsRegistered reports whether an advisor is registered for dbType and ruleType.
func IsRegistered(dbType storepb.Engine, ruleType storepb.SQLReviewRule_Type) bool {
	return advisors[dbType][ruleType] != nil
}

// Check runs the advisor and returns the advices.
func Check(ctx context.Context, dbType storepb.Engine, ruleType storepb.SQLReviewRule_Type, checkCtx Context) (adviceList []*storepb.Advice, err error) {
	defer func() {
		if panicErr := recover(); panicErr != nil {
			panicErr, ok := panicErr.(error)
			if !ok {
				panicErr = errors.Errorf("%v", panicErr)
			}
			err = errors.Errorf("advisor check PANIC RECOVER, type: %v, err: %v", ruleType, panicErr)

			slog.Error("advisor check PANIC RECOVER", log.BBError(panicErr), log.BBStack("panic-stack"))
		}
	}()

	dbAdvisors, ok := advisors[dbType]
	if !ok {
		return nil, errors.Errorf("advisor: unknown db advisor type %v", dbType)
	}

	f, ok := dbAdvisors[ruleType]
	if !ok {
		return nil, errors.Errorf("advisor: unknown advisor %v for %v", ruleType, dbType)
	}

	return f(ctx, checkCtx)
}
