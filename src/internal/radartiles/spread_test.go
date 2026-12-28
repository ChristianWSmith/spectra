package radartiles

import (
	"math"
	"math/rand"
	"slices"
	"testing"
)

// spreadWhole is spread as the research program writes it: the whole set dilated at every step.
func spreadWhole(seed, room []bool, w, h int, units, upp float64) []bool {
	a := make([]bool, len(seed))
	copy(a, seed)
	r := or(room, seed)
	k := disc(2)
	for i := 0; i < max(int(math.RoundToEven(units/upp/2)), 1); i++ {
		a = andAll(dilateAt(a, w, h, k), r)
	}
	return a
}

// TestSpreadFrontMatchesWhole wants the front version to give the bits of the whole-set dilation, for
// random seeds, rooms, sizes (the edges included) and distances, including a distance of zero.
func TestSpreadFrontMatchesWhole(t *testing.T) {
	rng := rand.New(rand.NewSource(11))
	for trial := 0; trial < 300; trial++ {
		w, h := 1+rng.Intn(70), 1+rng.Intn(70)
		seed := make([]bool, w*h)
		room := make([]bool, w*h)
		density := rng.Float64() * .05
		for i := range seed {
			seed[i] = rng.Float64() < density
			room[i] = rng.Float64() < .8
		}
		units := float64(rng.Intn(60)) * .5
		upp := .5 + rng.Float64()*2
		want := spreadWhole(seed, room, w, h, units, upp)
		got := spread(seed, room, w, h, units, upp)
		if !slices.Equal(got, want) {
			t.Fatalf("trial %d (%dx%d, units %g, upp %g): front spread differs from the whole-set spread", trial, w, h, units, upp)
		}
	}
}

// spreadCase is a 1024 x 1024 picture of a room with some seeds, spread the length of a typical call.
func spreadCase() (seed, room []bool, w, h int) {
	w, h = 1024, 1024
	seed = make([]bool, w*h)
	room = make([]bool, w*h)
	rng := rand.New(rand.NewSource(5))
	for i := range room {
		room[i] = true
		seed[i] = i%w < 40 && i/w%64 < 3
	}
	for i := 0; i < 2000; i++ {
		seed[rng.Intn(w*h)] = true
	}
	return seed, room, w, h
}

func BenchmarkSpreadWhole(b *testing.B) {
	seed, room, w, h := spreadCase()
	for i := 0; i < b.N; i++ {
		spreadWhole(seed, room, w, h, 40, 1)
	}
}

func BenchmarkSpreadFront(b *testing.B) {
	seed, room, w, h := spreadCase()
	for i := 0; i < b.N; i++ {
		spread(seed, room, w, h, 40, 1)
	}
}
