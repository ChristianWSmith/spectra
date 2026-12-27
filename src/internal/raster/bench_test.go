package raster

import (
	"fmt"
	"math/rand"
	"testing"
)

// benchGrids are the two picture sizes the map jobs work on.
var benchGrids = []int{2300, 4096}

// blobMask is a deterministic mask with about a tenth of its pixels set in clumps, so components,
// holes and kernels all have work to do.
func blobMask(n int) Grid[bool] {
	r := rand.New(rand.NewSource(1))
	m := NewGrid[bool](n, n)
	for i := range m.Pix {
		m.Pix[i] = r.Intn(10) == 0
	}
	return m
}

func blobFloats(n int) Grid[float32] {
	r := rand.New(rand.NewSource(2))
	f := NewGrid[float32](n, n)
	for i := range f.Pix {
		f.Pix[i] = float32(r.Intn(400)) / 4
	}
	return f
}

func BenchmarkEDT(b *testing.B) {
	for _, n := range benchGrids {
		seed := blobMask(n)
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			var d Grid[float32]
			var idx Grid[int32]
			for i := 0; i < b.N; i++ {
				d, idx = EDT(seed, d, idx)
			}
		})
	}
}

func BenchmarkEDTDistance(b *testing.B) {
	for _, n := range benchGrids {
		seed := blobMask(n)
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			var d Grid[float32]
			for i := 0; i < b.N; i++ {
				d = EDTDistance(seed, d)
			}
		})
	}
}

func BenchmarkComponents8(b *testing.B) {
	for _, n := range benchGrids {
		m := blobMask(n)
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			var lab Grid[int32]
			var st []Stat
			for i := 0; i < b.N; i++ {
				lab, st = Components(m, 8, lab, st)
			}
		})
	}
}

func BenchmarkDilateDisc7(b *testing.B) {
	for _, n := range benchGrids {
		m := blobMask(n)
		k := Disc(7)
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			var d Grid[bool]
			for i := 0; i < b.N; i++ {
				d = Dilate(m, k, d)
			}
		})
	}
}

func BenchmarkCloseRect25(b *testing.B) {
	for _, n := range benchGrids {
		m := blobMask(n)
		k := Rect(25, 25)
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			var d, tmp Grid[bool]
			for i := 0; i < b.N; i++ {
				d = Close(m, k, d, tmp)
			}
		})
	}
}

func BenchmarkGaussianSigma2(b *testing.B) {
	for _, n := range benchGrids {
		f := blobFloats(n)
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			var d Grid[float32]
			for i := 0; i < b.N; i++ {
				d = GaussianBlur(f, 2.0, d)
			}
		})
	}
}

func BenchmarkGaussianSigma30(b *testing.B) {
	for _, n := range benchGrids {
		f := blobFloats(n)
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			var d Grid[float32]
			for i := 0; i < b.N; i++ {
				d = GaussianBlur(f, 30, d)
			}
		})
	}
}

func BenchmarkMedian5(b *testing.B) {
	for _, n := range benchGrids {
		f := blobFloats(n)
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			var d Grid[float32]
			for i := 0; i < b.N; i++ {
				d = Median5(f, d)
			}
		})
	}
}

// BenchmarkMedian5Sparse is a mostly clear picture with clumps, the shape of a real radar layer.
func BenchmarkMedian5Sparse(b *testing.B) {
	for _, n := range benchGrids {
		m := blobMask(n)
		f := NewGrid[float32](n, n)
		for i := range m.Pix {
			if m.Pix[i] {
				f.Pix[i] = 100
			}
		}
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			var d Grid[float32]
			for i := 0; i < b.N; i++ {
				d = Median5(f, d)
			}
		})
	}
}

func BenchmarkAreaResizeHalf(b *testing.B) {
	for _, n := range benchGrids {
		f := blobFloats(n)
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			var d []float32
			for i := 0; i < b.N; i++ {
				d = AreaResize(f.Pix, n, n, 1, n/2, n/2, d)
			}
		})
	}
}

func BenchmarkFillHoles(b *testing.B) {
	for _, n := range benchGrids {
		m := blobMask(n)
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			var d Grid[bool]
			for i := 0; i < b.N; i++ {
				d = FillHoles(m, d)
			}
		})
	}
}
