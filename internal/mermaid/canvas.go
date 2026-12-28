// =============================================================================
// File: internal/mermaid/canvas.go
// Author: John Lam <johnlam90@gmail.com>
// Created: 2026-12-28
// Copyright: 2026 John Lam. All rights reserved.
// =============================================================================

package mermaid

import (
	"strings"

	"github.com/rivo/uniseg"
)

// Directional bitmask for merging orthogonal box-drawing edge segments.
const (
	dirUp uint8 = 1 << iota
	dirRight
	dirDown
	dirLeft
)

// lineStyle distinguishes solid, dotted, and thick Mermaid edges.
type lineStyle uint8

const (
	lineSolid lineStyle = iota
	lineDotted
	lineThick
)

// canvasCell is one terminal column on the 2D drawing canvas. Wide
// grapheme clusters occupy their leading column with width > 1 and mark
// trailing columns with cont=true so serialization stays cluster-safe.
type canvasCell struct {
	cluster string
	width   int
	kind    Kind
	cont    bool
	// edgeMask tracks connected directions when the cell holds an
	// orthogonal edge segment so crossing/joining lines merge cleanly.
	edgeMask  uint8
	edgeStyle lineStyle
}

// canvas is a bounded 2D cell grid for composing Unicode box-drawing
// diagrams before serializing them into width-checked Rows.
type canvas struct {
	w, h  int
	cells []canvasCell
}

// newCanvas allocates an empty w-by-h canvas filled with spaces.
func newCanvas(w, h int) *canvas {
	if w < 1 {
		w = 1
	}
	if h < 1 {
		h = 1
	}
	cells := make([]canvasCell, w*h)
	for i := range cells {
		cells[i] = canvasCell{cluster: " ", width: 1, kind: KindSpace}
	}
	return &canvas{w: w, h: h, cells: cells}
}

// inBounds reports whether (x, y) lies inside the canvas.
func (c *canvas) inBounds(x, y int) bool {
	return x >= 0 && x < c.w && y >= 0 && y < c.h
}

// at returns a pointer to the cell at (x, y), or nil if out of bounds.
func (c *canvas) at(x, y int) *canvasCell {
	if !c.inBounds(x, y) {
		return nil
	}
	return &c.cells[y*c.w+x]
}

// clearWide clears any wide cluster overlapping column x on row y so
// overwriting half of a CJK/emoji glyph never leaves a torn cell.
func (c *canvas) clearWide(x, y int) {
	if !c.inBounds(x, y) {
		return
	}
	// Walk left if x lands on a continuation cell.
	start := x
	for start > 0 && c.cells[y*c.w+start].cont {
		start--
	}
	w := c.cells[y*c.w+start].width
	if w <= 1 && !c.cells[y*c.w+x].cont {
		return
	}
	for dx := 0; dx < w && start+dx < c.w; dx++ {
		c.cells[y*c.w+start+dx] = canvasCell{cluster: " ", width: 1, kind: KindSpace}
	}
}

// setRune places a single width-1 rune at (x, y), clearing edge state.
func (c *canvas) setRune(x, y int, r rune, kind Kind) {
	if !c.inBounds(x, y) {
		return
	}
	c.clearWide(x, y)
	c.cells[y*c.w+x] = canvasCell{cluster: string(r), width: 1, kind: kind}
}

// writeText writes s starting at (x, y), advancing by grapheme cluster
// widths and stopping at the canvas's right edge.
func (c *canvas) writeText(x, y int, s string, kind Kind) {
	if y < 0 || y >= c.h {
		return
	}
	col := x
	state := -1
	for rest := s; rest != ""; {
		var cluster string
		var cw int
		cluster, rest, cw, state = uniseg.FirstGraphemeClusterInString(rest, state)
		if cw <= 0 {
			continue
		}
		if col < 0 {
			col += cw
			continue
		}
		if col+cw > c.w {
			break
		}
		for dx := 0; dx < cw; dx++ {
			c.clearWide(col+dx, y)
		}
		c.cells[y*c.w+col] = canvasCell{cluster: cluster, width: cw, kind: kind}
		for dx := 1; dx < cw; dx++ {
			c.cells[y*c.w+col+dx] = canvasCell{cont: true, kind: kind}
		}
		col += cw
	}
}

// writeCentered writes s centered inside [x, x+width) on row y.
func (c *canvas) writeCentered(x, y, width int, s string, kind Kind) {
	tw := uniseg.StringWidth(s)
	start := x + (width-tw)/2
	if start < x {
		start = x
	}
	c.writeText(start, y, s, kind)
}

