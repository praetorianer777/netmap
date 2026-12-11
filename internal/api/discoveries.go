package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/praetorianer777/netmap/internal/discovery"
	"github.com/praetorianer777/netmap/internal/discovery/snmplldp"
	"github.com/praetorianer777/netmap/internal/importer"
	"github.com/praetorianer777/netmap/internal/merge"
)

// Limits and defaults of a discovery run started through the API.
const (
	DefaultDiscoveryHopLimit = 2
	MaxDiscoveryHopLimit     = 8
	// KeptDiscoveries is how many finished runs the API still answers for;
	// the oldest is forgotten first.
	KeptDiscoveries = 20
)

// discoveryImporter is what a pending import staged by a discovery reports
// as its importer.
const discoveryImporter = "snmp-lldp"

// Discovery run states.
const (
	discoveryRunning   = "running"
	discoveryDone      = "done"
	discoveryFailed    = "failed"
	discoveryCancelled = "cancelled"
)

// discoveries holds the runs started through the API. Only one runs at a
// time: a walk polls devices one after the other, and two walks over the
// same network would stage overlapping imports.
//
// A run's SNMP credentials live only in the configuration its goroutine
// holds; no discoveryRun field carries them, so no response can return
// them and they are gone when the run ends.
type discoveries struct {
	mu    sync.Mutex
	runs  map[string]*discoveryRun
	order []string
	next  int
	// timeout, when not zero, replaces snmplldp's wait for an answer;
	// tests shorten it.
	timeout time.Duration
	wg      sync.WaitGroup
}

type discoveryRun struct {
	id         string
	seeds      []string
	hopLimit   int
	version    string
	startedAt  time.Time
	finishedAt time.Time
	state      string
	progress   discovery.Progress
	importID   string
	reason     discovery.Reason
	err        string
	cancel     context.CancelFunc
}

type discoveryIn struct {
	Seeds    []string `json:"seeds"`
	HopLimit *int     `json:"hopLimit"`
	SNMP     snmpIn   `json:"snmp"`
}

type snmpIn struct {
	Version        string `json:"version"`
	Port           int    `json:"port"`
	Community      string `json:"community"`
	User           string `json:"user"`
	AuthProtocol   string `json:"authProtocol"`
	AuthPassphrase string `json:"authPassphrase"`
	PrivProtocol   string `json:"privProtocol"`
	PrivPassphrase string `json:"privPassphrase"`
}

type discoveryJSON struct {
	ID             string            `json:"id"`
	State          string            `json:"state"`
	Seeds          []string          `json:"seeds"`
	HopLimit       int               `json:"hopLimit"`
	SNMPVersion    string            `json:"snmpVersion"`
	StartedAt      time.Time         `json:"startedAt"`
	FinishedAt     *time.Time        `json:"finishedAt,omitempty"`
	DevicesVisited int               `json:"devicesVisited"`
	DevicesTotal   int               `json:"devicesTotal"`
	Errors         []deviceErrorJSON `json:"errors"`
	Import         string            `json:"import,omitempty"`
	Reason         discovery.Reason  `json:"reason,omitempty"`
	Error          string            `json:"error,omitempty"`
}

type deviceErrorJSON struct {
	Address string `json:"address"`
	Error   string `json:"error"`
}

// discoverySource is the source of a discovery from seeds: the same for
// every run from the same seeds, in whatever order they come, and different
// for other seeds, so that a run replaces what an earlier run from the same
// seeds reported and nothing that a walk from elsewhere found.
func discoverySource(seeds []string) string {
	sorted := make([]string, len(seeds))
	for i, s := range seeds {
		sorted[i] = strings.ToLower(s)
	}
	slices.Sort(sorted)
	return snmplldp.DefaultSource + ":" + strings.Join(slices.Compact(sorted), ",")
}

