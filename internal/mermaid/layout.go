// =============================================================================
// File: internal/mermaid/layout.go
// Author: John Lam <johnlam90@gmail.com>
// Created: 2026-12-28
// Copyright: 2026 John Lam. All rights reserved.
// =============================================================================

package mermaid

import (
	"math"
	"sort"
	"strings"
)

// lNode is one layout node inside a Sugiyama layer: either a real
// parsed flowNode or a 1-cell dummy waypoint carrying a skip-layer
// edge through an intermediate rank without colliding with boxes.
type lNode struct {
	id         string
	node       *flowNode
	dummy      bool
	dummyStyle lineStyle
	order      int
	layer      int
	pos        int // index within its layer

	lines []string
	w, h  int
	x, y  int
}

// cx returns the horizontal center column of n.
func (n *lNode) cx() int {
	return n.x + n.w/2
}

// cy returns the vertical center row of n.
func (n *lNode) cy() int {
	return n.y + n.h/2
}

// lEdge is a directed edge normalized for acyclic layering. Reversed
// back-edges point forward in layer order while keeping arrowTop/Bot
// faithful to the original Mermaid direction.
type lEdge struct {
	from      *lNode
	to        *lNode
	label     []string
	style     lineStyle
	arrowTop  bool
	arrowBot  bool
	reversed  bool
	invisible bool
	order     int
}

// lSeg is a unit-rank segment between adjacent layers (layer -> layer+1).
type lSeg struct {
	from      *lNode
	to        *lNode
	label     []string
	style     lineStyle
	arrowTop  bool
	arrowBot  bool
	invisible bool
	order     int

	srcPort int
	dstPort int
	track   int
}

// layeredGraph holds the ranked, ordered Sugiyama structure ready for
// coordinate assignment and orthogonal routing.
type layeredGraph struct {
	layers    [][]*lNode
	segs      [][]*lSeg // segs[L] connects layers[L] to layers[L+1]
	subgraphs []*flowSubgraph
}

// renderFlowchart lays out g in its requested direction and paints it
// onto a Unicode canvas fitting inside maxWidth cells. Horizontal
// (LR/RL) diagrams that cannot fit maxWidth even after label wrapping
// automatically reflow vertically (TD/BT) so nodes are never clipped.
func renderFlowchart(g *flowGraph, maxWidth int) (Grid, bool) {
	if len(g.nodes) == 0 {
		return Grid{}, false
	}
	if g.dir == dirLR || g.dir == dirRL {
		if grid, ok := renderFlowchartHorizontal(g, maxWidth); ok {
			return grid, true
		}
		// Reflow vertically when the horizontal diagram overflows the pane.
		vert := *g
		if g.dir == dirLR {
			vert.dir = dirTD
		} else {
			vert.dir = dirBT
		}
		return renderFlowchartVertical(&vert, maxWidth)
	}
	return renderFlowchartVertical(g, maxWidth)
}

