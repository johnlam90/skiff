// =============================================================================
// File: internal/mermaid/mermaid_test.go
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

// TestRender_DispatchesSupportedTypes pins the top-level dispatch for
// flowchart, graph, stateDiagram-v2, and sequenceDiagram blocks.
func TestRender_DispatchesSupportedTypes(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want string
	}{
		{"flowchart", "flowchart TD\n  A[Start] --> B[End]\n", "Start"},
		{"graph", "graph LR\n  A(One) --> B(Two)\n", "Two"},
		{"state", "stateDiagram-v2\n  [*] --> Idle\n  Idle --> Active : wake\n", "Active"},
		{"sequence", "sequenceDiagram\n  Alice->>Bob: Ping\n  Bob-->>Alice: Pong\n", "Ping"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			grid, ok := Render(tc.src, 80)
			if !ok {
				t.Fatalf("Render(%s) returned ok=false", tc.name)
			}
			var all []string
			for _, r := range grid.Rows {
				if len(r.Runes) != len(r.Kinds) {
					t.Fatalf("row rune/kind mismatch: %d vs %d", len(r.Runes), len(r.Kinds))
				}
				if w := uniseg.StringWidth(r.String()); w > 80 {
					t.Fatalf("row %q exceeds budget 80 (%d cells)", r.String(), w)
				}
				all = append(all, r.String())
			}
			if !strings.Contains(strings.Join(all, "\n"), tc.want) {
				t.Fatalf("output missing %q:\n%s", tc.want, strings.Join(all, "\n"))
			}
		})
	}
}

// TestRender_UnsupportedAndDegenerateReturnFalse pins graceful fallback:
// unknown diagram types, empty input, and impossibly narrow panes return
// ok=false so mdrender falls back to showing the raw code block.
func TestRender_UnsupportedAndDegenerateReturnFalse(t *testing.T) {
	for _, tc := range []struct {
		name  string
		src   string
		width int
	}{
		{"empty", "", 80},
		{"comments only", "%% just a comment\n", 80},
		{"unsupported pie", "pie title Pets\n  \"Dogs\" : 386\n", 80},
		{"unsupported gantt", "gantt\n  title Plan\n", 80},
		{"too narrow", "flowchart TD\n  A --> B\n", 8},
		{"no nodes", "flowchart TD\n  %% empty\n", 80},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, ok := Render(tc.src, tc.width); ok {
				t.Fatalf("Render(%s) unexpectedly returned ok=true", tc.name)
			}
		})
	}
}
