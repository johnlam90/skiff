// =============================================================================
// File: internal/mermaid/parse.go
// Author: John Lam <johnlam90@gmail.com>
// Created: 2026-12-28
// Copyright: 2026 John Lam. All rights reserved.
// =============================================================================

package mermaid

import (
	"fmt"
	"strings"
)

// flowDir names a flowchart's primary layout axis.
type flowDir uint8

const (
	dirTD flowDir = iota
	dirBT
	dirLR
	dirRL
)

// nodeShape selects the box-drawing frame for a flowchart node.
type nodeShape uint8

const (
	shapeRect nodeShape = iota
	shapeRound
	shapeDiamond
	shapeDouble
	shapeCylinder
	shapeCircle
)

// flowNode is one logical node in a flowchart or state diagram.
type flowNode struct {
	id         string
	label      []string
	shape      nodeShape
	hasDef     bool
	subgraphID string
	order      int
}

// flowEdge is one directed or undirected link between two flowNodes.
type flowEdge struct {
	from       string
	to         string
	label      []string
	style      lineStyle
	arrowEnd   bool
	arrowStart bool
	invisible  bool
	order      int
}

// flowSubgraph groups nodes declared inside a Mermaid subgraph block.
type flowSubgraph struct {
	id    string
	title string
}

// flowGraph is the parsed intermediate representation shared by
// flowcharts, graphs, and state diagrams.
type flowGraph struct {
	dir       flowDir
	nodes     []*flowNode
	nodeByID  map[string]*flowNode
	edges     []*flowEdge
	subgraphs []*flowSubgraph
}

// splitDiagramHeader strips optional YAML frontmatter, %%{...}%% init
// directives, and leading comments/blanks, returning the first active
// header line and the remaining body lines.
func splitDiagramHeader(src string) (string, []string) {
	rawLines := strings.Split(strings.ReplaceAll(src, "\r\n", "\n"), "\n")
	i := 0
	// Skip leading blank lines.
	for i < len(rawLines) && strings.TrimSpace(rawLines[i]) == "" {
		i++
	}
	// Skip optional YAML frontmatter block (`---` ... `---`).
	if i < len(rawLines) && strings.TrimSpace(rawLines[i]) == "---" {
		end := -1
		for j := i + 1; j < len(rawLines); j++ {
			if strings.TrimSpace(rawLines[j]) == "---" {
				end = j
				break
			}
		}
		if end > i {
			i = end + 1
		}
	}
	var cleaned []string
	for ; i < len(rawLines); i++ {
		line := strings.TrimSpace(stripLineComment(rawLines[i]))
		if line == "" {
			continue
		}
		cleaned = append(cleaned, line)
	}
	if len(cleaned) == 0 {
		return "", nil
	}
	return cleaned[0], cleaned[1:]
}

// stripLineComment removes a trailing `%%` comment outside quoted
// strings, including `%%{init: ...}%%` directives.
func stripLineComment(line string) string {
	inQuote := false
	for i := 0; i < len(line); i++ {
		if line[i] == '"' && (i == 0 || line[i-1] != '\\') {
			inQuote = !inQuote
		}
		if !inQuote && line[i] == '%' && i+1 < len(line) && line[i+1] == '%' {
			return line[:i]
		}
	}
	return line
}

// isFlowHeader reports whether header opens a Mermaid flowchart or graph.
func isFlowHeader(header string) bool {
	fields := strings.Fields(strings.ToLower(header))
	if len(fields) == 0 {
		return false
	}
	return fields[0] == "flowchart" || fields[0] == "graph"
}

// isStateHeader reports whether header opens a Mermaid state diagram.
func isStateHeader(header string) bool {
	fields := strings.Fields(strings.ToLower(header))
	if len(fields) == 0 {
		return false
	}
	return fields[0] == "statediagram" || fields[0] == "statediagram-v2"
}

// isSequenceHeader reports whether header opens a Mermaid sequence diagram.
func isSequenceHeader(header string) bool {
	fields := strings.Fields(strings.ToLower(header))
	if len(fields) == 0 {
		return false
	}
	return fields[0] == "sequencediagram"
}

