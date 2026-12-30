package fpview

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/source2"
)

// wallMesh is one vertical wall triangle in front of the origin camera: it
// spans the view centre at x=200, the eye is at z=64.
func wallMesh(withUV bool) source2.Mesh {
	m := source2.Mesh{
		Min:       source2.Vec3{200, -100, 0},
		Max:       source2.Vec3{200, 100, 128},
		Vertices:  []source2.Vec3{{200, -100, 0}, {200, 100, 0}, {200, 0, 128}},
		Triangles: []source2.Triangle{{0, 1, 2}},
	}
	if withUV {
		m.UVs = []source2.Vec2{{0, 0}, {1, 0}, {0.5, 1}}
	}
	return m
}

// renderFrame renders the scene at an arbitrary size (tests use small frames).
func renderFrame(s Scene, cam Camera, w, h int) (*image.RGBA, Stats) {
	img, st, _ := renderFrameCtx(context.Background(), s, cam, w, h)
	return img, st
}

// checkerboard is a 2x2 texture, all red, so a textured pixel is red-only.
func checkerboard() *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, 2, 2))
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = 255, 0, 0, 255
	}
	return img
}

// TestRenderSyntheticPNG renders a one-triangle world and checks the PNG is
// non-empty, decodes, and is the fixed still size.
func TestRenderSyntheticPNG(t *testing.T) {
	scene := Scene{
		Meshes: []source2.Mesh{wallMesh(false)},
		Names:  []string{"wall"},
	}
	img, st, err := RenderContext(context.Background(), scene, Camera{})
	if err != nil {
		t.Fatalf("RenderContext: %v", err)
	}
	if st.Triangles != 1 {
		t.Fatalf("triangles drawn = %d, want 1", st.Triangles)
	}
	data, err := EncodePNG(img)
	if err != nil {
		t.Fatalf("EncodePNG: %v", err)
	}
	if len(data) == 0 {
		t.Fatal("PNG is empty")
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("decode PNG: %v", err)
	}
	if cfg.Width != 1280 || cfg.Height != 720 {
		t.Fatalf("PNG size = %dx%d, want 1280x720", cfg.Width, cfg.Height)
	}
}

// TestRenderEmptySceneIsSky checks that with no triangles the frame is the
// sky gradient (nothing drawn, top darker blue than bottom).
func TestRenderEmptySceneIsSky(t *testing.T) {
	img, st := renderFrame(Scene{}, Camera{}, 64, 36)
	if st.Triangles != 0 {
		t.Fatalf("triangles drawn = %d, want 0", st.Triangles)
	}
	top := img.RGBAAt(0, 0)
	bot := img.RGBAAt(0, 35)
	if top.B <= top.R || bot.R <= top.R {
		t.Fatalf("sky top %v bottom %v, want a blue-to-pale gradient", top, bot)
	}
}

// TestRenderTexturedTriangleUsesTexture checks that a triangle with UVs and a
// decoded texture is drawn with the texture (red only), and that the same
// triangle without the texture is not red-only.
func TestRenderTexturedTriangleUsesTexture(t *testing.T) {
	scene := Scene{
		Meshes: []source2.Mesh{wallMesh(true)},
		Mats:   [][]uint16{{0}},
		Names:  []string{"wall"},
		Texture: func(name string) *image.NRGBA {
			if name == "wall" {
				return checkerboard()
			}
			return nil
		},
	}
	img, st := renderFrame(scene, Camera{EyeZ: 64}, 320, 180)
	if st.TexturedTriangles != 1 {
		t.Fatalf("textured triangles = %d, want 1", st.TexturedTriangles)
	}
	c := redOnlyCentre(img)
	if c.R == 0 || c.G != 0 || c.B != 0 {
		t.Fatalf("centre pixel %v, want red only (the texture)", c)
	}
}

// TestUntexturedFallbackWhenTextureSourceAbsent checks the fallback: with no
// texture source, the same UV'd triangle draws in its fallback colour, reports
// zero textured triangles, and is not the texture's red.
func TestUntexturedFallbackWhenTextureSourceAbsent(t *testing.T) {
	scene := Scene{
		Meshes:  []source2.Mesh{wallMesh(true)},
		Mats:    [][]uint16{{0}},
		Names:   []string{"wall"},
		Texture: nil,
	}
	img, st := renderFrame(scene, Camera{EyeZ: 64}, 320, 180)
	if st.Triangles != 1 {
		t.Fatalf("triangles drawn = %d, want 1", st.Triangles)
	}
	if st.TexturedTriangles != 0 {
		t.Fatalf("textured triangles = %d with no texture source, want 0", st.TexturedTriangles)
	}
	c := img.RGBAAt(160, 90)
	if c.G == 0 && c.B == 0 {
		t.Fatalf("centre pixel %v is red-only without a texture source", c)
	}
}

// TestUntexturedFallbackFromRenderFile checks the service's no-install path:
// with CS2Dir reporting the install absent, the still is drawn from the map's
// .render file, untextured (Textured false), and it is a valid PNG.
func TestUntexturedFallbackFromRenderFile(t *testing.T) {
	dir := t.TempDir()
	var buf bytes.Buffer
	if err := source2.WriteMeshes(&buf, []source2.Mesh{wallMesh(false)}); err != nil {
		t.Fatalf("WriteMeshes: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "testmap.render"), buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	svc := NewService(dir, func() string { return "" })
	res, err := svc.Still(context.Background(), "testmap", Camera{})
	if err != nil {
		t.Fatalf("Still: %v", err)
	}
	if res.Textured {
		t.Fatal("still reports textured with the install absent")
	}
	if _, err := png.Decode(bytes.NewReader(res.PNG)); err != nil {
		t.Fatalf("decode still: %v", err)
	}
	again, err := svc.Still(context.Background(), "testmap", Camera{})
	if err != nil || !bytes.Equal(again.PNG, res.PNG) {
		t.Fatalf("repeat still differs or failed: %v", err)
	}
}

// TestStillMissingGeometry checks that a map with no .render and no install
// reports the missing geometry as a not-exist error (the route's 404).
func TestStillMissingGeometry(t *testing.T) {
	svc := NewService(t.TempDir(), nil)
	_, err := svc.Still(context.Background(), "nomap", Camera{})
	if err == nil || !os.IsNotExist(unwrapAll(err)) {
		t.Fatalf("Still with no geometry: err = %v, want a not-exist error", err)
	}
}

// unwrapAll returns the innermost wrapped error.
func unwrapAll(err error) error {
	for {
		u, ok := err.(interface{ Unwrap() error })
		if !ok {
			return err
		}
		next := u.Unwrap()
		if next == nil {
			return err
		}
		err = next
	}
}

// redOnlyCentre returns the frame's centre pixel.
func redOnlyCentre(img *image.RGBA) color.RGBA {
	b := img.Bounds()
	return img.RGBAAt(b.Dx()/2, b.Dy()/2)
}
