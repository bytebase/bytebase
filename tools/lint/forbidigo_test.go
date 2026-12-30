package main

import (
	"testing"

	"golang.org/x/tools/go/analysis/analysistest"
)

func TestForbidigo(t *testing.T) {
	testdata := analysistest.TestData()
	analysistest.Run(t, testdata, forbidigoAnalyzer, "a")
}
