// Package store keeps a graph's history on disk, so that the graph and
// every past state of it survive a restart.
//
// The history is an append-only file, changes.jsonl, in the data folder:
// one JSON object per line and per committed change, in the order the
// changes were made. Open replays the file into a fresh graph and then
// appends every change the graph commits.
//
// # Record format
//
// Every line carries "v", the format version, which is 1. Version 1 has
// the fields
//
//	v         format version, 1
//	kind      a graph.RecordKind such as "node-added" or "value-set"
//	at        time of the change, RFC 3339 with nanoseconds
//	node      {"id","type","layer","source"} for node-added
//	link      {"id","type","layer","a","b","source"} for link-added
//	upper     upper element for rides-over-added and rides-over-removed
//	lower     lower element for the same
//	id        element for value-set, value-removed, node-placed,
//	          node-removed, link-removed and type-changed
//	attr      {"name","state","value","source"} for value-set; name and
//	          state for value-removed
//	attrs     list of attr objects: the initial values of node-added and
//	          link-added
//	location  {"id","name","level","parent","source"} for location-added;
//	          name is optional, since files written before it existed
//	          lack it
//	place     location for node-placed
//	type      new type for type-changed; files written before elements
//	          could be given another type have no such records
//	source    who added the relation for rides-over-added, who placed
//	          the node for node-placed, and who changed the type for
//	          type-changed
//
// The source of a node, link, location, rides-over relation or placement is
// optional, since files written before netmap recorded it lack it; such
// records load with graph.UnknownSource.
//
// Empty fields are left out. A store refuses to open a file with a line of
// a version it does not know, so a later format can be introduced with a
// migration instead of being misread.
//
// # Durability
//
// Each committed change is written to the file at once with a single
// write, so a crash of the process loses nothing the graph accepted. Sync
// forces the written changes to the disk; callers call it after a batch of
// changes, such as a confirmed import, before they report success, so a
// power loss loses at most the changes of a batch that was not yet
// reported. Close syncs as well.
//
// A crash during a write can leave a partial last line. Open drops a last
// line that has no line end or cannot be read, cuts it off the file and
// reports it through the warn function. A line that cannot be read or
// replayed anywhere else means the file is damaged; Open then refuses to
// start and names the line.
//
// After a failed write the store stops writing: the file would otherwise
// miss a change that later ones build on. Sync and Close return the
// error from then on, while the graph in memory keeps working.
//
// The data folder is created with permission 0700 and the file with 0600,
// since the graph describes the network. Only one process may use a data
// folder at a time; on Unix systems Open takes an exclusive lock on the
// file and fails if another process holds it.
//
// # Node positions
//
// Where the map places each node is view data, kept apart from the history
// in positions.json; PositionsFileName describes its format and how it is
// saved.
package store

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/praetorianer777/netmap/internal/graph"
)

// FileName is the name of the history file in the data folder.
const FileName = "changes.jsonl"

// Version is the record format version the store writes.
const Version = 1

// ErrDamaged reports a history file that cannot be read back: a line in
// the middle of it that is not a valid record or cannot be replayed.
var ErrDamaged = errors.New("history file damaged")

// Store is a graph whose history lives in a data folder. Sync is safe to
// call at any time; Close must not run concurrently with a use of the
// graph, which is not safe for concurrent use either.
type Store struct {
	g    *graph.Graph
	path string

	positions map[graph.ID]Position

	mu  sync.Mutex
	f   *os.File
	err error
}

