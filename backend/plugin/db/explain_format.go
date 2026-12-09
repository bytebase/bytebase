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

// ExplainFormatProto is the API's name for format, the inverse of ExplainFormat.
func ExplainFormatProto(format omnianalysis.ExplainFormat) v1pb.QueryOption_ExplainFormat {
	switch format {
	case omnianalysis.ExplainFormatText:
		return v1pb.QueryOption_TEXT
	case omnianalysis.ExplainFormatJSON:
		return v1pb.QueryOption_JSON
	case omnianalysis.ExplainFormatXML:
		return v1pb.QueryOption_XML
	case omnianalysis.ExplainFormatYAML:
		return v1pb.QueryOption_YAML
	default:
		return v1pb.QueryOption_EXPLAIN_FORMAT_UNSPECIFIED
	}
}
