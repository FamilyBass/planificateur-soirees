package planner

import (
	"testing"
	"time"
)

var base = time.Date(2026, 6, 1, 18, 0, 0, 0, time.UTC)

func rng(fromH, toH int) Range {
	return Range{base.Add(time.Duration(fromH) * time.Hour), base.Add(time.Duration(toH) * time.Hour)}
}

func byShift(r Result) map[int64][]int64 {
	m := map[int64][]int64{}
	for _, p := range r.Pairs {
		m[p.ShiftID] = append(m[p.ShiftID], p.UserID)
	}
	return m
}

func TestRespectsUnavailabilityAndPosts(t *testing.T) {
	in := Input{
		Shifts: []Shift{
			{ID: 1, PostID: 10, Range: rng(0, 2), Capacity: 1},
			{ID: 2, PostID: 20, Range: rng(0, 2), Capacity: 1},
		},
		Volunteers: []Volunteer{
			{ID: 1, Unavailable: []Range{rng(1, 3)}}, // indispo sur les deux créneaux
			{ID: 2, Posts: map[int64]bool{10: true}}, // veut seulement le poste 10
			{ID: 3, Posts: map[int64]bool{20: true}}, // veut seulement le poste 20
		},
	}
	got := byShift(Generate(in))
	if len(got[1]) != 1 || got[1][0] != 2 {
		t.Errorf("créneau 1 : attendu bénévole 2, obtenu %v", got[1])
	}
	if len(got[2]) != 1 || got[2][0] != 3 {
		t.Errorf("créneau 2 : attendu bénévole 3, obtenu %v", got[2])
	}
}

func TestNoOverlapAndCapacity(t *testing.T) {
	in := Input{
		Shifts: []Shift{
			{ID: 1, PostID: 10, Range: rng(0, 3), Capacity: 2},
			{ID: 2, PostID: 20, Range: rng(2, 4), Capacity: 2}, // chevauche le 1
		},
		Volunteers: []Volunteer{{ID: 1}, {ID: 2}},
	}
	r := Generate(in)
	got := byShift(r)
	if len(got[1]) != 2 {
		t.Fatalf("créneau 1 devrait être complet : %v", got[1])
	}
	if len(got[2]) != 0 {
		t.Errorf("créneau 2 ne peut être rempli (chevauchement), obtenu %v", got[2])
	}
	if len(r.Unfilled) != 1 || r.Unfilled[0].ShiftID != 2 || r.Unfilled[0].Missing != 2 {
		t.Errorf("manque mal signalé : %+v", r.Unfilled)
	}
}

func TestKeepsExistingAssignments(t *testing.T) {
	in := Input{
		Shifts: []Shift{
			{ID: 1, PostID: 10, Range: rng(0, 2), Capacity: 2, Assigned: []int64{1}},
			{ID: 2, PostID: 10, Range: rng(1, 3), Capacity: 1}, // bénévole 1 déjà pris
		},
		Volunteers: []Volunteer{{ID: 1}, {ID: 2}},
	}
	got := byShift(Generate(in))
	if len(got[1]) != 1 || got[1][0] != 2 {
		t.Errorf("la place restante du créneau 1 doit aller à 2, obtenu %v", got[1])
	}
	for _, uid := range got[2] {
		if uid == 1 {
			t.Errorf("le bénévole 1 est déjà occupé sur le créneau 2")
		}
	}
}

func TestSpreadsLoadFairly(t *testing.T) {
	in := Input{Volunteers: []Volunteer{{ID: 1}, {ID: 2}, {ID: 3}}}
	for i := 0; i < 6; i++ {
		in.Shifts = append(in.Shifts, Shift{ID: int64(i + 1), PostID: 10, Range: rng(i*2, i*2+2), Capacity: 1})
	}
	count := map[int64]int{}
	for _, p := range Generate(in).Pairs {
		count[p.UserID]++
	}
	for uid := int64(1); uid <= 3; uid++ {
		if count[uid] != 2 {
			t.Errorf("bénévole %d : %d créneaux, attendu 2 (%v)", uid, count[uid], count)
		}
	}
}

func TestMostConstrainedShiftFirst(t *testing.T) {
	// Le bénévole 1 est le seul à pouvoir faire le créneau 2 ; le créneau 1 doit
	// donc être confié à 2 même si 1 est le premier candidat disponible.
	in := Input{
		Shifts: []Shift{
			{ID: 1, PostID: 10, Range: rng(0, 2), Capacity: 1},
			{ID: 2, PostID: 20, Range: rng(1, 3), Capacity: 1},
		},
		Volunteers: []Volunteer{
			{ID: 1},
			{ID: 2, Posts: map[int64]bool{10: true}},
		},
	}
	r := Generate(in)
	if len(r.Unfilled) != 0 {
		t.Fatalf("tout devait être rempli : %+v", r.Unfilled)
	}
}

