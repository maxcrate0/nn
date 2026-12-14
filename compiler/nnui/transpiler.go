package nnui

import (
	"fmt"
	"path/filepath"
	"strings"
	"unicode"
)

type StateVar struct {
	Type string
	Name string
	Init string
}

type Prop struct {
	Key   string
	Value string
}

type Node struct {
	Kind     string // "widget", "if", "for", "raw"
	Name     string // widget name, or condition/header
	PosArgs  []string
	Props    []Prop
	Children []*Node
	Else     []*Node
	RawCode  string
}

type AppAST struct {
	Imports []string
	Title   string
	Width   string
	Height  string
	Theme   string
	States  []StateVar
	Funcs   []string
	Root    []*Node
}

type parser struct {
	src string
	pos int
}

func (p *parser) skipWS() {
	for p.pos < len(p.src) {
		c := p.src[p.pos]
		if c == ' ' || c == '\t' || c == '\r' || c == '\n' {
			p.pos++
			continue
		}
		if p.pos+1 < len(p.src) && p.src[p.pos] == '/' && p.src[p.pos+1] == '/' {
			p.pos += 2
			for p.pos < len(p.src) && p.src[p.pos] != '\n' {
				p.pos++
			}
			continue
		}
		if p.pos+1 < len(p.src) && p.src[p.pos] == '/' && p.src[p.pos+1] == '*' {
			p.pos += 2
			for p.pos+1 < len(p.src) && !(p.src[p.pos] == '*' && p.src[p.pos+1] == '/') {
				p.pos++
			}
			if p.pos+1 < len(p.src) {
				p.pos += 2
			}
			continue
		}
		break
	}
}

func (p *parser) peek() byte {
	p.skipWS()
	if p.pos >= len(p.src) {
		return 0
	}
	return p.src[p.pos]
}

func (p *parser) matchStr(s string) bool {
	p.skipWS()
	if strings.HasPrefix(p.src[p.pos:], s) {
		if len(s) > 0 && (unicode.IsLetter(rune(s[len(s)-1])) || unicode.IsDigit(rune(s[len(s)-1]))) {
			if p.pos+len(s) < len(p.src) {
				next := rune(p.src[p.pos+len(s)])
				if unicode.IsLetter(next) || unicode.IsDigit(next) || next == '_' {
					return false
				}
			}
		}
		p.pos += len(s)
		return true
	}
	return false
}

func (p *parser) readIdent() string {
	p.skipWS()
	start := p.pos
	for p.pos < len(p.src) {
		c := rune(p.src[p.pos])
		if unicode.IsLetter(c) || unicode.IsDigit(c) || c == '_' {
			p.pos++
		} else {
			break
		}
	}
	return p.src[start:p.pos]
}

func (p *parser) readString() (string, error) {
	p.skipWS()
	if p.pos >= len(p.src) || p.src[p.pos] != '"' {
		return "", fmt.Errorf("expected string literal at pos %d", p.pos)
	}
	start := p.pos
	p.pos++
	for p.pos < len(p.src) {
		c := p.src[p.pos]
		p.pos++
		if c == '\\' && p.pos < len(p.src) {
			p.pos++
			continue
		}
		if c == '"' {
			return p.src[start:p.pos], nil
		}
	}
	return "", fmt.Errorf("unterminated string literal")
}

func (p *parser) readBalanced(openCh, closeCh byte) (string, error) {
	p.skipWS()
	if p.pos >= len(p.src) || p.src[p.pos] != openCh {
		return "", fmt.Errorf("expected '%c' at pos %d", openCh, p.pos)
	}
	p.pos++
	start := p.pos
	depth := 1
	for p.pos < len(p.src) && depth > 0 {
		c := p.src[p.pos]
		if c == '"' {
			p.pos++
			for p.pos < len(p.src) {
				if p.src[p.pos] == '\\' {
					p.pos += 2
					continue
				}
				if p.src[p.pos] == '"' {
					p.pos++
					break
				}
				p.pos++
			}
			continue
		}
		if c == openCh {
			depth++
		} else if c == closeCh {
			depth--
			if depth == 0 {
				res := p.src[start:p.pos]
				p.pos++
				return res, nil
			}
		}
		p.pos++
	}
	return "", fmt.Errorf("unterminated '%c...%c'", openCh, closeCh)
}