// drawEdgeBit merges a directional edge bitmask into (x, y), turning
// perpendicular crossings into ┼ and T-joins into ┬/┴/├/┤. Box borders
// and text cells are never clobbered.
func (c *canvas) drawEdgeBit(x, y int, mask uint8, st lineStyle) {
	cell := c.at(x, y)
	if cell == nil {
		return
	}
	// Never overwrite box interiors, box borders, or arrowheads.
	switch cell.kind {
	case KindBoxBorder, KindDecisionBorder, KindNodeText, KindArrow, KindNoteBorder, KindNoteText:
		return
	}
	if cell.kind == KindEdge {
		cell.edgeMask |= mask
		if st == lineThick {
			cell.edgeStyle = lineThick
		}
		cell.cluster = string(edgeRune(cell.edgeMask, cell.edgeStyle))
		return
	}
	c.clearWide(x, y)
	c.cells[y*c.w+x] = canvasCell{
		cluster:   string(edgeRune(mask, st)),
		width:     1,
		kind:      KindEdge,
		edgeMask:  mask,
		edgeStyle: st,
	}
}

// drawHLine draws a horizontal edge from x1 to x2 (inclusive) on row y.
// Endpoints receive only the inward direction bits unless includeEnds
// is true, letting corners merge cleanly with vertical drops.
func (c *canvas) drawHLine(x1, x2, y int, st lineStyle) {
	if x1 == x2 {
		return
	}
	if x1 > x2 {
		x1, x2 = x2, x1
	}
	for x := x1; x <= x2; x++ {
		var mask uint8
		if x > x1 {
			mask |= dirLeft
		}
		if x < x2 {
			mask |= dirRight
		}
		c.drawEdgeBit(x, y, mask, st)
	}
}

// drawVLine draws a vertical edge from y1 to y2 (inclusive) on column x.
func (c *canvas) drawVLine(x, y1, y2 int, st lineStyle) {
	if y1 == y2 {
		c.drawEdgeBit(x, y1, dirUp|dirDown, st)
		return
	}
	if y1 > y2 {
		y1, y2 = y2, y1
	}
	for y := y1; y <= y2; y++ {
		var mask uint8
		if y > y1 {
			mask |= dirUp
		}
		if y < y2 {
			mask |= dirDown
		}
		c.drawEdgeBit(x, y, mask, st)
	}
}

// attachPort upgrades a box border character at (x, y) to a T-junction
// facing outDir so an outgoing edge visibly plugs into the box frame.
func (c *canvas) attachPort(x, y int, outDir uint8) {
	cell := c.at(x, y)
	if cell == nil {
		return
	}
	if cell.kind != KindBoxBorder && cell.kind != KindDecisionBorder {
		return
	}
	switch cell.cluster {
	case "─":
		if outDir == dirDown {
			cell.cluster = "┬"
		} else if outDir == dirUp {
			cell.cluster = "┴"
		}
	case "│":
		if outDir == dirRight {
			cell.cluster = "├"
		} else if outDir == dirLeft {
			cell.cluster = "┤"
		}
	case "═":
		if outDir == dirDown {
			cell.cluster = "╤"
		} else if outDir == dirUp {
			cell.cluster = "╧"
		}
	case "║":
		if outDir == dirRight {
			cell.cluster = "╟"
		} else if outDir == dirLeft {
			cell.cluster = "╢"
		}
	}
}

// drawBox paints a node box at (x, y) with dimensions (w, h) in the
// requested nodeShape, centering label lines inside the interior.
func (c *canvas) drawBox(x, y, w, h int, shape nodeShape, lines []string) {
	if w < 3 || h < 3 {
		return
	}
	tl, tr, bl, br, hz, vt := '┌', '┐', '└', '┘', '─', '│'
	borderKind := KindBoxBorder
	switch shape {
	case shapeRound, shapeCircle:
		tl, tr, bl, br = '╭', '╮', '╰', '╯'
	case shapeDiamond:
		tl, tr, bl, br = '╭', '╮', '╰', '╯'
		borderKind = KindDecisionBorder
	case shapeDouble:
		tl, tr, bl, br, hz, vt = '╔', '╗', '╚', '╝', '═', '║'
	case shapeCylinder:
		tl, tr, bl, br = '╭', '╮', '╰', '╯'
	}

	// Fill interior with spaces first so earlier background frames (such
	// as subgraph borders) stay behind the box.
	for row := y; row < y+h; row++ {
		for col := x; col < x+w; col++ {
			c.setRune(col, row, ' ', KindNodeText)
		}
	}

	c.setRune(x, y, tl, borderKind)
	c.setRune(x+w-1, y, tr, borderKind)
	c.setRune(x, y+h-1, bl, borderKind)
	c.setRune(x+w-1, y+h-1, br, borderKind)
	for col := x + 1; col < x+w-1; col++ {
		c.setRune(col, y, hz, borderKind)
		c.setRune(col, y+h-1, hz, borderKind)
	}
	for row := y + 1; row < y+h-1; row++ {
		c.setRune(x, row, vt, borderKind)
		c.setRune(x+w-1, row, vt, borderKind)
	}

	// Decision nodes carry a ◇ badge on the top border so they stay
	// unmistakable even on monochrome terminals.
	if shape == shapeDiamond && w >= 7 {
		c.setRune(x+2, y, ' ', borderKind)
		c.setRune(x+3, y, '◇', borderKind)
		c.setRune(x+4, y, ' ', borderKind)
	} else if shape == shapeDiamond && w >= 5 {
		c.setRune(x+w/2, y, '◇', borderKind)
	}

	// Cylinder/database nodes draw a horizontal cap line under the top
	// curve when tall enough to accommodate it.
	textTop := y + 1
	if shape == shapeCylinder && h >= len(lines)+3 {
		c.setRune(x, y+1, '├', borderKind)
		c.setRune(x+w-1, y+1, '┤', borderKind)
		for col := x + 1; col < x+w-1; col++ {
			c.setRune(col, y+1, '─', borderKind)
		}
		textTop = y + 2
	}

	innerW := w - 2
	for i, l := range lines {
		if textTop+i >= y+h-1 {
			break
		}
		c.writeCentered(x+1, textTop+i, innerW, l, KindNodeText)
	}
}