// config turns in into a discovery configuration, or explains why it
// cannot be one.
func (in discoveryIn) config() (snmplldp.Config, error) {
	var seeds []string
	for _, s := range in.Seeds {
		if s = strings.TrimSpace(s); s != "" && !slices.Contains(seeds, s) {
			seeds = append(seeds, s)
		}
	}
	hops := DefaultDiscoveryHopLimit
	if in.HopLimit != nil {
		hops = *in.HopLimit
	}
	if hops < 0 || hops > MaxDiscoveryHopLimit {
		return snmplldp.Config{}, fmt.Errorf("hopLimit must be between 0 and %d", MaxDiscoveryHopLimit)
	}
	if in.SNMP.Port < 0 || in.SNMP.Port > 65535 {
		return snmplldp.Config{}, errors.New("snmp.port must be between 1 and 65535")
	}
	cfg := snmplldp.Config{
		Seeds:    seeds,
		Source:   discoverySource(seeds),
		Port:     uint16(in.SNMP.Port),
		Retries:  1,
		HopLimit: hops,
	}
	switch in.SNMP.Version {
	case "2c":
		cfg.Version = snmplldp.V2c
		cfg.Community = in.SNMP.Community
	case "3":
		cfg.Version = snmplldp.V3
		cfg.USM = snmplldp.USM{
			User:           in.SNMP.User,
			AuthProtocol:   snmplldp.AuthProtocol(in.SNMP.AuthProtocol),
			AuthPassphrase: in.SNMP.AuthPassphrase,
			PrivProtocol:   snmplldp.PrivProtocol(in.SNMP.PrivProtocol),
			PrivPassphrase: in.SNMP.PrivPassphrase,
		}
	default:
		return snmplldp.Config{}, fmt.Errorf("snmp.version must be \"2c\" or \"3\", not %q", in.SNMP.Version)
	}
	return cfg, cfg.Validate()
}

func (s *Server) postDiscovery(w http.ResponseWriter, r *http.Request) {
	var in discoveryIn
	if !readBody(w, r, &in) {
		return
	}
	cfg, err := in.config()
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	d := &s.discoveries
	if d.timeout != 0 {
		cfg.Timeout = d.timeout
	}

	d.mu.Lock()
	for _, id := range d.order {
		if run := d.runs[id]; run.state == discoveryRunning {
			d.mu.Unlock()
			writeError(w, http.StatusConflict, fmt.Sprintf("discovery %s is still running; wait for it or cancel it", id))
			return
		}
	}
	if d.runs == nil {
		d.runs = map[string]*discoveryRun{}
	}
	d.next++
	ctx, cancel := context.WithCancel(context.Background())
	run := &discoveryRun{
		id:        strconv.Itoa(d.next),
		seeds:     cfg.Seeds,
		hopLimit:  cfg.HopLimit,
		version:   in.SNMP.Version,
		startedAt: time.Now().UTC(),
		state:     discoveryRunning,
		progress:  discovery.Progress{Total: len(cfg.Seeds)},
		cancel:    cancel,
	}
	d.runs[run.id] = run
	d.order = append(d.order, run.id)
	d.forgetOld()
	out := run.json()
	d.mu.Unlock()

	cfg.Progress = func(p discovery.Progress) {
		d.mu.Lock()
		run.progress = p
		d.mu.Unlock()
	}
	d.wg.Go(func() {
		defer cancel()
		staged, devErrs, err := discovery.Stage(ctx, stagerFunc(s.stage), cfg.Run())
		s.finishDiscovery(run, staged, devErrs, err)
	})

	w.Header().Set("Location", Prefix+"/discoveries/"+run.id)
	writeJSON(w, http.StatusAccepted, out)
}

// forgetOld drops the oldest finished runs beyond KeptDiscoveries. It must
// be called with mu held.
func (d *discoveries) forgetOld() {
	for len(d.order) > KeptDiscoveries {
		i := slices.IndexFunc(d.order, func(id string) bool { return d.runs[id].state != discoveryRunning })
		if i < 0 {
			return
		}
		delete(d.runs, d.order[i])
		d.order = slices.Delete(d.order, i, i+1)
	}
}

