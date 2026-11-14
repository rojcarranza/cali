package skillstate

import "testing"

// Intent (CALI-19 machine 2): every state has a way out. A state the table
// cannot leave is the loop of "status says run sync, sync says run update,
// update says run sync".
func TestEveryStateHasAWayOut(t *testing.T) {
	for _, n := range Names() {
		r, ok := Table[n]
		if !ok {
			t.Errorf("%s: not in the table", n)
			continue
		}
		if r.Label == "" {
			t.Errorf("%s: no label", n)
		}
		for _, c := range Commands {
			if r.Acts[c] == "" {
				t.Errorf("%s: no act for %s", n, c)
			}
		}
		if r.Acts[Status] != Pass {
			t.Errorf("%s: status only reads, got %s", n, r.Acts[Status])
		}
		if r.Resting && r.Next == "" {
			continue // a resting state needs no command
		}
		if r.Next == "" || r.NextRun == "" {
			t.Errorf("%s: no way out named, and it is not a resting state", n)
			continue
		}
		if a := r.Acts[r.Next]; a != Fix && a != Force {
			t.Errorf("%s: the hint names %s, which does %s there", n, r.Next, a)
		}
		var ways int
		for _, c := range Commands {
			if a := r.Acts[c]; a == Fix || a == Force {
				ways++
			}
		}
		if ways == 0 {
			t.Errorf("%s: no command moves a skill out of it", n)
		}
	}
	if len(Table) != len(Names()) {
		t.Errorf("table has %d states, Names lists %d", len(Table), len(Names()))
	}
}

// Intent: one function names one state for every combination of the four facts.
func TestOfNamesEveryCombination(t *testing.T) {
	seen := map[Name]bool{}
	for lock := LockNone; lock <= LockSourceChanged; lock++ {
		for folder := FolderNone; folder <= FolderEdited; folder++ {
			for _, pristine := range []bool{false, true} {
				for _, od := range []bool{false, true} {
					n := Of(Facts{Lock: lock, Pristine: pristine, Folder: folder, OnDemand: od})
					if _, ok := Table[n]; !ok {
						t.Errorf("Of(%v %v pristine=%v ondemand=%v) = %q, not in the table", lock, folder, pristine, od, n)
					}
					seen[n] = true
				}
			}
		}
	}
	for _, n := range Names() {
		if !seen[n] {
			t.Errorf("no combination of facts reaches %s", n)
		}
	}
}

// Intent: the audit's loops each land in a state that names the other way.
func TestFaultsHaveNamedStates(t *testing.T) {
	cases := []struct {
		name string
		f    Facts
		want Name
		next Command
	}{
		{"ref only", Facts{Lock: LockRefChanged, Pristine: true, Folder: FolderSame}, RefChanged, Update},
		{"source change", Facts{Lock: LockSourceChanged, Pristine: true, Folder: FolderSame}, SourceChanged, Remove},
		{"differing folder before the entry", Facts{Lock: LockNone, Folder: FolderEdited}, Foreign, Remove},
		{"edited", Facts{Lock: LockMatches, Pristine: true, Folder: FolderEdited}, Modified, Update},
		{"behind", Facts{Lock: LockMatches, Pristine: true, Folder: FolderBehind}, Behind, Sync},
		{"on-demand behind", Facts{Lock: LockMatches, Pristine: true, Folder: FolderBehind, OnDemand: true}, BehindOnDemand, Update},
	}
	for _, c := range cases {
		got := Of(c.f)
		if got != c.want || Table[got].Next != c.next {
			t.Errorf("%s: state %s next %s, want %s next %s", c.name, got, Table[got].Next, c.want, c.next)
		}
	}
}
