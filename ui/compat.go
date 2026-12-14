// Package ui preserves the original Go import path of the NNUI frontend.
// New code can import nn/compiler/nnui directly.
package ui

import (
	"path/filepath"

	"nn/compiler/nnui"
)

type (
	StateVar = nnui.StateVar
	Prop     = nnui.Prop
	Node     = nnui.Node
	AppAST   = nnui.AppAST
)

func ParseNNUI(src string) (*AppAST, error) {
	return nnui.ParseNNUI(src)
}

func TranspileNNUI(src, stdDirFromSource string) (string, error) {
	return nnui.Transpile(src, filepath.Join(stdDirFromSource, "ui.nn"))
}
