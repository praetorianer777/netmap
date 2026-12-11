package merge

import (
	"crypto/rand"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"sync"

	"github.com/praetorianer777/netmap/internal/graph"
	"github.com/praetorianer777/netmap/internal/importer"
	"github.com/praetorianer777/netmap/internal/types"
)

var (
	// ErrUnknownImport reports an ID that names no pending import: it was
	// never staged, or it was confirmed, discarded or refused already.
	ErrUnknownImport = errors.New("unknown pending import")
	// ErrPreviewOutdated reports a pending import whose preview no longer
	// describes what confirming it would do, because the graph changed
	// after it was staged. Nothing was applied and the import is no longer
	// pending; staging the fragment again shows a fresh preview.
	ErrPreviewOutdated = errors.New("preview no longer matches the graph")
)

// Staged is an import waiting for a person to confirm or discard it.
type Staged struct {
	// ID names the pending import. It is random and hard to guess.
	ID string `json:"id"`
	// Source names where the import came from, such as "importer:netplan".
	Source  string  `json:"source"`
	Preview Preview `json:"preview"`
	// Notes are the fragment's notes: what the importer could not take in.
	Notes []string `json:"notes,omitempty"`
}

type pendingImport struct {
	staged Staged
	frag   importer.Fragment
	plan   Plan
	// seen is a copy of staged.Preview that no caller holds, so that what
	// Confirm compares against cannot be changed through Stage or Get.
	seen Preview
}

// Pending holds imports that have been previewed but not yet applied, so
// that an import changes the graph only after a person confirms what its
// preview shows. It is safe for concurrent use.
//
// Pending reads and changes its graph only while holding its own lock, so
// its calls never interleave on the graph. The graph itself is not safe for
// concurrent use: whoever else reads or changes it must not do so while a
// call of Pending runs.
type Pending struct {
	mu sync.Mutex
	g  *graph.Graph
	// reg returns the types to merge with, read anew on every Stage and
	// Confirm so that a pending store over a types.Live follows reloads.
	reg     func() *types.Registry
	imports map[string]*pendingImport
}

// NewPending returns an empty store of pending imports into g, whose types
// reg defines.
func NewPending(g *graph.Graph, reg *types.Registry) *Pending {
	return &Pending{g: g, reg: func() *types.Registry { return reg }, imports: map[string]*pendingImport{}}
}

// NewLivePending returns an empty store of pending imports into g that
// merges with the types live holds at the time of each Stage and Confirm.
// A pending import staged before the types were reloaded is outdated when
// the reload changes its plan or preview.
func NewLivePending(g *graph.Graph, live *types.Live) *Pending {
	return &Pending{g: g, reg: live.Registry, imports: map[string]*pendingImport{}}
}

// Stage computes how frag would merge into the graph and keeps the result
// under a new ID, without changing the graph. source names where frag came
// from; what source reported before and frag no longer contains is removed
// on Confirm (see ComputeFrom). It returns the errors of Compute, and then stages nothing. Pending
// imports do not expire; each stays until it is confirmed or discarded.
func (p *Pending) Stage(frag importer.Fragment, source string) (Staged, error) {
	frag = cloneFragment(frag)
	p.mu.Lock()
	defer p.mu.Unlock()
	plan, err := ComputeFrom(p.g, p.reg(), frag, source)
	if err != nil {
		return Staged{}, err
	}
	s := Staged{ID: p.newID(), Source: source, Preview: plan.Preview(p.g), Notes: slices.Clone(frag.Notes)}
	p.imports[s.ID] = &pendingImport{staged: s, frag: frag, plan: plan, seen: plan.Preview(p.g)}
	return s, nil
}

func (p *Pending) newID() string {
	for {
		id := rand.Text()
		if _, taken := p.imports[id]; !taken {
			return id
		}
	}
}

// Get returns the pending import id, or ErrUnknownImport.
func (p *Pending) Get(id string) (Staged, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	pi, ok := p.imports[id]
	if !ok {
		return Staged{}, fmt.Errorf("%w: %q", ErrUnknownImport, id)
	}
	return pi.staged, nil
}

// Confirm applies the pending import id to the graph and removes it from
// the store, so that confirming it again returns ErrUnknownImport.
//
// Confirm applies exactly what the import's preview shows. It computes the
// plan again on the graph as it is now, and if that plan or its preview
// differs from the staged one, or can no longer be computed, it applies
// nothing, removes the import and returns ErrPreviewOutdated. An error of
// Apply means the graph changed in a way Pending did not see; the changes
// made before it stay in the graph.
func (p *Pending) Confirm(id string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	pi, ok := p.imports[id]
	if !ok {
		return fmt.Errorf("%w: %q", ErrUnknownImport, id)
	}
	delete(p.imports, id)
	plan, err := ComputeFrom(p.g, p.reg(), pi.frag, pi.staged.Source)
	if err != nil {
		return fmt.Errorf("confirm import %q: %w: %w", id, ErrPreviewOutdated, err)
	}
	if !reflect.DeepEqual(plan, pi.plan) || !reflect.DeepEqual(plan.Preview(p.g), pi.seen) {
		return fmt.Errorf("confirm import %q: %w", id, ErrPreviewOutdated)
	}
	plan.Source = pi.staged.Source
	if err := Apply(p.g, plan); err != nil {
		return fmt.Errorf("confirm import %q: %w", id, err)
	}
	return nil
}

// Discard removes the pending import id without changing the graph, or
// returns ErrUnknownImport.
func (p *Pending) Discard(id string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if _, ok := p.imports[id]; !ok {
		return fmt.Errorf("%w: %q", ErrUnknownImport, id)
	}
	delete(p.imports, id)
	return nil
}

// cloneFragment copies the slices of frag, so that a caller changing its
// fragment after Stage cannot change what Confirm applies.
func cloneFragment(frag importer.Fragment) importer.Fragment {
	out := importer.Fragment{
		Nodes:     slices.Clone(frag.Nodes),
		Links:     slices.Clone(frag.Links),
		RidesOver: slices.Clone(frag.RidesOver),
		Notes:     slices.Clone(frag.Notes),
	}
	for i := range out.Nodes {
		out.Nodes[i].Attrs = slices.Clone(out.Nodes[i].Attrs)
	}
	for i := range out.Links {
		out.Links[i].Attrs = slices.Clone(out.Links[i].Attrs)
	}
	return out
}
