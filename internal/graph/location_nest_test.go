package graph

import (
	"errors"
	"testing"
	"time"

	"github.com/praetorianer777/netmap/internal/req"
)

func TestLocationsNestOneLevelAtATime(t *testing.T) {
	req.Verifies(t, "NETMAP-R70")

	g := New(anyTypes{})
	byLevel := map[Level]ID{}
	var parent ID
	for _, l := range Levels() {
		id := ID("a-" + string(l))
		mustAddLocation(t, g, Location{ID: id, Level: l, Parent: parent})
		byLevel[l], parent = id, id
	}

	t.Run("each level accepts only the level directly above as parent", func(t *testing.T) {
		levels := Levels()
		for i, child := range levels {
			for j, above := range levels {
				loc := Location{ID: ID("x-" + string(child) + "-in-" + string(above)), Level: child, Parent: byLevel[above]}
				err := g.AddLocation(loc)
				if j == i-1 {
					if err != nil {
						t.Errorf("a %s in a %s: %v, want accepted", child, above, err)
					}
					continue
				}
				if !errors.Is(err, ErrInvalidParent) {
					t.Errorf("a %s in a %s: got %v, want ErrInvalidParent", child, above, err)
				}
				if _, ok := g.Location(loc.ID); ok {
					t.Errorf("a %s in a %s was stored", child, above)
				}
			}
		}
	})

	t.Run("a region has no parent and every other level needs one", func(t *testing.T) {
		if err := g.AddLocation(Location{ID: "top", Level: Region}); err != nil {
			t.Errorf("a region without a parent: %v, want accepted", err)
		}
		for _, l := range Levels()[1:] {
			if err := g.AddLocation(Location{ID: ID("orphan-" + string(l)), Level: l}); !errors.Is(err, ErrInvalidParent) {
				t.Errorf("a %s without a parent: got %v, want ErrInvalidParent", l, err)
			}
		}
	})

	t.Run("a stored history with a skipped level still loads", func(t *testing.T) {
		at := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
		old := New(anyTypes{})
		for _, r := range []Record{
			{Kind: RecordLocationAdded, At: at, Location: Location{ID: "fra1", Level: Site}},
			{Kind: RecordLocationAdded, At: at, Location: Location{ID: "rack-a", Level: Rack, Parent: "fra1"}},
		} {
			if err := old.Replay(r); err != nil {
				t.Fatalf("Replay(%+v) = %v, want the location loaded as recorded", r.Location, err)
			}
		}
		if got, ok := old.Location("rack-a"); !ok || got.Parent != "fra1" {
			t.Errorf("Location(rack-a) = %+v, %v after replay", got, ok)
		}
	})
}