// buildLayeredGraph runs cycle breaking, longest-path layering, dummy
// waypoint insertion, and barycenter crossing minimization on g.
func buildLayeredGraph(g *flowGraph, invert bool) *layeredGraph {
	lg := &layeredGraph{
		subgraphs: g.subgraphs,
	}
	byID := make(map[string]*lNode, len(g.nodes))
	realNodes := make([]*lNode, 0, len(g.nodes))
	for _, fn := range g.nodes {
		ln := &lNode{
			id:    fn.id,
			node:  fn,
			order: fn.order,
			lines: append([]string(nil), fn.label...),
		}
		byID[fn.id] = ln
		realNodes = append(realNodes, ln)
	}

	// Build adjacency for DFS cycle detection.
	adj := make(map[string][]*flowEdge, len(g.nodes))
	inDeg := make(map[string]int, len(g.nodes))
	for _, e := range g.edges {
		if e.from == e.to {
			continue
		}
		adj[e.from] = append(adj[e.from], e)
		inDeg[e.to]++
	}

	// DFS from roots first (preserving declaration order), then any
	// remaining nodes in cycle-only components.
	state := make(map[string]uint8, len(g.nodes)) // 0=unvisited, 1=visiting, 2=done
	backEdge := make(map[*flowEdge]bool)
	var dfs func(id string)
	dfs = func(id string) {
		state[id] = 1
		for _, e := range adj[id] {
			switch state[e.to] {
			case 1:
				backEdge[e] = true
			case 0:
				dfs(e.to)
			}
		}
		state[id] = 2
	}
	for _, fn := range g.nodes {
		if inDeg[fn.id] == 0 && state[fn.id] == 0 {
			dfs(fn.id)
		}
	}
	for _, fn := range g.nodes {
		if state[fn.id] == 0 {
			dfs(fn.id)
		}
	}

	// Build acyclic layout edges.
	var lEdges []*lEdge
	dagOut := make(map[*lNode][]*lNode, len(realNodes))
	dagIn := make(map[*lNode]int, len(realNodes))
	for _, e := range g.edges {
		if e.from == e.to {
			continue
		}
		u := byID[e.from]
		v := byID[e.to]
		if u == nil || v == nil {
			continue
		}
		le := &lEdge{
			from:      u,
			to:        v,
			label:     e.label,
			style:     e.style,
			arrowTop:  e.arrowStart,
			arrowBot:  e.arrowEnd,
			invisible: e.invisible,
			order:     e.order,
		}
		if backEdge[e] {
			le.from, le.to = v, u
			le.arrowTop, le.arrowBot = le.arrowBot, le.arrowTop
			le.reversed = true
		}
		lEdges = append(lEdges, le)
		dagOut[le.from] = append(dagOut[le.from], le.to)
		dagIn[le.to]++
	}

	// Kahn longest-path layering.
	var queue []*lNode
	for _, n := range realNodes {
		if dagIn[n] == 0 {
			queue = append(queue, n)
		}
	}
	remIn := make(map[*lNode]int, len(realNodes))
	for k, v := range dagIn {
		remIn[k] = v
	}
	for len(queue) > 0 {
		u := queue[0]
		queue = queue[1:]
		for _, v := range dagOut[u] {
			if u.layer+1 > v.layer {
				v.layer = u.layer + 1
			}
			remIn[v]--
			if remIn[v] == 0 {
				queue = append(queue, v)
			}
		}
	}

	// Pull source nodes down next to their earliest child so dangling
	// inputs don't create unnecessary multi-layer rails.
	for _, n := range realNodes {
		if dagIn[n] == 0 && len(dagOut[n]) > 0 {
			minChild := math.MaxInt
			for _, c := range dagOut[n] {
				if c.layer < minChild {
					minChild = c.layer
				}
			}
			if minChild > 1 && minChild < math.MaxInt {
				n.layer = minChild - 1
			}
		}
	}

	maxLayer := 0
	for _, n := range realNodes {
		if n.layer > maxLayer {
			maxLayer = n.layer
		}
	}

	// Invert ranks for BT and RL so the same forward router draws arrows
	// pointing back toward lower indices.
	if invert {
		for _, n := range realNodes {
			n.layer = maxLayer - n.layer
		}
		for _, le := range lEdges {
			le.from, le.to = le.to, le.from
			le.arrowTop, le.arrowBot = le.arrowBot, le.arrowTop
			le.reversed = !le.reversed
		}
	}

	lg.layers = make([][]*lNode, maxLayer+1)
	for _, n := range realNodes {
		lg.layers[n.layer] = append(lg.layers[n.layer], n)
	}
	if maxLayer > 0 {
		lg.segs = make([][]*lSeg, maxLayer)
	}

	// Split skip-layer edges into unit-rank segments joined by dummy
	// waypoints so long edges run down clean, box-free lanes.
	dummySeq := 0
	for _, le := range lEdges {
		span := le.to.layer - le.from.layer
		if span <= 0 {
			continue
		}
		if span == 1 {
			lg.segs[le.from.layer] = append(lg.segs[le.from.layer], &lSeg{
				from:      le.from,
				to:        le.to,
				label:     le.label,
				style:     le.style,
				arrowTop:  le.arrowTop,
				arrowBot:  le.arrowBot,
				invisible: le.invisible,
				order:     le.order,
			})
			continue
		}
		prev := le.from
		for rank := le.from.layer + 1; rank < le.to.layer; rank++ {
			dummySeq++
			dn := &lNode{
				id:         "__d",
				dummy:      true,
				dummyStyle: le.style,
				order:      le.order*1000 + dummySeq,
				layer:      rank,
				w:          1,
				h:          1,
			}
			lg.layers[rank] = append(lg.layers[rank], dn)
			seg := &lSeg{
				from:      prev,
				to:        dn,
				style:     le.style,
				invisible: le.invisible,
				order:     le.order,
			}
			if rank == le.from.layer+1 {
				seg.arrowTop = le.arrowTop
				if !le.reversed {
					seg.label = le.label
				}
			}
			lg.segs[rank-1] = append(lg.segs[rank-1], seg)
			prev = dn
		}
		lastSeg := &lSeg{
			from:      prev,
			to:        le.to,
			style:     le.style,
			arrowBot:  le.arrowBot,
			invisible: le.invisible,
			order:     le.order,
		}
		if le.reversed {
			lastSeg.label = le.label
		}
		lg.segs[le.to.layer-1] = append(lg.segs[le.to.layer-1], lastSeg)
	}

	minimizeCrossings(lg)
	return lg
}

// minimizeCrossings runs alternating downward and upward barycenter
// sweeps over the layers, keeping the ordering with the fewest total
// edge crossings so declaration order is preserved when already planar.
func minimizeCrossings(lg *layeredGraph) {
	if len(lg.layers) <= 1 {
		return
	}
	updateLayerPos := func() {
		for _, layer := range lg.layers {
			for i, n := range layer {
				n.pos = i
			}
		}
	}
	snapshot := func() [][]*lNode {
		cp := make([][]*lNode, len(lg.layers))
		for i, l := range lg.layers {
			cp[i] = append([]*lNode(nil), l...)
		}
		return cp
	}

	updateLayerPos()
	best := snapshot()
	bestCross := countAllCrossings(lg)
	if bestCross == 0 {
		return
	}

	for iter := 0; iter < 6; iter++ {
		// Downward sweep: order layer L by average parent position in L-1.
		for l := 1; l < len(lg.layers); l++ {
			bary := make(map[*lNode]float64, len(lg.layers[l]))
			cnt := make(map[*lNode]int, len(lg.layers[l]))
			for _, seg := range lg.segs[l-1] {
				bary[seg.to] += float64(seg.from.pos)
				cnt[seg.to]++
			}
			sortLayerByBary(lg.layers[l], bary, cnt)
			updateLayerPos()
		}
		// Upward sweep: order layer L by average child position in L+1.
		for l := len(lg.layers) - 2; l >= 0; l-- {
			bary := make(map[*lNode]float64, len(lg.layers[l]))
			cnt := make(map[*lNode]int, len(lg.layers[l]))
			for _, seg := range lg.segs[l] {
				bary[seg.from] += float64(seg.to.pos)
				cnt[seg.from]++
			}
			sortLayerByBary(lg.layers[l], bary, cnt)
			updateLayerPos()
		}
		if c := countAllCrossings(lg); c < bestCross {
			bestCross = c
			best = snapshot()
			if bestCross == 0 {
				break
			}
		}
	}
	lg.layers = best
	updateLayerPos()
}

