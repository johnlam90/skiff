// =============================================================================
// File: internal/mermaid/sequence.go
// Author: John Lam <johnlam90@gmail.com>
// Created: 2026-12-28
// Copyright: 2026 John Lam. All rights reserved.
// =============================================================================

package mermaid

import (
	"fmt"
	"strings"

	"github.com/rivo/uniseg"
)

// seqParticipant is one lifeline column in a sequence diagram.
type seqParticipant struct {
	id    string
	label string
	actor bool
}

// seqEventKind distinguishes messages, notes, and control blocks.
type seqEventKind uint8

const (
	seqMsg seqEventKind = iota
	seqNote
	seqBlockStart
	seqBlockElse
	seqBlockEnd
)

// seqEvent is one ordered row item in a sequence diagram.
type seqEvent struct {
	kind       seqEventKind
	from, to   string
	text       string
	style      lineStyle
	arrow      bool
	noteSide   string // "left", "right", "over"
	blockLabel string
}

// seqDiagram is the parsed sequenceDiagram IR.
type seqDiagram struct {
	participants []*seqParticipant
	byID         map[string]*seqParticipant
	events       []seqEvent
	autonumber   bool
}

// ensureParticipant returns an existing participant or appends one on
// first reference.
func (d *seqDiagram) ensureParticipant(id, label string, actor bool) *seqParticipant {
	if p, ok := d.byID[id]; ok {
		if label != "" && p.label == p.id {
			p.label = label
		}
		if actor {
			p.actor = true
		}
		return p
	}
	if label == "" {
		label = id
	}
	p := &seqParticipant{id: id, label: label, actor: actor}
	d.byID[id] = p
	d.participants = append(d.participants, p)
	return p
}

// parseSequence parses the body of a `sequenceDiagram` block.
func parseSequence(body []string) (*seqDiagram, bool) {
	d := &seqDiagram{byID: map[string]*seqParticipant{}}
	for _, rawLine := range body {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		low := strings.ToLower(line)
		if low == "autonumber" {
			d.autonumber = true
			continue
		}
		if strings.HasPrefix(low, "activate ") || strings.HasPrefix(low, "deactivate ") ||
			strings.HasPrefix(low, "title ") || strings.HasPrefix(low, "title:") ||
			strings.HasPrefix(low, "box ") || strings.HasPrefix(low, "link ") {
			continue
		}
		if strings.HasPrefix(low, "participant ") || strings.HasPrefix(low, "actor ") {
			actor := strings.HasPrefix(low, "actor ")
			rest := strings.TrimSpace(line[strings.IndexByte(line, ' ')+1:])
			id, lbl := parseParticipantDecl(rest)
			if id != "" {
				d.ensureParticipant(id, lbl, actor)
			}
			continue
		}
		if low == "end" {
			d.events = append(d.events, seqEvent{kind: seqBlockEnd})
			continue
		}
		if strings.HasPrefix(low, "else") && (len(low) == 4 || low[4] == ' ') {
			lbl := strings.TrimSpace(line[4:])
			d.events = append(d.events, seqEvent{kind: seqBlockElse, blockLabel: "else " + lbl})
			continue
		}
		if strings.HasPrefix(low, "and") && (len(low) == 3 || low[3] == ' ') {
			lbl := strings.TrimSpace(line[3:])
			d.events = append(d.events, seqEvent{kind: seqBlockElse, blockLabel: "and " + lbl})
			continue
		}
		if isSeqBlockOpener(low) {
			d.events = append(d.events, seqEvent{kind: seqBlockStart, blockLabel: line})
			continue
		}
		if strings.HasPrefix(low, "note ") {
			if ev, ok := parseSeqNote(d, line); ok {
				d.events = append(d.events, ev)
			}
			continue
		}
		if ev, ok := parseSeqMessage(d, line); ok {
			d.events = append(d.events, ev)
		}
	}
	return d, len(d.participants) > 0
}