func (p *parser) readUntil(stop byte) (string, error) {
	start := p.pos
	depth := 0
	for p.pos < len(p.src) {
		c := p.src[p.pos]
		if c == '"' {
			p.pos++
			for p.pos < len(p.src) {
				if p.src[p.pos] == '\\' {
					p.pos += 2
					continue
				}
				if p.src[p.pos] == '"' {
					p.pos++
					break
				}
				p.pos++
			}
			continue
		}
		if c == '(' || c == '[' || c == '{' {
			depth++
		} else if c == ')' || c == ']' || c == '}' {
			if depth > 0 {
				depth--
			}
		} else if c == stop && depth == 0 {
			res := strings.TrimSpace(p.src[start:p.pos])
			p.pos++
			return res, nil
		}
		p.pos++
	}
	return "", fmt.Errorf("expected '%c'", stop)
}

func splitTopLevelArgs(s string) []string {
	var args []string
	var cur strings.Builder
	depth := 0
	inStr := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if inStr {
			cur.WriteByte(c)
			if c == '\\' && i+1 < len(s) {
				i++
				cur.WriteByte(s[i])
			} else if c == '"' {
				inStr = false
			}
			continue
		}
		if c == '"' {
			inStr = true
			cur.WriteByte(c)
			continue
		}
		if c == '(' || c == '[' || c == '{' {
			depth++
		} else if c == ')' || c == ']' || c == '}' {
			if depth > 0 {
				depth--
			}
		} else if c == ',' && depth == 0 {
			part := strings.TrimSpace(cur.String())
			if part != "" {
				args = append(args, part)
			}
			cur.Reset()
			continue
		}
		cur.WriteByte(c)
	}
	part := strings.TrimSpace(cur.String())
	if part != "" {
		args = append(args, part)
	}
	return args
}

func parseArgList(argStr string) ([]string, []Prop) {
	var posArgs []string
	var props []Prop
	for _, item := range splitTopLevelArgs(argStr) {
		// Check for top-level key: value (not inside string or parens)
		colonIdx := -1
		depth := 0
		inStr := false
		for i := 0; i < len(item); i++ {
			c := item[i]
			if inStr {
				if c == '\\' {
					i++
				} else if c == '"' {
					inStr = false
				}
				continue
			}
			if c == '"' {
				inStr = true
			} else if c == '(' || c == '[' || c == '{' {
				depth++
			} else if c == ')' || c == ']' || c == '}' {
				if depth > 0 {
					depth--
				}
			} else if c == ':' && depth == 0 {
				colonIdx = i
				break
			}
		}
		if colonIdx > 0 {
			k := strings.TrimSpace(item[:colonIdx])
			v := strings.TrimSpace(item[colonIdx+1:])
			props = append(props, Prop{Key: k, Value: v})
		} else {
			posArgs = append(posArgs, item)
		}
	}
	return posArgs, props
}