// sortLayerByBary stably sorts nodes by their neighbor barycenter,
// keeping disconnected nodes anchored near their current position.
func sortLayerByBary(layer []*lNode, bary map[*lNode]float64, cnt map[*lNode]int) {
	score := make(map[*lNode]float64, len(layer))
	for _, n := range layer {
		if cnt[n] > 0 {
			score[n] = bary[n] / float64(cnt[n])
		} else {
			score[n] = float64(n.pos)
		}
	}
	sort.SliceStable(layer, func(i, j int) bool {
		si, sj := score[layer[i]], score[layer[j]]
		if math.Abs(si-sj) > 1e-6 {
			return si < sj
		}
		return layer[i].order < layer[j].order
	})
}

// countAllCrossings counts pairwise segment inversions across all
// adjacent layer gaps.
func countAllCrossings(lg *layeredGraph) int {
	total := 0
	for _, segs := range lg.segs {
		for i := 0; i < len(segs); i++ {
			for j := i + 1; j < len(segs); j++ {
				a, b := segs[i], segs[j]
				if (a.from.pos < b.from.pos && a.to.pos > b.to.pos) ||
					(a.from.pos > b.from.pos && a.to.pos < b.to.pos) {
					total++
				}
			}
		}
	}
	return total
}

// sizeNodeBox computes width and height for one real node after
// wrapping its label to textBudget cells.
func sizeNodeBox(n *lNode, textBudget int) {
	if n.dummy {
		n.w, n.h = 1, 1
		return
	}
	if textBudget > 0 {
		n.lines = wrapLabel(n.node.label, textBudget)
	} else {
		n.lines = append([]string(nil), n.node.label...)
	}
	tw := maxLineWidth(n.lines)
	w := tw + 4
	minW := 5
	if n.node.shape == shapeDiamond {
		minW = 7
	}
	if w < minW {
		w = minW
	}
	h := len(n.lines) + 2
	if n.node.shape == shapeCylinder {
		h++
	}
	n.w, n.h = w, h
}

// fitLayersToWidth sizes every box naturally, then progressively wraps
// the widest nodes in overflowing layers until every layer fits within
// maxWidth (or reaches its minimum readable width).
func fitLayersToWidth(lg *layeredGraph, maxWidth int) int {
	// Natural sizing first, capped so single giant boxes still wrap.
	singleCap := max(12, maxWidth-4)
	for _, layer := range lg.layers {
		for _, n := range layer {
			if n.dummy {
				n.w, n.h = 1, 1
				continue
			}
			sizeNodeBox(n, singleCap)
		}
	}

	gapFor := func(a, b *lNode, baseGap int) int {
		if a.dummy || b.dummy {
			if baseGap >= 2 {
				return 2
			}
			return 1
		}
		return baseGap
	}

	layerWidth := func(layer []*lNode, baseGap int) int {
		w := 0
		for i, n := range layer {
			w += n.w
			if i > 0 {
				w += gapFor(layer[i-1], n, baseGap)
			}
		}
		return w
	}

	baseGap := 3
	// Shrink overflowing layers by wrapping their widest real nodes.
	for _, layer := range lg.layers {
		for iter := 0; iter < 16 && layerWidth(layer, baseGap) > maxWidth; iter++ {
			widest := -1
			for i, n := range layer {
				if !n.dummy && n.w > 12 {
					if widest < 0 || n.w > layer[widest].w {
						widest = i
					}
				}
			}
			if widest < 0 {
				break
			}
			over := layerWidth(layer, baseGap) - maxWidth
			n := layer[widest]
			curText := n.w - 4
			target := curText - max(2, over/2)
			if target < 8 {
				target = 8
			}
			if target >= curText {
				break
			}
			prevW := n.w
			sizeNodeBox(n, target)
			if n.w >= prevW {
				break
			}
		}
	}

	for baseGap > 1 {
		fits := true
		for _, layer := range lg.layers {
			if layerWidth(layer, baseGap) > maxWidth {
				fits = false
				break
			}
		}
		if fits {
			break
		}
		baseGap--
	}
	return baseGap
}

// pavBlock is one merged contiguous run in the 1D Pool Adjacent
// Violators coordinate projection.
type pavBlock struct {
	start   int
	end     int
	x       int
	span    int
	sumBase float64
	count   int
}

