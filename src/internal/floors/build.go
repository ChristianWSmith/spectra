package floors

import (
	"math"
	"time"
)

// Stats are the counts and timings of one Build.
type Stats struct {
	Surfaces  int     // walkable surfaces rasterized (before the standable test)
	Standable int     // surfaces a player can stand on
	Floors    int     // connected components of the standable surfaces
	Skipped   int     // walkable faces dropped as degenerate or corrupt-scale (never silent)
	Seconds   float64 // wall time of the whole build
}

// Build turns the geometry into a floor map. Two standable surfaces in
// 4-neighbour lattice columns are joined when their heights differ by at most
// StepHeight and the clearance probe is clear at the midpoint at both
// heights; a floor is one connected component of the joined surfaces.
func Build(in Input) (*File, Stats, error) {
	return build(in, true)
}

// build is Build with the face drop switchable (see march).
func build(in Input, dropFaces bool) (*File, Stats, error) {
	t0 := time.Now()
	a, err := march(in, dropFaces)
	if err != nil {
		return nil, Stats{}, err
	}
	nS := len(a.Surfaces)
	stand := make([]bool, nS)
	nStand := 0
	for ni := range a.Nodes {
		nd := &a.Nodes[ni]
		for j := nd.surfStart; j < nd.surfEnd; j++ {
			if a.standable(nd.x, nd.y, a.Surfaces[j].z) {
				stand[j] = true
				nStand++
			}
		}
	}
	par := make([]int32, nS)
	for i := range par {
		par[i] = int32(i)
	}
	find := func(x int32) int32 {
		for par[x] != x {
			par[x] = par[par[x]]
			x = par[x]
		}
		return x
	}
	for ni := range a.Nodes {
		nd := &a.Nodes[ni]
		for _, d := range [2][2]int32{{1, 0}, {0, 1}} {
			nb, ok := a.nodeAt[nodeKey{nd.gx + d[0], nd.gy + d[1]}]
			if !ok {
				continue
			}
			nn := &a.Nodes[nb]
			mx, my := (nd.x+nn.x)/2, (nd.y+nn.y)/2
			for i := nd.surfStart; i < nd.surfEnd; i++ {
				if !stand[i] {
					continue
				}
				zi := a.Surfaces[i].z
				for k := nn.surfStart; k < nn.surfEnd; k++ {
					if !stand[k] {
						continue
					}
					zk := a.Surfaces[k].z
					if math.Abs(zi-zk) > StepHeight {
						continue
					}
					// Already one floor: the probes cannot change the components.
					ri, rk := find(i), find(k)
					if ri == rk {
						continue
					}
					// Equal heights probe the same box once.
					if a.probeHit(mx, my, zi) || (zk != zi && a.probeHit(mx, my, zk)) {
						continue
					}
					par[ri] = rk
				}
			}
		}
	}
	f := &File{Cell: CellSize, OffX: CellSize / 2, OffY: CellSize / 2}
	floorID := map[int32]uint32{}
	for ni := range a.Nodes {
		nd := &a.Nodes[ni]
		var col *Column
		// Surfaces are stored z descending; the file lists them ascending.
		for j := nd.surfEnd - 1; j >= nd.surfStart; j-- {
			if !stand[j] {
				continue
			}
			if col == nil {
				f.Columns = append(f.Columns, Column{GX: nd.gx, GY: nd.gy})
				col = &f.Columns[len(f.Columns)-1]
			}
			root := find(j)
			id, ok := floorID[root]
			if !ok {
				id = uint32(len(floorID))
				floorID[root] = id
			}
			col.Heights = append(col.Heights, quantizeHeight(a.Surfaces[j].z))
			col.Floors = append(col.Floors, id)
		}
	}
	f.Floors = uint32(len(floorID))
	st := Stats{Surfaces: nS, Standable: nStand, Floors: len(floorID), Skipped: a.skipped,
		Seconds: time.Since(t0).Seconds()}
	return f, st, nil
}

// quantizeHeight stores a height in hundredths of a world unit.
func quantizeHeight(z float64) int32 {
	return int32(math.Round(z * 100))
}