// parseFlowDir maps a Mermaid direction keyword onto a flowDir.
func parseFlowDir(tok string) (flowDir, bool) {
	switch strings.ToUpper(strings.TrimSpace(tok)) {
	case "TD", "TB":
		return dirTD, true
	case "BT":
		return dirBT, true
	case "LR":
		return dirLR, true
	case "RL":
		return dirRL, true
	default:
		return dirTD, false
	}
}

// newFlowGraph initializes an empty flowGraph with the given direction.
func newFlowGraph(dir flowDir) *flowGraph {
	return &flowGraph{
		dir:      dir,
		nodeByID: map[string]*flowNode{},
	}
}

// ensureNode returns the node for id, creating it on first sight and
// upgrading its label/shape when a non-bare definition arrives later.
func (g *flowGraph) ensureNode(id string, label []string, shape nodeShape, hasDef bool, subID string) *flowNode {
	n, ok := g.nodeByID[id]
	if !ok {
		lbl := label
		if len(lbl) == 0 {
			lbl = []string{id}
		}
		n = &flowNode{
			id:         id,
			label:      lbl,
			shape:      shape,
			hasDef:     hasDef,
			subgraphID: subID,
			order:      len(g.nodes),
		}
		g.nodeByID[id] = n
		g.nodes = append(g.nodes, n)
		return n
	}
	if hasDef && !n.hasDef {
		n.label = label
		n.shape = shape
		n.hasDef = true
	}
	if n.subgraphID == "" && subID != "" {
		n.subgraphID = subID
	}
	return n
}

// parseFlowchart parses a `flowchart` or `graph` block into a flowGraph.
func parseFlowchart(header string, body []string) (*flowGraph, bool) {
	dir := dirTD
	fields := strings.Fields(header)
	if len(fields) >= 2 {
		if d, ok := parseFlowDir(strings.TrimSuffix(fields[1], ";")); ok {
			dir = d
		}
	}
	g := newFlowGraph(dir)
	var subStack []string
	subCount := 0

	for _, rawLine := range body {
		for _, stmt := range splitStatements(rawLine) {
			stmt = strings.TrimSpace(stmt)
			if stmt == "" {
				continue
			}
			low := strings.ToLower(stmt)
			if isIgnoredFlowDirective(low) {
				continue
			}
			if strings.HasPrefix(low, "direction ") {
				if len(subStack) == 0 {
					if d, ok := parseFlowDir(strings.TrimSpace(stmt[len("direction "):])); ok {
						g.dir = d
					}
				}
				continue
			}
			if low == "end" {
				if len(subStack) > 0 {
					subStack = subStack[:len(subStack)-1]
				}
				continue
			}
			if strings.HasPrefix(low, "subgraph ") || low == "subgraph" {
				subCount++
				id, title := parseSubgraphHeader(stmt, subCount)
				g.subgraphs = append(g.subgraphs, &flowSubgraph{id: id, title: title})
				subStack = append(subStack, id)
				continue
			}
			curSub := ""
			if len(subStack) > 0 {
				curSub = subStack[len(subStack)-1]
			}
			parseFlowStatement(g, stmt, curSub)
		}
	}
	return g, len(g.nodes) > 0
}

// isIgnoredFlowDirective reports whether a lowercase statement is a
// Mermaid styling or metadata directive that carries no topology.
func isIgnoredFlowDirective(low string) bool {
	for _, pref := range []string{
		"classdef ", "class ", "style ", "linkstyle ", "click ",
		"acctitle", "accdescr",
	} {
		if strings.HasPrefix(low, pref) {
			return true
		}
	}
	return false
}

