// Package raster holds the image operations the textured radar used to take from OpenCV and scipy,
// ported to plain Go (no cgo). Every function is single threaded and works on row-major grids:
// pixel (x, y) of a W x H grid is Pix[y*W+x]. Destination grids are passed in and reused where a
// caller already has one, so a map job allocates the same buffers over and over, not per pixel.
//
// Border rules follow the OpenCV calls they replace: morphology ignores pixels outside the grid
// (erosion sees them as set, dilation as clear), blurs and remaps reflect or replicate the edge,
// as named on each function.
package raster

// Grid is a W x H row-major image of T.
type Grid[T any] struct {
	W, H int
	Pix  []T
}

// NewGrid returns a zeroed W x H grid.
func NewGrid[T any](w, h int) Grid[T] {
	return Grid[T]{W: w, H: h, Pix: make([]T, w*h)}
}

// At returns the pixel at (x, y); the caller keeps x and y inside the grid.
func (g Grid[T]) At(x, y int) T {
	return g.Pix[y*g.W+x]
}

// Row returns row y as a slice that shares the grid's memory.
func (g Grid[T]) Row(y int) []T {
	return g.Pix[y*g.W : (y+1)*g.W]
}

// Same reports whether a grid of the given size fits in g's memory, reallocating when it does not.
// It returns the grid to use: g itself when the size matches, else a new one.
func Same[T any](g Grid[T], w, h int) Grid[T] {
	if g.W == w && g.H == h && len(g.Pix) == w*h {
		return g
	}
	return NewGrid[T](w, h)
}
