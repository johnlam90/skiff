// =============================================================================
// File: internal/mermaid/layout_test.go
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

// pipelineDiagram is the 14-node, 15-edge real-world flowchart with
// multi-line <br/> labels, diamond human gates, 3-way fan-out, and
// skip-layer edges that motivated native Mermaid rendering.
const pipelineDiagram = `flowchart TD
    T1["systemd: svlab-jira-watch.timer<br/>(every 3h – open NSV0 JQL)"] --> S["tools/svlab_jira_watch.py"]
    T2["systemd: svlab-jira-followups.timer<br/>(every 15m – watched/replied tickets)"] --> S
    S -->|New / updated ticket| N1["Teams Adaptive Card<br/>(immediate alert)"]
    S -->|Watched reply / status / close / reopen| N3["Teams Adaptive Card<br/>(follow-up delta)"]
    S -->|Spawn non-focus-stealing Rex tab| W1["Worker: Claude Opus 5.5<br/>Strictly READ-ONLY RCA"]
    W1 -->|Writes rca/<KEY>.md| V1["Manager & Verifier: omp<br/>Independent live read-only audit"]
    V1 -->|VERIFIED / WITH NOTES / NEEDS REWORK| N2["Teams Adaptive Card<br/>(TL;DR, evidence, fix plan, draft reply)"]
    N2 --> G1{"Human Gate 1:<br/>Approve Fix?"}
    G1 -->|Reply only| G2{"Human Gate 2:<br/>Approve Jira Comment?"}
    G1 -->|Explicit go-ahead| W2["Worker resumes same Rex session<br/>Executes approved fix plan"]
    W2 -->|Writes fixes/<KEY>.md| V2["Manager & Verifier: omp<br/>Independent post-fix live verification"]
    V2 -->|PASS / PASS WITH NOTES / FAIL| G2
    G2 -->|Approved| J["jira-comment posts reply<br/>+ auto-enrolls in 15m watchlist"]
    V1 --> R["Auto-sync git register<br/>svlab-tickets.json + SVLAB-TICKETS.md"]
    V2 --> R
`

// gridText flattens a Grid into a newline-joined string for assertions.
func gridText(g Grid) string {
	lines := make([]string, len(g.Rows))
	for i, r := range g.Rows {
		lines[i] = r.String()
	}
	return strings.Join(lines, "\n")
}

// TestRenderFlowchart_PipelineDiagramFitsWidths pins rendering of the
// full 14-node pipeline across realistic terminal pane widths: every
// node and key edge label survives, decision gates carry ◇, and no row
// exceeds maxWidth.
func TestRenderFlowchart_PipelineDiagramFitsWidths(t *testing.T) {
	for _, width := range []int{80, 100, 120, 140} {
		grid, ok := Render(pipelineDiagram, width)
		if !ok {
			t.Fatalf("width %d: Render returned ok=false", width)
		}
		for i, r := range grid.Rows {
			if len(r.Runes) != len(r.Kinds) {
				t.Fatalf("width %d row %d: runes %d != kinds %d", width, i, len(r.Runes), len(r.Kinds))
			}
			if w := uniseg.StringWidth(r.String()); w > width {
				t.Fatalf("width %d row %d exceeds budget (%d > %d): %q", width, i, w, width, r.String())
			}
		}
		out := gridText(grid)
		if width == 120 {
			t.Logf("Rendered at width %d (%d rows):\n%s", width, len(grid.Rows), out)
		}
		for _, want := range []string{
			"svlab-jira-watch.timer",
			"svlab_jira_watch.py",
			"Teams Adaptive Card",
			"Claude Opus 5.5",
			"Human Gate 1:",
			"Human Gate 2:",
			"Approve Fix?",
			"Approve Jira Comment?",
			"jira-comment",
			"Auto-sync git register",
			"Writes rca/<KEY>.md",
			"Reply only",
			"Approved",
			"◇",
			"▼",
		} {
			if !strings.Contains(out, want) {
				t.Fatalf("width %d: output missing %q:\n%s", width, want, out)
			}
		}
	}
}

// TestRenderFlowchart_CyclesAndDirections pins cycle breaking (back
// edges draw ▲ without infinite loops), BT inversion, LR horizontal
// layout, and LR->TD fallback when a horizontal chain overflows maxWidth.
func TestRenderFlowchart_CyclesAndDirections(t *testing.T) {
	// Cycle with back-edge.
	cycleSrc := "flowchart TD\n  A[Start] --> B[Work]\n  B --> C[Check]\n  C -->|retry| A\n"
	grid, ok := Render(cycleSrc, 80)
	if !ok {
		t.Fatal("cycle flowchart failed")
	}
	out := gridText(grid)
	if !strings.Contains(out, "▲") || !strings.Contains(out, "retry") {
		t.Fatalf("back-edge missing upward arrow or label:\n%s", out)
	}

	// Compact LR stays horizontal (▸ arrows).
	lrSrc := "flowchart LR\n  A[Input] -->|parse| B[Process] --> C[Output]\n"
	lrGrid, ok := Render(lrSrc, 100)
	if !ok {
		t.Fatal("LR flowchart failed")
	}
	lrOut := gridText(lrGrid)
	if !strings.Contains(lrOut, "▸") || !strings.Contains(lrOut, "parse") {
		t.Fatalf("LR layout should render horizontal arrows:\n%s", lrOut)
	}

	// Long LR chain in a narrow pane reflows vertically (▼) instead of clipping.
	longLR := "flowchart LR\n  A[Stage One] --> B[Stage Two] --> C[Stage Three] --> D[Stage Four] --> E[Stage Five]\n"
	narrowGrid, ok := Render(longLR, 40)
	if !ok {
		t.Fatal("narrow LR fallback failed")
	}
	narrowOut := gridText(narrowGrid)
	if !strings.Contains(narrowOut, "Stage Five") || !strings.Contains(narrowOut, "▼") {
		t.Fatalf("narrow LR should reflow vertically and keep all stages:\n%s", narrowOut)
	}
	for _, r := range narrowGrid.Rows {
		if w := uniseg.StringWidth(r.String()); w > 40 {
			t.Fatalf("narrow reflow row exceeds 40: %q", r.String())
		}
	}

	// BT points arrows upward.
	btGrid, ok := Render("flowchart BT\n  Bottom[Leaf] --> Top[Root]\n", 60)
	if !ok {
		t.Fatal("BT flowchart failed")
	}
	if !strings.Contains(gridText(btGrid), "▲") {
		t.Fatalf("BT diagram should point arrows up:\n%s", gridText(btGrid))
	}
}

// TestRenderFlowchart_SubgraphFrame pins subgraph box framing around
// grouped nodes with the subgraph title visible.
func TestRenderFlowchart_SubgraphFrame(t *testing.T) {
	src := `flowchart TD
    subgraph backend [Backend Services]
        API[API] --> DB[(Postgres)]
    end
    Client --> API
`
	grid, ok := Render(src, 80)
	if !ok {
		t.Fatal("subgraph flowchart failed")
	}
	out := gridText(grid)
	if !strings.Contains(out, "Backend Services") || !strings.Contains(out, "Postgres") {
		t.Fatalf("subgraph output missing title or node:\n%s", out)
	}
}