// parseSubgraphHeader extracts an id and display title from a
// `subgraph id [Title]`, `subgraph "Title"`, or `subgraph Title` line.
func parseSubgraphHeader(stmt string, idx int) (string, string) {
	rest := strings.TrimSpace(stmt[len("subgraph"):])
	if rest == "" {
		return fmt.Sprintf("sg%d", idx), ""
	}
	if strings.HasPrefix(rest, "\"") && strings.HasSuffix(rest, "\"") && len(rest) >= 2 {
		title := strings.TrimSpace(rest[1 : len(rest)-1])
		return title, title
	}
	if bi := strings.IndexByte(rest, '['); bi > 0 && strings.HasSuffix(rest, "]") {
		id := strings.TrimSpace(rest[:bi])
		inner := strings.TrimSpace(rest[bi+1 : len(rest)-1])
		if strings.HasPrefix(inner, "\"") && strings.HasSuffix(inner, "\"") && len(inner) >= 2 {
			inner = inner[1 : len(inner)-1]
		}
		return id, strings.Join(normalizeLabel(inner), " ")
	}
	return rest, rest
}

// splitStatements splits a flowchart line on semicolons that appear
// outside quotes, brackets, braces, and pipe edge labels.
func splitStatements(line string) []string {
	var out []string
	start := 0
	inQuote := false
	inPipe := false
	bracketDepth, parenDepth, braceDepth := 0, 0, 0
	for i := 0; i < len(line); i++ {
		ch := line[i]
		if ch == '"' && (i == 0 || line[i-1] != '\\') {
			inQuote = !inQuote
			continue
		}
		if inQuote {
			continue
		}
		switch ch {
		case '[':
			bracketDepth++
		case ']':
			if bracketDepth > 0 {
				bracketDepth--
			}
		case '(':
			parenDepth++
		case ')':
			if parenDepth > 0 {
				parenDepth--
			}
		case '{':
			braceDepth++
		case '}':
			if braceDepth > 0 {
				braceDepth--
			}
		case '|':
			inPipe = !inPipe
		case ';':
			if bracketDepth == 0 && parenDepth == 0 && braceDepth == 0 && !inPipe {
				out = append(out, line[start:i])
				start = i + 1
			}
		}
	}
	if start < len(line) {
		out = append(out, line[start:])
	}
	return out
}

// flowScanner walks one flowchart statement left-to-right, tokenising
// node references (with optional shapes/labels) and edge operators.
type flowScanner struct {
	s   string
	pos int
}

// skipSpaces advances past ASCII spaces and tabs.
func (sc *flowScanner) skipSpaces() {
	for sc.pos < len(sc.s) && (sc.s[sc.pos] == ' ' || sc.s[sc.pos] == '\t') {
		sc.pos++
	}
}

// eof reports whether the scanner has reached the end of the statement.
func (sc *flowScanner) eof() bool {
	sc.skipSpaces()
	return sc.pos >= len(sc.s)
}

// parsedNode holds the result of scanning one node token.
type parsedNode struct {
	id     string
	label  []string
	shape  nodeShape
	hasDef bool
}

// parsedEdge holds the result of scanning one edge operator + label.
type parsedEdge struct {
	label      []string
	style      lineStyle
	arrowEnd   bool
	arrowStart bool
	invisible  bool
}

// parseFlowStatement parses a chain of node groups connected by edges
// (such as `A & B -->|ok| C --> D`) into g.
func parseFlowStatement(g *flowGraph, stmt, curSub string) {
	sc := &flowScanner{s: stmt}
	prevGroup := sc.scanNodeGroup(g, curSub)
	if len(prevGroup) == 0 {
		return
	}
	for !sc.eof() {
		edge, ok := sc.scanEdge()
		if !ok {
			break
		}
		nextGroup := sc.scanNodeGroup(g, curSub)
		if len(nextGroup) == 0 {
			break
		}
		for _, u := range prevGroup {
			for _, v := range nextGroup {
				g.edges = append(g.edges, &flowEdge{
					from:       u.id,
					to:         v.id,
					label:      edge.label,
					style:      edge.style,
					arrowEnd:   edge.arrowEnd,
					arrowStart: edge.arrowStart,
					invisible:  edge.invisible,
					order:      len(g.edges),
				})
			}
		}
		prevGroup = nextGroup
	}
}

