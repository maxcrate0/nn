package compiler

import (
	"fmt"
	"os"
	"path/filepath"
)

type sourceFile struct {
	path    string
	program *Program
	names   map[moduleName]moduleSymbol
	aliases map[string]*sourceFile
	legacy  []*sourceFile
	active  bool
}

type sourceLoader struct {
	files       map[string]*sourceFile
	order       []*sourceFile
	stack       []*sourceFile
	identifiers map[string]bool
}

// LoadProgram parses an entry file and merges its imports in dependency order.
func LoadProgram(entryPath string) (*Program, error) {
	path, err := filepath.Abs(entryPath)
	if err != nil {
		return nil, err
	}
	loader := &sourceLoader{files: make(map[string]*sourceFile), identifiers: make(map[string]bool)}
	entry, err := loader.read(path)
	if err != nil {
		return nil, err
	}
	if err := loader.visit(entry); err != nil {
		return nil, err
	}
	if err := loader.resolveModules(entry); err != nil {
		return nil, err
	}
	program := &Program{Module: entry.program.Module}
	for _, file := range loader.order {
		mergeSource(program, file)
	}
	return program, nil
}

func (l *sourceLoader) read(path string) (*sourceFile, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	if file := l.files[abs]; file != nil {
		return file, nil
	}

	data, err := os.ReadFile(abs)
	if err != nil {
		return nil, err
	}
	tokens, err := NewLexer(abs, string(data)).Tokenize()
	if err != nil {
		return nil, err
	}
	program, err := NewParser(tokens).ParseProgram()
	if err != nil {
		return nil, err
	}
	for _, tok := range tokens {
		if tok.Kind == TokIdent {
			l.identifiers[tok.Lexeme] = true
		}
	}

	file := &sourceFile{path: abs, program: program}
	l.files[abs] = file
	return file, nil
}

func (l *sourceLoader) visit(file *sourceFile) error {
	file.active = true
	l.stack = append(l.stack, file)
	file.aliases = make(map[string]*sourceFile)
	for _, imp := range file.program.imports {
		path := imp.path
		if !filepath.IsAbs(path) {
			path = filepath.Join(filepath.Dir(file.path), path)
		}
		target, err := l.read(path)
		if err != nil {
			return err
		}
		alias := imp.alias.Lexeme
		if alias == "" {
			if target.program.Module != "" {
				return moduleError(imp.tok, "module %q must be imported with an alias", target.program.Module)
			}
			file.legacy = append(file.legacy, target)
		} else {
			if target.program.Module == "" {
				return moduleError(imp.alias, "%q is not a module", imp.path)
			}
			if file.aliases[alias] != nil {
				return moduleError(imp.alias, "duplicate import alias %q", alias)
			}
			file.aliases[alias] = target
		}
		if target.active {
			// Preserve legacy include cycles; module dependencies require a
			// well-defined order for constants and emitted declarations.
			for i := len(l.stack) - 1; i >= 0; i-- {
				member := l.stack[i]
				if member.program.Module != "" {
					return moduleError(imp.tok, "module import cycle through %q", imp.path)
				}
				if member == target {
					break
				}
			}
		} else if target.aliases == nil {
			if err := l.visit(target); err != nil {
				return err
			}
		}
	}
	l.stack = l.stack[:len(l.stack)-1]
	file.active = false
	l.order = append(l.order, file)
	return nil
}

func mergeSource(program *Program, source *sourceFile) {
	file := source.program
	dir := filepath.Dir(source.path)
	program.Links = append(program.Links, file.Links...)
	for _, cf := range file.CFiles {
		if !filepath.IsAbs(cf) {
			cf = filepath.Join(dir, cf)
		}
		program.CFiles = append(program.CFiles, cf)
	}
	program.Externs = append(program.Externs, file.Externs...)
	program.Consts = append(program.Consts, file.Consts...)
	program.Structs = append(program.Structs, file.Structs...)
	program.Funcs = append(program.Funcs, file.Funcs...)
}

func moduleError(tok Token, format string, args ...any) error {
	return fmt.Errorf("%s:%d:%d: %s", tok.File, tok.Line, tok.Col, fmt.Sprintf(format, args...))
}
