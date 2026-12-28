// =============================================================================
// File: internal/mermaid/canvas_test.go
// Author: John Lam <johnlam90@gmail.com>
// Created: 2026-12-28
// Copyright: 2026 John Lam. All rights reserved.
// =============================================================================

package mermaid

import (
	"strings"
	"testing"

	"github.com/rivo/uniseg"
)

// TestCanvas_EdgeJunctionMerging pins orthogonal line merging: crossing
// lines form ┼ and a drop from a horizontal bus forms ┬ without
// clobbering box borders.
func TestCanvas_EdgeJunctionMerging(t *testing.T) {
	c := newCanvas(10, 5)
	c.drawHLine(1, 7, 2, lineSolid)
	c.drawVLine(4, 0, 4, lineSolid)
	if got := c.at(4, 2).cluster; got != "┼" {
		t.Fatalf("crossing glyph = %q, want ┼", got)
	}

	c2 := newCanvas(10, 5)
	c2.drawHLine(1, 7, 1, lineSolid)
	c2.drawVLine(4, 1, 4, lineSolid)
	if got := c2.at(4, 1).cluster; got != "┬" {
		t.Fatalf("tee glyph = %q, want ┬", got)
	}
}

// TestCanvas_WideClustersStayInBudgetAndAligned pins cluster-safe
// writing and serialization for CJK and emoji labels so rune/kind counts
// stay equal and no wide glyph overflows maxWidth.
func TestCanvas_WideClustersStayInBudgetAndAligned(t *testing.T) {
	c := newCanvas(12, 3)
	c.drawBox(0, 0, 12, 3, shapeRect, []string{"日本語A"})
	g := c.toGrid(12)
	if len(g.Rows) != 3 {
		t.Fatalf("expected 3 rows, got %d", len(g.Rows))
	}
	for i, r := range g.Rows {
		if len(r.Runes) != len(r.Kinds) {
			t.Fatalf("row %d: runes %d != kinds %d", i, len(r.Runes), len(r.Kinds))
		}
		if w := uniseg.StringWidth(r.String()); w > 12 {
			t.Fatalf("row %d exceeds width 12: %q (%d)", i, r.String(), w)
		}
	}
	if !strings.Contains(g.Rows[1].String(), "日本語A") {
		t.Fatalf("CJK label lost: %q", g.Rows[1].String())
	}
}

// TestCanvas_DiamondAndCylinderShapes pins distinct visual frames for
// decision gates (◇ badge + KindDecisionBorder) and database cylinders.
func TestCanvas_DiamondAndCylinderShapes(t *testing.T) {
	c := newCanvas(16, 4)
	c.drawBox(0, 0, 14, 3, shapeDiamond, []string{"Approve?"})
	if !strings.Contains(c.extractRow(0, 16).String(), "◇") {
		t.Fatalf("diamond top border missing ◇: %q", c.extractRow(0, 16).String())
	}
	if c.at(0, 0).kind != KindDecisionBorder {
		t.Fatalf("diamond corner kind = %v, want KindDecisionBorder", c.at(0, 0).kind)
	}

	c2 := newCanvas(16, 5)
	c2.drawBox(0, 0, 12, 4, shapeCylinder, []string{"DB"})
	if !strings.HasPrefix(c2.extractRow(1, 16).String(), "├") {
		t.Fatalf("cylinder missing cap separator: %q", c2.extractRow(1, 16).String())
	}
}

// TestWrapLabel_BreaksAtSpacesAndHardWrapsLongWords pins label wrapping
// so narrow widths stay inside the requested cell budget.
func TestWrapLabel_BreaksAtSpacesAndHardWrapsLongWords(t *testing.T) {
	got := wrapLabel([]string{"VERIFIED / WITH NOTES / NEEDS REWORK"}, 18)
	if len(got) < 2 {
		t.Fatalf("expected multi-line wrap, got %q", got)
	}
	for _, l := range got {
		if w := uniseg.StringWidth(l); w > 18 {
			t.Fatalf("wrapped line %q is %d cells > 18", l, w)
		}
	}
	hard := wrapLabel([]string{"abcdefghijklmnopqrstuvwxyz"}, 10)
	if len(hard) != 3 {
		t.Fatalf("expected 3 hard-wrapped chunks, got %q", hard)
	}
}
