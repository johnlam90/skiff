// =============================================================================
// File: internal/mermaid/parse_test.go
// Author: John Lam <johnlam90@gmail.com>
// Created: 2026-12-28
// Copyright: 2026 John Lam. All rights reserved.
// =============================================================================

package mermaid

import (
	"reflect"
	"testing"
)

// TestParseFlowchart_QuotedBreaksShapesAndPipeLabels pins parsing of
// quoted multi-line labels with <br/>, diamond decision nodes, angle
// brackets inside pipe edge labels (<KEY>), and bare node reuse.
func TestParseFlowchart_QuotedBreaksShapesAndPipeLabels(t *testing.T) {
	src := `flowchart TD
    %% comment to ignore
    T1["systemd: watch.timer<br/>(every 3h – open)"] --> S["tools/watch.py"]
    T2["followups.timer"] --> S
    S -->|Writes rca/<KEY>.md| G1{"Human Gate 1:<br/>Approve Fix?"}
    G1 -.->|Reply only| J(["Done"])
`
	hdr, body := splitDiagramHeader(src)
	g, ok := parseFlowchart(hdr, body)
	if !ok {
		t.Fatal("parseFlowchart failed")
	}
	if g.dir != dirTD {
		t.Fatalf("dir = %v, want dirTD", g.dir)
	}
	if len(g.nodes) != 5 || len(g.edges) != 4 {
		t.Fatalf("got %d nodes and %d edges, want 5 and 4", len(g.nodes), len(g.edges))
	}
	wantT1 := []string{"systemd: watch.timer", "(every 3h – open)"}
	if !reflect.DeepEqual(g.nodeByID["T1"].label, wantT1) {
		t.Fatalf("T1 label = %q, want %q", g.nodeByID["T1"].label, wantT1)
	}
	if g.nodeByID["G1"].shape != shapeDiamond {
		t.Fatalf("G1 shape = %v, want shapeDiamond", g.nodeByID["G1"].shape)
	}
	if g.nodeByID["J"].shape != shapeRound {
		t.Fatalf("J shape = %v, want shapeRound", g.nodeByID["J"].shape)
	}
	if got := g.edges[2].label; !reflect.DeepEqual(got, []string{"Writes rca/<KEY>.md"}) {
		t.Fatalf("edge 2 label = %q, want <KEY> preserved", got)
	}
	if g.edges[3].style != lineDotted {
		t.Fatalf("edge 3 style = %v, want lineDotted", g.edges[3].style)
	}
}

// TestParseFlowchart_ChainedAmpersandInlineAndSubgraphs pins advanced
// flowchart syntax: chained arrows, `&` fan-in/out, inline labels,
// semicolons, class shorthand, frontmatter, and subgraphs.
func TestParseFlowchart_ChainedAmpersandInlineAndSubgraphs(t *testing.T) {
	src := `---
title: Demo
---
graph LR
    subgraph api [API Layer]
        A[Client]:::pub & B[CLI] -- sends --> C[(DB)] ==> D((Out))
    end
    classDef pub fill:#fff;
    C --- E[Logs]; E -. opt .-> D
`
	hdr, body := splitDiagramHeader(src)
	g, ok := parseFlowchart(hdr, body)
	if !ok {
		t.Fatal("parseFlowchart failed")
	}
	if g.dir != dirLR {
		t.Fatalf("dir = %v, want dirLR", g.dir)
	}
	if len(g.subgraphs) != 1 || g.subgraphs[0].title != "API Layer" {
		t.Fatalf("subgraphs = %+v", g.subgraphs)
	}
	if g.nodeByID["A"].subgraphID != "api" || g.nodeByID["E"].subgraphID != "" {
		t.Fatalf("subgraph membership wrong: A=%q E=%q", g.nodeByID["A"].subgraphID, g.nodeByID["E"].subgraphID)
	}
	if g.nodeByID["C"].shape != shapeCylinder || g.nodeByID["D"].shape != shapeCircle {
		t.Fatalf("shapes wrong: C=%v D=%v", g.nodeByID["C"].shape, g.nodeByID["D"].shape)
	}
	// A->C, B->C, C->D, C->E, E->D = 5 edges.
	if len(g.edges) != 5 {
		t.Fatalf("got %d edges, want 5", len(g.edges))
	}
	if !reflect.DeepEqual(g.edges[0].label, []string{"sends"}) {
		t.Fatalf("inline label = %q, want [sends]", g.edges[0].label)
	}
	if g.edges[2].style != lineThick {
		t.Fatalf("==> should be lineThick, got %v", g.edges[2].style)
	}
}

// TestParseStateDiagram_TransitionsAndTerminals pins stateDiagram-v2
// parsing including [*] start/end markers and transition labels.
func TestParseStateDiagram_TransitionsAndTerminals(t *testing.T) {
	src := `stateDiagram-v2
    [*] --> Idle
    Idle --> Running : start
    Running --> [*]
`
	_, body := splitDiagramHeader(src)
	g, ok := parseStateDiagram(body)
	if !ok {
		t.Fatal("parseStateDiagram failed")
	}
	if len(g.nodes) != 4 || len(g.edges) != 3 {
		t.Fatalf("got %d nodes and %d edges, want 4 and 3", len(g.nodes), len(g.edges))
	}
	if g.nodeByID["__start"].label[0] != "●" || g.nodeByID["__end"].label[0] != "◉" {
		t.Fatalf("start/end glyphs wrong: %q / %q", g.nodeByID["__start"].label, g.nodeByID["__end"].label)
	}
}