// project1D computes optimal non-overlapping left positions within
// [0, limit] closest to desired[i] while respecting widths[i] and gaps.
func project1D(desired []float64, widths, gaps []int, limit int) []int {
	n := len(widths)
	if n == 0 {
		return nil
	}
	stack := make([]pavBlock, 0, n)
	for i := 0; i < n; i++ {
		cur := pavBlock{
			start:   i,
			end:     i,
			x:       int(math.Round(desired[i])),
			span:    widths[i],
			sumBase: desired[i],
			count:   1,
		}
		for len(stack) > 0 {
			top := stack[len(stack)-1]
			g := gaps[top.end]
			if top.x+top.span+g <= cur.x {
				break
			}
			offset := float64(top.span + g)
			mergedCount := top.count + cur.count
			mergedBase := top.sumBase + (cur.sumBase - float64(cur.count)*offset)
			cur = pavBlock{
				start:   top.start,
				end:     cur.end,
				x:       int(math.Round(mergedBase / float64(mergedCount))),
				span:    top.span + g + cur.span,
				sumBase: mergedBase,
				count:   mergedCount,
			}
			stack = stack[:len(stack)-1]
		}
		stack = append(stack, cur)
	}

	// Clamp to [0, limit] while preserving separation.
	if stack[0].x < 0 {
		stack[0].x = 0
	}
	for i := 1; i < len(stack); i++ {
		minX := stack[i-1].x + stack[i-1].span + gaps[stack[i-1].end]
		if stack[i].x < minX {
			stack[i].x = minX
		}
	}
	last := len(stack) - 1
	if stack[last].x+stack[last].span > limit {
		stack[last].x = limit - stack[last].span
		for i := last - 1; i >= 0; i-- {
			maxX := stack[i+1].x - gaps[stack[i].end] - stack[i].span
			if stack[i].x > maxX {
				stack[i].x = maxX
			}
		}
		if stack[0].x < 0 {
			stack[0].x = 0
			for i := 1; i < len(stack); i++ {
				minX := stack[i-1].x + stack[i-1].span + gaps[stack[i-1].end]
				if stack[i].x < minX {
					stack[i].x = minX
				}
			}
		}
	}

	out := make([]int, n)
	for _, b := range stack {
		pos := b.x
		for i := b.start; i <= b.end; i++ {
			out[i] = pos
			if i < b.end {
				pos += widths[i] + gaps[i]
			}
		}
	}
	return out
}

// assignVerticalX positions every node horizontally across layers using
// alternating top-down and bottom-up alignment with PAV overlap
// projection so chains and dummy rails stay vertically aligned.
func assignVerticalX(lg *layeredGraph, maxWidth, baseGap int) int {
	gapBetween := func(a, b *lNode) int {
		if a.dummy || b.dummy {
			if baseGap >= 2 {
				return 2
			}
			return 1
		}
		return baseGap
	}

	// Build parent/child lookup lists for alignment pulls.
	parents := map[*lNode][]*lNode{}
	children := map[*lNode][]*lNode{}
	for _, segs := range lg.segs {
		for _, s := range segs {
			parents[s.to] = append(parents[s.to], s.from)
			children[s.from] = append(children[s.from], s.to)
		}
	}

	// Determine target span: wide enough for the widest layer, capped at
	// maxWidth (with a tiny margin when there are subgraphs).
	maxRowW := 0
	for _, layer := range lg.layers {
		w := 0
		for i, n := range layer {
			w += n.w
			if i > 0 {
				w += gapBetween(layer[i-1], n)
			}
		}
		if w > maxRowW {
			maxRowW = w
		}
	}
	limit := min(maxWidth, max(maxRowW, min(maxWidth, maxRowW+12)))
	if len(lg.subgraphs) > 0 && limit+4 <= maxWidth {
		limit += 4
	}
	if limit < maxRowW {
		limit = maxRowW
	}

	// Seed every layer centered within [0, limit].
	for _, layer := range lg.layers {
		rowW := 0
		for i, n := range layer {
			rowW += n.w
			if i > 0 {
				rowW += gapBetween(layer[i-1], n)
			}
		}
		cur := max(0, (limit-rowW)/2)
		for i, n := range layer {
			n.x = cur
			if i+1 < len(layer) {
				cur += n.w + gapBetween(n, layer[i+1])
			}
		}
	}

	relaxLayer := func(layer []*lNode, pull func(*lNode) (float64, bool)) {
		if len(layer) == 0 {
			return
		}
		desired := make([]float64, len(layer))
		widths := make([]int, len(layer))
		gaps := make([]int, len(layer))
		for i, n := range layer {
			widths[i] = n.w
			if i+1 < len(layer) {
				gaps[i] = gapBetween(n, layer[i+1])
			}
			if cx, ok := pull(n); ok {
				desired[i] = cx - float64(n.w/2)
			} else {
				desired[i] = float64(n.x)
			}
		}
		xs := project1D(desired, widths, gaps, limit)
		for i, n := range layer {
			n.x = xs[i]
		}
	}

	avgCenter := func(nodes []*lNode, preferDummy bool) (float64, bool) {
		if len(nodes) == 0 {
			return 0, false
		}
		sum, wSum := 0.0, 0.0
		for _, m := range nodes {
			wt := 1.0
			if preferDummy && m.dummy {
				wt = 4.0
			}
			sum += float64(m.cx()) * wt
			wSum += wt
		}
		return sum / wSum, true
	}

	for iter := 0; iter < 8; iter++ {
		for l := 1; l < len(lg.layers); l++ {
			relaxLayer(lg.layers[l], func(n *lNode) (float64, bool) {
				return avgCenter(parents[n], n.dummy)
			})
		}
		for l := len(lg.layers) - 2; l >= 0; l-- {
			relaxLayer(lg.layers[l], func(n *lNode) (float64, bool) {
				return avgCenter(children[n], n.dummy)
			})
		}
	}

	// Compact left so the diagram starts at column 0 (or 2 with subgraphs).
	minX := math.MaxInt
	maxRight := 0
	for _, layer := range lg.layers {
		for _, n := range layer {
			if n.x < minX {
				minX = n.x
			}
			if n.x+n.w > maxRight {
				maxRight = n.x + n.w
			}
		}
	}
	padLeft := 0
	if len(lg.subgraphs) > 0 && maxRight-minX+4 <= maxWidth {
		padLeft = 2
	}
	shift := minX - padLeft
	maxRight = 0
	for _, layer := range lg.layers {
		for _, n := range layer {
			n.x -= shift
			if n.x+n.w > maxRight {
				maxRight = n.x + n.w
			}
		}
	}
	totalW := maxRight
	if padLeft > 0 {
		totalW += padLeft
	}
	if totalW > maxWidth {
		totalW = maxWidth
	}
	return totalW
}

