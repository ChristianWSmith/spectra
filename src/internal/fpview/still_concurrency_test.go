package fpview

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/ChristianWSmith/spectra/internal/budget"
	"github.com/ChristianWSmith/spectra/internal/budget/budgettest"
	"github.com/ChristianWSmith/spectra/internal/source2"
)

// wallService returns a service whose testmap is the untextured wall, with
// no CS2 install, and a budget of n tokens (the free-memory gate off, so a
// token is granted whenever one is free).
func wallService(t *testing.T, n int) *Service {
	t.Helper()
	dir := t.TempDir()
	var buf bytes.Buffer
	if err := source2.WriteMeshes(&buf, []source2.Mesh{wallMesh(false)}); err != nil {
		t.Fatalf("WriteMeshes: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "testmap.render"), buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	svc := NewService(dir, func() string { return "" })
	b := budgettest.New(n)
	b.SetHeadroom(0)
	svc.Budget = b
	return svc
}

// TestStillConcurrentSameKeyRendersOnce: many concurrent calls for one camera
// perform exactly one render and every caller gets the same PNG.
func TestStillConcurrentSameKeyRendersOnce(t *testing.T) {
	svc := wallService(t, 4)
	const callers = 12
	var wg sync.WaitGroup
	out := make([][]byte, callers)
	errs := make([]error, callers)
	for i := 0; i < callers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			res, err := svc.Still(context.Background(), "testmap", Camera{Yaw: 30})
			out[i], errs[i] = res.PNG, err
		}(i)
	}
	wg.Wait()
	for i := 0; i < callers; i++ {
		if errs[i] != nil {
			t.Fatalf("caller %d: %v", i, errs[i])
		}
		if !bytes.Equal(out[i], out[0]) {
			t.Fatalf("caller %d got a different still", i)
		}
	}
	if got := svc.renders.Load(); got != 1 {
		t.Fatalf("renders = %d, want 1 (singleflight)", got)
	}
}

// TestStillCancelledIsNotCached: a cancelled request returns its error, its
// partial render is not cached, and the next request renders the still.
func TestStillCancelledIsNotCached(t *testing.T) {
	svc := wallService(t, 4)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := svc.Still(ctx, "testmap", Camera{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled Still: err = %v, want context.Canceled", err)
	}
	if got := svc.renders.Load(); got != 0 {
		t.Fatalf("renders after a cancelled call = %d, want 0", got)
	}
	res, err := svc.Still(context.Background(), "testmap", Camera{})
	if err != nil || len(res.PNG) == 0 {
		t.Fatalf("Still after a cancel: %v", err)
	}
	if got := svc.renders.Load(); got != 1 {
		t.Fatalf("renders = %d, want 1", got)
	}
}

// TestStillTakesBudgetTokenAroundRender: a render waits while the only token
// is held elsewhere, runs once it is released, and holds no token afterwards.
func TestStillTakesBudgetTokenAroundRender(t *testing.T) {
	svc := wallService(t, 1)
	b := svc.Budget
	hold, _ := b.Acquire(nil, "test", "")

	done := make(chan error, 1)
	go func() {
		_, err := svc.Still(context.Background(), "testmap", Camera{})
		done <- err
	}()
	time.Sleep(100 * time.Millisecond)
	if got := svc.renders.Load(); got != 0 {
		t.Fatalf("render ran with no token free: renders = %d", got)
	}
	hold.Release()
	if err := <-done; err != nil {
		t.Fatalf("Still: %v", err)
	}
	if !tokenFree(b) {
		t.Fatal("the render left its work token held")
	}
}

// TestStillCancelWhileWaitingForToken: a request cancelled while it waits for
// a token returns without rendering and without taking one.
func TestStillCancelWhileWaitingForToken(t *testing.T) {
	svc := wallService(t, 1)
	b := svc.Budget
	hold, _ := b.Acquire(nil, "test", "")

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := svc.Still(ctx, "testmap", Camera{})
		done <- err
	}()
	time.Sleep(50 * time.Millisecond)
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if got := svc.renders.Load(); got != 0 {
		t.Fatalf("renders = %d, want 0", got)
	}
	hold.Release()
	if !tokenFree(b) {
		t.Fatal("the cancelled request left a work token held")
	}
}

// TestStillRenderContextAborts: a cancelled context aborts RenderContext with
// no frame, between mesh iterations.
func TestStillRenderContextAborts(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	img, _, err := RenderContext(ctx, Scene{Meshes: []source2.Mesh{wallMesh(false)}}, Camera{})
	if !errors.Is(err, context.Canceled) || img != nil {
		t.Fatalf("RenderContext(cancelled) = (%v, %v), want (nil, context.Canceled)", img, err)
	}
}

// TestPNGBestSpeedDecodesIdentical: the still encoder is lossless. Its output
// decodes to exactly the pixels the default encoder's output decodes to.
func TestPNGBestSpeedDecodesIdentical(t *testing.T) {
	img, _, err := RenderContext(context.Background(), Scene{Meshes: []source2.Mesh{wallMesh(false)}}, Camera{Yaw: 20})
	if err != nil {
		t.Fatal(err)
	}
	var ref bytes.Buffer
	if err := png.Encode(&ref, img); err != nil {
		t.Fatal(err)
	}
	fast, err := EncodePNG(img)
	if err != nil {
		t.Fatal(err)
	}
	want, err := png.Decode(&ref)
	if err != nil {
		t.Fatal(err)
	}
	got, err := png.Decode(bytes.NewReader(fast))
	if err != nil {
		t.Fatal(err)
	}
	if got.Bounds() != want.Bounds() {
		t.Fatalf("bounds %v, want %v", got.Bounds(), want.Bounds())
	}
	if !bytes.Equal(toRGBA(got).Pix, toRGBA(want).Pix) {
		t.Fatal("BestSpeed PNG decodes to different pixels than the default encoder")
	}
}

// tokenFree reports whether a work token is free, without waiting for one.
func tokenFree(b *budget.Budget) bool {
	done := make(chan struct{})
	close(done)
	j, ok := b.Acquire(done, "test", "")
	if !ok {
		return false
	}
	j.Release()
	return true
}

// toRGBA copies a decoded image into an RGBA so pixels compare byte-wise.
func toRGBA(src image.Image) *image.RGBA {
	b := src.Bounds()
	dst := image.NewRGBA(b)
	draw.Draw(dst, b, src, b.Min, draw.Src)
	return dst
}
