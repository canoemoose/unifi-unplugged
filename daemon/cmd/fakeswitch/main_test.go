package main

import (
	"slices"
	"testing"
)

func TestFleet(t *testing.T) {
	seen := map[string]bool{}
	for group := range 2 {
		for _, f := range fleet(3, group, 2, false) {
			if seen[f.MAC.String()] {
				t.Errorf("two switches are %s", f.MAC)
			}
			seen[f.MAC.String()] = true
			if len(f.Neighbours[2]) != 2 || len(f.Neighbours[5]) != 0 {
				t.Errorf("neighbours: %v", f.Neighbours)
			}
		}
	}
	c := fleet(3, 0, 0, true)
	a, b, last := c[0], c[1], c[2]
	if !slices.Equal(a.Neighbours[5], []string{b.MAC.String(), last.MAC.String()}) || !slices.Equal(b.Neighbours[1], []string{a.MAC.String()}) || len(last.Neighbours[5]) != 0 {
		t.Errorf("chain: %v, %v, %v", a.Neighbours, b.Neighbours, last.Neighbours)
	}
}