// packedLabel records the placed bounding box of one edge label inside
// a vertical inter-layer gap.
type packedLabel struct {
	seg   *lSeg
	lines []string
	x     int
	relY  int
	w     int
}

// gapPlan holds the complete orthogonal routing and label packing plan
// between layer L and layer L+1.
type gapPlan struct {
	numTracks   int
	labels      []packedLabel
	labelRows   int
	height      int
	hasRealEdge bool
}

// planVerticalGap assigns box entry/exit ports, interval-colored
// horizontal routing tracks, and non-overlapping label rows for the
// gap between layers[L] and layers[L+1].
func planVerticalGap(segs []*lSeg, canvasW int) gapPlan {
	var plan gapPlan
	if len(segs) == 0 {
		plan.height = 1
		return plan
	}

	// Group incoming segments per target box so wide boxes with multiple
	// inputs get distinct, crossing-free entry ports.
	inByTarget := map[*lNode][]*lSeg{}
	for _, s := range segs {
		if s.invisible {
			continue
		}
		if !s.from.dummy || !s.to.dummy {
			plan.hasRealEdge = true
		}
		if s.from.dummy {
			s.srcPort = s.from.x
		} else {
			s.srcPort = s.from.cx()
		}
		inByTarget[s.to] = append(inByTarget[s.to], s)
	}

	for target, list := range inByTarget {
		if target.dummy || len(list) == 1 {
			for _, s := range list {
				if target.dummy {
					s.dstPort = target.x
				} else {
					s.dstPort = target.cx()
				}
			}
			continue
		}
		sort.SliceStable(list, func(i, j int) bool {
			if list[i].srcPort != list[j].srcPort {
				return list[i].srcPort < list[j].srcPort
			}
			return list[i].order < list[j].order
		})
		count := len(list)
		if target.w-2 >= 2*count+1 && count <= 5 {
			left := target.x + 2
			right := target.x + target.w - 3
			span := right - left
			for i, s := range list {
				if count == 1 {
					s.dstPort = target.cx()
				} else {
					s.dstPort = left + (span*i)/(count-1)
				}
			}
		} else {
			for _, s := range list {
				s.dstPort = target.cx()
			}
		}
	}

	// Group horizontal turns by source node so fan-outs from one node
	// share a single clean horizontal bus, then interval-color spans so
	// buses from different sources never merge ambiguously.
	type busSpan struct {
		src  *lNode
		lo   int
		hi   int
		segs []*lSeg
	}
	bySrc := map[*lNode]*busSpan{}
	var buses []*busSpan
	for _, s := range segs {
		if s.invisible || s.srcPort == s.dstPort {
			s.track = -1
			continue
		}
		b, ok := bySrc[s.from]
		if !ok {
			b = &busSpan{src: s.from, lo: s.srcPort, hi: s.srcPort}
			bySrc[s.from] = b
			buses = append(buses, b)
		}
		if s.dstPort < b.lo {
			b.lo = s.dstPort
		}
		if s.dstPort > b.hi {
			b.hi = s.dstPort
		}
		b.segs = append(b.segs, s)
	}
	sort.SliceStable(buses, func(i, j int) bool {
		if buses[i].lo != buses[j].lo {
			return buses[i].lo < buses[j].lo
		}
		return buses[i].hi < buses[j].hi
	})

	type interval struct{ lo, hi int }
	var tracks [][]interval
	for _, b := range buses {
		placed := -1
		for ti, tr := range tracks {
			conflict := false
			for _, iv := range tr {
				if b.lo <= iv.hi+1 && b.hi >= iv.lo-1 {
					conflict = true
					break
				}
			}
			if !conflict {
				placed = ti
				break
			}
		}
		if placed < 0 {
			placed = len(tracks)
			tracks = append(tracks, nil)
		}
		tracks[placed] = append(tracks[placed], interval{lo: b.lo, hi: b.hi})
		for _, s := range b.segs {
			s.track = placed
		}
	}
	plan.numTracks = len(tracks)

	// Collect labeled segments and pack their wrapped labels into rows
	// without colliding with each other.
	var labeled []*lSeg
	for _, s := range segs {
		if !s.invisible && len(s.label) > 0 && strings.TrimSpace(strings.Join(s.label, "")) != "" {
			labeled = append(labeled, s)
		}
	}
	sort.SliceStable(labeled, func(i, j int) bool {
		if labeled[i].dstPort != labeled[j].dstPort {
			return labeled[i].dstPort < labeled[j].dstPort
		}
		return labeled[i].order < labeled[j].order
	})

	labelMaxW := min(38, max(12, canvasW-2))
	if len(labeled) >= 2 {
		labelMaxW = min(28, max(12, (canvasW-2*len(labeled))/len(labeled)))
	}

	for _, s := range labeled {
		lines := wrapLabel(s.label, labelMaxW)
		lw := maxLineWidth(lines)
		lh := len(lines)
		x0 := s.dstPort - lw/2
		if x0 < 0 {
			x0 = 0
		}
		if x0+lw > canvasW {
			x0 = max(0, canvasW-lw)
		}
		// Find the first vertical offset where [x0-1, x0+lw] is clear.
		relY := 0
		for {
			conflict := false
			for _, pl := range plan.labels {
				yOverlap := relY < pl.relY+len(pl.lines) && relY+lh > pl.relY
				xOverlap := x0 <= pl.x+pl.w+1 && x0+lw+1 >= pl.x
				if yOverlap && xOverlap {
					conflict = true
					break
				}
			}
			if !conflict {
				break
			}
			relY++
		}
		plan.labels = append(plan.labels, packedLabel{
			seg:   s,
			lines: lines,
			x:     x0,
			relY:  relY,
			w:     lw,
		})
		if relY+lh > plan.labelRows {
			plan.labelRows = relY + lh
		}
	}

	// Compute total gap height:
	// [stem row] + [routing tracks] + [label rows] + [arrow row].
	h := 0
	if plan.numTracks > 0 {
		h += 1 + plan.numTracks // stem + tracks
	}
	if plan.labelRows > 0 {
		if h == 0 {
			h = 1 // visible stem above label
		}
		h += plan.labelRows
	}
	if plan.hasRealEdge {
		h++ // arrowhead row right above target boxes
		if h < 2 {
			h = 2
		}
	}
	if h < 1 {
		h = 1
	}
	plan.height = h
	return plan
}

