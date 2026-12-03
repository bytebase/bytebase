package reviewrun

import (
	"context"
	"slices"

	mariadbreview "github.com/bytebase/omni/mariadb/review"
	mssqlreview "github.com/bytebase/omni/mssql/review"
	mysqlreview "github.com/bytebase/omni/mysql/review"
	oceanbasereview "github.com/bytebase/omni/oceanbase/review"
	oraclereview "github.com/bytebase/omni/oracle/review"
	pgreview "github.com/bytebase/omni/pg/review"
	"github.com/bytebase/omni/review"
	snowflakereview "github.com/bytebase/omni/snowflake/review"
	tidbreview "github.com/bytebase/omni/tidb/review"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
)

// engineReview is an engine's omni Review entry point and the rules it
// evaluates. Review evaluates no other rule, whatever the policy turns on, so
// the AI review checks such a rule itself.
type engineReview struct {
	review review.ReviewFunc
	rules  []review.Rule
}

// engineReviews maps an engine to its omni review. An engine absent here has
// no standard rule review: a run skips its targets, and the plan checks keep
// V1's statement advice for it.
var engineReviews = map[storepb.Engine]engineReview{
	storepb.Engine_POSTGRES:  {pgreview.Review, pgreview.Rules},
	storepb.Engine_MYSQL:     {mysqlreview.Review, mysqlreview.Rules},
	storepb.Engine_OCEANBASE: {oceanbasereview.ReviewOceanBase, oceanbasereview.Rules},
	storepb.Engine_MARIADB:   {mariadbreview.Review, mariadbreview.Rules},
	storepb.Engine_TIDB:      {tidbreview.Review, tidbreview.Rules},
	storepb.Engine_MSSQL:     {mssqlreview.Review, mssqlreview.Rules},
	storepb.Engine_ORACLE:    {oraclereview.Review, oraclereview.Rules},
	storepb.Engine_SNOWFLAKE: {snowflakereview.Review, snowflakereview.Rules},
}

// ReviewsEngine reports whether the standard rule review covers the engine.
func ReviewsEngine(engine storepb.Engine) bool {
	_, ok := engineReviews[engine]
	return ok
}

// reviewsRule reports whether the standard rule review evaluates the rule on
// the engine.
func reviewsRule(engine storepb.Engine, rule storepb.ReviewRuleType) bool {
	return slices.Contains(engineReviews[engine].rules, review.Rule(rule.String()))
}

// statementBodies returns the body of each statement of sql as the standard
// rule review reads it, or false for an engine it does not cover. omni gives
// the bodies only with a review, and a review with no rules splits and parses
// and nothing more.
func statementBodies(ctx context.Context, engine storepb.Engine, sql string) ([]review.Range, bool) {
	e, ok := engineReviews[engine]
	if !ok {
		return nil, false
	}
	result, err := e.review(ctx, sql, review.Options{Rules: []review.Rule{}}, nil)
	if err != nil {
		return nil, false
	}
	return result.Bodies, true
}
