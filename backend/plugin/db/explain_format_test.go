package db_test

import (
	"testing"

	omnianalysis "github.com/bytebase/omni/analysis"
	"github.com/stretchr/testify/require"

	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/plugin/db"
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
