package main

import (
	"go/ast"
	"go/token"
	"strings"

	"github.com/gostaticanalysis/comment"
	"github.com/gostaticanalysis/comment/passes/commentmap"
	"github.com/kisielk/errcheck/errcheck"
	"golang.org/x/tools/go/analysis"
)

// errcheckAnalyzer wraps kisielk/errcheck to skip generated files,
// Close/Flush cleanup idioms, and //lint:ignore errcheck directives.
var errcheckAnalyzer = &analysis.Analyzer{
	Name:     errcheck.Analyzer.Name,
	Doc:      errcheck.Analyzer.Doc,
	Flags:    errcheck.Analyzer.Flags,
	Run:      runErrcheck,
	Requires: []*analysis.Analyzer{commentmap.Analyzer},
}

func runErrcheck(pass *analysis.Pass) (any, error) {
	cmaps := pass.ResultOf[commentmap.Analyzer].(comment.Maps)

	fileByName := make(map[string]*token.File, len(pass.Files))
	generated := make(map[string]bool, len(pass.Files))
	for _, f := range pass.Files {
		tf := pass.Fset.File(f.Pos())
		fileByName[tf.Name()] = tf
		generated[tf.Name()] = ast.IsGenerated(f)
	}

	subPass := *pass
	subPass.Report = func(analysis.Diagnostic) {}
	raw, err := errcheck.Analyzer.Run(&subPass)
	if err != nil {
		return nil, err
	}
	res, ok := raw.(errcheck.Result)
	if !ok {
		return nil, nil
	}

	for _, u := range res.UncheckedErrors {
		if generated[u.Pos.Filename] {
			continue
		}
		if isExcludedErrcheckMethod(u) {
			continue
		}
		tf := fileByName[u.Pos.Filename]
		if tf == nil {
			continue
		}
		pos := tf.Pos(u.Pos.Offset)
		if cmaps.IgnorePosLine(pass.Fset, pos, "errcheck") {
			continue
		}
		name := u.FuncName
		if name == "" {
			name = u.SelectorName
		}
		if name != "" {
			pass.Reportf(pos, "Error return value of `%s` is not checked", name)
		} else {
			pass.Reportf(pos, "unchecked error")
		}
	}
	return nil, nil
}

func isExcludedErrcheckMethod(u errcheck.UncheckedError) bool {
	return u.SelectorName == "Close" ||
		u.SelectorName == "Flush" ||
		strings.HasSuffix(u.FuncName, ".Close") ||
		strings.HasSuffix(u.FuncName, ".Flush")
}