// scanNodeGroup scans one or more nodes joined by `&`.
func (sc *flowScanner) scanNodeGroup(g *flowGraph, curSub string) []*flowNode {
	var group []*flowNode
	for {
		pn, ok := sc.scanNode()
		if !ok {
			break
		}
		group = append(group, g.ensureNode(pn.id, pn.label, pn.shape, pn.hasDef, curSub))
		sc.skipSpaces()
		if sc.pos < len(sc.s) && sc.s[sc.pos] == '&' {
			sc.pos++
			continue
		}
		break
	}
	return group
}

// scanNode reads a node identifier followed by an optional shape/label
// block and optional `:::class` suffix.
func (sc *flowScanner) scanNode() (parsedNode, bool) {
	sc.skipSpaces()
	if sc.pos >= len(sc.s) {
		return parsedNode{}, false
	}
	start := sc.pos
	for sc.pos < len(sc.s) {
		ch := sc.s[sc.pos]
		if ch == ' ' || ch == '\t' || ch == '&' || ch == ';' ||
			ch == '[' || ch == '(' || ch == '{' || ch == '>' {
			break
		}
		if strings.HasPrefix(sc.s[sc.pos:], ":::") {
			break
		}
		if sc.pos > start && sc.startsEdgeAt(sc.pos) {
			break
		}
		sc.pos++
	}
	id := strings.TrimSpace(sc.s[start:sc.pos])
	if id == "" {
		return parsedNode{}, false
	}
	pn := parsedNode{id: id, shape: shapeRect}
	if sc.pos < len(sc.s) {
		if raw, shape, ok := sc.scanNodeShape(); ok {
			pn.label = normalizeLabel(raw)
			pn.shape = shape
			pn.hasDef = true
		}
	}
	// Skip optional Mermaid class shorthand (`A:::highlight`).
	if strings.HasPrefix(sc.s[sc.pos:], ":::") {
		sc.pos += 3
		for sc.pos < len(sc.s) && sc.s[sc.pos] != ' ' && sc.s[sc.pos] != '\t' &&
			sc.s[sc.pos] != '&' && sc.s[sc.pos] != ';' && !sc.startsEdgeAt(sc.pos) {
			sc.pos++
		}
	}
	return pn, true
}

// scanNodeShape scans any Mermaid node delimiter pair at the current
// position, honouring quoted strings so embedded punctuation and <br/>
// tags stay intact.
func (sc *flowScanner) scanNodeShape() (string, nodeShape, bool) {
	rem := sc.s[sc.pos:]
	type delim struct {
		open, close string
		shape       nodeShape
	}
	delims := []delim{
		{"(((", ")))", shapeDouble},
		{"((", "))", shapeCircle},
		{"([", "])", shapeRound},
		{"[[", "]]", shapeDouble},
		{"[(", ")]", shapeCylinder},
		{"{{", "}}", shapeDouble},
		{"[/", "/]", shapeRect},
		{"[\\", "\\]", shapeRect},
		{"[/", "\\]", shapeRect},
		{"[\\", "/]", shapeRect},
		{"[", "]", shapeRect},
		{"(", ")", shapeRound},
		{"{", "}", shapeDiamond},
		{">", "]", shapeRect},
	}
	for _, d := range delims {
		if !strings.HasPrefix(rem, d.open) {
			continue
		}
		bodyStart := sc.pos + len(d.open)
		end, ok := findClosingDelim(sc.s, bodyStart, d.open, d.close)
		if !ok {
			continue
		}
		raw := sc.s[bodyStart:end]
		sc.pos = end + len(d.close)
		return raw, d.shape, true
	}
	return "", shapeRect, false
}