func parseNodes(p *parser) ([]*Node, error) {
	var nodes []*Node
	for {
		ch := p.peek()
		if ch == 0 || ch == '}' {
			break
		}
		if p.matchStr("if") {
			cond, err := p.readBalanced('(', ')')
			if err != nil {
				return nil, err
			}
			bodyStr, err := p.readBalanced('{', '}')
			if err != nil {
				return nil, err
			}
			bp := &parser{src: bodyStr}
			children, err := parseNodes(bp)
			if err != nil {
				return nil, err
			}
			var elseChildren []*Node
			if p.matchStr("else") {
				elseStr, err := p.readBalanced('{', '}')
				if err != nil {
					return nil, err
				}
				ep := &parser{src: elseStr}
				elseChildren, err = parseNodes(ep)
				if err != nil {
					return nil, err
				}
			}
			nodes = append(nodes, &Node{
				Kind:     "if",
				Name:     strings.TrimSpace(cond),
				Children: children,
				Else:     elseChildren,
			})
			continue
		}
		if p.matchStr("for") {
			hdr, err := p.readBalanced('(', ')')
			if err != nil {
				return nil, err
			}
			bodyStr, err := p.readBalanced('{', '}')
			if err != nil {
				return nil, err
			}
			bp := &parser{src: bodyStr}
			children, err := parseNodes(bp)
			if err != nil {
				return nil, err
			}
			nodes = append(nodes, &Node{
				Kind:     "for",
				Name:     strings.TrimSpace(hdr),
				Children: children,
			})
			continue
		}

		name := p.readIdent()
		if name == "" {
			return nil, fmt.Errorf("unexpected token at pos %d: %q", p.pos, p.src[p.pos:])
		}
		var posArgs []string
		var props []Prop
		if p.peek() == '(' {
			argStr, err := p.readBalanced('(', ')')
			if err != nil {
				return nil, err
			}
			posArgs, props = parseArgList(argStr)
		}
		n := &Node{
			Kind:    "widget",
			Name:    name,
			PosArgs: posArgs,
			Props:   props,
		}
		if p.peek() == '{' {
			bodyStr, err := p.readBalanced('{', '}')
			if err != nil {
				return nil, err
			}
			if name == "Button" {
				n.RawCode = strings.TrimSpace(bodyStr)
			} else {
				bp := &parser{src: bodyStr}
				children, err := parseNodes(bp)
				if err != nil {
					return nil, err
				}
				n.Children = children
			}
		}
		nodes = append(nodes, n)
	}
	return nodes, nil
}

func ParseNNUI(src string) (*AppAST, error) {
	p := &parser{src: src}
	ast := &AppAST{
		Title:  "\"nnui App\"",
		Width:  "800",
		Height: "600",
		Theme:  "dark",
	}

	for p.peek() != 0 {
		if p.matchStr("import") {
			imp, err := p.readString()
			if err != nil {
				return nil, err
			}
			p.matchStr(";")
			ast.Imports = append(ast.Imports, imp[1:len(imp)-1])
			continue
		}
		if p.matchStr("app") {
			title, err := p.readString()
			if err != nil {
				return nil, err
			}
			ast.Title = title
			if p.peek() == '(' {
				argStr, err := p.readBalanced('(', ')')
				if err != nil {
					return nil, err
				}
				_, props := parseArgList(argStr)
				for _, pr := range props {
					switch pr.Key {
					case "width":
						ast.Width = pr.Value
					case "height":
						ast.Height = pr.Value
					case "theme":
						ast.Theme = pr.Value
					}
				}
			}
			bodyStr, err := p.readBalanced('{', '}')
			if err != nil {
				return nil, err
			}
			bp := &parser{src: bodyStr}
			for bp.peek() != 0 {
				if bp.matchStr("state") {
					typ := bp.readIdent()
					// Handle array/slice or pointer types like f32[4] or f32[]
					for bp.peek() == '[' || bp.peek() == '*' {
						if bp.peek() == '[' {
							inner, err := bp.readBalanced('[', ']')
							if err != nil {
								return nil, err
							}
							typ += "[" + inner + "]"
						} else {
							bp.pos++
							typ += "*"
						}
					}
					vname := bp.readIdent()
					if !bp.matchStr("=") {
						return nil, fmt.Errorf("expected '=' in state %s", vname)
					}
					initExpr, err := bp.readUntil(';')
					if err != nil {
						return nil, err
					}
					ast.States = append(ast.States, StateVar{Type: typ, Name: vname, Init: initExpr})
					continue
				}
				if bp.matchStr("fn") {
					ret := bp.readIdent()
					fname := bp.readIdent()
					params, err := bp.readBalanced('(', ')')
					if err != nil {
						return nil, err
					}
					fbody, err := bp.readBalanced('{', '}')
					if err != nil {
						return nil, err
					}
					ast.Funcs = append(ast.Funcs, fmt.Sprintf("%s %s(%s) {\n%s\n}", ret, fname, params, fbody))
					continue
				}
				nodes, err := parseNodes(bp)
				if err != nil {
					return nil, err
				}
				ast.Root = append(ast.Root, nodes...)
			}
			continue
		}
		return nil, fmt.Errorf("unexpected top-level token at pos %d", p.pos)
	}
	return ast, nil
}