// isSeqBlockOpener reports whether a lowercase line opens a sequence
// control block (`loop`, `alt`, `opt`, `par`, `critical`, `break`).
func isSeqBlockOpener(low string) bool {
	for _, kw := range []string{"loop ", "alt ", "opt ", "par ", "critical ", "break ", "rect "} {
		if strings.HasPrefix(low, kw) {
			return true
		}
	}
	return false
}

// parseParticipantDecl splits `id as Display Name` into (id, label).
func parseParticipantDecl(rest string) (string, string) {
	low := strings.ToLower(rest)
	if idx := strings.Index(low, " as "); idx > 0 {
		id := strings.TrimSpace(rest[:idx])
		lbl := strings.Join(normalizeLabel(rest[idx+4:]), " ")
		return id, lbl
	}
	id := strings.TrimSpace(rest)
	return id, id
}

// parseSeqNote parses `Note right of A: text`, `Note left of A: text`,
// and `Note over A,B: text`.
func parseSeqNote(d *seqDiagram, line string) (seqEvent, bool) {
	col := strings.IndexByte(line, ':')
	if col < 0 {
		return seqEvent{}, false
	}
	head := strings.TrimSpace(line[len("note "):col])
	text := strings.Join(normalizeLabel(line[col+1:]), " ")
	low := strings.ToLower(head)
	ev := seqEvent{kind: seqNote, text: text}
	switch {
	case strings.HasPrefix(low, "right of "):
		id := strings.TrimSpace(head[len("right of "):])
		d.ensureParticipant(id, "", false)
		ev.noteSide, ev.from, ev.to = "right", id, id
		return ev, true
	case strings.HasPrefix(low, "left of "):
		id := strings.TrimSpace(head[len("left of "):])
		d.ensureParticipant(id, "", false)
		ev.noteSide, ev.from, ev.to = "left", id, id
		return ev, true
	case strings.HasPrefix(low, "over "):
		parts := strings.Split(head[len("over "):], ",")
		from := strings.TrimSpace(parts[0])
		to := from
		if len(parts) > 1 {
			to = strings.TrimSpace(parts[len(parts)-1])
		}
		if from == "" {
			return seqEvent{}, false
		}
		d.ensureParticipant(from, "", false)
		d.ensureParticipant(to, "", false)
		ev.noteSide, ev.from, ev.to = "over", from, to
		return ev, true
	default:
		return seqEvent{}, false
	}
}

// parseSeqMessage parses `Alice->>Bob: Hello` and its arrow variants.
func parseSeqMessage(d *seqDiagram, line string) (seqEvent, bool) {
	// Longest operators first so `-->>` matches before `-->` or `->`.
	ops := []struct {
		tok   string
		style lineStyle
		arrow bool
	}{
		{"<<-->>", lineDotted, true},
		{"<<->>", lineSolid, true},
		{"-->>", lineDotted, true},
		{"--x", lineDotted, true},
		{"--)", lineDotted, true},
		{"-->", lineDotted, false},
		{"->>", lineSolid, true},
		{"-x", lineSolid, true},
		{"-)", lineSolid, true},
		{"->", lineSolid, false},
	}
	for _, op := range ops {
		idx := strings.Index(line, op.tok)
		if idx <= 0 {
			continue
		}
		from := strings.TrimSpace(line[:idx])
		rest := line[idx+len(op.tok):]
		// Optional activation +/- marker right after the arrow.
		rest = strings.TrimLeft(rest, "+-")
		var to, msg string
		if col := strings.IndexByte(rest, ':'); col >= 0 {
			to = strings.TrimSpace(rest[:col])
			msg = strings.Join(normalizeLabel(rest[col+1:]), " ")
		} else {
			to = strings.TrimSpace(rest)
		}
		if from == "" || to == "" {
			continue
		}
		d.ensureParticipant(from, "", false)
		d.ensureParticipant(to, "", false)
		return seqEvent{
			kind:  seqMsg,
			from:  from,
			to:    to,
			text:  msg,
			style: op.style,
			arrow: op.arrow,
		}, true
	}
	return seqEvent{}, false
}

