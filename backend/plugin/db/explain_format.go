package db

import (
	omnianalysis "github.com/bytebase/omni/analysis"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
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

// SupportedExplainFormats lists the formats an engine's explain path accepts, as
// its omni driver states them. An engine with none is refused an explain
// request outright, since its driver would run the statement as written.
func SupportedExplainFormats(engine storepb.Engine) []v1pb.QueryOption_ExplainFormat {
	driversMu.RLock()
	f, ok := drivers[engine]
	driversMu.RUnlock()
	if !ok {
		return nil
	}
	lister, ok := f().(interface{ ExplainFormats() []string })
	if !ok {
		return nil
	}
	var formats []v1pb.QueryOption_ExplainFormat
	for _, name := range lister.ExplainFormats() {
		if format, ok := v1pb.QueryOption_ExplainFormat_value[name]; ok {
			formats = append(formats, v1pb.QueryOption_ExplainFormat(format))
		}
	}
	return formats
}
