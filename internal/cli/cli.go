package cli

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"nn/compiler"
	"nn/compiler/nnui"
)

func printUsage() {
	fmt.Println("nnc - nn language AOT compiler")
	fmt.Println("Usage:")
	fmt.Println("  nnc build <file.nn|file.nnui> [-o <out.exe>] [--emit-c] [--emit-nn] [--release] [--run]")
	fmt.Println("  nnc run <file.nn|file.nnui> [--release]")
}

// Run executes an nnc command and returns its process exit code.
func Run(args []string) int {
	if len(args) < 2 {
		printUsage()
		return 1
	}

	cmd := args[0]
	if cmd != "build" && cmd != "run" {
		printUsage()
		return 1
	}

	srcPath := args[1]
	outPath := ""
	emitC := false
	emitNN := false
	release := false
	runAfter := cmd == "run"

	for i := 2; i < len(args); i++ {
		arg := args[i]
		switch arg {
		case "-o":
			if i+1 < len(args) {
				outPath = args[i+1]
				i++
			}
		case "--emit-c":
			emitC = true
		case "--emit-nn":
			emitNN = true
		case "--release":
			release = true
		case "--run":
			runAfter = true
		default:
			fmt.Fprintf(os.Stderr, "Unknown option: %s\n", arg)
			return 1
		}
	}

	if outPath == "" {
		base := strings.TrimSuffix(srcPath, filepath.Ext(srcPath))
		outPath = base + ".exe"
	}

	tStart := time.Now()
	actualSrc := srcPath
	if strings.EqualFold(filepath.Ext(srcPath), ".nnui") {
		rawUI, err := os.ReadFile(srcPath)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Failed to read .nnui file: %v\n", err)
			return 1
		}
		absSrc, _ := filepath.Abs(srcPath)
		srcDir := filepath.Dir(absSrc)
		exePath, _ := os.Executable()
		stdAbs := filepath.Join(filepath.Dir(exePath), "std")
		if _, err := os.Stat(stdAbs); err != nil {
			cwd, _ := os.Getwd()
			stdAbs = filepath.Join(cwd, "std")
		}
		relStd, err := filepath.Rel(srcDir, stdAbs)
		if err != nil {
			relStd = stdAbs
		}
		nnCode, err := nnui.TranspileNNUI(string(rawUI), relStd)
		if err != nil {
			fmt.Fprintf(os.Stderr, "NNUI parse error: %v\n", err)
			return 1
		}
		nnPath := strings.TrimSuffix(absSrc, filepath.Ext(absSrc)) + ".generated.nn"
		if err := os.WriteFile(nnPath, []byte(nnCode), 0644); err != nil {
			fmt.Fprintf(os.Stderr, "Failed to write generated .nn file: %v\n", err)
			return 1
		}
		if !emitNN {
			defer os.Remove(nnPath)
		}
		actualSrc = nnPath
	}

	prog, err := compiler.LoadProgram(actualSrc)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Compile error: %v\n", err)
		return 1
	}

	checker := compiler.NewChecker(prog)
	if err := checker.Check(); err != nil {
		fmt.Fprintf(os.Stderr, "Type error: %v\n", err)
		return 1
	}

	cg := compiler.NewCodegen(prog, checker)
	cCode := cg.Generate()
	tTranspile := time.Since(tStart)

	cPath := strings.TrimSuffix(outPath, filepath.Ext(outPath)) + ".nn.c"
	if err := os.WriteFile(cPath, []byte(cCode), 0644); err != nil {
		fmt.Fprintf(os.Stderr, "Failed to write C file: %v\n", err)
		return 1
	}
	if !emitC {
		defer os.Remove(cPath)
	}

	tGccStart := time.Now()
	gccArgs := []string{"-std=c11", cPath}
	seenC := make(map[string]bool)
	for _, cf := range prog.CFiles {
		if !seenC[cf] {
			seenC[cf] = true
			gccArgs = append(gccArgs, cf)
		}
	}
	gccArgs = append(gccArgs, "-o", outPath, "-lm")
	seenLib := map[string]bool{"m": true}
	for _, lib := range prog.Links {
		if !seenLib[lib] {
			seenLib[lib] = true
			gccArgs = append(gccArgs, "-l"+lib)
		}
	}
	if release {
		gccArgs = append([]string{"-O3", "-march=native", "-DNDEBUG"}, gccArgs...)
	} else {
		gccArgs = append([]string{"-O0"}, gccArgs...)
	}
	gccCmd := exec.Command("gcc", gccArgs...)
	gccOut, err := gccCmd.CombinedOutput()
	tGcc := time.Since(tGccStart)
	if err != nil {
		fmt.Fprintf(os.Stderr, "GCC error:\n%s\n%v\n", string(gccOut), err)
		return 1
	}

	total := time.Since(tStart)
	fmt.Printf("[nnc] Built %s in %v (frontend: %v, gcc AOT: %v)\n",
		outPath, total.Round(time.Millisecond), tTranspile.Round(time.Microsecond), tGcc.Round(time.Millisecond))

	if runAfter {
		runCmd := exec.Command(outPath)
		runCmd.Stdout = os.Stdout
		runCmd.Stderr = os.Stderr
		runCmd.Stdin = os.Stdin
		if err := runCmd.Run(); err != nil {
			if exitErr, ok := err.(*exec.ExitError); ok {
				return exitErr.ExitCode()
			}
			fmt.Fprintf(os.Stderr, "Run error: %v\n", err)
			return 1
		}
	}
	return 0
}