type stagerFunc func(importer.Fragment, string) (merge.Staged, error)

func (f stagerFunc) Stage(frag importer.Fragment, source string) (merge.Staged, error) {
	return f(frag, source)
}

func (s *Server) stage(frag importer.Fragment, source string) (merge.Staged, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.pending.Stage(frag, source)
}

// finishDiscovery records how run ended. A run cancelled while it staged
// its import has the import discarded again, so a cancelled run never
// leaves one behind.
func (s *Server) finishDiscovery(run *discoveryRun, staged merge.Staged, devErrs []discovery.DeviceError, err error) {
	d := &s.discoveries
	d.mu.Lock()
	defer d.mu.Unlock()
	run.finishedAt = time.Now().UTC()
	run.progress.Errors = devErrs
	switch reason := discovery.Why(err); {
	case run.state == discoveryCancelled:
		if err == nil {
			s.pending.Discard(staged.ID)
		}
		run.cancelled()
	case err == nil:
		run.state = discoveryDone
		run.importID = staged.ID
		s.formatsMu.Lock()
		s.formats[staged.ID] = discoveryImporter
		s.formatsMu.Unlock()
	case reason == discovery.Cancelled:
		run.cancelled()
	case reason == discovery.NothingFound:
		run.state = discoveryFailed
		run.reason = reason
		run.err = "found no device, interface or link; nothing was staged"
	default:
		run.state = discoveryFailed
		run.reason = reason
		run.err = err.Error()
	}
}

func (run *discoveryRun) cancelled() {
	run.state = discoveryCancelled
	run.reason = discovery.Cancelled
	run.err = "cancelled before it finished; nothing was staged"
}

// json must be called with the discoveries' mu held.
func (run *discoveryRun) json() discoveryJSON {
	out := discoveryJSON{
		ID:             run.id,
		State:          run.state,
		Seeds:          slices.Clone(run.seeds),
		HopLimit:       run.hopLimit,
		SNMPVersion:    run.version,
		StartedAt:      run.startedAt,
		DevicesVisited: run.progress.Visited,
		DevicesTotal:   run.progress.Total,
		Errors:         []deviceErrorJSON{},
		Import:         run.importID,
		Reason:         run.reason,
		Error:          run.err,
	}
	if !run.finishedAt.IsZero() {
		t := run.finishedAt
		out.FinishedAt = &t
	}
	for _, e := range run.progress.Errors {
		out.Errors = append(out.Errors, deviceErrorJSON{e.Address, e.Err.Error()})
	}
	return out
}

func (s *Server) getDiscovery(w http.ResponseWriter, r *http.Request) {
	d := &s.discoveries
	d.mu.Lock()
	run, ok := d.runs[r.PathValue("id")]
	var out discoveryJSON
	if ok {
		out = run.json()
	}
	d.mu.Unlock()
	if !ok {
		writeError(w, http.StatusNotFound, fmt.Sprintf("no discovery %q", r.PathValue("id")))
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) cancelDiscovery(w http.ResponseWriter, r *http.Request) {
	d := &s.discoveries
	d.mu.Lock()
	run, ok := d.runs[r.PathValue("id")]
	var out discoveryJSON
	running := ok && run.state == discoveryRunning
	if running {
		run.cancelled()
		run.cancel()
	}
	if ok {
		out = run.json()
	}
	d.mu.Unlock()
	switch {
	case !ok:
		writeError(w, http.StatusNotFound, fmt.Sprintf("no discovery %q", r.PathValue("id")))
	case !running:
		writeError(w, http.StatusConflict, fmt.Sprintf("discovery %s is not running; it is %s", out.ID, out.State))
	default:
		writeJSON(w, http.StatusOK, out)
	}
}
