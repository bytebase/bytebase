package pg

import (
	"errors"

	pganalysis "github.com/bytebase/omni/pg/analysis"

	"github.com/bytebase/bytebase/backend/plugin/advisor/code"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
)

// CheckSDLStyle performs SDL style/convention checks on PostgreSQL declarative schema files.
// The judgment and messages are omni's pganalysis.CheckSDLStyle.
//
// For integrity checks (foreign key validation, duplicate detection, etc.), use CheckSDLIntegrity from sdl_integrity_check.go.
func CheckSDLStyle(statement string) ([]*storepb.Advice, error) {
	findings := pganalysis.CheckSDLStyle(statement)
	if len(findings) == 1 && findings[0].Code == pganalysis.SDLSyntaxError {
		return nil, errors.New(findings[0].Detail)
	}

	var adviceList []*storepb.Advice
	for _, f := range findings {
		adviceList = append(adviceList, sdlAdvice(sdlStyleCode(f.Code), f))
	}
	return adviceList, nil
}

func sdlStyleCode(c pganalysis.SDLCode) code.Code {
	switch c {
	case pganalysis.SDLColumnConstraint:
		return code.SDLDisallowColumnConstraint
	case pganalysis.SDLUnnamedConstraint:
		return code.SDLRequireConstraintName
	case pganalysis.SDLUnnamedIndex:
		return code.SDLRequireIndexName
	default:
		return code.SDLRequireSchemaName
	}
}

// sdlAdvice is the advice for an omni SDL finding; a finding on line 0 has no position.
func sdlAdvice(c code.Code, f pganalysis.SDLFinding) *storepb.Advice {
	advice := &storepb.Advice{
		Status:  storepb.Advice_ERROR,
		Code:    c.Int32(),
		Title:   f.Title,
		Content: f.Content,
	}
	if f.Line > 0 {
		advice.StartPosition = &storepb.Position{Line: int32(f.Line)}
	}
	return advice
}