// findClosingDelim locates close starting from start while ignoring
// characters inside double quotes and balancing nested single-char
// delimiters when unquoted.
func findClosingDelim(s string, start int, open, close string) (int, bool) {
	inQuote := false
	depth := 0
	singleNest := len(open) == 1 && len(close) == 1 && open[0] != '>'
	for i := start; i < len(s); i++ {
		if s[i] == '"' && (i == start || s[i-1] != '\\') {
			inQuote = !inQuote
			continue
		}
		if inQuote {
			continue
		}
		if singleNest && s[i] == open[0] {
			depth++
			continue
		}
		if strings.HasPrefix(s[i:], close) {
			if depth == 0 {
				return i, true
			}
			depth--
		}
	}
	return 0, false
}

// startsEdgeAt reports whether s[pos:] begins with a Mermaid edge token.
func (sc *flowScanner) startsEdgeAt(pos int) bool {
	rem := sc.s[pos:]
	for _, pref := range []string{
		"-->", "---", "-.", "==>", "===", "<--", "<==", "<-.", "o--", "x--", "~~~", "-- ", "== ",
	} {
		if strings.HasPrefix(rem, pref) {
			return true
		}
	}
	return false
}

// scanEdge scans a Mermaid edge operator and any inline or pipe label.
func (sc *flowScanner) scanEdge() (parsedEdge, bool) {
	sc.skipSpaces()
	if sc.pos >= len(sc.s) {
		return parsedEdge{}, false
	}
	rem := sc.s[sc.pos:]

	// Invisible link (`~~~` or longer).
	if strings.HasPrefix(rem, "~~~") {
		n := 0
		for n < len(rem) && rem[n] == '~' {
			n++
		}
		sc.pos += n
		return parsedEdge{invisible: true}, true
	}

	// Inline-labeled edges: `-- text -->`, `-. text .->`, `== text ==>`.
	if pe, ok := sc.scanInlineLabeledEdge(); ok {
		return pe, true
	}

	// Standard operator token, optionally followed by `|label|`.
	pe, ok := sc.scanPlainEdgeOp()
	if !ok {
		return parsedEdge{}, false
	}
	sc.skipSpaces()
	if sc.pos < len(sc.s) && sc.s[sc.pos] == '|' {
		if lbl, ok := sc.scanPipeLabel(); ok {
			pe.label = normalizeLabel(lbl)
		}
	}
	return pe, true
}

// scanInlineLabeledEdge parses `-- label -->`, `-- label ---`,
// `-. label .->`, `-. label .-`, `== label ==>`, and `== label ===`.
func (sc *flowScanner) scanInlineLabeledEdge() (parsedEdge, bool) {
	rem := sc.s[sc.pos:]
	type pat struct {
		start      string
		endArrow   string
		endPlain   string
		style      lineStyle
		arrowStart bool
	}
	pats := []pat{
		{"-- ", "-->", "---", lineSolid, false},
		{"-. ", ".->", ".-", lineDotted, false},
		{"== ", "==>", "===", lineThick, false},
		{"<-- ", "-->", "---", lineSolid, true},
		{"<-. ", ".->", ".-", lineDotted, true},
		{"<== ", "==>", "===", lineThick, true},
	}
	for _, p := range pats {
		if !strings.HasPrefix(rem, p.start) {
			continue
		}
		rest := rem[len(p.start):]
		idxA := strings.Index(rest, p.endArrow)
		idxP := strings.Index(rest, p.endPlain)
		idx := -1
		endLen := 0
		arrowEnd := false
		if idxA >= 0 && (idxP < 0 || idxA <= idxP) {
			idx, endLen, arrowEnd = idxA, len(p.endArrow), true
		} else if idxP >= 0 {
			idx, endLen, arrowEnd = idxP, len(p.endPlain), false
		}
		if idx < 0 {
			continue
		}
		lbl := strings.TrimSpace(rest[:idx])
		sc.pos += len(p.start) + idx + endLen
		return parsedEdge{
			label:      normalizeLabel(lbl),
			style:      p.style,
			arrowStart: p.arrowStart,
			arrowEnd:   arrowEnd,
		}, true
	}
	return parsedEdge{}, false
}

