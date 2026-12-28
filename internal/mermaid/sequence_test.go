// =============================================================================
// File: internal/mermaid/sequence_test.go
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

// TestRenderSequence_MessagesNotesAndBlocks pins sequenceDiagram
// rendering: participant boxes, lifelines, solid/dashed arrows in both
// directions, self-calls, notes, autonumber, and loop/alt markers.
func TestRenderSequence_MessagesNotesAndBlocks(t *testing.T) {
	src := `sequenceDiagram
    autonumber
    actor U as User
    participant A as API
    participant DB as Database
    U->>A: POST /login
    Note right of A: Validate JWT
    loop Retry
        A->>DB: SELECT user
        DB-->>A: row
    end
    A->>A: Sign token
    A-->>U: 200 OK
`
	grid, ok := Render(src, 90)
	if !ok {
		t.Fatal("Render sequenceDiagram failed")
	}
	out := gridText(grid)
	for _, r := range grid.Rows {
		if len(r.Runes) != len(r.Kinds) {
			t.Fatalf("rune/kind mismatch: %d vs %d", len(r.Runes), len(r.Kinds))
		}
		if w := uniseg.StringWidth(r.String()); w > 90 {
			t.Fatalf("sequence row exceeds 90 (%d): %q", w, r.String())
		}
	}
	for _, want := range []string{
		"User", "API", "Database",
		"1. POST /login", "Validate JWT",
		"loop Retry", "Sign token", "200 OK",
		"▸", "◂", "┄",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("sequence output missing %q:\n%s", want, out)
		}
	}
}
