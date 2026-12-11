package store

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"runtime"

	"github.com/praetorianer777/netmap/internal/graph"
)

// PositionsFileName is the name of the file in the data folder that holds
// where the map places each node.
//
// The file is one JSON object:
//
//	{"v": 1, "positions": {"<node ID>": {"x": 10, "y": -20.5}, ...}}
//
// v is the format version, PositionsVersion. Positions may name nodes the
// graph does not hold. The file is replaced as a whole on every save: the
// new content is written to a temporary file in the data folder, synced
// and renamed over the old one, and the folder is synced, so the file
// holds either the old or the new positions after a crash, never a mix.
const PositionsFileName = "positions.json"

// PositionsVersion is the positions file format version the store writes.
const PositionsVersion = 1

// ErrPositionsDamaged reports a positions file that cannot be read back.
var ErrPositionsDamaged = errors.New("positions file damaged")

// Position is where the map places a node.
type Position struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

type positionsFile struct {
	V         int                   `json:"v"`
	Positions map[graph.ID]Position `json:"positions"`
}

// Positions returns the node positions the data folder held when the store
// was opened.
func (s *Store) Positions() map[graph.ID]Position {
	out := make(map[graph.ID]Position, len(s.positions))
	for id, p := range s.positions {
		out[id] = p
	}
	return out
}

// SavePositions replaces the stored node positions with m, durably: when
// it returns nil, m survives a crash or power loss.
func (s *Store) SavePositions(m map[graph.ID]Position) error {
	return writePositions(filepath.Dir(s.path), m)
}

// readPositions reads the positions file in dir. A missing file holds no
// positions.
func readPositions(dir string) (map[graph.ID]Position, error) {
	path := filepath.Join(dir, PositionsFileName)
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return map[graph.ID]Position{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("positions %s: %w", path, err)
	}
	var f positionsFile
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	err = dec.Decode(&f)
	switch {
	case err != nil:
	case dec.More():
		err = errors.New("more than one JSON value")
	case f.V != PositionsVersion:
		err = fmt.Errorf("format version %d is not supported (this netmap reads version %d)", f.V, PositionsVersion)
	case f.Positions == nil:
		err = errors.New("no positions object")
	}
	if err == nil {
		for id, p := range f.Positions {
			if id == "" || math.IsNaN(p.X) || math.IsInf(p.X, 0) || math.IsNaN(p.Y) || math.IsInf(p.Y, 0) {
				err = fmt.Errorf("invalid position for node %q", id)
				break
			}
		}
	}
	if err != nil {
		return nil, fmt.Errorf("positions %s: %w: %w", path, ErrPositionsDamaged, err)
	}
	return f.Positions, nil
}

func writePositions(dir string, m map[graph.ID]Position) (err error) {
	path := filepath.Join(dir, PositionsFileName)
	defer func() {
		if err != nil {
			err = fmt.Errorf("positions %s: %w", path, err)
		}
	}()
	if m == nil {
		m = map[graph.ID]Position{}
	}
	data, err := json.Marshal(positionsFile{V: PositionsVersion, Positions: m})
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, PositionsFileName+".*.tmp")
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			tmp.Close()
			os.Remove(tmp.Name())
		}
	}()
	if _, err = tmp.Write(append(data, '\n')); err != nil {
		return err
	}
	if err = tmp.Sync(); err != nil {
		return err
	}
	if err = tmp.Close(); err != nil {
		return err
	}
	if err = os.Rename(tmp.Name(), path); err != nil {
		return err
	}
	return syncDir(dir)
}

// syncDir makes a rename in dir durable. Windows cannot open a folder for
// syncing, so there the rename is left to the file system.
func syncDir(dir string) error {
	if runtime.GOOS == "windows" {
		return nil
	}
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}
