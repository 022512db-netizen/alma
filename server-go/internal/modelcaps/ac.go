package modelcaps

import "sort"

// acMaxMemo caps the lowered-model-id -> matched-key memo cache on Catalog.
const acMaxMemo = 4096

type acBuildEdge struct {
	ch byte
	to int32
}

type acBuildNode struct {
	edges   []acBuildEdge
	bestIdx int32
	bestLen int32
}

type acNode struct {
	edgeStart int32
	edgeEnd   int32
	fail      int32
	bestIdx   int32
	bestLen   int32
}

// knownModelAC is a compact CSR Aho-Corasick automaton over lowercased catalog
// model IDs. Given any lowercased query id, match(lower) returns the exact same
// key as scanning keys in insertion order with:
//
//	if len(kl) > bestLen && strings.Contains(lower, kl) { best, bestLen = k, len(kl) }
//
// i.e. the longest byte-length lowercased match, breaking ties by earliest key
// index in keys. Average search time is O(len(lower)) with zero allocations.
type knownModelAC struct {
	keys     []string
	rootNext [256]int32
	nodes    []acNode
	edgeCh   []byte
	edgeTo   []int32
}

func buildKnownModelAC(keys []string) *knownModelAC {
	if len(keys) == 0 {
		return nil
	}
	bn := make([]acBuildNode, 1, min(len(keys)*4, 131072))
	bn[0].bestIdx = -1
	totalEdges := 0
	for i, k := range keys {
		kl := jsLower(k)
		if len(kl) == 0 {
			continue
		}
		cur := int32(0)
		for p := 0; p < len(kl); p++ {
			ch := kl[p]
			next := int32(-1)
			edges := bn[cur].edges
			for _, e := range edges {
				if e.ch == ch {
					next = e.to
					break
				}
			}
			if next < 0 {
				next = int32(len(bn))
				bn = append(bn, acBuildNode{bestIdx: -1})
				bn[cur].edges = append(bn[cur].edges, acBuildEdge{ch: ch, to: next})
				totalEdges++
			}
			cur = next
		}
		// All keys landing on cur have identical len(kl); keep earliest index.
		if bn[cur].bestIdx < 0 {
			bn[cur].bestIdx = int32(i)
			bn[cur].bestLen = int32(len(kl))
		}
	}
	if totalEdges == 0 {
		return nil
	}

	ac := &knownModelAC{
		keys:   keys,
		nodes:  make([]acNode, len(bn)),
		edgeCh: make([]byte, 0, totalEdges),
		edgeTo: make([]int32, 0, totalEdges),
	}
	for i := range ac.rootNext {
		ac.rootNext[i] = -1
	}

	// Flatten trie edges into sorted CSR layout for cache locality and low RAM.
	for i := range bn {
		edges := bn[i].edges
		if len(edges) > 1 {
			sort.Slice(edges, func(a, b int) bool { return edges[a].ch < edges[b].ch })
		}
		start := int32(len(ac.edgeCh))
		for _, e := range edges {
			ac.edgeCh = append(ac.edgeCh, e.ch)
			ac.edgeTo = append(ac.edgeTo, e.to)
			if i == 0 {
				ac.rootNext[e.ch] = e.to
			}
		}
		ac.nodes[i] = acNode{
			edgeStart: start,
			edgeEnd:   int32(len(ac.edgeCh)),
			bestIdx:   bn[i].bestIdx,
			bestLen:   bn[i].bestLen,
		}
		bn[i].edges = nil // release build slice early
	}
	bn = nil

	// BFS to populate failure links and propagate best suffix match in O(nodes).
	queue := make([]int32, 0, len(ac.nodes))
	r := ac.nodes[0]
	for e := r.edgeStart; e < r.edgeEnd; e++ {
		v := ac.edgeTo[e]
		ac.nodes[v].fail = 0
		queue = append(queue, v)
	}
	for head := 0; head < len(queue); head++ {
		u := queue[head]
		un := ac.nodes[u]
		for e := un.edgeStart; e < un.edgeEnd; e++ {
			ch := ac.edgeCh[e]
			v := ac.edgeTo[e]
			f := un.fail
			for f != 0 {
				if nxt := ac.step(f, ch); nxt >= 0 {
					f = nxt
					goto setFail
				}
				f = ac.nodes[f].fail
			}
			if nxt := ac.rootNext[ch]; nxt >= 0 {
				f = nxt
			}
		setFail:
			ac.nodes[v].fail = f
			fb := ac.nodes[f]
			vn := &ac.nodes[v]
			if fb.bestIdx >= 0 && (fb.bestLen > vn.bestLen || (fb.bestLen == vn.bestLen && (vn.bestIdx < 0 || fb.bestIdx < vn.bestIdx))) {
				vn.bestLen = fb.bestLen
				vn.bestIdx = fb.bestIdx
			}
			queue = append(queue, v)
		}
	}
	return ac
}

func (a *knownModelAC) step(state int32, ch byte) int32 {
	if state == 0 {
		return a.rootNext[ch]
	}
	n := a.nodes[state]
	lo, hi := n.edgeStart, n.edgeEnd
	if hi-lo <= 8 {
		for i := lo; i < hi; i++ {
			c := a.edgeCh[i]
			if c == ch {
				return a.edgeTo[i]
			}
			if c > ch {
				return -1
			}
		}
		return -1
	}
	for lo < hi {
		mid := int32(uint32(lo+hi) >> 1)
		c := a.edgeCh[mid]
		if c == ch {
			return a.edgeTo[mid]
		}
		if c < ch {
			lo = mid + 1
		} else {
			hi = mid
		}
	}
	return -1
}

// match returns the longest matching key inside lower (breaking ties by
// earliest index in keys), or "" when no key is a substring of lower.
func (a *knownModelAC) match(lower string) string {
	if a == nil || len(lower) == 0 {
		return ""
	}
	state := int32(0)
	bestLen := int32(0)
	bestIdx := int32(-1)
	for i := 0; i < len(lower); i++ {
		ch := lower[i]
		for state != 0 {
			if nxt := a.step(state, ch); nxt >= 0 {
				state = nxt
				goto check
			}
			state = a.nodes[state].fail
		}
		if nxt := a.rootNext[ch]; nxt >= 0 {
			state = nxt
		}
	check:
		n := a.nodes[state]
		if n.bestIdx >= 0 && (n.bestLen > bestLen || (n.bestLen == bestLen && (bestIdx < 0 || n.bestIdx < bestIdx))) {
			bestLen = n.bestLen
			bestIdx = n.bestIdx
		}
	}
	if bestIdx < 0 {
		return ""
	}
	return a.keys[bestIdx]
}
