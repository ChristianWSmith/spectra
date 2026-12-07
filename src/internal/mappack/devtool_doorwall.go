package mappack

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"

	"github.com/ChristianWSmith/spectra/internal/data"
	"github.com/ChristianWSmith/spectra/internal/source2"
)

// `cs2find doorwall --map <map>` — which way each door's doorway runs (dev
// tool, READ-ONLY). For every door entity of the lump, the static render
// world's VERTICAL faces inside a box around the door (the doorway's own
// jambs and header) are summed by area and split by normal: a wall whose
// face normal points along X runs along Y, and vice versa. A closed leaf
// lies IN its doorway's wall plane, so the split says which axis a shut
// leaf must span. Door models are not read; the door's leaf is not in the
// static world (the door artifact holds it).
const doorWallHalfWidth = 80.0 // u, each side of the hinge in XY
const doorWallHeight = 120.0   // u, from the hinge up

func (dt *devTool) cmdDoorWall(args []string) int {
	if devToolHelpRequested(args) {
		return dt.printUsageLine("doorwall")
	}
	mapName, renderDir := "", ""
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--map":
			if i+1 >= len(args) {
				dt.errorf("doorwall: --map needs a value\n")
				return 2
			}
			i++
			mapName = args[i]
		case "--render":
			if i+1 >= len(args) {
				dt.errorf("doorwall: --render needs a value\n")
				return 2
			}
			i++
			renderDir = args[i]
		default:
			dt.errorf("doorwall: unexpected argument %q\n", args[i])
			return 2
		}
	}
	if mapName == "" {
		dt.errorf("doorwall: --map is required\n")
		return 2
	}
	cs2 := FindCS2(dt.manual)
	if cs2 == "" {
		dt.errorf("doorwall: no local CS2 install found\n")
		return 1
	}
	if renderDir == "" {
		renderDir = filepath.Join(data.RootDir(), "render")
	}
	path := filepath.Join(renderDir, mapName+".render")
	f, err := os.Open(path)
	if err != nil {
		dt.errorf("doorwall: %v\n", err)
		return 1
	}
	world, err := source2.ReadMeshes(f)
	_ = f.Close()
	if err != nil {
		dt.errorf("doorwall: %s: %v\n", path, err)
		return 1
	}
	lumps, err := entityValues(cs2, mapName)
	if err != nil {
		dt.errorf("doorwall: %v\n", err)
		return 1
	}
	mv, err := openVPK(filepath.Join(cs2, "maps", mapName+".vpk"))
	if err != nil {
		dt.errorf("doorwall: %v\n", err)
		return 1
	}
	defer mv.close()
	shared, err := openVPK(filepath.Join(cs2, "pak01_dir.vpk"))
	if err != nil {
		dt.errorf("doorwall: %v\n", err)
		return 1
	}
	defer shared.close()
	v := chainedVPK{mv, shared}
	drm := &renderMaterials{index: map[string]uint16{}}
	for _, ents := range lumps {
		for _, vs := range ents {
			class, _ := vs["classname"].(string)
			if !doorClass(class) {
				continue
			}
			o, ok := vec3Value(vs["origin"])
			if !ok {
				continue
			}
			ang := vec3Of(vs["angles"], [3]float64{})
			nx, ny := doorWallAreas(world, o)
			verdict := "no vertical wall in the box"
			switch {
			case nx > 2*ny && nx > 0:
				verdict = "faces in the hinge's X plane: wall runs along Y -> shut leaf spans Y"
			case ny > 2*nx && ny > 0:
				verdict = "faces in the hinge's Y plane: wall runs along X -> shut leaf spans X"
			}
			model, _ := vs["model"].(string)
			model = strings.TrimSuffix(model, "_c")
			doorModelReport(dt, v, model)
			rAxis, pAxis := doorLeafAxes(v, drm, model, vs)
			dt.printf("%s model=%s origin=(%.1f,%.1f,%.1f) yaw=%.1f\n    wall: in-plane area xplane=%.0f yplane=%.0f -> %s\n    leaf long axis: render=%s physics=%s\n",
				class, model, o[0], o[1], o[2], ang[1], nx, ny, verdict, rAxis, pAxis)
		}
	}
	return 0
}

// doorWallAreas sums the area of the static world's vertical triangles lying
// IN the planes through the hinge: X-normal faces whose centroid x is within
// doorPlaneTol of the hinge x (a wall running along Y through the hinge), and
// Y-normal faces within doorPlaneTol of the hinge y (a wall along X). Only the
// door's box (doorWallHalfWidth, doorWallHeight) is searched.
const doorPlaneTol = 3.0 // u