func TestDeterministic(t *testing.T) {
	in := Input{
		Shifts:     []Shift{{ID: 1, PostID: 10, Range: rng(0, 2), Capacity: 2}},
		Volunteers: []Volunteer{{ID: 3}, {ID: 1}, {ID: 2}},
	}
	a, b := Generate(in), Generate(in)
	if len(a.Pairs) != 2 || a.Pairs[0] != b.Pairs[0] || a.Pairs[1] != b.Pairs[1] {
		t.Errorf("résultat non déterministe : %v / %v", a.Pairs, b.Pairs)
	}
	if a.Pairs[0].UserID != 1 || a.Pairs[1].UserID != 2 {
		t.Errorf("départage par identifiant attendu, obtenu %v", a.Pairs)
	}
}

func TestRestrictedPostNeedsExplicitChoice(t *testing.T) {
	in := Input{
		Shifts: []Shift{{ID: 1, PostID: 10, Restricted: true, Range: rng(0, 2), Capacity: 2}},
		Volunteers: []Volunteer{
			{ID: 1},                                  // aucune préférence : exclu d'un poste sur sélection
			{ID: 2, Posts: map[int64]bool{10: true}}, // a choisi la régie
			{ID: 3, Posts: map[int64]bool{20: true}}, // a choisi autre chose
		},
	}
	r := Generate(in)
	if len(r.Pairs) != 1 || r.Pairs[0].UserID != 2 {
		t.Fatalf("seul le bénévole 2 peut tenir ce poste, obtenu %+v", r.Pairs)
	}
	if len(r.Unfilled) != 1 || r.Unfilled[0].Missing != 1 {
		t.Errorf("une place doit rester vide : %+v", r.Unfilled)
	}
}

func TestSliceEvenBlocks(t *testing.T) {
	w := rng(0, 6)
	got := Slice(w, nil, 2*time.Hour)
	if len(got) != 3 || got[0] != rng(0, 2) || got[1] != rng(2, 4) || got[2] != rng(4, 6) {
		t.Fatalf("3 blocs de 2h attendus : %v", got)
	}
	got = Slice(rng(0, 5), nil, 2*time.Hour)
	if len(got) != 3 {
		t.Fatalf("5h / 2h max = 3 blocs : %v", got)
	}
	for _, b := range got {
		if d := b.End.Sub(b.Start); d != 100*time.Minute && d != 105*time.Minute && d != 95*time.Minute {
			t.Errorf("bloc inégal : %v", d)
		}
	}
	if got[0].Start != rng(0, 5).Start || got[2].End != rng(0, 5).End || got[0].End != got[1].Start || got[1].End != got[2].Start {
		t.Errorf("blocs non jointifs : %v", got)
	}
	if one := Slice(w, nil, 0); len(one) != 1 || one[0] != w {
		t.Errorf("sans limite : un seul bloc attendu, obtenu %v", one)
	}
}

func TestSliceSkipsCoveredParts(t *testing.T) {
	got := Slice(rng(0, 6), []Range{rng(0, 2), rng(3, 4)}, 2*time.Hour)
	// trous : 2-3 (1h) et 4-6 (2h)
	if len(got) != 2 || got[0] != rng(2, 3) || got[1] != rng(4, 6) {
		t.Fatalf("trous mal comblés : %v", got)
	}
	if len(Slice(rng(0, 6), []Range{rng(0, 6)}, 2*time.Hour)) != 0 {
		t.Errorf("plage entièrement couverte : rien à créer")
	}
	if len(Slice(rng(0, 2), []Range{{base.Add(5 * time.Minute), base.Add(2 * time.Hour)}}, time.Hour)) != 0 {
		t.Errorf("un trou de 5 min ne doit pas devenir un créneau")
	}
}

func TestNoBackToBackOnSamePost(t *testing.T) {
	in := Input{
		Shifts: []Shift{
			{ID: 1, PostID: 10, NoBackToBack: true, Range: rng(0, 2), Capacity: 1},
			{ID: 2, PostID: 10, NoBackToBack: true, Range: rng(2, 4), Capacity: 1},
		},
		Volunteers: []Volunteer{{ID: 1}, {ID: 2}},
	}
	got := byShift(Generate(in))
	if len(got[1]) != 1 || len(got[2]) != 1 || got[1][0] == got[2][0] {
		t.Fatalf("deux personnes différentes attendues : %v", got)
	}
	// Avec une seule personne, le second créneau reste vide plutôt que d'enchaîner.
	in.Volunteers = in.Volunteers[:1]
	r := Generate(in)
	if len(r.Pairs) != 1 || len(r.Unfilled) != 1 {
		t.Errorf("un seul bénévole : un créneau doit rester vide, obtenu %+v", r)
	}
}