// scanPlainEdgeOp scans a bare Mermaid edge operator (`-->`, `-.->`,
// `==>`, `---`, `<-->`, `o--o`, `x--x`, etc.) without a label.
func (sc *flowScanner) scanPlainEdgeOp() (parsedEdge, bool) {
	rem := sc.s[sc.pos:]
	i := 0
	pe := parsedEdge{style: lineSolid}

	if i < len(rem) && (rem[i] == '<' || rem[i] == 'o' || rem[i] == 'x') {
		if rem[i] == '<' {
			pe.arrowStart = true
		}
		i++
	}
	if i >= len(rem) {
		return parsedEdge{}, false
	}

	switch rem[i] {
	case '=':
		pe.style = lineThick
		count := 0
		for i < len(rem) && rem[i] == '=' {
			i++
			count++
		}
		if count < 2 {
			return parsedEdge{}, false
		}
	case '-':
		dashes := 0
		dots := 0
		for i < len(rem) && (rem[i] == '-' || rem[i] == '.') {
			if rem[i] == '.' {
				dots++
			} else {
				dashes++
			}
			i++
		}
		if dots > 0 {
			pe.style = lineDotted
			if dashes < 2 {
				return parsedEdge{}, false
			}
		} else if dashes < 2 {
			return parsedEdge{}, false
		}
	default:
		return parsedEdge{}, false
	}

	if i < len(rem) && (rem[i] == '>' || rem[i] == 'o' || rem[i] == 'x') {
		if rem[i] == '>' {
			pe.arrowEnd = true
		}
		i++
	} else if pe.style == lineSolid && i < 3 {
		// `--` without an arrow head or third dash is not a full edge.
		return parsedEdge{}, false
	}

	sc.pos += i
	return pe, true
}

// scanPipeLabel scans a `|...|` label immediately following an edge
// operator, respecting double quotes inside the pipes.
func (sc *flowScanner) scanPipeLabel() (string, bool) {
	if sc.pos >= len(sc.s) || sc.s[sc.pos] != '|' {
		return "", false
	}
	start := sc.pos + 1
	inQuote := false
	for i := start; i < len(sc.s); i++ {
		if sc.s[i] == '"' && (i == start || sc.s[i-1] != '\\') {
			inQuote = !inQuote
			continue
		}
		if !inQuote && sc.s[i] == '|' {
			raw := sc.s[start:i]
			sc.pos = i + 1
			return raw, true
		}
	}
	return "", false
}

// normalizeLabel strips outer quotes, converts HTML/Mermaid line breaks
// (<br>, <br/>, \n) into separate lines, and decodes common entities.
func normalizeLabel(raw string) []string {
	s := strings.TrimSpace(raw)
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		s = s[1 : len(s)-1]
	}
	s = strings.ReplaceAll(s, `\"`, `"`)
	s = strings.ReplaceAll(s, `\n`, "\n")
	s = replaceHTMLBreaks(s)
	s = decodeEntities(s)

	parts := strings.Split(s, "\n")
	var out []string
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	if len(out) == 0 {
		return []string{""}
	}
	return out
}

// replaceHTMLBreaks turns `<br>`, `<br/>`, and `<br />` (any case) into
// newline characters without touching unrelated angle-bracket text such
// as `<KEY>`.
func replaceHTMLBreaks(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); {
		if s[i] == '<' {
			if end, ok := matchBRTag(s, i); ok {
				b.WriteByte('\n')
				i = end
				continue
			}
		}
		b.WriteByte(s[i])
		i++
	}
	return b.String()
}

// matchBRTag checks whether s[i:] begins with a `<br>`, `<br/>`, or
// `<br />` tag and returns the index right after `>`.
func matchBRTag(s string, i int) (int, bool) {
	if i+3 >= len(s) || s[i] != '<' {
		return 0, false
	}
	if (s[i+1] != 'b' && s[i+1] != 'B') || (s[i+2] != 'r' && s[i+2] != 'R') {
		return 0, false
	}
	j := i + 3
	for j < len(s) && (s[j] == ' ' || s[j] == '\t') {
		j++
	}
	if j < len(s) && s[j] == '/' {
		j++
	}
	for j < len(s) && (s[j] == ' ' || s[j] == '\t') {
		j++
	}
	if j < len(s) && s[j] == '>' {
		return j + 1, true
	}
	return 0, false
}