func doorWallAreas(world []source2.Mesh, o [3]float64) (ax, ay float64) {
	for _, m := range world {
		for _, t := range m.Triangles {
			a, b, c := m.Vertices[t[0]], m.Vertices[t[1]], m.Vertices[t[2]]
			cx := (float64(a[0]) + float64(b[0]) + float64(c[0])) / 3
			cy := (float64(a[1]) + float64(b[1]) + float64(c[1])) / 3
			cz := (float64(a[2]) + float64(b[2]) + float64(c[2])) / 3
			if math.Abs(cx-o[0]) > doorWallHalfWidth || math.Abs(cy-o[1]) > doorWallHalfWidth ||
				cz < o[2] || cz > o[2]+doorWallHeight {
				continue
			}
			u := [3]float64{float64(b[0]) - float64(a[0]), float64(b[1]) - float64(a[1]), float64(b[2]) - float64(a[2])}
			w := [3]float64{float64(c[0]) - float64(a[0]), float64(c[1]) - float64(a[1]), float64(c[2]) - float64(a[2])}
			n := [3]float64{u[1]*w[2] - u[2]*w[1], u[2]*w[0] - u[0]*w[2], u[0]*w[1] - u[1]*w[0]}
			l := math.Sqrt(n[0]*n[0] + n[1]*n[1] + n[2]*n[2])
			if l == 0 {
				continue
			}
			area := l / 2
			nzAbs := math.Abs(n[2]) / l
			if nzAbs > 0.5 {
				continue // floors, ceilings, slopes: not a doorway wall
			}
			switch {
			case math.Abs(n[0])/l > 0.8 && math.Abs(cx-o[0]) <= doorPlaneTol:
				ax += area
			case math.Abs(n[1])/l > 0.8 && math.Abs(cy-o[1]) <= doorPlaneTol:
				ay += area
			}
		}
	}
	return ax, ay
}

// doorLeafAxes returns the long horizontal axis ("X" or "Y") of a door
// model's footprint in world space, for the render meshes and for the PHYS
// hull vertices, each placed by the entity's lump transform.
func doorLeafAxes(v resourceReader, drm *renderMaterials, model string, vs map[string]any) (render, physics string) {
	origin, _ := vec3Value(vs["origin"])
	tf := placement(vs)
	var rp, pp [][2]float64
	if ms, _, err := renderModelMeshes(v, model, drm); err == nil {
		for _, m := range ms {
			for _, vt := range m.Vertices {
				w := placedPoint(tf, vt)
				rp = append(rp, [2]float64{w[0] - origin[0], w[1] - origin[1]})
			}
		}
	}
	if data, found, err := v.read(model + "_c"); err == nil && found {
		if blocks, err := source2.ParseResource(data); err == nil {
			if d, ok := source2.FindBlock(blocks, "PHYS"); ok {
				if kv, err := source2.Decode(d); err == nil {
					if hulls, _, err := source2.PhysicsShapes(kv); err == nil {
						for _, h := range hulls {
							for _, vt := range h.Vertices {
								w := placedPoint(tf, vt)
								pp = append(pp, [2]float64{w[0] - origin[0], w[1] - origin[1]})
							}
						}
					}
				}
			}
		}
	}
	return longAxis(rp), longAxis(pp)
}

// placedPoint maps a model-local vertex into world space.
func placedPoint(tf affine, vt source2.Vec3) [3]float64 {
	x := float64(vt[0]) * tf.scale[0]
	y := float64(vt[1]) * tf.scale[1]
	z := float64(vt[2]) * tf.scale[2]
	var w [3]float64
	for k := 0; k < 3; k++ {
		w[k] = tf.origin[k] + x*tf.fwd[k] + y*tf.left[k] + z*tf.up[k]
	}
	return w
}

// longAxis names the horizontal axis with the larger extent of the points.
func longAxis(pts [][2]float64) string {
	if len(pts) == 0 {
		return "none"
	}
	minX, maxX, minY, maxY := pts[0][0], pts[0][0], pts[0][1], pts[0][1]
	for _, p := range pts {
		minX, maxX = math.Min(minX, p[0]), math.Max(maxX, p[0])
		minY, maxY = math.Min(minY, p[1]), math.Max(maxY, p[1])
	}
	if maxX-minX >= maxY-minY {
		return fmt.Sprintf("X (%.0fx%.0f)", maxX-minX, maxY-minY)
	}
	return fmt.Sprintf("Y (%.0fx%.0f)", maxX-minX, maxY-minY)
}

// doorModelReport prints one door model's leaf decision (agree / rotate /
// fallback, see doorLeafGeometry) with the render and hull boxes, and each
// material with whether the door artifact drops it as see-through.
func doorModelReport(dt *devTool, v resourceReader, model string) {
	rm := &renderMaterials{index: map[string]uint16{}}
	ms, mats, _, err := renderModelParts(v, model, rm)
	if err != nil {
		dt.printf("    render: %v\n", err)
		return
	}
	leaf := physLeafOf(v, model)
	rb, _ := meshesBox(ms)
	_, _, how := doorLeafGeometry(ms, mats, leaf, &renderMaterials{index: map[string]uint16{}})
	dt.printf("    decision=%s render=%s..%s", how, boxText(rb.Min), boxText(rb.Max))
	if leaf.ok {
		dt.printf(" hull=%s..%s", boxText(leaf.mesh.Min), boxText(leaf.mesh.Max))
	}
	dt.printf("\n")
	decls := materialDecls(rm.table, v)
	labels := materialLabels(rm.table, decls, ms, mats, v)
	for i, name := range rm.table {
		skip := skipByDecl(decls[i], name) || labels[i] == labelClear
		dt.printf("    material %s label=%d seethrough-dropped=%v\n", name, labels[i], skip)
	}
}

func boxText(p source2.Vec3) string {
	return fmt.Sprintf("(%.1f,%.1f,%.1f)", p[0], p[1], p[2])
}
