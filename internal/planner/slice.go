package planner

import (
	"sort"
	"time"
)

// minBlock : en dessous, un trou entre deux créneaux existants n'est pas comblé.
const minBlock = 15 * time.Minute

// Slice découpe la plage window, privée des plages déjà couvertes (existing),
// en blocs de durée au plus maxLen (0 = un seul bloc par trou). Chaque trou est
// réparti en blocs égaux, arrondis à 5 minutes : 5 h avec 2 h max donne
// 3 blocs de 1 h 40 plutôt que 2 h + 2 h + 1 h.
func Slice(window Range, existing []Range, maxLen time.Duration) []Range {
	ex := append([]Range(nil), existing...)
	sort.Slice(ex, func(i, j int) bool { return ex[i].Start.Before(ex[j].Start) })

	var gaps []Range
	cur := window.Start
	for _, e := range ex {
		if e.Start.After(cur) {
			end := e.Start
			if end.After(window.End) {
				end = window.End
			}
			if end.After(cur) {
				gaps = append(gaps, Range{cur, end})
			}
		}
		if e.End.After(cur) {
			cur = e.End
		}
		if !cur.Before(window.End) {
			break
		}
	}
	if cur.Before(window.End) {
		gaps = append(gaps, Range{cur, window.End})
	}

	var out []Range
	for _, g := range gaps {
		total := g.End.Sub(g.Start)
		if total < minBlock {
			continue
		}
		n := 1
		if maxLen > 0 {
			n = int((total + maxLen - 1) / maxLen)
		}
		prev := g.Start
		for i := 1; i <= n; i++ {
			next := g.End
			if i < n {
				next = g.Start.Add((total * time.Duration(i) / time.Duration(n)).Round(5 * time.Minute))
			}
			if next.After(prev) {
				out = append(out, Range{prev, next})
				prev = next
			}
		}
	}
	return out
}
