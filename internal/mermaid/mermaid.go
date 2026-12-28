// =============================================================================
// File: internal/mermaid/mermaid.go
// Author: John Lam <johnlam90@gmail.com>
// Created: 2026-12-28
// Copyright: 2026 John Lam. All rights reserved.
// =============================================================================

// Package mermaid parses common Mermaid diagrams (flowcharts/graphs,
// state diagrams, and sequence diagrams) and renders them into
// width-bounded Unicode box-drawing rows with per-rune semantic kinds.
//
// The package deliberately has no tcell or theme dependency (like
// internal/diff and internal/scrollbar): callers map Kind onto their
// own terminal styles. Unsupported diagram types and malformed input
// return ok=false so markdown preview can fall back to the raw fenced
// code block without dropping content.
package mermaid

// Kind classifies a rendered cell so callers can paint borders, labels,
// decision gates, arrows, and subgraphs in their own theme colours.
type Kind uint8

const (
	// KindSpace is empty background padding.
	KindSpace Kind = iota
	// KindBoxBorder is the outline of a standard node or participant box.
	KindBoxBorder
	// KindDecisionBorder is the outline of a diamond/decision node.
	KindDecisionBorder
	// KindNodeText is text inside a node or participant box.
	KindNodeText
	// KindEdge is a connecting edge line or lifeline.
	KindEdge
	// KindArrow is an arrowhead glyph (▼, ▲, ▸, ◂).
	KindArrow
	// KindEdgeLabel is text annotating an edge or sequence message.
	KindEdgeLabel
	// KindSubgraphBorder is the frame of a subgraph or sequence block.
	KindSubgraphBorder
	// KindSubgraphTitle is the title of a subgraph or sequence block.
	KindSubgraphTitle
	// KindNoteBorder is the outline of a sequence diagram note box.
	KindNoteBorder
	// KindNoteText is text inside a sequence diagram note box.
	KindNoteText
)

// Row is one rendered line of a diagram. Runes and Kinds are always the
// same length (one Kind per rune), matching mdrender's rune-indexed
// style grid even when labels contain multi-rune grapheme clusters.
type Row struct {
	Runes []rune
	Kinds []Kind
}

// String returns the plain text of the row.
func (r Row) String() string {
	return string(r.Runes)
}

// Grid is a rendered diagram: a non-empty slice of rows whose display
// widths never exceed the requested maxWidth.
type Grid struct {
	Rows []Row
}

// Render parses Mermaid source and renders it into Unicode box-drawing
// rows fitting within maxWidth terminal cells. Returns ok=false when
// the source is empty, uses an unsupported diagram type, or has no
// drawable elements, signalling the caller to fall back to raw code.
func Render(src string, maxWidth int) (Grid, bool) {
	if maxWidth < 12 {
		return Grid{}, false
	}
	header, body := splitDiagramHeader(src)
	if header == "" {
		return Grid{}, false
	}
	switch {
	case isFlowHeader(header):
		g, ok := parseFlowchart(header, body)
		if !ok || len(g.nodes) == 0 {
			return Grid{}, false
		}
		return renderFlowchart(g, maxWidth)
	case isStateHeader(header):
		g, ok := parseStateDiagram(body)
		if !ok || len(g.nodes) == 0 {
			return Grid{}, false
		}
		return renderFlowchart(g, maxWidth)
	case isSequenceHeader(header):
		seq, ok := parseSequence(body)
		if !ok || len(seq.participants) == 0 {
			return Grid{}, false
		}
		return renderSequence(seq, maxWidth)
	default:
		return Grid{}, false
	}
}
