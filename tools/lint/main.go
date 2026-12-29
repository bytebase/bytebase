package main

import (
	"github.com/golangci/rowserrcheck/passes/rowserr"
	"github.com/gostaticanalysis/nilerr"
	"github.com/nishanths/exhaustive/passes/exhaustive"
	sqlclosecheck "github.com/ryanrolds/sqlclosecheck/pkg/analyzer"
	"github.com/timakin/bodyclose/passes/bodyclose"
	"golang.org/x/tools/go/analysis/passes/nilness"
	"golang.org/x/tools/go/analysis/passes/unusedwrite"
	"golang.org/x/tools/go/analysis/unitchecker"
)

func main() {
	unitchecker.Main(
		bodyclose.Analyzer,
		errcheckAnalyzer,
		exhaustive.Analyzer,
		forbidigoAnalyzer,
		nilerr.Analyzer,
		nilness.Analyzer,
		rowserr.NewAnalyzer(),
		sqlclosecheck.NewAnalyzer(),
		unusedwrite.Analyzer,
	)
}
