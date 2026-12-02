package advisor_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/advisor"
)

// TestTemplateAdvisorRegistrations holds every rule of the frontend's SQL review templates to a
// registered advisor (BYT-8388). An unregistered one is removed from the template, with a
// migration for the configs holding it, or implemented in omni.
func TestTemplateAdvisorRegistrations(t *testing.T) {
	type rule struct {
		Type   string `yaml:"type"`
		Engine string `yaml:"engine"`
	}
	for _, file := range []string{"sql-review.prod.yaml", "sql-review.dev.yaml", "sql-review-schema.yaml"} {
		data, err := os.ReadFile(filepath.Join("../../../frontend/src/types", file))
		require.NoError(t, err)
		var rules []rule
		if file == "sql-review-schema.yaml" {
			require.NoError(t, yaml.Unmarshal(data, &rules))
		} else {
			var template struct {
				RuleList []rule `yaml:"ruleList"`
			}
			require.NoError(t, yaml.Unmarshal(data, &template))
			rules = template.RuleList
		}
		require.NotEmpty(t, rules)
		for _, r := range rules {
			if r.Type == "" || r.Engine == "" || r.Type == "BUILTIN_STATEMENT_MAXIMUM_SQL_SIZE" {
				continue
			}
			ruleType, ok := storepb.SQLReviewRule_Type_value[strings.TrimPrefix(r.Type, "storepb.SQLReviewRule_")]
			require.True(t, ok, "%s: unknown rule type %s", file, r.Type)
			require.True(t, advisor.IsRegistered(storepb.Engine(storepb.Engine_value[r.Engine]), storepb.SQLReviewRule_Type(ruleType)), "%s: %s has no rule %s", file, r.Engine, r.Type)
		}
	}
}
