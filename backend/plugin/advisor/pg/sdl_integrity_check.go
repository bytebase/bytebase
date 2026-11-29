package pg

import (
	pganalysis "github.com/bytebase/omni/pg/analysis"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/advisor/code"
)

// CheckSDLIntegrity performs comprehensive integrity checks across SDL files.
// The judgment and messages are omni's pganalysis.CheckSDLIntegrity.
//
// Parameters:
//   - files: map[filePath]sqlContent - All SDL files to check together.
//     For single-file checking, use a map with one entry.
//
// Returns:
//   - map[filePath][]*storepb.Advice - Per-file advice list
//   - error - Parse or system errors
func CheckSDLIntegrity(files map[string]string) (map[string][]*storepb.Advice, error) {
	sdlFiles := make([]pganalysis.SDLFile, 0, len(files))
	for path, text := range files {
		sdlFiles = append(sdlFiles, pganalysis.SDLFile{Path: path, Text: text})
	}

	results := make(map[string][]*storepb.Advice)
	for path, findings := range pganalysis.CheckSDLIntegrity(sdlFiles) {
		advices := make([]*storepb.Advice, 0, len(findings))
		for _, f := range findings {
			advices = append(advices, sdlAdvice(sdlIntegrityCode(f.Code), f))
		}
		results[path] = advices
	}
	return results, nil
}

// checkSingleStatement is a helper for backward compatibility with single-statement checks.
// It wraps the statement in a single-file map and extracts the results.
func checkSingleStatement(statement string) ([]*storepb.Advice, error) {
	const defaultFileName = "statement.sql"
	results, err := CheckSDLIntegrity(map[string]string{
		defaultFileName: statement,
	})
	if err != nil {
		return nil, err
	}
	return results[defaultFileName], nil
}

func sdlIntegrityCode(c pganalysis.SDLCode) code.Code {
	switch c {
	case pganalysis.SDLSyntaxError:
		return code.StatementSyntaxError
	case pganalysis.SDLDuplicateTable, pganalysis.SDLDuplicateTableAcrossFiles, pganalysis.SDLDuplicateViewAcrossFiles:
		return code.SDLDuplicateTableName
	case pganalysis.SDLDuplicateColumn:
		return code.SDLDuplicateColumnName
	case pganalysis.SDLDuplicateConstraint, pganalysis.SDLDuplicateConstraintAcrossFiles:
		return code.SDLDuplicateConstraintName
	case pganalysis.SDLDuplicateIndex, pganalysis.SDLDuplicateIndexAcrossFiles:
		return code.SDLDuplicateIndexName
	case pganalysis.SDLMultiplePrimaryKeys:
		return code.SDLMultiplePrimaryKey
	case pganalysis.SDLForeignKeyTableNotFound:
		return code.SDLForeignKeyTableNotFound
	case pganalysis.SDLForeignKeyColumnNotFound:
		return code.SDLForeignKeyColumnNotFound
	case pganalysis.SDLViewDependencyNotFound:
		return code.SDLViewDependencyNotFound
	default:
		return code.Ok
	}
}
