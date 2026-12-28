// =============================================================================
// File: internal/app/mdpreview_test.go
// Author: John Lam <johnlam90@gmail.com>
// Created: 2026-08-30
// Copyright: 2026 John Lam. All rights reserved.
// =============================================================================

// Tests for the markdown preview mode: the ≡ View row's visibility
// gate, the toggle's render/teardown, the read-only key guard, wheel
// and arrow scrolling of the rendered view, the draw pass, and cache
// invalidation when the buffer reloads underneath the preview.

package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"

	"github.com/johnlam90/skiff/internal/editor"
	"github.com/johnlam90/skiff/internal/textdraw"
	"github.com/johnlam90/skiff/internal/theme"
)

// seedMarkdownTab writes a small markdown file and opens it, returning
// the tab — the shared fixture for every preview test.
func seedMarkdownTab(t *testing.T, a *App, name, content string) *editor.Tab {
	t.Helper()
	path := filepath.Join(a.rootDir, name)
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	return openTabAtPath(t, a, path)
}

// TestPreviewMarkdownRow_VisibleOnlyForMarkdownTabs pins the "visible
// when a .md file is selected" contract: the ≡ View row exists exactly
// when the active tab is a markdown file.
func TestPreviewMarkdownRow_VisibleOnlyForMarkdownTabs(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	seedMarkdownTab(t, a, "notes.md", "# Title\n\nhello\n")
	// labelFor rows carry no static label, so resolve dynamically the
	// way the draw pass does.
	var item menuItemDef
	found := false
	items, _, _ := a.menuLayout()
	for _, it := range items {
		if it.labelFor != nil && it.labelFor(a) == "Preview Markdown" {
			item, found = it, true
			break
		}
	}
	if !found {
		t.Fatal("Preview Markdown row not in the menu with a markdown tab active")
	}
	if item.visible == nil {
		t.Fatal("row must carry a visibility predicate")
	}
	if !item.visible(a) {
		t.Fatal("row hidden with a markdown tab active")
	}
	goPath := filepath.Join(a.rootDir, "x.go")
	if err := os.WriteFile(goPath, []byte("package x\n"), 0644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	openTabAtPath(t, a, goPath)
	if item.visible(a) {
		t.Fatal("row visible with a Go tab active")
	}
}

// TestTogglePreviewMarkdown_RendersAndTearsDown pins the toggle's whole
// lifecycle: on renders the buffer into cached preview lines, the label
// flips, off drops the cache, and closing a previewing tab cleans its
// entry so the map can't leak across tab lifetimes.
func TestTogglePreviewMarkdown_RendersAndTearsDown(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	tab := seedMarkdownTab(t, a, "notes.md", "# Title\n\nhello world\n")

	a.menuTogglePreviewMarkdown()
	st := a.mdPreview[tab]
	if st == nil || len(st.lines) == 0 {
		t.Fatal("toggle on should render preview lines")
	}
	if got := a.previewMarkdownLabel(); got != "Edit Markdown" {
		t.Fatalf("label while previewing = %q", got)
	}
	a.menuTogglePreviewMarkdown()
	if a.mdPreview[tab] != nil {
		t.Fatal("toggle off should drop the preview state")
	}
	if got := a.previewMarkdownLabel(); got != "Preview Markdown" {
		t.Fatalf("label while editing = %q", got)
	}

	a.menuTogglePreviewMarkdown()
	a.closeTab(tab)
	if a.mdPreview[tab] != nil {
		t.Fatal("closing the tab must drop its preview state")
	}
}

// TestPreviewMarkdown_ReadOnlyKeysAndScroll pins the input contract
// while previewing: printable keys never reach the buffer, and the
// arrows scroll the rendered view instead of moving the caret.
func TestPreviewMarkdown_ReadOnlyKeysAndScroll(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	body := "# T\n\n"
	for range 100 {
		body += "para line words here\n\n"
	}
	tab := seedMarkdownTab(t, a, "notes.md", body)
	before := tab.Buffer.String()
	a.menuTogglePreviewMarkdown()

	a.handleKey(tcell.NewEventKey(tcell.KeyRune, 'x', tcell.ModNone))
	if tab.Buffer.String() != before {
		t.Fatal("typing while previewing reached the buffer")
	}
	cursorBefore := tab.Cursor
	a.handleKey(tcell.NewEventKey(tcell.KeyDown, 0, tcell.ModNone))
	if tab.Cursor != cursorBefore {
		t.Fatal("arrow moved the caret instead of the preview")
	}
	if a.mdPreview[tab].scroll == 0 {
		t.Fatal("Down should scroll the preview")
	}

	// The wheel scrolls the preview too, and never the buffer viewport.
	ex, _, _, _ := a.editorRect()
	sy := tab.ScrollY
	got := a.mdPreview[tab].scroll
	a.handleMouse(tcell.NewEventMouse(ex+3, 5, tcell.WheelDown, tcell.ModNone))
	if a.mdPreview[tab].scroll <= got {
		t.Fatal("wheel should scroll the preview")
	}
	if tab.ScrollY != sy {
		t.Fatal("wheel while previewing must not move the text viewport")
	}
}

// TestDrawPreviewMarkdown_PaintsRenderedText pins the draw pass: with
// the preview on, the screen shows the rendered heading text (no #
// marker) in the theme's accent, and the raw markdown is not painted.
func TestDrawPreviewMarkdown_PaintsRenderedText(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	seedMarkdownTab(t, a, "notes.md", "# BigHeading\n\nplain body\n")
	a.menuTogglePreviewMarkdown()
	a.draw()
	scr := a.screen.(tcell.SimulationScreen)
	scr.Show()
	found := false
	for y := 0; y < a.height; y++ {
		row := screenLine(scr, y)
		if strings.Contains(row, "# BigHeading") {
			t.Fatalf("raw markdown painted: %q", row)
		}
		if strings.Contains(row, "BigHeading") {
			found = true
			x := strings.Index(row, "BigHeading")
			cells, w, _ := scr.GetContents()
			fg, _, _ := cells[y*w+x].Style.Decompose()
			if fg != a.theme.Accent {
				t.Fatalf("heading fg = %v, want Accent", fg)
			}
		}
	}
	if !found {
		t.Fatal("rendered heading not on screen")
	}
}

// TestPreviewMarkdown_ReloadInvalidates pins the freshness contract: a
// silent external reload re-renders the preview, so the screen can
// never show stale content the buffer no longer holds.
func TestPreviewMarkdown_ReloadInvalidates(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	tab := seedMarkdownTab(t, a, "notes.md", "# Old\n")
	a.menuTogglePreviewMarkdown()
	if findPreviewLine(a, tab, "Old") < 0 {
		t.Fatal("fixture: preview should hold the old heading")
	}

	if err := os.WriteFile(tab.Path, []byte("# New\n"), 0644); err != nil {
		t.Fatalf("rewrite: %v", err)
	}
	info, err := os.Stat(tab.Path)
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	a.reconcileTab(tab, tabProbe{path: tab.Path, mtime: info.ModTime().Add(1)})
	if findPreviewLine(a, tab, "New") < 0 || findPreviewLine(a, tab, "Old") >= 0 {
		t.Fatal("preview not re-rendered after the silent reload")
	}
}

// findPreviewLine returns the index of the first cached preview line
// containing sub, or -1 — including -1 when no preview is active.
func findPreviewLine(a *App, tab *editor.Tab, sub string) int {
	st := a.mdPreview[tab]
	if st == nil {
		return -1
	}
	for i, l := range st.lines {
		if strings.Contains(l, sub) {
			return i
		}
	}
	return -1
}

// TestStatusBar_PreviewChip pins the subtle affordance: with a markdown
// tab in front the status bar shows a dim "Preview" chip, flipping to
// "Edit" while the preview is up — and no chip at all for other files.
func TestStatusBar_PreviewChip(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	seedMarkdownTab(t, a, "notes.md", "# T\n")
	a.draw()
	scr := a.screen.(tcell.SimulationScreen)
	scr.Show()
	if !strings.Contains(screenLine(scr, a.height-1), "Preview") {
		t.Fatalf("status bar missing the Preview chip: %q", screenLine(scr, a.height-1))
	}

	a.menuTogglePreviewMarkdown()
	a.statusMsg = "" // the toggle's own flash also names the modes
	a.draw()
	scr.Show()
	// Judge only the right-hand group — the left side is the flash/path
	// text, which legitimately mentions the mode names.
	bar := screenLine(scr, a.height-1)
	right := bar[len(bar)-20:]
	if !strings.Contains(right, "Edit") || strings.Contains(right, "Preview") {
		t.Fatalf("chip should read Edit while previewing: %q", right)
	}

	goPath := filepath.Join(a.rootDir, "x.go")
	if err := os.WriteFile(goPath, []byte("package x\n"), 0644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	openTabAtPath(t, a, goPath)
	a.draw()
	scr.Show()
	bar = screenLine(scr, a.height-1)
	if strings.Contains(bar, "Preview") || strings.Contains(bar, "Edit") {
		t.Fatalf("chip must vanish for non-markdown tabs: %q", bar)
	}
}

// TestStatusBarClick_TogglesPreview pins the chip's click target using
// the same segment geometry the draw pass uses — the whole point of
// deriving both from statusRightSegments is that they cannot disagree.
func TestStatusBarClick_TogglesPreview(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	tab := seedMarkdownTab(t, a, "notes.md", "# T\n")

	chipX := func() int {
		sx, _, sw, _ := a.statusRect()
		rightX := sx + sw
		for _, seg := range a.statusRightSegments(sw) {
			rightX -= runeLen(seg.text)
			if strings.Contains(seg.text, "Preview") || strings.Contains(seg.text, "Edit") {
				return rightX
			}
		}
		t.Fatal("chip segment not in statusRightSegments")
		return -1
	}

	a.statusBarClick(chipX())
	if a.mdPreview[tab] == nil {
		t.Fatal("clicking the chip should enable the preview")
	}
	a.statusBarClick(chipX())
	if a.mdPreview[tab] != nil {
		t.Fatal("clicking the Edit chip should disable the preview")
	}
}

// TestPreviewMarkdown_ThemeChangeRerenders pins the live-theme
// contract: the preview cache bakes theme colors into its style grid,
// so switching themes (the picker previews live) must re-render it —
// without this, a light theme paints its ground while the cached runes
// keep the old dark backgrounds, striping the page.
func TestPreviewMarkdown_ThemeChangeRerenders(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	tab := seedMarkdownTab(t, a, "notes.md", "# Title\n\nbody words\n")
	a.menuTogglePreviewMarkdown()
	oldBG := a.theme.BG

	light, ok := theme.ByID("github-light")
	if !ok {
		t.Fatal("github-light missing from the registry")
	}
	a.theme = light
	a.draw()
	scr := a.screen.(tcell.SimulationScreen)
	scr.Show()

	st := a.mdPreview[tab]
	if st == nil {
		t.Fatal("preview vanished")
	}
	// Every cached rune style must now sit on the new theme's ground.
	for li, row := range st.styles {
		for ri, s := range row {
			_, bg, _ := s.Decompose()
			if bg == oldBG {
				t.Fatalf("line %d rune %d still carries the old theme bg", li, ri)
			}
		}
	}
	// And the painted body cell agrees.
	ex, ey, _, _ := a.editorRect()
	cells, w, _ := scr.GetContents()
	if _, bg, _ := cells[ey*w+ex+1].Style.Decompose(); bg == oldBG {
		t.Fatal("painted preview cell still on the old theme bg")
	}
}

// previewLineAt locates a rendered line containing sub and returns its
// index plus the screen y it draws at — the coordinate helper the
// selection tests share.
func previewLineAt(t *testing.T, a *App, tab *editor.Tab, sub string) (int, int) {
	t.Helper()
	st := a.mdPreview[tab]
	if st == nil {
		t.Fatal("no preview active")
	}
	li := findPreviewLine(a, tab, sub)
	if li < 0 {
		t.Fatalf("rendered line %q not found in %q", sub, st.lines)
	}
	_, ey, _, _ := a.editorRect()
	return li, ey + li - st.scroll
}

// TestPreviewMarkdown_DragSelectCopiesRenderedText pins select-to-copy
// inside the preview — skiff's identity gesture must work on rendered
// text too: press, drag, release copies the RENDERED characters (no
// markdown syntax) into the clipboard, exactly like the editor.
func TestPreviewMarkdown_DragSelectCopiesRenderedText(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	tab := seedMarkdownTab(t, a, "notes.md", "# Title\n\nalpha **beta** gamma\n")
	a.menuTogglePreviewMarkdown()
	li, y := previewLineAt(t, a, tab, "alpha beta gamma")
	st := a.mdPreview[tab]
	ex, _, _ := a.mdPreviewGeom()
	x0 := ex + strings.Index(st.lines[li], "alpha")
	x1 := ex + strings.Index(st.lines[li], "beta") + len("beta")

	a.handleMouse(tcell.NewEventMouse(x0, y, tcell.Button1, tcell.ModNone))
	a.handleMouse(tcell.NewEventMouse(x1, y, tcell.Button1, tcell.ModNone))
	a.handleMouse(tcell.NewEventMouse(x1, y, 0, tcell.ModNone))

	if a.clipBuf != "alpha beta" {
		t.Fatalf("clipBuf = %q, want the rendered %q", a.clipBuf, "alpha beta")
	}
	if tab.HasSelection() {
		t.Fatal("preview selection must not leak into the buffer's own selection")
	}
}

// TestPreviewMarkdown_MultiLineDragJoins pins the multi-line shape: a
// drag across rendered lines copies them newline-joined, partial ends
// respected.
func TestPreviewMarkdown_MultiLineDragJoins(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	tab := seedMarkdownTab(t, a, "notes.md", "first words here\n\nsecond words there\n")
	a.menuTogglePreviewMarkdown()
	l1, y1 := previewLineAt(t, a, tab, "first words")
	_, y2 := previewLineAt(t, a, tab, "second words")
	st := a.mdPreview[tab]
	ex, _, _ := a.mdPreviewGeom()
	x0 := ex + strings.Index(st.lines[l1], "words")
	x1 := ex + len("second")

	a.handleMouse(tcell.NewEventMouse(x0, y1, tcell.Button1, tcell.ModNone))
	a.handleMouse(tcell.NewEventMouse(x1, y2, tcell.Button1, tcell.ModNone))
	a.handleMouse(tcell.NewEventMouse(x1, y2, 0, tcell.ModNone))

	want := "words here\n\nsecond"
	if a.clipBuf != want {
		t.Fatalf("clipBuf = %q, want %q", a.clipBuf, want)
	}
}

// TestPreviewMarkdown_SelectionHighlightAndClickClears pins the visual
// half plus the collapse rule: a live drag paints the range on the
// Selection background, and a plain click (no drag) selects nothing
// and copies nothing.
func TestPreviewMarkdown_SelectionHighlightAndClickClears(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	tab := seedMarkdownTab(t, a, "notes.md", "plain selectable words\n")
	a.menuTogglePreviewMarkdown()
	li, y := previewLineAt(t, a, tab, "selectable")
	st := a.mdPreview[tab]
	ex, _, _ := a.mdPreviewGeom()
	x0 := ex + strings.Index(st.lines[li], "selectable")

	a.handleMouse(tcell.NewEventMouse(x0, y, tcell.Button1, tcell.ModNone))
	a.handleMouse(tcell.NewEventMouse(x0+6, y, tcell.Button1, tcell.ModNone))
	a.draw()
	scr := a.screen.(tcell.SimulationScreen)
	scr.Show()
	cells, w, _ := scr.GetContents()
	if _, bg, _ := cells[y*w+x0+2].Style.Decompose(); bg != a.theme.Selection {
		t.Fatalf("dragged range bg = %v, want Selection", bg)
	}
	a.handleMouse(tcell.NewEventMouse(x0+6, y, 0, tcell.ModNone))

	// Plain click elsewhere: collapses, copies nothing new.
	before := a.clipBuf
	a.handleMouse(tcell.NewEventMouse(x0, y, tcell.Button1, tcell.ModNone))
	a.handleMouse(tcell.NewEventMouse(x0, y, 0, tcell.ModNone))
	if a.clipBuf != before {
		t.Fatalf("plain click must not copy: %q -> %q", before, a.clipBuf)
	}
	a.draw()
	scr.Show()
	cells, w, _ = scr.GetContents()
	if _, bg, _ := cells[y*w+x0+2].Style.Decompose(); bg == a.theme.Selection {
		t.Fatal("click should clear the highlight")
	}
}

// TestPreviewMarkdown_ClampsMeasureLeftAligned pins the wide-terminal
// rule: on a 200-column editor prose is wrapped at mdPreviewMaxWidth
// rather than 197 cells, the column starts a fixed gutter past the
// editor's edge rather than centred a screen-width from the sidebar,
// tables may run out to the pane's width, and the drag hit-test uses
// the same origin as the paint — so select-to-copy still lands on the
// words under the pointer when the text is not flush left.
func TestPreviewMarkdown_ClampsMeasureLeftAligned(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	resizeTestApp(t, a, 200, 40)
	a.sidebarShown = false
	wideCell := strings.Repeat("x", 120)
	src := strings.Repeat("word ", 60) + "\n\n| a | b |\n|---|---|\n| " + wideCell + " | y |\n"
	tab := seedMarkdownTab(t, a, "notes.md", src)
	a.menuTogglePreviewMarkdown()
	st := a.mdPreview[tab]
	if st.width != mdPreviewMaxWidth {
		t.Fatalf("wrap width = %d, want the %d cap", st.width, mdPreviewMaxWidth)
	}
	ex, _, ew, _ := a.editorRect()
	contentX, contentW, wideW := a.mdPreviewGeom()
	if contentX != ex+1+mdPreviewGutter || contentW != mdPreviewMaxWidth || wideW != ew-3-mdPreviewGutter {
		t.Fatalf("geom x=%d w=%d wide=%d, want x=%d w=%d wide=%d", contentX, contentW, wideW,
			ex+1+mdPreviewGutter, mdPreviewMaxWidth, ew-3-mdPreviewGutter)
	}
	sawWideTable := false
	for _, l := range st.lines {
		w := textdraw.Width(l)
		if w > wideW {
			t.Fatalf("line %q is %d cells, over the pane budget %d", l, w, wideW)
		}
		if strings.Contains(l, wideCell) {
			sawWideTable = true
		} else if !strings.ContainsAny(l, "│─") && w > mdPreviewMaxWidth {
			t.Fatalf("prose line %q is %d cells, over the %d measure", l, w, mdPreviewMaxWidth)
		}
	}
	if !sawWideTable {
		t.Fatal("a table that fits the pane must not be ellipsised to the prose measure")
	}
	a.draw()
	scr := a.screen.(tcell.SimulationScreen)
	scr.Show()
	li, y := previewLineAt(t, a, tab, "word")
	row := screenLine(scr, y)
	if strings.TrimSpace(row[:contentX]) != "" {
		t.Fatalf("text painted left of the content column: %q", row)
	}
	if strings.Index(row, "word") != contentX {
		t.Fatalf("first word at column %d, want the content origin %d", strings.Index(row, "word"), contentX)
	}
	// A drag over the third and fourth words, addressed from the shared
	// origin, copies exactly those words.
	x0 := contentX + strings.Index(st.lines[li], "word word word") + len("word word ")
	x1 := x0 + len("word word")
	a.handleMouse(tcell.NewEventMouse(x0, y, tcell.Button1, tcell.ModNone))
	a.handleMouse(tcell.NewEventMouse(x1, y, tcell.Button1, tcell.ModNone))
	a.handleMouse(tcell.NewEventMouse(x1, y, 0, tcell.ModNone))
	if a.clipBuf != "word word" {
		t.Fatalf("clipBuf = %q, want the two words under the drag", a.clipBuf)
	}
}

// TestPreviewMarkdown_HitAtGutteredOriginIsColumnZero pins the hit-test
// against the paint on a document set off by the gutter, row by row: a press on the
// first content cell maps to column 0 of the rendered line, whether
// that cell is prose, a code row's rail or an H1 rule — the rows the
// heading scheme and the code rectangle added — and the glyph painted
// there is that column's rune. A press in the centring margin left of
// the origin clamps to column 0 rather than going negative, and one
// three cells in lands on column 3, so select-to-copy addresses the
// text under the pointer and not the text shifted by the margin.
func TestPreviewMarkdown_HitAtGutteredOriginIsColumnZero(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	resizeTestApp(t, a, 200, 40)
	a.sidebarShown = false
	tab := seedMarkdownTab(t, a, "notes.md", "# Title\n\nprose line here\n\n```go\nx := 1\n```\n")
	a.menuTogglePreviewMarkdown()
	st := a.mdPreview[tab]
	ex, _, _, _ := a.editorRect()
	contentX, _, _ := a.mdPreviewGeom()
	if contentX != ex+1+mdPreviewGutter {
		t.Fatalf("content origin %d should sit one gutter past the editor edge %d", contentX, ex)
	}
	a.draw()
	scr := a.screen.(tcell.SimulationScreen)
	scr.Show()
	cells, w, _ := scr.GetContents()
	for _, sub := range []string{"Title", "━━━", "prose line", "▏x := 1"} {
		li, y := previewLineAt(t, a, tab, sub)
		first := []rune(st.lines[li])[0]
		if got := cells[y*w+contentX].Runes[0]; got != first {
			t.Fatalf("%q: cell at the origin paints %q, want the line's first rune %q", sub, got, first)
		}
		if hit := a.mdPreviewHit(st, contentX, y); hit.line != li || hit.col != 0 {
			t.Fatalf("%q: hit at the origin = %+v, want line %d col 0", sub, hit, li)
		}
		if hit := a.mdPreviewHit(st, ex, y); hit.line != li || hit.col != 0 {
			t.Fatalf("%q: hit in the centring margin = %+v, want it clamped to col 0", sub, hit)
		}
		if hit := a.mdPreviewHit(st, contentX+3, y); hit.col != 3 {
			t.Fatalf("%q: hit three cells in = col %d, want 3", sub, hit.col)
		}
	}
}

// typeFind opens the find bar over whatever the active tab shows and
// types query into it, one key at a time — the gesture a user makes,
// so the tests exercise the routing in handleKey rather than calling
// applyQuery directly.
func typeFind(a *App, query string) *findStrip {
	a.handleKey(keyEv(tcell.KeyEsc, 0))
	a.handleKey(keyEv(tcell.KeyRune, 'f'))
	for _, r := range query {
		a.handleKey(keyEv(tcell.KeyRune, r))
	}
	return a.findBar()
}

// TestPreviewMarkdown_FindScrollsAndHighlightsRenderedText is the bug
// this path exists for: Esc f over a preview used to search the hidden
// markdown source, so the caret moved in a buffer nobody could see and
// the rendered page never budged. The bar must search what the reader
// sees — matching the rendered "beta", not the source's "**beta**" —
// scroll the hit into view, and paint it on FindCurrent.
func TestPreviewMarkdown_FindScrollsAndHighlightsRenderedText(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	body := "# Title\n\n" + strings.Repeat("filler line here\n\n", 40) + "alpha **beta** gamma\n"
	tab := seedMarkdownTab(t, a, "notes.md", body)
	a.menuTogglePreviewMarkdown()
	st := a.mdPreview[tab]

	s := typeFind(a, "beta")
	if s == nil {
		t.Fatal("Esc f must open the find bar over a preview")
	}
	if len(st.findMatches) != 1 {
		t.Fatalf("preview matched %d times, want the one rendered hit", len(st.findMatches))
	}
	if st.scroll == 0 {
		t.Fatal("the preview never scrolled — the hit is still off screen")
	}
	if tab.HasSelection() || len(tab.FindMatches) != 0 {
		t.Fatal("searching the preview must not disturb the buffer underneath")
	}

	// The source spelling must NOT match: the reader never sees it.
	for range "beta" {
		a.handleKey(keyEv(tcell.KeyBackspace2, 0))
	}
	for _, r := range "**beta**" {
		a.handleKey(keyEv(tcell.KeyRune, r))
	}
	if len(st.findMatches) != 0 {
		t.Fatalf("the markdown source spelling matched %d times in the rendered view", len(st.findMatches))
	}
	if !s.hasNoMatches() {
		t.Fatal("the counter must read the preview's misses, not the buffer's")
	}
}

// TestPreviewMarkdown_FindPaintsMatchTints pins the visual half: every
// hit in view carries the FindMatch tint and the current one the
// louder FindCurrent, the same vocabulary the editor body uses.
func TestPreviewMarkdown_FindPaintsMatchTints(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	tab := seedMarkdownTab(t, a, "notes.md", "word here\n\nword there\n")
	a.menuTogglePreviewMarkdown()
	typeFind(a, "word")
	st := a.mdPreview[tab]
	if len(st.findMatches) != 2 {
		t.Fatalf("want 2 rendered hits, got %d", len(st.findMatches))
	}
	a.draw()
	scr := a.screen.(tcell.SimulationScreen)
	scr.Show()
	cells, w, _ := scr.GetContents()
	ex, _, _ := a.mdPreviewGeom()
	_, ey, _, _ := a.editorRect()
	bgAt := func(m editor.Match) tcell.Color {
		y := ey + m.Line - st.scroll
		_, bg, _ := cells[y*w+ex+m.Col].Style.Decompose()
		return bg
	}
	if got := bgAt(st.findMatches[st.findIndex]); got != a.theme.FindCurrent {
		t.Fatalf("current match bg = %v, want FindCurrent", got)
	}
	other := st.findMatches[(st.findIndex+1)%2]
	if got := bgAt(other); got != a.theme.FindMatch {
		t.Fatalf("other match bg = %v, want FindMatch", got)
	}
}

// TestPreviewMarkdown_FindNextWrapsAndCounts pins Enter in the bar and
// Esc ; outside it walking the rendered match list with wrap-around,
// and the counter reporting the preview's own tally.
func TestPreviewMarkdown_FindNextWrapsAndCounts(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	tab := seedMarkdownTab(t, a, "notes.md", "word one\n\nword two\n\nword three\n")
	a.menuTogglePreviewMarkdown()
	s := typeFind(a, "word")
	st := a.mdPreview[tab]
	if len(st.findMatches) != 3 {
		t.Fatalf("want 3 hits, got %d", len(st.findMatches))
	}
	if got := s.counterText(); got != "1 of 3" {
		t.Fatalf("counter = %q, want %q", got, "1 of 3")
	}
	a.handleKey(keyEv(tcell.KeyEnter, 0))
	if st.findIndex != 1 {
		t.Fatalf("Enter should step to hit 2, index = %d", st.findIndex)
	}
	a.handleKey(keyEv(tcell.KeyEnter, 0))
	a.handleKey(keyEv(tcell.KeyEnter, 0))
	if st.findIndex != 0 {
		t.Fatalf("Enter past the last hit should wrap, index = %d", st.findIndex)
	}
	// Esc closes the bar but keeps the query for the next Esc f / Esc ;.
	a.handleKey(keyEv(tcell.KeyEsc, 0))
	if a.findBarOpen() {
		t.Fatal("Esc should close the bar")
	}
	if len(st.findMatches) != 0 {
		t.Fatal("closing the bar must take the rendered highlights down")
	}
	if !a.hasFindQuery() {
		t.Fatal("the preview's query must survive for Esc ;")
	}
	a.menuFindNext() // the Esc ; action
	if len(st.findMatches) != 3 {
		t.Fatalf("Esc ; should relight the search, %d matches", len(st.findMatches))
	}
	// And Esc f picks the query back up rather than making the user retype.
	a.openFind()
	if got := a.findBar().query.Text(); got != "word" {
		t.Fatalf("Esc f seeded %q, want the remembered %q", got, "word")
	}
}

// TestPreviewMarkdown_FindSurvivesRerender pins the re-render seam: a
// resize (or theme change) rebuilds the rendered lines, so the match
// list indexes text that no longer exists. It must be recomputed, not
// dropped — a search that silently goes dark on a resize is the same
// "find does nothing" complaint from a different angle.
func TestPreviewMarkdown_FindSurvivesRerender(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	tab := seedMarkdownTab(t, a, "notes.md", "alpha word beta\n\nsecond word line\n")
	a.menuTogglePreviewMarkdown()
	typeFind(a, "word")
	st := a.mdPreview[tab]
	if len(st.findMatches) != 2 {
		t.Fatalf("want 2 hits before the resize, got %d", len(st.findMatches))
	}
	resizeTestApp(t, a, 70, 30)
	a.draw()
	if st.findQuery != "word" {
		t.Fatalf("the query was lost across the re-render: %q", st.findQuery)
	}
	if len(st.findMatches) != 2 {
		t.Fatalf("re-render left %d matches, want the search re-run to 2", len(st.findMatches))
	}
}

// TestPreviewMarkdown_ToggleRepointsFindBar pins the other half of the
// same bug: with the bar open, toggling between the rendered page and
// the buffer must re-point the search at whichever surface is now on
// screen, and never leave highlights lit on the one that isn't.
func TestPreviewMarkdown_ToggleRepointsFindBar(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	tab := seedMarkdownTab(t, a, "notes.md", "alpha **word** beta\n")
	a.menuTogglePreviewMarkdown()
	typeFind(a, "word")
	st := a.mdPreview[tab]
	if len(st.findMatches) != 1 || len(tab.FindMatches) != 0 {
		t.Fatalf("preview %d / buffer %d matches, want 1 / 0", len(st.findMatches), len(tab.FindMatches))
	}
	// Back to editing: the buffer takes the search over.
	a.menuTogglePreviewMarkdown()
	if a.mdPreviewFor(tab) != nil {
		t.Fatal("preview should be off")
	}
	if len(tab.FindMatches) != 1 {
		t.Fatalf("the buffer should carry the search now, %d matches", len(tab.FindMatches))
	}
	// And back into preview: the buffer's highlights come down.
	a.menuTogglePreviewMarkdown()
	if len(tab.FindMatches) != 0 {
		t.Fatal("the buffer's highlights must not stay lit behind the rendered page")
	}
	if st2 := a.mdPreview[tab]; st2 == nil || len(st2.findMatches) != 1 {
		t.Fatal("the rendered page should have picked the search back up")
	}
}

// TestPreviewMarkdown_FindMatchCaseRoutes pins Alt+c over a preview:
// the toggle lives on the Tab (it is the user's mode, not the
// surface's) but must re-run the search against the rendered page.
func TestPreviewMarkdown_FindMatchCaseRoutes(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	tab := seedMarkdownTab(t, a, "notes.md", "Word here\n\nword there\n")
	a.menuTogglePreviewMarkdown()
	s := typeFind(a, "word")
	st := a.mdPreview[tab]
	if len(st.findMatches) != 2 {
		t.Fatalf("smart-case should match both spellings, got %d", len(st.findMatches))
	}
	a.handleKey(tcell.NewEventKey(tcell.KeyRune, 'c', tcell.ModAlt))
	if !tab.FindMatchCase {
		t.Fatal("Alt+c should arm match case on the tab")
	}
	if len(st.findMatches) != 1 {
		t.Fatalf("match case should re-run over the rendered page, got %d hits", len(st.findMatches))
	}
	if got := s.counterText(); got != "1 of 1 · Aa" {
		t.Fatalf("counter = %q, want the preview's tally with the Aa marker", got)
	}
}

// TestDrawPreviewMarkdown_PaintsWholeClusters pins the painter's unit
// against the audit's line: a raw tab, a decomposed é and a ZWJ family.
// Painting rune by rune skipped every zero-width rune, so the accent
// vanished ("cafe"), the family came out as three separate people, and
// the tab — zero cells to uniseg — fused "col1col2". Each cluster must
// land whole in its own cell(s), at the width the wrapper measured, and
// a click must map back to the rune under the pointer.
func TestDrawPreviewMarkdown_PaintsWholeClusters(t *testing.T) {
	const family = "👨‍👩‍👧"
	a := newTestApp(t, t.TempDir())
	tab := seedMarkdownTab(t, a, "notes.md", "col1\tcol2 café "+family+" end\n")
	a.menuTogglePreviewMarkdown()
	st := a.mdPreview[tab]
	li, y := previewLineAt(t, a, tab, "col1")
	a.draw()
	scr := a.screen.(tcell.SimulationScreen)
	scr.Show()
	cells, w, _ := scr.GetContents()
	contentX, _, _ := a.mdPreviewGeom()
	cell := func(off int) string { return string(cells[y*w+contentX+off].Runes) }

	// "col1 col2 café 👨‍👩‍👧 end": cells 0-3 col1, 4 the space the tab
	// became, 5-8 col2, 9 space, 10-13 café (é one cell), 14 space,
	// 15-16 the family, 17 space, 18-20 end.
	if got := cell(3) + cell(4) + cell(5); got != "1 c" {
		t.Fatalf("tab should paint as one space between the words, got %q", got)
	}
	if got := cell(13); got != "é" {
		t.Fatalf("cell 13 holds %q, want the e with its combining accent", got)
	}
	if got := cell(15); got != family {
		t.Fatalf("cell 15 holds %q, want the whole ZWJ family in one cluster", got)
	}
	if got := cell(18) + cell(19) + cell(20); got != "end" {
		t.Fatalf("text after the family painted %q at cells 18-20, want \"end\"", got)
	}
	if got, want := textdraw.Width(st.lines[li]), 21; got != want {
		t.Fatalf("rendered line %q measures %d cells, want %d", st.lines[li], got, want)
	}

	// The hit-test is the painter's inverse: the cell "end" starts on
	// maps to its rune index, and either cell of the family maps to the
	// family's first rune — never to a column inside the cluster.
	runes := []rune(st.lines[li])
	endCol := len(runes) - 3
	if hit := a.mdPreviewHit(st, contentX+18, y); hit.line != li || hit.col != endCol {
		t.Fatalf("hit on \"end\" = %+v, want line %d col %d", hit, li, endCol)
	}
	famCol := strings.Index(st.lines[li], family)
	famCol = len([]rune(st.lines[li][:famCol]))
	for _, off := range []int{15, 16} {
		if hit := a.mdPreviewHit(st, contentX+off, y); hit.col != famCol {
			t.Fatalf("hit on family cell %d = col %d, want its first rune %d", off, hit.col, famCol)
		}
	}
}

// TestPreviewMarkdown_EditVerbsAreRefused is the read-only contract on
// the paths the menu's hidden rows never covered: every Esc-leader edit
// verb, plus Revert and the shift-lines pair, dispatched straight at the
// action. Each must leave the hidden markdown source byte-for-byte
// alone and flash the read-only notice.
func TestPreviewMarkdown_EditVerbsAreRefused(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	tab := seedMarkdownTab(t, a, "notes.md", "# Title\n\n  one\ntwo\n")
	// Give every verb something it WOULD do: an edit to undo and revert,
	// a selection to cut, a clipboard to paste.
	tab.InsertString("typed ")
	tab.Undo()
	tab.Redo()
	tab.SelectAll()
	a.clipBuf = "clip"
	a.menuTogglePreviewMarkdown()
	want := tab.Buffer.String()

	verbs := map[string]func(*App){
		"Revert":      (*App).menuRevert,
		"Shift right": (*App).menuIndentLines,
		"Shift left":  (*App).menuOutdentLines,
	}
	for _, r := range "vxdjk/ur" {
		verbs["Esc "+string(r)] = leaderActionFor(r)
	}
	for name, verb := range verbs {
		a.statusMsg = ""
		verb(a)
		if got := tab.Buffer.String(); got != want {
			t.Fatalf("%s edited the source behind the preview:\n got %q\nwant %q", name, got, want)
		}
		if a.statusMsg != previewReadOnlyFlash {
			t.Fatalf("%s: flash = %q, want the read-only notice", name, a.statusMsg)
		}
	}
	if a.mdPreviewFor(tab) == nil {
		t.Fatal("a refused edit must leave the preview up")
	}
}

// TestPreviewMarkdown_MutatingRowsHideCopyAndFindStay pins the menu
// side: rows that write the buffer are dropped while the preview is up
// (hide, don't dim), and the read-only ones — copy, find — are not.
func TestPreviewMarkdown_MutatingRowsHideCopyAndFindStay(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	seedMarkdownTab(t, a, "notes.md", "# Title\n\nhello\n")
	a.menuTogglePreviewMarkdown()

	shown := map[string]bool{}
	for _, group := range builtinMenuGroups() {
		for _, it := range group {
			if it.label != "" {
				shown[it.label] = it.visible == nil || it.visible(a)
			}
		}
	}
	for _, label := range []string{
		"Undo", "Redo", "Cut selection", "Paste", "Toggle line comment",
		"Move line up", "Move line down", "Duplicate line",
		"Shift lines right", "Shift lines left", "Revert file",
	} {
		if vis, ok := shown[label]; !ok || vis {
			t.Errorf("%q must be hidden over a preview (found=%v visible=%v)", label, ok, vis)
		}
	}
	for _, label := range []string{"Copy selection", "Find in file", "Select all"} {
		if !shown[label] {
			t.Errorf("%q must stay available over a preview", label)
		}
	}
}

// TestPreviewMarkdown_MenuCopyTakesTheRenderedSelection keeps copy
// working in the preview and pointed at what the reader selected: the
// rendered text, not the buffer selection hidden behind the page.
func TestPreviewMarkdown_MenuCopyTakesTheRenderedSelection(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	tab := seedMarkdownTab(t, a, "notes.md", "# Title\n\nhello **beta** world\n")
	tab.SelectAll()
	a.menuTogglePreviewMarkdown()
	st := a.mdPreviewFor(tab)
	if a.hasCopyableSelection() {
		t.Fatal("no rendered selection yet: the Copy row must not light up off the hidden one")
	}
	line := findPreviewLine(a, tab, "beta")
	if line < 0 {
		t.Fatal("precondition: the rendered page should contain the word")
	}
	st.selA = previewPos{line: line, col: 0}
	st.selB = previewPos{line: line, col: len([]rune(st.lines[line]))}
	if !a.hasCopyableSelection() {
		t.Fatal("a rendered selection must enable the Copy row")
	}

	a.menuCopy()
	if a.clipBuf != st.lines[line] {
		t.Fatalf("clipboard = %q, want the rendered line %q", a.clipBuf, st.lines[line])
	}
}

// TestDrawPreviewMarkdown_RendersMermaidDiagram pins the end-to-end
// preview path for a markdown file containing a ```mermaid flowchart:
// toggling Preview Markdown draws Unicode boxes and arrows onto the
// screen instead of raw `flowchart TD` source, and Esc f finds text
// inside the rendered diagram nodes.
func TestDrawPreviewMarkdown_RendersMermaidDiagram(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	resizeTestApp(t, a, 120, 40)
	src := "## Pipeline\n\n```mermaid\nflowchart TD\n    T1[\"Watch Timer<br/>(every 3h)\"] --> S[\"watch.py\"]\n    S -->|alert| G1{\"Human Gate 1:<br/>Approve Fix?\"}\n```\n"
	tab := seedMarkdownTab(t, a, "arch.md", src)
	a.menuTogglePreviewMarkdown()
	a.draw()
	scr := a.screen.(tcell.SimulationScreen)
	scr.Show()

	var screenRows []string
	for y := 0; y < a.height; y++ {
		screenRows = append(screenRows, screenLine(scr, y))
	}
	joined := strings.Join(screenRows, "\n")
	if strings.Contains(joined, "flowchart TD") {
		t.Fatalf("raw mermaid source painted on screen:\n%s", joined)
	}
	for _, want := range []string{"Watch Timer", "watch.py", "Human Gate 1:", "◇", "▼"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("rendered mermaid diagram missing %q on screen:\n%s", want, joined)
		}
	}

	// Esc f searches the rendered diagram labels.
	typeFind(a, "Human Gate")
	st := a.mdPreview[tab]
	if len(st.findMatches) != 1 {
		t.Fatalf("expected 1 find match inside rendered diagram, got %d", len(st.findMatches))
	}
}