// Open opens the history in the folder dir, creating the folder and an
// empty history if they are missing, and returns a store whose graph holds
// the replayed history and accepts the types t. Every change the graph
// commits from then on is appended to the history. warn, which may be
// nil, receives a message about a dropped partial last line. Open also
// reads the node positions of the folder (see PositionsFileName) and
// refuses a damaged positions file as it refuses a damaged history.
func Open(dir string, t graph.Types, warn func(string)) (*Store, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("data folder: %w", err)
	}
	path := filepath.Join(dir, FileName)
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, fmt.Errorf("history: %w", err)
	}
	if err := lock(f); err != nil {
		f.Close()
		return nil, fmt.Errorf("history %s: %w", path, err)
	}
	s := &Store{g: graph.New(t), path: path, f: f}
	if err := s.load(warn); err != nil {
		f.Close()
		return nil, err
	}
	if s.positions, err = readPositions(dir); err != nil {
		f.Close()
		return nil, err
	}
	s.g.OnCommit(s.append)
	return s, nil
}

// Graph returns the graph the store keeps.
func (s *Store) Graph() *graph.Graph { return s.g }

// Path returns the path of the history file.
func (s *Store) Path() string { return s.path }

func (s *Store) load(warn func(string)) error {
	data, err := io.ReadAll(s.f)
	if err != nil {
		return fmt.Errorf("history %s: %w", s.path, err)
	}
	good := 0
	for n := 1; good < len(data); n++ {
		rest := data[good:]
		end := bytes.IndexByte(rest, '\n')
		complete := end >= 0
		if !complete {
			end = len(rest)
		}
		r, err := decode(rest[:end])
		cutOff := !complete || (err != nil && good+end+1 == len(data) && !errors.As(err, new(versionError)))
		if cutOff {
			if err == nil {
				err = errors.New("no line end")
			}
			if warn != nil {
				warn(fmt.Sprintf("history %s: dropped unreadable last line %d, likely cut off by a crash: %v", s.path, n, err))
			}
			if err := s.f.Truncate(int64(good)); err != nil {
				return fmt.Errorf("history %s: %w", s.path, err)
			}
			break
		}
		if err == nil {
			err = s.g.Replay(r)
		}
		if err != nil {
			return fmt.Errorf("history %s line %d: %w: %w", s.path, n, ErrDamaged, err)
		}
		good += end + 1
	}
	if _, err := s.f.Seek(int64(good), io.SeekStart); err != nil {
		return fmt.Errorf("history %s: %w", s.path, err)
	}
	return nil
}

func (s *Store) append(r graph.Record) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err != nil {
		return
	}
	line, err := encode(r)
	if err == nil {
		_, err = s.f.Write(line)
	}
	if err != nil {
		s.err = fmt.Errorf("history %s: change at %s not saved: %w", s.path, r.At.Format(time.RFC3339Nano), err)
		return
	}
}

// Sync forces every change written so far to the disk. It returns the
// error of a failed write, if any happened since Open.
func (s *Store) Sync() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err != nil {
		return s.err
	}
	if err := s.f.Sync(); err != nil {
		s.err = fmt.Errorf("history %s: %w", s.path, err)
	}
	return s.err
}

// Close syncs the history and closes the file. The graph keeps working,
// but its changes are no longer saved.
func (s *Store) Close() error {
	s.g.OnCommit(nil)
	err := s.Sync()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.f == nil {
		return err
	}
	if cerr := s.f.Close(); err == nil {
		err = cerr
	}
	s.f = nil
	if s.err == nil {
		s.err = errors.New("store closed")
	}
	return err
}

type nodeJSON struct {
	ID     graph.ID    `json:"id"`
	Type   string      `json:"type"`
	Layer  graph.Layer `json:"layer"`
	Source string      `json:"source,omitempty"`
}

type linkJSON struct {
	ID     graph.ID    `json:"id"`
	Type   string      `json:"type"`
	Layer  graph.Layer `json:"layer"`
	A      graph.ID    `json:"a"`
	B      graph.ID    `json:"b"`
	Source string      `json:"source,omitempty"`
}

type attrJSON struct {
	Name   string      `json:"name"`
	State  graph.State `json:"state"`
	Value  string      `json:"value,omitempty"`
	Source string      `json:"source,omitempty"`
}

type locationJSON struct {
	ID     graph.ID    `json:"id"`
	Name   string      `json:"name,omitempty"`
	Level  graph.Level `json:"level"`
	Parent graph.ID    `json:"parent,omitempty"`
	Source string      `json:"source,omitempty"`
}

