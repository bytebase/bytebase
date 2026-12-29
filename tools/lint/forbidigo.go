package main

import (
	"go/ast"
	"go/types"

	"github.com/gostaticanalysis/comment"
	"github.com/gostaticanalysis/comment/passes/commentmap"
	"golang.org/x/tools/go/analysis"
	"golang.org/x/tools/go/analysis/passes/inspect"
	"golang.org/x/tools/go/ast/inspector"
)

type forbiddenTarget struct {
	pkgPath string
	name    string
	msg     string
}

var forbiddenTargets = []forbiddenTarget{
	{pkgPath: "fmt", name: "Errorf", msg: "use of `fmt.Errorf` forbidden; Please use errors.Wrap|Wrapf|Errorf instead"},
	{pkgPath: "io/ioutil", name: "ReadDir", msg: "use of `ioutil.ReadDir` forbidden; Please use os.ReadDir instead"},
	{pkgPath: "google.golang.org/protobuf/encoding/protojson", name: "Unmarshal", msg: "use of `protojson.Unmarshal` forbidden; Please use ProtojsonUnmarshaler instead"},
	{pkgPath: "google.golang.org/protobuf/encoding/protojson", name: "UnmarshalOptions", msg: "use of `protojson.UnmarshalOptions` forbidden; Please use ProtojsonUnmarshaler instead"},
	{pkgPath: "sort", name: "Slice", msg: "use of `sort.Slice` forbidden; Please use slices.SortFunc instead"},
	{pkgPath: "sort", name: "SliceStable", msg: "use of `sort.SliceStable` forbidden; Please use slices.SortStableFunc instead"},
	{pkgPath: "sort", name: "SliceIsSorted", msg: "use of `sort.SliceIsSorted` forbidden; Please use slices.IsSortedFunc instead"},
	{pkgPath: "sort", name: "Strings", msg: "use of `sort.Strings` forbidden; Please use slices.Sort instead"},
	{pkgPath: "sort", name: "Ints", msg: "use of `sort.Ints` forbidden; Please use slices.Sort instead"},
}

var forbidigoAnalyzer = &analysis.Analyzer{
	Name: "forbidigo",
	Doc:  "forbids specific package-level identifiers configured for Bytebase",
	Run:  runForbidigo,
	Requires: []*analysis.Analyzer{
		inspect.Analyzer,
		commentmap.Analyzer,
	},
}

func runForbidigo(pass *analysis.Pass) (any, error) {
	insp := pass.ResultOf[inspect.Analyzer].(*inspector.Inspector)
	cmaps := pass.ResultOf[commentmap.Analyzer].(comment.Maps)

	generated := make(map[*ast.File]bool, len(pass.Files))
	for _, f := range pass.Files {
		if ast.IsGenerated(f) {
			generated[f] = true
		}
	}

	nodeFilter := []ast.Node{(*ast.SelectorExpr)(nil)}
	insp.WithStack(nodeFilter, func(n ast.Node, push bool, stack []ast.Node) bool {
		if !push {
			return false
		}
		if len(stack) > 0 {
			if f, ok := stack[0].(*ast.File); ok && generated[f] {
				return false
			}
		}
		sel := n.(*ast.SelectorExpr)
		obj := pass.TypesInfo.Uses[sel.Sel]
		if obj == nil || obj.Pkg() == nil {
			return true
		}
		// Only match package-level symbols (package.Ident), not methods on values.
		if _, ok := obj.(*types.Func); ok && obj.(*types.Func).Type().(*types.Signature).Recv() != nil {
			return true
		}
		pkgPath := obj.Pkg().Path()
		name := obj.Name()
		for _, target := range forbiddenTargets {
			if pkgPath != target.pkgPath || name != target.name {
				continue
			}
			if isIgnored(pass, cmaps, stack, sel) {
				break
			}
			pass.Reportf(sel.Pos(), "%s", target.msg)
			break
		}
		return true
	})

	return nil, nil
}

func isIgnored(pass *analysis.Pass, cmaps comment.Maps, stack []ast.Node, sel *ast.SelectorExpr) bool {
	if cmaps.IgnorePosLine(pass.Fset, sel.Pos(), "forbidigo") {
		return true
	}
	for i := len(stack) - 1; i >= 0; i-- {
		if cmaps.Ignore(stack[i], "forbidigo") {
			return true
		}
	}
	return false
}