func rewriteStateExpr(expr string, states map[string]string) string {
	var out strings.Builder
	i := 0
	inStr := false
	for i < len(expr) {
		c := expr[i]
		if inStr {
			out.WriteByte(c)
			if c == '\\' && i+1 < len(expr) {
				i++
				out.WriteByte(expr[i])
			} else if c == '"' {
				inStr = false
			}
			i++
			continue
		}
		if c == '"' {
			inStr = true
			out.WriteByte(c)
			i++
			continue
		}
		if unicode.IsLetter(rune(c)) || c == '_' {
			start := i
			for i < len(expr) && (unicode.IsLetter(rune(expr[i])) || unicode.IsDigit(rune(expr[i])) || expr[i] == '_') {
				i++
			}
			ident := expr[start:i]
			// Do not rewrite if preceded by '.' (member access)
			prevDot := start > 0 && expr[start-1] == '.'
			if _, ok := states[ident]; ok && !prevDot {
				out.WriteString("st." + ident)
			} else {
				out.WriteString(ident)
			}
			continue
		}
		out.WriteByte(c)
		i++
	}
	return out.String()
}

func resolveColor(val string) string {
	switch val {
	case "primary":
		return "ui.theme.primary"
	case "accent":
		return "ui.theme.accent"
	case "success", "green":
		return "ui.theme.success"
	case "warning", "orange":
		return "ui.theme.warning"
	case "danger", "red":
		return "ui.theme.danger"
	case "blue":
		return "ColorBlue()"
	case "white":
		return "ColorWhite()"
	default:
		return val
	}
}

func emitStringArg(sb *strings.Builder, indent string, raw string, states map[string]string, tmpCounter *int) string {
	if len(raw) < 2 || raw[0] != '"' || !strings.Contains(raw, "{") {
		return rewriteStateExpr(raw, states)
	}
	inner := raw[1 : len(raw)-1]
	var fmtStr strings.Builder
	var args []string
	i := 0
	for i < len(inner) {
		if inner[i] == '{' {
			end := strings.IndexByte(inner[i:], '}')
			if end > 0 {
				expr := strings.TrimSpace(inner[i+1 : i+end])
				fmtSpec := ""
				if colon := strings.IndexByte(expr, ':'); colon > 0 {
					fmtSpec = expr[colon+1:]
					expr = strings.TrimSpace(expr[:colon])
				}
				rw := rewriteStateExpr(expr, states)
				typ := states[expr]
				if fmtSpec != "" {
					fmtStr.WriteString("%" + fmtSpec)
					if strings.HasSuffix(fmtSpec, "f") {
						args = append(args, "cast<f64>("+rw+")")
					} else {
						args = append(args, rw)
					}
				} else {
					switch typ {
					case "f32", "f64":
						fmtStr.WriteString("%.2f")
						args = append(args, "cast<f64>("+rw+")")
					case "bool":
						fmtStr.WriteString("%s")
						args = append(args, "("+rw+" ? \"true\" : \"false\")")
					case "i64":
						fmtStr.WriteString("%lld")
						args = append(args, rw)
					case "str":
						fmtStr.WriteString("%.*s")
						args = append(args, "cast<int>("+rw+".len), "+rw+".ptr")
					default:
						fmtStr.WriteString("%d")
						args = append(args, "cast<i32>("+rw+")")
					}
				}
				i += end + 1
				continue
			}
		}
		if inner[i] == '%' {
			fmtStr.WriteString("%%")
		} else {
			fmtStr.WriteByte(inner[i])
		}
		i++
	}
	*tmpCounter++
	id := *tmpCounter
	bufVar := fmt.Sprintf("_sbuf_%d", id)
	lenVar := fmt.Sprintf("_slen_%d", id)
	sb.WriteString(fmt.Sprintf("%su8[256] %s;\n", indent, bufVar))
	sb.WriteString(fmt.Sprintf("%ssnprintf(cast<char*>(&%s[0]), 256, \"%s\", %s);\n",
		indent, bufVar, fmtStr.String(), strings.Join(args, ", ")))
	sb.WriteString(fmt.Sprintf("%susize %s = 0;\n", indent, lenVar))
	sb.WriteString(fmt.Sprintf("%swhile (%s < 255 && %s[%s] != 0) { %s++; }\n",
		indent, lenVar, bufVar, lenVar, lenVar))
	return fmt.Sprintf("cast<str>(%s[0..%s])", bufVar, lenVar)
}