type recordJSON struct {
	V        int              `json:"v"`
	Kind     graph.RecordKind `json:"kind"`
	At       time.Time        `json:"at"`
	Node     *nodeJSON        `json:"node,omitempty"`
	Link     *linkJSON        `json:"link,omitempty"`
	Upper    graph.ID         `json:"upper,omitempty"`
	Lower    graph.ID         `json:"lower,omitempty"`
	ID       graph.ID         `json:"id,omitempty"`
	Attr     *attrJSON        `json:"attr,omitempty"`
	Attrs    []attrJSON       `json:"attrs,omitempty"`
	Location *locationJSON    `json:"location,omitempty"`
	Place    graph.ID         `json:"place,omitempty"`
	Type     string           `json:"type,omitempty"`
	Source   string           `json:"source,omitempty"`
}

func encode(r graph.Record) ([]byte, error) {
	j := recordJSON{V: Version, Kind: r.Kind, At: r.At, Upper: r.Upper, Lower: r.Lower, ID: r.ID, Place: r.Place, Type: r.Type, Source: r.Source}
	switch r.Kind {
	case graph.RecordNodeAdded:
		j.Node = &nodeJSON{r.Node.ID, r.Node.Type, r.Node.Layer, r.Node.Source}
	case graph.RecordLinkAdded:
		j.Link = &linkJSON{r.Link.ID, r.Link.Type, r.Link.Layer, r.Link.A, r.Link.B, r.Link.Source}
	case graph.RecordValueSet, graph.RecordValueRemoved:
		j.Attr = &attrJSON{r.Attr.Name, r.Attr.State, r.Attr.Value, r.Attr.Source}
	case graph.RecordLocationAdded:
		j.Location = &locationJSON{r.Location.ID, r.Location.Name, r.Location.Level, r.Location.Parent, r.Location.Source}
	}
	for _, a := range r.Attrs {
		j.Attrs = append(j.Attrs, attrJSON{a.Name, a.State, a.Value, a.Source})
	}
	b, err := json.Marshal(j)
	if err != nil {
		return nil, err
	}
	return append(b, '\n'), nil
}

type versionError int

func (v versionError) Error() string {
	return fmt.Sprintf("record format version %d is not supported (this netmap reads version %d)", int(v), Version)
}

func decode(line []byte) (graph.Record, error) {
	var j recordJSON
	dec := json.NewDecoder(bytes.NewReader(line))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&j); err != nil {
		return graph.Record{}, err
	}
	if dec.More() {
		return graph.Record{}, errors.New("more than one record on the line")
	}
	if j.V != Version {
		return graph.Record{}, versionError(j.V)
	}
	r := graph.Record{Kind: j.Kind, At: j.At, Upper: j.Upper, Lower: j.Lower, ID: j.ID, Place: j.Place, Type: j.Type, Source: j.Source}
	if j.Node != nil {
		r.Node = graph.Node{ID: j.Node.ID, Type: j.Node.Type, Layer: j.Node.Layer, Source: j.Node.Source}
	}
	if j.Link != nil {
		r.Link = graph.Link{ID: j.Link.ID, Type: j.Link.Type, Layer: j.Link.Layer, A: j.Link.A, B: j.Link.B, Source: j.Link.Source}
	}
	if j.Attr != nil {
		r.Attr = graph.AttrValue{Name: j.Attr.Name, State: j.Attr.State, Value: j.Attr.Value, Source: j.Attr.Source}
	}
	for _, a := range j.Attrs {
		r.Attrs = append(r.Attrs, graph.AttrValue{Name: a.Name, State: a.State, Value: a.Value, Source: a.Source})
	}
	if j.Location != nil {
		r.Location = graph.Location{ID: j.Location.ID, Name: j.Location.Name, Level: j.Location.Level, Parent: j.Location.Parent, Source: j.Location.Source}
	}
	return r, nil
}