// renderFlowchartVertical lays out and paints a TD or BT flowchart.
func renderFlowchartVertical(g *flowGraph, maxWidth int) (Grid, bool) {
	lg := buildLayeredGraph(g, g.dir == dirBT)
	baseGap := fitLayersToWidth(lg, maxWidth)
	canvasW := assignVerticalX(lg, maxWidth, baseGap)

	// Ensure canvasW fits both edge labels and subgraph titles when
	// maxWidth allows.
	for _, sg := range lg.subgraphs {
		need := maxLineWidth([]string{sg.title}) + 6
		if need > canvasW && need <= maxWidth {
			canvasW = need
		}
	}
	plans := make([]gapPlan, len(lg.segs))
	for l, segs := range lg.segs {
		plans[l] = planVerticalGap(segs, canvasW)
		for _, pl := range plans[l].labels {
			if pl.x+pl.w > canvasW && pl.x+pl.w <= maxWidth {
				canvasW = pl.x + pl.w
			}
		}
	}

	// Reserve top/bottom padding if subgraphs are present.
	topPad := 0
	botPad := 0
	if len(lg.subgraphs) > 0 {
		topPad = 2
		botPad = 1
	}

	// Assign Y coordinates to every layer and node.
	layerTop := make([]int, len(lg.layers))
	layerBot := make([]int, len(lg.layers))
	y := topPad
	for l, layer := range lg.layers {
		layerTop[l] = y
		rowH := 1
		for _, n := range layer {
			if !n.dummy && n.h > rowH {
				rowH = n.h
			}
		}
		for _, n := range layer {
			if n.dummy {
				n.y = y
				n.h = rowH
			} else {
				n.y = y + (rowH-n.h)/2
			}
		}
		layerBot[l] = y + rowH - 1
		y += rowH
		if l < len(plans) {
			y += plans[l].height
		}
	}
	canvasH := y + botPad

	c := newCanvas(canvasW, canvasH)

	// 1. Draw real node boxes first so edges attach cleanly to borders.
	for _, layer := range lg.layers {
		for _, n := range layer {
			if n.dummy {
				continue
			}
			c.drawBox(n.x, n.y, n.w, n.h, n.node.shape, n.lines)
		}
	}

	// 2. Draw dummy vertical rails through their own layers.
	for l, layer := range lg.layers {
		for _, n := range layer {
			if !n.dummy {
				continue
			}
			c.drawVLine(n.x, layerTop[l], layerBot[l], n.dummyStyle)
		}
	}

	// 3. Draw orthogonal edges between layer L and layer L+1.
	for l, segs := range lg.segs {
		plan := plans[l]
		gapStart := layerBot[l] + 1
		gapEnd := layerTop[l+1] - 1

		for _, s := range segs {
			if s.invisible {
				continue
			}
			yStart := s.from.y + s.from.h
			if s.from.dummy {
				yStart = gapStart
			}
			yEnd := s.to.y - 1
			if s.to.dummy {
				yEnd = gapEnd
			}
			if yEnd < yStart {
				continue
			}

			if !s.from.dummy && !s.arrowTop {
				c.attachPort(s.srcPort, s.from.y+s.from.h-1, dirDown)
			}

			if s.srcPort == s.dstPort {
				drawTop := yStart
				drawBot := yEnd
				if s.arrowTop && !s.from.dummy {
					drawTop++
				}
				if s.arrowBot && !s.to.dummy {
					drawBot--
				}
				if drawTop <= drawBot {
					c.drawVLine(s.srcPort, drawTop, drawBot, s.style)
					// Ensure continuity with adjacent dummy rails.
					if s.from.dummy {
						c.drawEdgeBit(s.srcPort, drawTop, dirUp, s.style)
					}
					if s.to.dummy {
						c.drawEdgeBit(s.srcPort, drawBot, dirDown, s.style)
					}
				}
			} else {
				yBus := gapStart + 1 + s.track
				if yBus > yEnd {
					yBus = yEnd
				}
				if yBus < yStart {
					yBus = yStart
				}
				// Vertical stem from source to bus.
				stemTop := yStart
				if s.arrowTop && !s.from.dummy {
					stemTop++
				}
				if stemTop < yBus {
					c.drawVLine(s.srcPort, stemTop, yBus, s.style)
				} else if stemTop == yBus {
					c.drawEdgeBit(s.srcPort, yBus, dirUp, s.style)
				}
				// Horizontal run on bus track.
				c.drawHLine(s.srcPort, s.dstPort, yBus, s.style)
				// Vertical drop from bus to target.
				dropBot := yEnd
				if s.arrowBot && !s.to.dummy {
					dropBot--
				}
				if yBus < dropBot {
					c.drawVLine(s.dstPort, yBus, dropBot, s.style)
				} else if yBus == dropBot {
					c.drawEdgeBit(s.dstPort, yBus, dirDown, s.style)
				}
			}

			if s.arrowTop && !s.from.dummy {
				c.setRune(s.srcPort, yStart, '▲', KindArrow)
			}
			if s.arrowBot && !s.to.dummy {
				c.setRune(s.dstPort, yEnd, '▼', KindArrow)
			}
		}

		// 4. Draw packed edge labels cleanly over the label band.
		if plan.labelRows > 0 {
			labelStart := gapStart + 1
			if plan.numTracks > 0 {
				labelStart = gapStart + 1 + plan.numTracks
			}
			for _, pl := range plan.labels {
				for i, line := range pl.lines {
					rowY := labelStart + pl.relY + i
					if rowY >= gapEnd && !pl.seg.to.dummy {
						rowY = gapEnd - 1
					}
					if rowY >= gapStart && rowY <= gapEnd {
						c.writeCentered(pl.x, rowY, pl.w, line, KindEdgeLabel)
					}
				}
			}
		}
	}

	// 5. Draw subgraph frames around member nodes (without overwriting boxes).
	drawSubgraphFrames(c, lg)

	return c.toGrid(maxWidth), true
}