func getProp(props []Prop, key, def string) string {
	for _, p := range props {
		if p.Key == key {
			return p.Value
		}
	}
	return def
}

func emitNodes(sb *strings.Builder, nodes []*Node, indent string, states map[string]string, tmpCounter *int) {
	for _, n := range nodes {
		switch n.Kind {
		case "if":
			cond := rewriteStateExpr(n.Name, states)
			sb.WriteString(fmt.Sprintf("%sif (%s) {\n", indent, cond))
			emitNodes(sb, n.Children, indent+"    ", states, tmpCounter)
			if len(n.Else) > 0 {
				sb.WriteString(fmt.Sprintf("%s} else {\n", indent))
				emitNodes(sb, n.Else, indent+"    ", states, tmpCounter)
			}
			sb.WriteString(fmt.Sprintf("%s}\n", indent))
		case "for":
			hdr := rewriteStateExpr(n.Name, states)
			sb.WriteString(fmt.Sprintf("%sfor (%s) {\n", indent, hdr))
			emitNodes(sb, n.Children, indent+"    ", states, tmpCounter)
			sb.WriteString(fmt.Sprintf("%s}\n", indent))
		case "widget":
			switch n.Name {
			case "Column":
				gap := getProp(n.Props, "gap", "8")
				pad := getProp(n.Props, "padding", "0")
				sb.WriteString(fmt.Sprintf("%sui.BeginColumn(%s, %s);\n", indent, gap, pad))
				emitNodes(sb, n.Children, indent, states, tmpCounter)
				sb.WriteString(fmt.Sprintf("%sui.EndLayout();\n", indent))
			case "Row":
				gap := getProp(n.Props, "gap", "8")
				pad := getProp(n.Props, "padding", "0")
				sb.WriteString(fmt.Sprintf("%sui.BeginRow(%s, %s);\n", indent, gap, pad))
				emitNodes(sb, n.Children, indent, states, tmpCounter)
				sb.WriteString(fmt.Sprintf("%sui.EndLayout();\n", indent))
			case "Card":
				title := "\"\""
				if len(n.PosArgs) > 0 {
					title = emitStringArg(sb, indent, n.PosArgs[0], states, tmpCounter)
				} else if t := getProp(n.Props, "title", ""); t != "" {
					title = emitStringArg(sb, indent, t, states, tmpCounter)
				}
				w := getProp(n.Props, "width", "260")
				h := getProp(n.Props, "height", "180")
				sb.WriteString(fmt.Sprintf("%sui.BeginCard(%s, %s, %s);\n", indent, title, w, h))
				emitNodes(sb, n.Children, indent, states, tmpCounter)
				sb.WriteString(fmt.Sprintf("%sui.EndCard();\n", indent))
			case "Heading":
				txt := emitStringArg(sb, indent, n.PosArgs[0], states, tmpCounter)
				sb.WriteString(fmt.Sprintf("%sUiHeading(ui, %s);\n", indent, txt))
			case "Label":
				txt := emitStringArg(sb, indent, n.PosArgs[0], states, tmpCounter)
				sb.WriteString(fmt.Sprintf("%sUiLabel(ui, %s);\n", indent, txt))
			case "LabelMuted":
				txt := emitStringArg(sb, indent, n.PosArgs[0], states, tmpCounter)
				sb.WriteString(fmt.Sprintf("%sUiLabelMuted(ui, %s);\n", indent, txt))
			case "Badge":
				txt := emitStringArg(sb, indent, n.PosArgs[0], states, tmpCounter)
				col := resolveColor(getProp(n.Props, "color", "primary"))
				sb.WriteString(fmt.Sprintf("%sUiBadge(ui, %s, %s);\n", indent, txt, col))
			case "Separator":
				w := getProp(n.Props, "width", "240")
				sb.WriteString(fmt.Sprintf("%sUiSeparator(ui, %s);\n", indent, w))
			case "Spacer":
				w := getProp(n.Props, "width", "0")
				h := getProp(n.Props, "height", "12")
				sb.WriteString(fmt.Sprintf("%sUiSpacer(ui, %s, %s);\n", indent, w, h))
			case "ProgressBar":
				val := rewriteStateExpr(getProp(n.Props, "value", "0.0f"), states)
				w := getProp(n.Props, "width", "220")
				h := getProp(n.Props, "height", "14")
				sb.WriteString(fmt.Sprintf("%sUiProgressBar(ui, %s, %s, %s);\n", indent, val, w, h))
			case "Button":
				txt := emitStringArg(sb, indent, n.PosArgs[0], states, tmpCounter)
				w := getProp(n.Props, "width", "0")
				h := getProp(n.Props, "height", "0")
				sb.WriteString(fmt.Sprintf("%sif (UiButton(ui, %s, %s, %s)) {\n", indent, txt, w, h))
				if n.RawCode != "" {
					for _, line := range strings.Split(n.RawCode, "\n") {
						trimmed := strings.TrimSpace(line)
						if trimmed != "" {
							sb.WriteString(fmt.Sprintf("%s    %s\n", indent, rewriteStateExpr(trimmed, states)))
						}
					}
				}
				sb.WriteString(fmt.Sprintf("%s}\n", indent))
			case "Checkbox":
				txt := emitStringArg(sb, indent, n.PosArgs[0], states, tmpCounter)
				v := rewriteStateExpr(getProp(n.Props, "value", "false"), states)
				sb.WriteString(fmt.Sprintf("%sUiCheckbox(ui, %s, &%s);\n", indent, txt, v))
			case "Slider":
				txt := emitStringArg(sb, indent, n.PosArgs[0], states, tmpCounter)
				v := rewriteStateExpr(getProp(n.Props, "value", "0.0f"), states)
				mn := getProp(n.Props, "min", "0.0f")
				mx := getProp(n.Props, "max", "1.0f")
				w := getProp(n.Props, "width", "220")
				sb.WriteString(fmt.Sprintf("%sUiSliderFloat(ui, %s, &%s, %s, %s, %s);\n", indent, txt, v, mn, mx, w))
			case "TabBar":
				tabs := rewriteStateExpr(getProp(n.Props, "tabs", ""), states)
				act := rewriteStateExpr(getProp(n.Props, "active", "0"), states)
				w := getProp(n.Props, "width", "320")
				sb.WriteString(fmt.Sprintf("%sUiTabBar(ui, %s, &%s, %s);\n", indent, tabs, act, w))
			case "BarChart":
				vals := rewriteStateExpr(getProp(n.Props, "values", ""), states)
				lbls := rewriteStateExpr(getProp(n.Props, "labels", ""), states)
				w := getProp(n.Props, "width", "360")
				h := getProp(n.Props, "height", "180")
				sb.WriteString(fmt.Sprintf("%sUiBarChart(ui, %s, %s, %s, %s);\n", indent, vals, lbls, w, h))
			case "LineChart":
				vals := rewriteStateExpr(getProp(n.Props, "values", ""), states)
				w := getProp(n.Props, "width", "360")
				h := getProp(n.Props, "height", "180")
				col := resolveColor(getProp(n.Props, "color", "accent"))
				sb.WriteString(fmt.Sprintf("%sUiLineChart(ui, %s, %s, %s, %s);\n", indent, vals, w, h, col))
			}
		}
	}
}