// drawFrame paints a light labelled frame (used for subgraphs and
// sequence control blocks) without clobbering existing box content.
func (c *canvas) drawFrame(x, y, w, h int, title string, borderKind, titleKind Kind) {
	if w < 4 || h < 3 {
		return
	}
	putIfEmpty := func(px, py int, r rune, k Kind) {
		cell := c.at(px, py)
		if cell == nil || cell.kind != KindSpace {
			return
		}
		c.setRune(px, py, r, k)
	}
	putIfEmpty(x, y, '┌', borderKind)
	putIfEmpty(x+w-1, y, '┐', borderKind)
	putIfEmpty(x, y+h-1, '└', borderKind)
	putIfEmpty(x+w-1, y+h-1, '┘', borderKind)
	for col := x + 1; col < x+w-1; col++ {
		putIfEmpty(col, y, '─', borderKind)
		putIfEmpty(col, y+h-1, '─', borderKind)
	}
	for row := y + 1; row < y+h-1; row++ {
		putIfEmpty(x, row, '│', borderKind)
		putIfEmpty(x+w-1, row, '│', borderKind)
	}
	if title != "" && w > 6 {
		clipped := truncateWidth(title, w-6)
		c.writeText(x+2, y, " "+clipped+" ", titleKind)
	}
}

// toGrid converts the canvas into trimmed Rows bounded by maxWidth,
// dropping empty leading/trailing rows and trailing spaces per row.
func (c *canvas) toGrid(maxWidth int) Grid {
	firstRow, lastRow := -1, -1
	for y := 0; y < c.h; y++ {
		if c.rowNonEmpty(y) {
			if firstRow < 0 {
				firstRow = y
			}
			lastRow = y
		}
	}
	if firstRow < 0 {
		return Grid{}
	}
	rows := make([]Row, 0, lastRow-firstRow+1)
	for y := firstRow; y <= lastRow; y++ {
		rows = append(rows, c.extractRow(y, maxWidth))
	}
	return Grid{Rows: rows}
}

// rowNonEmpty reports whether row y has any non-space cell.
func (c *canvas) rowNonEmpty(y int) bool {
	base := y * c.w
	for x := 0; x < c.w; x++ {
		cell := c.cells[base+x]
		if !cell.cont && cell.cluster != " " && cell.cluster != "" {
			return true
		}
	}
	return false
}

// extractRow converts one canvas row into a trimmed Row capped at
// maxWidth terminal cells.
func (c *canvas) extractRow(y, maxWidth int) Row {
	base := y * c.w
	limit := c.w
	if maxWidth > 0 && limit > maxWidth {
		limit = maxWidth
	}
	last := -1
	for x := 0; x < limit; x++ {
		cell := c.cells[base+x]
		if cell.cont {
			continue
		}
		if cell.cluster != " " && cell.cluster != "" {
			// Skip wide clusters that would spill past limit.
			if x+cell.width <= limit {
				last = x
			}
		}
	}
	if last < 0 {
		return Row{}
	}
	var runes []rune
	var kinds []Kind
	for x := 0; x <= last; x++ {
		cell := c.cells[base+x]
		if cell.cont {
			continue
		}
		if x+cell.width > limit {
			break
		}
		for _, ru := range cell.cluster {
			runes = append(runes, ru)
			kinds = append(kinds, cell.kind)
		}
	}
	return Row{Runes: runes, Kinds: kinds}
}

