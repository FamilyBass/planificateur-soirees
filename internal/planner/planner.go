// Package planner génère automatiquement un planning de bénévoles à partir de
// leurs préférences (indisponibilités, postes souhaités). Le code est pur
// (aucun accès base ni HTTP) pour rester simple à tester.
package planner

import (
	"sort"
	"time"
)

// neutralPenalty : un bénévole sans poste préféré est servi après ceux qui ont
// explicitement demandé le poste, sauf s'il a déjà fait beaucoup moins d'heures
// (équivalent en heures de travail déjà affectées).
const neutralPenalty = 3.0

type Range struct{ Start, End time.Time }

func (r Range) overlaps(o Range) bool { return r.Start.Before(o.End) && r.End.After(o.Start) }

type busyEntry struct {
	r    Range
	post int64
}

type Shift struct {
	ID     int64
	PostID int64
	// Restricted : poste « sur sélection », réservé aux bénévoles qui l'ont choisi.
	Restricted bool
	// NoBackToBack : une même personne ne peut pas enchaîner deux créneaux de ce
	// poste (la durée max du poste n'a de sens que si on change de personne).
	NoBackToBack bool
	Range        Range
	Capacity     int
	Assigned     []int64 // inscrits déjà présents (conservés tels quels)
}

type Volunteer struct {
	ID          int64
	Unavailable []Range
	// Posts : postes souhaités. Vide = aucune préférence (tous les postes conviennent).
	// Non vide = le bénévole n'est affecté qu'à ces postes.
	Posts map[int64]bool
}

type Input struct {
	Shifts     []Shift
	Volunteers []Volunteer
}

type Pair struct{ ShiftID, UserID int64 }

// Gap décrit un créneau resté incomplet.
type Gap struct {
	ShiftID int64 `json:"shift_id"`
	Missing int   `json:"missing"`
}

type Result struct {
	Pairs    []Pair
	Unfilled []Gap
}

// Generate complète les créneaux : jamais sur une indisponibilité, jamais sur un
// poste non souhaité (si le bénévole en a choisi), jamais deux créneaux qui se
// chevauchent, jamais au-delà de la capacité. Les créneaux les plus contraints
// (le moins de candidats) sont traités en premier, et chaque place revient au
// candidat qui a le moins d'heures, pour répartir équitablement la charge.
func Generate(in Input) Result {
	vols := map[int64]*Volunteer{}
	for i := range in.Volunteers {
		vols[in.Volunteers[i].ID] = &in.Volunteers[i]
	}
	busy := map[int64][]busyEntry{}
	load := map[int64]float64{}
	taken := map[int64]map[int64]bool{} // shift -> users
	for _, s := range in.Shifts {
		taken[s.ID] = map[int64]bool{}
		for _, uid := range s.Assigned {
			taken[s.ID][uid] = true
			if _, ok := vols[uid]; ok {
				busy[uid] = append(busy[uid], busyEntry{s.Range, s.PostID})
				load[uid] += s.Range.End.Sub(s.Range.Start).Hours()
			}
		}
	}

	allowed := func(v *Volunteer, s Shift) bool {
		if (len(v.Posts) > 0 || s.Restricted) && !v.Posts[s.PostID] {
			return false
		}
		for _, u := range v.Unavailable {
			if u.overlaps(s.Range) {
				return false
			}
		}
		return true
	}

	type todo struct {
		s       Shift
		missing int
		cands   int
	}
	var queue []todo
	for _, s := range in.Shifts {
		missing := s.Capacity - len(s.Assigned)
		if missing <= 0 {
			continue
		}
		n := 0
		for i := range in.Volunteers {
			if allowed(&in.Volunteers[i], s) && !taken[s.ID][in.Volunteers[i].ID] {
				n++
			}
		}
		queue = append(queue, todo{s, missing, n})
	}
	sort.SliceStable(queue, func(i, j int) bool {
		a, b := queue[i], queue[j]
		if a.cands != b.cands {
			return a.cands < b.cands
		}
		if !a.s.Range.Start.Equal(b.s.Range.Start) {
			return a.s.Range.Start.Before(b.s.Range.Start)
		}
		return a.s.ID < b.s.ID
	})

	var res Result
	for _, t := range queue {
		for ; t.missing > 0; t.missing-- {
			var best *Volunteer
			bestScore := 0.0
			for i := range in.Volunteers {
				v := &in.Volunteers[i]
				if taken[t.s.ID][v.ID] || !allowed(v, t.s) {
					continue
				}
				free := true
				for _, b := range busy[v.ID] {
					if b.r.overlaps(t.s.Range) ||
						(t.s.NoBackToBack && b.post == t.s.PostID && (b.r.End.Equal(t.s.Range.Start) || b.r.Start.Equal(t.s.Range.End))) {
						free = false
						break
					}
				}
				if !free {
					continue
				}
				score := load[v.ID]
				if len(v.Posts) == 0 {
					score += neutralPenalty
				}
				if best == nil || score < bestScore || (score == bestScore && v.ID < best.ID) {
					best, bestScore = v, score
				}
			}
			if best == nil {
				break
			}
			taken[t.s.ID][best.ID] = true
			busy[best.ID] = append(busy[best.ID], busyEntry{t.s.Range, t.s.PostID})
			load[best.ID] += t.s.Range.End.Sub(t.s.Range.Start).Hours()
			res.Pairs = append(res.Pairs, Pair{ShiftID: t.s.ID, UserID: best.ID})
		}
		if t.missing > 0 {
			res.Unfilled = append(res.Unfilled, Gap{ShiftID: t.s.ID, Missing: t.missing})
		}
	}
	return res
}