// drawSubgraphFrames paints a light labelled frame around the bounding
// box of each subgraph's real nodes.
func drawSubgraphFrames(c *canvas, lg *layeredGraph) {
	for _, sg := range lg.subgraphs {
		minX, minY := math.MaxInt, math.MaxInt
		maxX, maxY := -1, -1
		for _, layer := range lg.layers {
			for _, n := range layer {
				if n.dummy || n.node == nil || n.node.subgraphID != sg.id {
					continue
				}
				if n.x < minX {
					minX = n.x
				}
				if n.y < minY {
					minY = n.y
				}
				if n.x+n.w-1 > maxX {
					maxX = n.x + n.w - 1
				}
				if n.y+n.h-1 > maxY {
					maxY = n.y + n.h - 1
				}
			}
		}
		if maxX < minX {
			continue
		}
		fx := max(0, minX-2)
		fy := max(0, minY-2)
		fw := (maxX - minX + 1) + 4
		if titleNeed := maxLineWidth([]string{sg.title}) + 6; titleNeed > fw {
			extra := titleNeed - fw
			fx = max(0, fx-extra/2)
			fw = titleNeed
		}
		if fx+fw > c.w {
			fx = max(0, c.w-fw)
		}
		fw = min(c.w-fx, fw)
		fh := min(c.h-fy, (maxY-minY+1)+3)
		c.drawFrame(fx, fy, fw, fh, sg.title, KindSubgraphBorder, KindSubgraphTitle)
	}
}

// renderFlowchartHorizontal lays out a LR or RL flowchart left-to-right.
// Returns ok=false if the diagram still exceeds maxWidth after compact
// label wrapping, signalling renderFlowchart to reflow vertically.
func renderFlowchartHorizontal(g *flowGraph, maxWidth int) (Grid, bool) {
	lg := buildLayeredGraph(g, g.dir == dirRL)

	// Try natural box widths first, then compact wrapping if needed.
	for _, textCap := range []int{32, 20, 14} {
		grid, ok := tryHorizontalLayout(lg, textCap, maxWidth)
		if ok {
			return grid, true
		}
	}
	return Grid{}, false
}