// decodeEntities replaces common HTML and Mermaid character entities.
func decodeEntities(s string) string {
	repl := strings.NewReplacer(
		"&amp;", "&",
		"&lt;", "<",
		"&gt;", ">",
		"&quot;", `"`,
		"&#39;", "'",
		"&nbsp;", " ",
		"#quot;", `"`,
		"#35;", "#",
	)
	return repl.Replace(s)
}

// parseStateDiagram lowers a `stateDiagram` / `stateDiagram-v2` block
// into the shared flowGraph representation so it reuses the layered
// flowchart layout engine.
func parseStateDiagram(body []string) (*flowGraph, bool) {
	g := newFlowGraph(dirTD)
	startCount, endCount := 0, 0
	for _, rawLine := range body {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		low := strings.ToLower(line)
		if strings.HasPrefix(low, "direction ") {
			if d, ok := parseFlowDir(strings.TrimSpace(line[len("direction "):])); ok {
				g.dir = d
			}
			continue
		}
		if strings.HasPrefix(low, "note ") || low == "end note" ||
			strings.HasPrefix(low, "classdef ") || strings.HasPrefix(low, "class ") ||
			strings.HasPrefix(low, "style ") {
			continue
		}
		// `state "Label" as id`
		if strings.HasPrefix(low, "state ") && strings.Contains(low, " as ") {
			rest := strings.TrimSpace(line[len("state "):])
			if idx := strings.LastIndex(strings.ToLower(rest), " as "); idx > 0 {
				lbl := strings.TrimSpace(rest[:idx])
				id := strings.TrimSpace(rest[idx+4:])
				if id != "" {
					g.ensureNode(id, normalizeLabel(lbl), shapeRound, true, "")
				}
			}
			continue
		}
		// Transition: `A --> B` or `A --> B : label`
		if arrowIdx := strings.Index(line, "-->"); arrowIdx > 0 {
			left := strings.TrimSpace(line[:arrowIdx])
			rightPart := strings.TrimSpace(line[arrowIdx+3:])
			var right, lbl string
			if col := strings.IndexByte(rightPart, ':'); col >= 0 {
				right = strings.TrimSpace(rightPart[:col])
				lbl = strings.TrimSpace(rightPart[col+1:])
			} else {
				right = rightPart
			}
			if left == "" || right == "" {
				continue
			}
			if left == "[*]" {
				startCount++
				left = "__start"
				if startCount > 1 {
					left = "__start" + strings.Repeat("_", startCount)
				}
				g.ensureNode(left, []string{"●"}, shapeCircle, true, "")
			} else {
				g.ensureNode(left, []string{left}, shapeRound, false, "")
			}
			if right == "[*]" {
				endCount++
				right = "__end"
				if endCount > 1 {
					right = "__end" + strings.Repeat("_", endCount)
				}
				g.ensureNode(right, []string{"◉"}, shapeCircle, true, "")
			} else {
				g.ensureNode(right, []string{right}, shapeRound, false, "")
			}
			var edgeLbl []string
			if lbl != "" {
				edgeLbl = normalizeLabel(lbl)
			}
			g.edges = append(g.edges, &flowEdge{
				from:     left,
				to:       right,
				label:    edgeLbl,
				style:    lineSolid,
				arrowEnd: true,
				order:    len(g.edges),
			})
			continue
		}
		// State description: `id : description`
		if col := strings.IndexByte(line, ':'); col > 0 {
			id := strings.TrimSpace(line[:col])
			desc := strings.TrimSpace(line[col+1:])
			if id != "" && !strings.ContainsAny(id, " \t") && desc != "" {
				g.ensureNode(id, normalizeLabel(id+"\n"+desc), shapeRound, true, "")
			}
		}
	}
	return g, len(g.nodes) > 0
}
