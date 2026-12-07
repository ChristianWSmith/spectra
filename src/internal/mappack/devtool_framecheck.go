package mappack

import (
	"fmt"
	"math"
	"path/filepath"
	"sort"
	"strings"

	"github.com/ChristianWSmith/spectra/internal/source2"
)

// `cs2find framecheck --map <map>` — do placed prop models carry the same
// render-vs-collision frame gap the door models do (dev tool, READ-ONLY)?
// For each distinct prop_* model of the map's entity lumps, the render
// bounds (embedded render meshes, model space) and the PHYS hull bounds
// (model space) are compared: a mismatch is a model whose two frames each
// have a decisive largest axis (at least 1.5 times the next) and those
// largest axes differ.
func (dt *devTool) cmdFrameCheck(args []string) int {
	if devToolHelpRequested(args) {
		return dt.printUsageLine("framecheck")
	}
	mapName := ""
	for i := 0; i < len(args); i++ {
		if args[i] == "--map" && i+1 < len(args) {
			i++
			mapName = args[i]
			continue
		}
		dt.errorf("framecheck: unexpected argument %q (use --map <map>)\n", args[i])
		return 2
	}
	if mapName == "" {
		dt.errorf("framecheck: --map is required\n")
		return 2
	}
	cs2 := FindCS2(dt.manual)
	if cs2 == "" {
		dt.errorf("framecheck: no local CS2 install found\n")
		return 1
	}
	mv, err := openVPK(filepath.Join(cs2, "maps", mapName+".vpk"))
	if err != nil {
		dt.errorf("framecheck: %v\n", err)
		return 1
	}
	defer mv.close()
	shared, err := openVPK(filepath.Join(cs2, "pak01_dir.vpk"))
	if err != nil {
		dt.errorf("framecheck: %v\n", err)
		return 1
	}
	defer shared.close()
	v := chainedVPK{mv, shared}
	lumps, err := entityValues(cs2, mapName)
	if err != nil {
		dt.errorf("framecheck: %v\n", err)
		return 1
	}
	models := map[string]string{} // model -> classname of its first use
	for _, ents := range lumps {
		for _, vs := range ents {
			class, _ := vs["classname"].(string)
			model, _ := vs["model"].(string)
			if !strings.HasPrefix(class, "prop_") || !strings.HasSuffix(model, ".vmdl") || doorClass(class) {
				continue
			}
			if _, seen := models[model]; !seen {
				models[model] = class
			}
		}
	}
	names := make([]string, 0, len(models))
	for m := range models {
		names = append(names, m)
	}
	sort.Strings(names)
	rm := &renderMaterials{index: map[string]uint16{}}
	checked, mismatched := 0, 0
	for _, m := range names {
		rb, rok := renderBoundsOf(v, rm, m)
		pb, pok := physBoundsOf(v, m)
		if !rok || !pok {
			continue
		}
		checked++
		rs, ps := axisOrder(rb), axisOrder(pb)
		// Only a decisive largest axis counts: a near-cube has no reliable
		// largest axis, so its order is noise.
		if decisive(rb, rs) && decisive(pb, ps) && rs[0] != ps[0] {
			mismatched++
			dt.printf("MISMATCH %s render-large=%s hull-large=%s render-small=%s hull-small=%s  render=%s hull=%s\n",
				m, axisName(rs[0]), axisName(ps[0]), axisName(rs[2]), axisName(ps[2]),
				sizeText(rb), sizeText(pb))
		}
	}
	dt.printf("%s: %d prop models with both frames, %d with a decisive largest axis that differs\n",
		mapName, checked, mismatched)
	return 0
}

// renderBoundsOf is the model-space bounds of a model's embedded render
// meshes, or ok=false when it has none.
func renderBoundsOf(v resourceReader, rm *renderMaterials, model string) (frameBox, bool) {
	ms, _, err := renderModelMeshes(v, model, rm)
	if err != nil || len(ms) == 0 {
		return frameBox{}, false
	}
	var pts []source2.Vec3
	for _, m := range ms {
		pts = append(pts, m.Vertices...)
	}
	lo, hi := bounds(pts)
	return frameBox{Min: lo, Max: hi}, len(pts) > 0
}

// physBoundsOf is the model-space bounds of a model's PHYS hull vertices.
func physBoundsOf(v resourceReader, model string) (frameBox, bool) {
	leaf := physLeafOf(v, model)
	if !leaf.ok {
		return frameBox{}, false
	}
	return frameBox{Min: leaf.mesh.Min, Max: leaf.mesh.Max}, true
}

// axisOrder returns the axes (0=X,1=Y,2=Z) sorted by decreasing extent.
func axisOrder(b frameBox) [3]int {
	var e [3]float64
	for k := 0; k < 3; k++ {
		e[k] = math.Abs(float64(b.Max[k]) - float64(b.Min[k]))
	}
	o := [3]int{0, 1, 2}
	sort.SliceStable(o[:], func(i, j int) bool { return e[o[i]] > e[o[j]] })
	return o
}

// decisive reports whether the largest extent is at least 1.5 times the
// second (the order of the axes is then a real property of the box).
func decisive(b frameBox, o [3]int) bool {
	e := func(a int) float64 { return math.Abs(float64(b.Max[a]) - float64(b.Min[a])) }
	return e(o[1]) > 0 && e(o[0]) >= 1.5*e(o[1])
}

// frameBox is a model-space box: the bounds of one frame of a model.
type frameBox struct{ Min, Max source2.Vec3 }

func axisName(a int) string { return [...]string{"X", "Y", "Z"}[a] }

func sizeText(b frameBox) string {
	return fmt.Sprintf("%.0fx%.0fx%.0f",
		float64(b.Max[0])-float64(b.Min[0]),
		float64(b.Max[1])-float64(b.Min[1]),
		float64(b.Max[2])-float64(b.Min[2]))
}
