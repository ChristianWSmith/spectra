package mappack

import (
	"github.com/ChristianWSmith/spectra/internal/floors"
)

// The floor map's bound: the square the overview transform defines. A lattice
// cell is built only when its box meets that square (grown by the reach the
// build reads, inside floors.Build), and a triangle or hull is dropped only
// when it lies beyond that reach. Everything the bound keeps is built exactly
// as it would be unbounded, so the heights inside the square never change; what
// lies outside is never rasterized. The bound comes from the overview alone
// (pos_x, pos_y, scale), so no radar image is read for it.

// frameBound is the world XY box of the overview square.
type frameBound struct {
	x0, y0, x1, y1 float64
}

// Keeps reports whether the box [x0, x1] x [y0, y1] meets the square (touching
// counts, as the keeper contract requires).
func (b frameBound) Keeps(x0, y0, x1, y1 float64) bool {
	return x1 >= b.x0 && x0 <= b.x1 && y1 >= b.y0 && y0 <= b.y1
}

// loadFloorBound returns the map's overview square as a build bound, or nil
// (build everything) when the install or the overview cannot be read, or the
// overview's scale is not usable. The overview's rotate key is not used: the
// pack keeps only pos_x, pos_y and scale, and the app maps every radar with
// that unrotated transform.
func loadFloorBound(cs2Dir, mapName string) floors.Keeper {
	pak := resolvePak(cs2Dir)
	if pak == "" {
		return nil
	}
	v, err := openVPK(pak)
	if err != nil {
		return nil
	}
	defer v.close()
	ov, err := readOverview(v, mapName)
	if err != nil || ov == nil {
		return nil
	}
	side := mapFrame * ov.Scale
	if !finiteFloat(ov.PosX) || !finiteFloat(ov.PosY) || !finiteFloat(side) || ov.Scale <= 0 {
		return nil
	}
	return frameBound{x0: ov.PosX, y0: ov.PosY - side, x1: ov.PosX + side, y1: ov.PosY}
}
