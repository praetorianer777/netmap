package graph

import (
	"errors"
	"fmt"
	"slices"
)

// Layer is the network layer a node or link belongs to.
type Layer string

const (
	Optical  Layer = "optical"
	Physical Layer = "physical"
	L2       Layer = "l2"
	L3       Layer = "l3"
	Overlay  Layer = "overlay"
	Cloud    Layer = "cloud"
)

// ErrInvalidLayer reports a layer that is missing or not one of Layers.
var ErrInvalidLayer = errors.New("invalid layer")

var layers = []Layer{Optical, Physical, L2, L3, Overlay, Cloud}

// Layers returns all known layers, bottom to top.
func Layers() []Layer { return slices.Clone(layers) }

// Valid reports whether l is one of Layers.
func (l Layer) Valid() bool { return slices.Contains(layers, l) }

// ParseLayer returns the layer named s, or ErrInvalidLayer.
func ParseLayer(s string) (Layer, error) {
	l := Layer(s)
	if !l.Valid() {
		return "", fmt.Errorf("%w: %q", ErrInvalidLayer, s)
	}
	return l, nil
}
