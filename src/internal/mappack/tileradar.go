package mappack

import (
	"context"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"slices"

	"github.com/ChristianWSmith/spectra/internal/radartiles"
)

// The game's own radar images as a tile source (the default detail, TileDetailRadar): every section's
// texture in pak01_dir.vpk, decoded and upscaled with Lanczos-3 (radartiles.WriteRadarSet). Nothing is
// drawn, so there is no planning and no geometry is read beyond the overview; the job is light.

// radarPrefix and radarSuffix name a map's radar texture in the pak: the default section's is
// <prefix><map><suffix>, another section's is <prefix><map>_<section><suffix>.
const (
	radarPrefix = "panorama/images/overheadmaps/"
	radarSuffix = "_radar_psd.vtex_c"
)

// fhdUpp is the finest detail a radar image is upscaled to at least (the "fhd" detail's units per px).
var fhdUpp = TileDetailUpp("fhd")

// radarTexturePath is the pak path of a section's radar texture.
func radarTexturePath(mapName, section string) string {
	if section == "default" {
		return radarPrefix + mapName + radarSuffix
	}
	return radarPrefix + mapName + "_" + section + radarSuffix
}

// radarFactor is the smallest power of two that makes a radar image of srcW px at least as fine as the
// fhd detail over the overview's frame: the frame is 1024 px of mapScale units each, so the picture is
// srcW*factor px across and its units per px is mapScale*1024/(srcW*factor), which must not exceed fhdUpp.
// One rule for every map.
func radarFactor(srcW int, mapScale float64) int {
	f := 1
	for f < radartiles.BlockSize && float64(srcW*f)*fhdUpp < mapScale*1024 {
		f *= 2
	}
	return f
}

// readRadarTexture decodes one radar texture from the shared pak. A texture the pak does not hold is an
// error, as one that does not decode is.
func readRadarTexture(pak *vpk, path string) (*image.NRGBA, error) {
	raw, found, err := pak.read(path)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, fmt.Errorf("%s is not in pak01_dir.vpk", path)
	}
	return decodeVTex(raw)
}

// imageTiles is a map's tile source from the game's radar images. The default section's texture is read
// when the source opens (without it the map has no radar tiles at all); another section's is read when
// its level is decided, and a section whose texture is missing or does not decode gets a set with no
// tile, so the map's other sections are still drawn and the pack stays complete (TilesComplete).
type imageTiles struct {
	cs2Dir, mapName string
	scale           float64 // the overview's units per px of the frame
	sections        []string
	def             *image.NRGBA // the default section's texture
	defWidth        int          // the default section's level 0 width in px (the empty sets' geometry)
}

// openImageTiles reads the overview and the default section's radar image of a map.
func openImageTiles(ctx context.Context, cs2Dir, mapName string) (*imageTiles, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	ov, err := readMapOverview(cs2Dir, mapName)
	if err != nil {
		return nil, err
	}
	pak, err := openVPK(filepath.Join(cs2Dir, "pak01_dir.vpk"))
	if err != nil {
		return nil, fmt.Errorf("radar image: %w", err)
	}
	defer pak.close()
	def, err := readRadarTexture(pak, radarTexturePath(mapName, "default"))
	if err != nil {
		return nil, fmt.Errorf("radar image: %w", err)
	}
	if !(ov.Scale > 0) {
		return nil, fmt.Errorf("radar image: %s has no scale in its overview", mapName)
	}
	return &imageTiles{
		cs2Dir: cs2Dir, mapName: mapName, scale: ov.Scale,
		sections: packSectionNames(ov.Sections), def: def,
		defWidth: def.Rect.Dx() * radarFactor(def.Rect.Dx(), ov.Scale),
	}, nil
}

// Sections lists the section names in draw order.
func (t *imageTiles) Sections() []string {
	return append([]string(nil), t.sections...)
}

// Level decides one section: its own texture, upscaled; or an empty set when that texture is missing
// (the reason goes to the log; the map's other sections are not affected).
func (t *imageTiles) Level(ctx context.Context, section string) (tileLevel, error) {
	if !slices.Contains(t.sections, section) {
		return nil, fmt.Errorf("no section %s", section)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	img := t.def
	if section != "default" {
		var err error
		if img, err = t.readSection(section); err != nil {
			fmt.Fprintf(os.Stderr, "mappack: %s: section %s has no radar image, its tiles are left out: %v\n", t.mapName, section, err)
			return &emptyImageLevel{scale: t.scale, width: t.defWidth}, nil
		}
	}
	return &imageLevel{img: img, factor: radarFactor(img.Rect.Dx(), t.scale), scale: t.scale}, nil
}

// readSection reads another section's radar texture from the shared pak.
func (t *imageTiles) readSection(section string) (*image.NRGBA, error) {
	pak, err := openVPK(filepath.Join(t.cs2Dir, "pak01_dir.vpk"))
	if err != nil {
		return nil, err
	}
	defer pak.close()
	return readRadarTexture(pak, radarTexturePath(t.mapName, section))
}

// Close has nothing to release: the textures are read and released per section.
func (t *imageTiles) Close() {}

// imageLevel is one section's radar image ready to upscale.
type imageLevel struct {
	img    *image.NRGBA
	factor int
	scale  float64
}

// WriteSet writes the section's upscaled radar image (the drawing units per px is not used: the factor
// makes the detail).
func (l *imageLevel) WriteSet(ctx context.Context, dir string, _ float64, progress radartiles.Progress) (*radartiles.Index, error) {
	return radartiles.WriteRadarSet(ctx, dir, l.img, l.factor, l.scale, progress)
}

// emptyImageLevel is a section with no radar image: its set has no tile.
type emptyImageLevel struct {
	scale float64
	width int
}

// WriteSet writes the empty set of the section.
func (l *emptyImageLevel) WriteSet(_ context.Context, dir string, _ float64, _ radartiles.Progress) (*radartiles.Index, error) {
	return radartiles.WriteEmptySet(dir, l.scale, l.width)
}