// TranspileNNUI converts a .nnui source file into valid .nn source code.
func TranspileNNUI(src string, stdDirFromSource string) (string, error) {
	return Transpile(src,
		filepath.Join(stdDirFromSource, "ui", "controls.nn"),
		filepath.Join(stdDirFromSource, "ui", "charts.nn"),
	)
}

// Transpile converts NNUI using the supplied runtime module paths.
func Transpile(src string, runtimeImports ...string) (string, error) {
	ast, err := ParseNNUI(src)
	if err != nil {
		return "", err
	}

	var sb strings.Builder
	sb.WriteString("// Gerado automaticamente por nnui (linguagem declarativa de UI para nn)\n")
	for _, path := range runtimeImports {
		sb.WriteString(fmt.Sprintf("import \"%s\";\n", filepath.ToSlash(path)))
	}
	for _, imp := range ast.Imports {
		sb.WriteString(fmt.Sprintf("import \"%s\";\n", imp))
	}
	sb.WriteByte('\n')

	states := make(map[string]string)
	sb.WriteString("struct _NnuiState {\n")
	if len(ast.States) == 0 {
		sb.WriteString("    public i32 _unused;\n")
	} else {
		for _, s := range ast.States {
			states[s.Name] = s.Type
			sb.WriteString(fmt.Sprintf("    public %s %s;\n", s.Type, s.Name))
		}
	}
	sb.WriteString("}\n\n")

	for _, fn := range ast.Funcs {
		sb.WriteString(rewriteStateExpr(fn, states))
		sb.WriteString("\n\n")
	}

	sb.WriteString("void _nnui_render(UiContext* ui, _NnuiState* st) {\n")
	tmpCounter := 0
	emitNodes(&sb, ast.Root, "    ", states, &tmpCounter)
	sb.WriteString("}\n\n")

	themeFn := "ThemeDark()"
	if ast.Theme == "light" {
		themeFn = "ThemeLight()"
	}

	sb.WriteString("int Main() {\n")
	sb.WriteString(fmt.Sprintf("    Window win = WindowCreate(%s, %s, %s);\n", ast.Title, ast.Width, ast.Height))
	sb.WriteString("    defer win.Close();\n")
	sb.WriteString("    Canvas canvas = CanvasCreate(win.width, win.height);\n")
	sb.WriteString("    defer canvas.Free();\n")
	sb.WriteString(fmt.Sprintf("    UiContext ui = UiCreate(&canvas, %s);\n", themeFn))
	sb.WriteString("    _NnuiState st = new _NnuiState {\n")
	if len(ast.States) == 0 {
		sb.WriteString("        _unused = 0\n")
	} else {
		for i, s := range ast.States {
			comma := ","
			if i == len(ast.States)-1 {
				comma = ""
			}
			sb.WriteString(fmt.Sprintf("        %s = %s%s\n", s.Name, s.Init, comma))
		}
	}
	sb.WriteString("    };\n\n")
	sb.WriteString("    while (win.PollEvents()) {\n")
	sb.WriteString("        if (win.width != canvas.width || win.height != canvas.height) {\n")
	sb.WriteString("            canvas.Resize(win.width, win.height);\n")
	sb.WriteString("        }\n")
	sb.WriteString("        ui.BeginFrame(&win);\n")
	sb.WriteString("        _nnui_render(&ui, &st);\n")
	sb.WriteString("        ui.EndFrame();\n")
	sb.WriteString("        win.Present(&canvas);\n")
	sb.WriteString("        SleepMs(16);\n")
	sb.WriteString("    }\n")
	sb.WriteString("    return 0;\n")
	sb.WriteString("}\n")

	return sb.String(), nil
}