// renderSequence lays out a sequenceDiagram onto a width-bounded canvas.
func renderSequence(d *seqDiagram, maxWidth int) (Grid, bool) {
	n := len(d.participants)
	if n == 0 {
		return Grid{}, false
	}
	idxOf := make(map[string]int, n)
	for i, p := range d.participants {
		idxOf[p.id] = i
	}

	// Size participant header boxes, wrapping labels if total width
	// exceeds maxWidth.
	boxW := make([]int, n)
	boxLines := make([][]string, n)
	maxBoxH := 3
	gap := 4
	perCap := max(8, (maxWidth-gap*(n-1))/n-4)
	if perCap > 24 {
		perCap = 24
	}
	for i, p := range d.participants {
		lines := wrapLabel([]string{p.label}, perCap)
		boxLines[i] = lines
		boxW[i] = max(5, maxLineWidth(lines)+4)
		if len(lines)+2 > maxBoxH {
			maxBoxH = len(lines) + 2
		}
	}

	// Compute desired inter-column spacing from adjacent message lengths.
	colGap := make([]int, max(0, n-1))
	for i := range colGap {
		colGap[i] = gap
	}
	for _, ev := range d.events {
		if ev.kind != seqMsg || ev.from == ev.to {
			continue
		}
		a, b := idxOf[ev.from], idxOf[ev.to]
		if a > b {
			a, b = b, a
		}
		if b == a+1 {
			need := min(28, uniseg.StringWidth(ev.text)+4) - (boxW[a]/2 + boxW[b]/2)
			if need > colGap[a] {
				colGap[a] = need
			}
		}
	}

	// Shrink gaps if the total header span overflows maxWidth.
	sumWidth := func() int {
		w := 0
		for i := 0; i < n; i++ {
			w += boxW[i]
			if i < len(colGap) {
				w += colGap[i]
			}
		}
		return w
	}
	for sumWidth() > maxWidth {
		widest := -1
		for i, g := range colGap {
			if g > 2 && (widest < 0 || g > colGap[widest]) {
				widest = i
			}
		}
		if widest < 0 {
			break
		}
		colGap[widest]--
	}

	// Compute lifeline X centers and canvas width.
	boxX := make([]int, n)
	lifeX := make([]int, n)
	x := 0
	for i := 0; i < n; i++ {
		boxX[i] = x
		lifeX[i] = x + boxW[i]/2
		x += boxW[i]
		if i < len(colGap) {
			x += colGap[i]
		}
	}
	canvasW := min(maxWidth, max(x, lifeX[n-1]+12))

	// Precompute vertical row budget.
	rows := maxBoxH + 1 // header + 1 stem
	for _, ev := range d.events {
		switch ev.kind {
		case seqMsg:
			rows += 3
		case seqNote:
			rows += 4
		case seqBlockStart, seqBlockElse, seqBlockEnd:
			rows += 2
		}
	}
	rows++

	c := newCanvas(canvasW, rows)

	// Draw participant header boxes and full-height lifelines.
	for i, p := range d.participants {
		shape := shapeRect
		if p.actor {
			shape = shapeRound
		}
		c.drawBox(boxX[i], 0, boxW[i], maxBoxH, shape, boxLines[i])
		c.attachPort(lifeX[i], maxBoxH-1, dirDown)
		c.drawVLine(lifeX[i], maxBoxH, rows-1, lineSolid)
	}

	// Draw events top-to-bottom.
	y := maxBoxH + 1
	msgNum := 0
	for _, ev := range d.events {
		switch ev.kind {
		case seqMsg:
			text := ev.text
			if d.autonumber {
				msgNum++
				if text != "" {
					text = fmt.Sprintf("%d. %s", msgNum, text)
				} else {
					text = fmt.Sprintf("%d.", msgNum)
				}
			}
			fi, ti := idxOf[ev.from], idxOf[ev.to]
			if fi == ti {
				// Self-call loop to the right of lifeline.
				lx := lifeX[fi]
				loopW := min(4, max(2, canvasW-lx-2))
				c.drawHLine(lx, lx+loopW, y, ev.style)
				c.drawVLine(lx+loopW, y, y+1, ev.style)
				c.drawHLine(lx+1, lx+loopW, y+1, ev.style)
				c.setRune(lx+1, y+1, '◂', KindArrow)
				if text != "" && lx+loopW+2 < canvasW {
					c.writeText(lx+loopW+2, y, truncateWidth(text, canvasW-(lx+loopW+2)), KindEdgeLabel)
				}
				y += 3
				continue
			}
			x1, x2 := lifeX[fi], lifeX[ti]
			lo, hi := x1, x2
			if lo > hi {
				lo, hi = hi, lo
			}
			span := hi - lo - 1
			if text != "" && span > 1 {
				lbl := truncateWidth(text, max(1, canvasW-lo-2))
				c.writeCentered(lo+1, y, max(span, uniseg.StringWidth(lbl)), lbl, KindEdgeLabel)
			}
			arrowY := y + 1
			if x1 < x2 {
				if x1+1 <= x2-2 {
					c.drawHLine(x1, x2-1, arrowY, ev.style)
				}
				if ev.arrow {
					c.setRune(x2-1, arrowY, '▸', KindArrow)
				}
			} else {
				if x2+2 <= x1-1 {
					c.drawHLine(x2+1, x1, arrowY, ev.style)
				}
				if ev.arrow {
					c.setRune(x2+1, arrowY, '◂', KindArrow)
				}
			}
			y += 3

		case seqNote:
			fi, ti := idxOf[ev.from], idxOf[ev.to]
			nw := min(canvasW-2, max(9, uniseg.StringWidth(ev.text)+4))
			var nx int
			switch ev.noteSide {
			case "right":
				nx = lifeX[fi] + 2
			case "left":
				nx = lifeX[fi] - nw - 1
			default:
				nx = (lifeX[fi]+lifeX[ti])/2 - nw/2
			}
			if nx < 0 {
				nx = 0
			}
			if nx+nw > canvasW {
				nx = max(0, canvasW-nw)
			}
			clipped := truncateWidth(ev.text, nw-4)
			drawNoteBox(c, nx, y, nw, clipped)
			y += 4

		case seqBlockStart:
			lbl := "┌─ " + truncateWidth(ev.blockLabel, max(4, canvasW-6)) + " ─"
			c.writeText(0, y, lbl, KindSubgraphTitle)
			y += 2
		case seqBlockElse:
			lbl := "├─ " + truncateWidth(ev.blockLabel, max(4, canvasW-6)) + " ─"
			c.writeText(0, y, lbl, KindSubgraphTitle)
			y += 2
		case seqBlockEnd:
			c.writeText(0, y, "└────────", KindSubgraphBorder)
			y += 2
		}
	}

	return c.toGrid(maxWidth), true
}

// drawNoteBox paints a 3-row note callout box in KindNoteBorder/KindNoteText.
func drawNoteBox(c *canvas, x, y, w int, text string) {
	if w < 5 {
		return
	}
	c.setRune(x, y, '┌', KindNoteBorder)
	c.setRune(x+w-1, y, '┐', KindNoteBorder)
	c.setRune(x, y+1, '│', KindNoteBorder)
	c.setRune(x+w-1, y+1, '│', KindNoteBorder)
	c.setRune(x, y+2, '└', KindNoteBorder)
	c.setRune(x+w-1, y+2, '┘', KindNoteBorder)
	for col := x + 1; col < x+w-1; col++ {
		c.setRune(col, y, '─', KindNoteBorder)
		c.setRune(col, y+1, ' ', KindNoteText)
		c.setRune(col, y+2, '─', KindNoteBorder)
	}
	c.writeCentered(x+1, y+1, w-2, text, KindNoteText)
}
