package compiler

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStandardLibraryNativeDependencies(t *testing.T) {
	std, err := filepath.Abs("../std")
	if err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		module string
		cfiles string
	}{
		{module: "gfx/particles.nn"},
		{module: "gfx/sprites.nn"},
		{module: "gfx/image/ppm.nn"},
		{module: "gfx/image/decode.nn", cfiles: "gfx/image/wic.c"},
		{module: "input/codes.nn"},
		{module: "time.nn", cfiles: "time/win32.c"},
		{module: "audio.nn", cfiles: "audio/win32.c"},
		{module: "ui/controls.nn", cfiles: "time/win32.c, window/win32.c"},
		{module: "ui/charts.nn", cfiles: "time/win32.c, window/win32.c"},
		{module: "ui.nn", cfiles: "time/win32.c, window/win32.c, gfx/image/wic.c, audio/win32.c"},
	}
	for _, tt := range tests {
		t.Run(tt.module, func(t *testing.T) {
			program, err := LoadProgram(filepath.Join(std, tt.module))
			if err != nil {
				t.Fatal(err)
			}
			var cfiles []string
			for _, path := range program.CFiles {
				if _, err := os.Stat(path); err != nil {
					t.Fatal(err)
				}
				relative, err := filepath.Rel(std, path)
				if err != nil {
					t.Fatal(err)
				}
				cfiles = append(cfiles, filepath.ToSlash(relative))
			}
			if got := strings.Join(cfiles, ", "); got != tt.cfiles {
				t.Errorf("native sources = %q, want %q", got, tt.cfiles)
			}
		})
	}
}

func TestStandardLibraryCapabilityBoundaries(t *testing.T) {
	tests := []struct {
		module  string
		present string
		absent  string
	}{
		{module: "math/matrix.nn", present: "MatMul", absent: "MatSigmoid"},
		{module: "math/autodiff.nn", present: "Backward", absent: "SGDStep"},
		{module: "math/optimization/sgd.nn", present: "SGDStep", absent: "Backward"},
		{module: "math/optimization.nn", present: "AdamStep", absent: "Backward"},
		{module: "dl/autograd.nn", present: "SGDStep", absent: "AdamStep"},
		{module: "ui/controls.nn", present: "UiButton", absent: "UiBarChart"},
		{module: "ui/charts.nn", present: "UiLineChart", absent: "UiTextInput"},
		{module: "text/line_buffer.nn", present: "EditorLineCreate", absent: "UiCreate"},
	}
	for _, tt := range tests {
		t.Run(tt.module, func(t *testing.T) {
			program, err := LoadProgram(filepath.Join("../std", tt.module))
			if err != nil {
				t.Fatal(err)
			}
			functions := make(map[string]bool)
			for _, function := range program.Funcs {
				functions[function.Name] = true
			}
			if !functions[tt.present] {
				t.Errorf("missing %s", tt.present)
			}
			if functions[tt.absent] {
				t.Errorf("unexpected transitive dependency on %s", tt.absent)
			}
		})
	}
}
