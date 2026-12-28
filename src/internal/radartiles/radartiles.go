// Package radartiles is the walkable floor and what is seen beside it, ported from the textured
// radar research program (radar/flood.py, ladders.py, climb.py, cut.py and their native parts
// column.cpp, flood.cpp, climb.cpp). It is pure Go and single threaded: a map extraction job owns
// one work token, so nothing here starts goroutines.
//
// The package does no file or VPK access. The caller passes the collision solids, the spawns, the
// ladder landings and the map frame; the outputs are flat grids. Lengths are world units unless a name says px. Grids are row-major
// with row 0 at the SOUTH edge of the map, so index (row j, column i) is j*N+i, where column i
// runs west to east and world x = X0 + (i+0.5)*CELL (for a 2 unit cell).
//
// Game facts, fixed for every map (none of them is per map):
//
//	STEP   18 units: the step a player walks up.
//	HEAD   54 units: a crouched player's height (head room needed over a floor).
//	JUMP   64 units: how high a crouch jump lifts a player.
//	STAND  72 units: a standing player's height. BOOST = STAND + JUMP = 136.
//	PLAYER 32 units: a player's width.
//	SLOPE  45.573 degrees: the steepest walkable slope (the same limit as the research).
//
// Chosen by eye, from the research program (plan section 10): CELL 2 units, the coarse tile 16
// units, NEAR 26, AIR 36, the 30 unit strip rule, and the drawing bands AROUND 40 and WALL 28.
package radartiles

import "math"

// Game facts and chosen constants (see the package comment).
const (
	Cell   = 2.0    // units: a cell of the walkable grid
	Step   = 18.0   // units: a step a player walks up
	Head   = 54.0   // units: a crouched player fits under
	Jump   = 64.0   // units: a crouch jump
	Stand  = 72.0   // units: a standing player
	Player = 32.0   // units: a player's width
	Boost  = 136.0  // units: Stand + Jump, the camera's climb at a time
	Slope  = 45.573 // degrees: the steepest walkable slope
	Tile   = 16.0   // units: the coarse flood's tile
	Near   = 26.0   // units: a fine cell is floor only this close to coarse flooded ground
	Air    = 36.0   // units of air that end a solid when walking upwards
	Around = 40.0   // units around the floor in which ground that cannot be walked on is still drawn
	Surf   = 10     // surfaces kept per cell (K)
	Pad    = 40     // cells of zero padding around the closing of the roof test
	cosLim = .7     // flood.COS: the steepest walkable slope, as a normal's z
	bin    = 32.0   // units: the bin size of the column and flood searches
)

// Tri is one world triangle.
type Tri [3][3]float64

// Input is what the caller passes for one level. Frame and level are the map's own numbers; the
// rest comes from the collision geometry and the spawns of the map.
type Input struct {
	Scale, PosX, PosY float64 // the frame: world units per px, and the world position of the picture's top left corner
	Z0, Z1            float64 // the level's heights [Z0, Z1) (z_range); use -1e9, 1e9 when there are no levels
	Solids            []Tri   // the triangles that stop a player (solids without player clips), faces turned outwards
	Clips             []Tri   // the same solids with player clips too (the reach flood uses these)
	Spawns            [][3]float64
	// Landings are the ladder landings, one group per set of ladders that are joined (ladders.landings):
	// each group lists the surfaces (x, y, z) a player on the ladder can step onto.
	Landings [][][3]float64
}

// Walk is the walkable floor of a level: per cell a floor flag and the floor's height. Z is NaN
// where there is neither floor nor anything that stands in the cell. Base is the height of the
// nearest floor cell (the ground the cell is measured from).
type Walk struct {
	N      int
	X0, Y0 float64 // world position of the south west corner of cell (0, 0)
	Floor  []bool
	Z      []float32
	Base   []float32
	// cols are the surfaces BuildWalk built, kept for BuildClimb (which releases them).
	cols *Columns
}

// Mask is a picture mask (true = set) of any size; row 0 is the NORTH edge, as the picture is drawn.
type Mask struct {
	W, H int
	Pix  []bool
}

// size returns the grid size for a frame: the picture is 1024 px of scale units each, so the
// grid is ceil(1024 * scale / CELL) cells square (flood.grid).
func size(scale float64) int {
	return int(math.Ceil(1024 * scale / Cell))
}

// sub, cross, dot, norm are small vector helpers on [3]float64.
func sub(a, b [3]float64) [3]float64 { return [3]float64{a[0] - b[0], a[1] - b[1], a[2] - b[2]} }

func cross(a, b [3]float64) [3]float64 {
	return [3]float64{a[1]*b[2] - a[2]*b[1], a[2]*b[0] - a[0]*b[2], a[0]*b[1] - a[1]*b[0]}
}

func dot(a, b [3]float64) float64 { return a[0]*b[0] + a[1]*b[1] + a[2]*b[2] }

func norm(a [3]float64) float64 { return math.Sqrt(dot(a, a)) }

func abs32(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}