// edgeRune maps a 4-direction connectivity mask and lineStyle onto its
// Unicode box-drawing glyph.
func edgeRune(mask uint8, st lineStyle) rune {
	switch mask {
	case dirUp, dirDown, dirUp | dirDown:
		switch st {
		case lineDotted:
			return '┆'
		case lineThick:
			return '┃'
		default:
			return '│'
		}
	case dirLeft, dirRight, dirLeft | dirRight:
		switch st {
		case lineDotted:
			return '┄'
		case lineThick:
			return '━'
		default:
			return '─'
		}
	case dirRight | dirDown:
		if st == lineThick {
			return '┏'
		}
		return '┌'
	case dirLeft | dirDown:
		if st == lineThick {
			return '┓'
		}
		return '┐'
	case dirRight | dirUp:
		if st == lineThick {
			return '┗'
		}
		return '└'
	case dirLeft | dirUp:
		if st == lineThick {
			return '┛'
		}
		return '┘'
	case dirLeft | dirRight | dirDown:
		if st == lineThick {
			return '┳'
		}
		return '┬'
	case dirLeft | dirRight | dirUp:
		if st == lineThick {
			return '┻'
		}
		return '┴'
	case dirUp | dirDown | dirRight:
		if st == lineThick {
			return '┣'
		}
		return '├'
	case dirUp | dirDown | dirLeft:
		if st == lineThick {
			return '┫'
		}
		return '┤'
	case dirUp | dirDown | dirLeft | dirRight:
		if st == lineThick {
			return '╋'
		}
		return '┼'
	default:
		return '─'
	}
}

// wrapLabel splits a multi-line label so every resulting line is at
// most maxW cells wide, breaking at whitespace when possible and
// falling back to cluster-safe hard breaks for long tokens.
func wrapLabel(lines []string, maxW int) []string {
	if maxW < 4 {
		maxW = 4
	}
	var out []string
	for _, raw := range lines {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		if uniseg.StringWidth(raw) <= maxW {
			out = append(out, raw)
			continue
		}
		words := strings.Fields(raw)
		cur := ""
		curW := 0
		for _, word := range words {
			ww := uniseg.StringWidth(word)
			if curW == 0 {
				if ww <= maxW {
					cur, curW = word, ww
				} else {
					parts := hardWrapWord(word, maxW)
					out = append(out, parts[:len(parts)-1]...)
					cur = parts[len(parts)-1]
					curW = uniseg.StringWidth(cur)
				}
				continue
			}
			if curW+1+ww <= maxW {
				cur += " " + word
				curW += 1 + ww
			} else {
				out = append(out, cur)
				if ww <= maxW {
					cur, curW = word, ww
				} else {
					parts := hardWrapWord(word, maxW)
					out = append(out, parts[:len(parts)-1]...)
					cur = parts[len(parts)-1]
					curW = uniseg.StringWidth(cur)
				}
			}
		}
		if cur != "" {
			out = append(out, cur)
		}
	}
	if len(out) == 0 {
		out = []string{""}
	}
	return out
}

// hardWrapWord splits a single token wider than maxW along grapheme
// cluster boundaries.
func hardWrapWord(word string, maxW int) []string {
	var parts []string
	var buf strings.Builder
	w := 0
	state := -1
	for rest := word; rest != ""; {
		var cluster string
		var cw int
		cluster, rest, cw, state = uniseg.FirstGraphemeClusterInString(rest, state)
		if w+cw > maxW && w > 0 {
			parts = append(parts, buf.String())
			buf.Reset()
			w = 0
		}
		buf.WriteString(cluster)
		w += cw
	}
	if buf.Len() > 0 {
		parts = append(parts, buf.String())
	}
	return parts
}

// truncateWidth clips s to at most maxW cells on cluster boundaries,
// appending an ellipsis when truncated.
func truncateWidth(s string, maxW int) string {
	if maxW <= 0 {
		return ""
	}
	if uniseg.StringWidth(s) <= maxW {
		return s
	}
	if maxW == 1 {
		return "…"
	}
	var buf strings.Builder
	w := 0
	state := -1
	for rest := s; rest != ""; {
		var cluster string
		var cw int
		cluster, rest, cw, state = uniseg.FirstGraphemeClusterInString(rest, state)
		if w+cw > maxW-1 {
			break
		}
		buf.WriteString(cluster)
		w += cw
	}
	buf.WriteRune('…')
	return buf.String()
}

// maxLineWidth returns the widest display width among lines.
func maxLineWidth(lines []string) int {
	w := 0
	for _, l := range lines {
		if lw := uniseg.StringWidth(l); lw > w {
			w = lw
		}
	}
	return w
}