// tryHorizontalLayout attempts a horizontal (column-by-column) layout
// capping box label lines to textCap, succeeding only if total width <=
// maxWidth.
func tryHorizontalLayout(lg *layeredGraph, textCap, maxWidth int) (Grid, bool) {
	numCols := len(lg.layers)
	colW := make([]int, numCols)
	for c, col := range lg.layers {
		w := 1
		for _, n := range col {
			if n.dummy {
				n.w, n.h = 1, 1
				continue
			}
			sizeNodeBox(n, textCap)
			if n.w > w {
				w = n.w
			}
		}
		colW[c] = w
	}

	// Size each horizontal gap to fit edge labels and routing turns.
	colGap := make([]int, len(lg.segs))
	for c, segs := range lg.segs {
		gap := 5
		for _, s := range segs {
			if len(s.label) > 0 {
				lw := maxLineWidth(wrapLabel(s.label, 22))
				if lw+4 > gap {
					gap = lw + 4
				}
			}
		}
		colGap[c] = gap
	}

	totalW := 0
	for c := 0; c < numCols; c++ {
		totalW += colW[c]
		if c < len(colGap) {
			totalW += colGap[c]
		}
	}
	if totalW > maxWidth {
		return Grid{}, false
	}

	// Compute column X positions and align boxes inside each column.
	colLeft := make([]int, numCols)
	colRight := make([]int, numCols)
	x := 0
	for c, col := range lg.layers {
		colLeft[c] = x
		colRight[c] = x + colW[c] - 1
		for _, n := range col {
			if n.dummy {
				n.x = x
				n.w = colW[c]
			} else {
				n.x = x + (colW[c]-n.w)/2
			}
		}
		x += colW[c]
		if c < len(colGap) {
			x += colGap[c]
		}
	}

	// Compute Y coordinates per column using the same PAV 1D projection.
	parents := map[*lNode][]*lNode{}
	children := map[*lNode][]*lNode{}
	for _, segs := range lg.segs {
		for _, s := range segs {
			parents[s.to] = append(parents[s.to], s.from)
			children[s.from] = append(children[s.from], s.to)
		}
	}

	const vGap = 2
	maxColH := 0
	for _, col := range lg.layers {
		h := 0
		for i, n := range col {
			h += n.h
			if i > 0 {
				h += vGap
			}
		}
		if h > maxColH {
			maxColH = h
		}
	}
	limitH := maxColH + 6
	for _, col := range lg.layers {
		h := 0
		for i, n := range col {
			h += n.h
			if i > 0 {
				h += vGap
			}
		}
		cur := max(1, (limitH-h)/2)
		for _, n := range col {
			n.y = cur
			cur += n.h + vGap
		}
	}

	relaxCol := func(col []*lNode, pull func(*lNode) (float64, bool)) {
		if len(col) == 0 {
			return
		}
		desired := make([]float64, len(col))
		heights := make([]int, len(col))
		gaps := make([]int, len(col))
		for i, n := range col {
			heights[i] = n.h
			gaps[i] = vGap
			if cy, ok := pull(n); ok {
				desired[i] = cy - float64(n.h/2)
			} else {
				desired[i] = float64(n.y)
			}
		}
		ys := project1D(desired, heights, gaps, limitH)
		for i, n := range col {
			n.y = ys[i]
		}
	}
	avgCY := func(nodes []*lNode) (float64, bool) {
		if len(nodes) == 0 {
			return 0, false
		}
		sum := 0.0
		for _, m := range nodes {
			sum += float64(m.cy())
		}
		return sum / float64(len(nodes)), true
	}
	for iter := 0; iter < 6; iter++ {
		for c := 1; c < numCols; c++ {
			relaxCol(lg.layers[c], func(n *lNode) (float64, bool) { return avgCY(parents[n]) })
		}
		for c := numCols - 2; c >= 0; c-- {
			relaxCol(lg.layers[c], func(n *lNode) (float64, bool) { return avgCY(children[n]) })
		}
	}

	// Compact vertically, leaving 1 top row for edge labels above top arrows.
	minY := math.MaxInt
	maxY := 0
	for _, col := range lg.layers {
		for _, n := range col {
			if n.y < minY {
				minY = n.y
			}
			if n.y+n.h > maxY {
				maxY = n.y + n.h
			}
		}
	}
	shiftY := minY - 1
	maxY = 0
	for _, col := range lg.layers {
		for _, n := range col {
			n.y -= shiftY
			if n.y+n.h > maxY {
				maxY = n.y + n.h
			}
		}
	}

	cv := newCanvas(totalW, maxY+1)

	// Draw boxes.
	for _, col := range lg.layers {
		for _, n := range col {
			if n.dummy {
				continue
			}
			cv.drawBox(n.x, n.y, n.w, n.h, n.node.shape, n.lines)
		}
	}
	// Draw dummy horizontal rails.
	for c, col := range lg.layers {
		for _, n := range col {
			if !n.dummy {
				continue
			}
			cv.drawHLine(colLeft[c], colRight[c], n.y, n.dummyStyle)
		}
	}

	// Route horizontal edges between column c and c+1.
	for c, segs := range lg.segs {
		gapL := colRight[c] + 1
		gapR := colLeft[c+1] - 1
		midX := (gapL + gapR) / 2
		turnIdx := 0
		for _, s := range segs {
			if s.invisible {
				continue
			}
			xStart := s.from.x + s.from.w
			if s.from.dummy {
				xStart = gapL
			}
			xEnd := s.to.x - 1
			if s.to.dummy {
				xEnd = gapR
			}
			y1 := s.from.cy()
			y2 := s.to.cy()
			if s.from.dummy {
				y1 = s.from.y
			}
			if s.to.dummy {
				y2 = s.to.y
			}
			if !s.from.dummy && !s.arrowTop {
				cv.attachPort(s.from.x+s.from.w-1, y1, dirRight)
			}

			drawL := xStart
			drawR := xEnd
			if s.arrowTop && !s.from.dummy {
				drawL++
			}
			if s.arrowBot && !s.to.dummy {
				drawR--
			}
			if y1 == y2 {
				if drawL <= drawR {
					cv.drawHLine(drawL, drawR, y1, s.style)
					if s.from.dummy {
						cv.drawEdgeBit(drawL, y1, dirLeft, s.style)
					}
					if s.to.dummy {
						cv.drawEdgeBit(drawR, y1, dirRight, s.style)
					}
				}
			} else {
				tx := midX + (turnIdx % max(1, (gapR-gapL)/2))
				if tx > drawR {
					tx = drawR
				}
				if tx < drawL {
					tx = drawL
				}
				turnIdx++
				cv.drawHLine(drawL, tx, y1, s.style)
				cv.drawVLine(tx, y1, y2, s.style)
				cv.drawHLine(tx, drawR, y2, s.style)
			}
			if s.arrowTop && !s.from.dummy {
				cv.setRune(xStart, y1, '◂', KindArrow)
			}
			if s.arrowBot && !s.to.dummy {
				cv.setRune(xEnd, y2, '▸', KindArrow)
			}
			if len(s.label) > 0 {
				lbl := strings.Join(wrapLabel(s.label, max(8, gapR-gapL)), " ")
				lbl = truncateWidth(lbl, max(4, gapR-gapL))
				ly := y2 - 1
				if ly < 0 {
					ly = 0
				}
				cv.writeCentered(gapL, ly, gapR-gapL+1, lbl, KindEdgeLabel)
			}
		}
	}

	return cv.toGrid(maxWidth), true
}
