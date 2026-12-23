package db

import (
	omnianalysis "github.com/bytebase/omni/analysis"

	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
)

// ExplainFormat maps the plan format a caller asked for onto the format omni's
// Explainer takes.
func ExplainFormat(format v1pb.QueryOption_ExplainFormat) omnianalysis.ExplainFormat {
	switch format {
	case v1pb.QueryOption_TEXT:
		return omnianalysis.ExplainFormatText
	case v1pb.QueryOption_JSON:
		return omnianalysis.ExplainFormatJSON
	case v1pb.QueryOption_XML:
		return omnianalysis.ExplainFormatXML
	case v1pb.QueryOption_YAML:
		return omnianalysis.ExplainFormatYAML
	default:
		return omnianalysis.ExplainFormatDefault
	}
}
