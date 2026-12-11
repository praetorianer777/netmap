// Package discovery runs network discoveries and hands what they find to the
// merge engine the way a pasted import is handed to it: a finished run's
// fragment is staged in merge.Pending, so it is matched against the graph by
// the same identity keys, its values carry the discovery as their source, and
// nothing reaches the graph until a person confirms the preview.
//
// A discovery method, such as snmplldp, provides a Run; Stage runs it and
// stages its result.
package discovery

import (
	"context"
	"errors"
	"fmt"

	"github.com/praetorianer777/netmap/internal/importer"
	"github.com/praetorianer777/netmap/internal/merge"
)

// ErrNothingFound reports a run whose fragment is empty, for example because
// no seed answered. Stage stages nothing then.
var ErrNothingFound = errors.New("discovery found nothing")

// Reason is why a run staged nothing.
type Reason string

// The reasons Why reports.
const (
	// Cancelled: the run's context was cancelled before it finished.
	Cancelled Reason = "cancelled"
	// NothingFound: the run finished without finding any element.
	NothingFound Reason = "nothing-found"
	// Failed: the run could not finish, or its result could not be staged.
	Failed Reason = "failed"
)

// Why tells why Stage returned err and staged nothing. It returns "" for a
// nil err.
func Why(err error) Reason {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, context.Canceled):
		return Cancelled
	case errors.Is(err, ErrNothingFound):
		return NothingFound
	default:
		return Failed
	}
}

// Result is what a discovery run found.
type Result struct {
	// Fragment holds the devices, interfaces and links found, as observed
	// values whose Source is the run's Source.
	Fragment importer.Fragment
	// Errors lists the devices that could not be polled. Their neighbours
	// may still have reported them, so they may appear in Fragment without
	// their own view of the network.
	Errors []DeviceError
}

// DeviceError is the failure to poll the device at Address.
type DeviceError struct {
	Address string
	Err     error
}

func (e DeviceError) Error() string { return e.Address + ": " + e.Err.Error() }

func (e DeviceError) Unwrap() error { return e.Err }

// Progress is how far a running discovery has got.
type Progress struct {
	// Visited counts the devices the run has tried to poll, whether they
	// answered or not.
	Visited int
	// Total is Visited plus the devices waiting to be polled. It grows as
	// the run learns of neighbours.
	Total int
	// Errors lists the devices that could not be polled so far.
	Errors []DeviceError
}

// Run is one configured discovery.
type Run interface {
	// Source names the discovery, such as "discovery:snmp-lldp". It is the
	// Source of every value in the fragment Discover returns.
	Source() string
	// Discover walks the network. It returns an error only when the run
	// could not finish, such as for an invalid configuration or an ended
	// context; a device that cannot be polled goes into Result.Errors.
	Discover(ctx context.Context) (Result, error)
}

// Stager stages a fragment as a pending import, as *merge.Pending does.
type Stager interface {
	Stage(frag importer.Fragment, source string) (merge.Staged, error)
}

// Stage runs r and stages its fragment in p under r's Source, the same call
// that stages a pasted import, so the graph changes only when the returned
// import is confirmed through p. It returns the device errors of the run
// alongside.
//
// Stage stages nothing and returns an error when the run does not finish,
// when ctx ends while it runs even if the run returns no error, when its
// fragment is empty (ErrNothingFound), or when the merge engine refuses the
// fragment. The device errors are returned in each case, and Why tells the
// cases apart. A partial result is never staged: in the preview it would
// look like the whole network and could be confirmed by mistake.
func Stage(ctx context.Context, p Stager, r Run) (merge.Staged, []DeviceError, error) {
	res, err := r.Discover(ctx)
	if err == nil {
		err = ctx.Err()
	}
	if err != nil {
		return merge.Staged{}, res.Errors, fmt.Errorf("discovery %s: %w", r.Source(), err)
	}
	f := res.Fragment
	if len(f.Nodes) == 0 && len(f.Links) == 0 && len(f.RidesOver) == 0 {
		return merge.Staged{}, res.Errors, fmt.Errorf("discovery %s: %w", r.Source(), ErrNothingFound)
	}
	s, err := p.Stage(f, r.Source())
	if err != nil {
		return merge.Staged{}, res.Errors, fmt.Errorf("discovery %s: %w", r.Source(), err)
	}
	return s, res.Errors, nil
}
