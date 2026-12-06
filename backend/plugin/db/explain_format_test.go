package db_test

import (
	"testing"

	omnianalysis "github.com/bytebase/omni/analysis"
	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/plugin/db"

	// Registers the drivers whose omni packages state each engine's formats.
	_ "github.com/bytebase/bytebase/backend/plugin/db/drivers"
)

func TestExplainFormat(t *testing.T) {
	tests := []struct {
		format v1pb.QueryOption_ExplainFormat
		want   omnianalysis.ExplainFormat
	}{
		{v1pb.QueryOption_EXPLAIN_FORMAT_UNSPECIFIED, omnianalysis.ExplainFormatDefault},
		{v1pb.QueryOption_TEXT, omnianalysis.ExplainFormatText},
		{v1pb.QueryOption_JSON, omnianalysis.ExplainFormatJSON},
		{v1pb.QueryOption_XML, omnianalysis.ExplainFormatXML},
		{v1pb.QueryOption_YAML, omnianalysis.ExplainFormatYAML},
	}
	for _, tc := range tests {
		require.Equalf(t, tc.want, db.ExplainFormat(tc.format), "%v", tc.format)
	}
	// A request with no option at all asks for no particular format.
	require.Equal(t, omnianalysis.ExplainFormatDefault, db.ExplainFormat((*v1pb.QueryOption)(nil).GetExplainFormat()))
}

// TestSupportedExplainFormats pins which engines are refused an explain request
// outright. An explain request skips the read-only validation an ordinary query
// gets, on the understanding that the driver turns the statement into a plan, so
// an engine whose driver would run the statement as written has to report no
// format at all.
func TestSupportedExplainFormats(t *testing.T) {
	for _, engine := range []storepb.Engine{
		storepb.Engine_REDIS,
		storepb.Engine_DYNAMODB,
		storepb.Engine_CASSANDRA,
	} {
		require.Emptyf(t, db.SupportedExplainFormats(engine), "%v", engine)
	}
	// Elasticsearch has one plan and it is its profile, which it states only
	// for a search it ran: explaining there runs the search, and the driver
	// refuses to profile anything that is not one.
	require.Equal(t,
		[]v1pb.QueryOption_ExplainFormat{v1pb.QueryOption_JSON},
		db.SupportedExplainFormats(storepb.Engine_ELASTICSEARCH))
	// Databricks plans a statement through its own SQL, so it takes the text
	// plan every engine without a reader of its own reports.
	require.Equal(t,
		[]v1pb.QueryOption_ExplainFormat{v1pb.QueryOption_TEXT},
		db.SupportedExplainFormats(storepb.Engine_DATABRICKS))
}
