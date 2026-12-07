package mappack

import (
	"fmt"
	"sort"
	"strings"

	"github.com/ChristianWSmith/spectra/internal/source2"
)

// `cs2find model <vmdl>` — the structure of one compiled model (dev tool,
// READ-ONLY): every resource block with its size, then each KV3 block
// (DATA, CTRL, MDAT, PHYS, ANIM, AGRP, …) as an indented tree. Arrays show
// their length and the first few elements; binary blobs show their length.
// Used to find where a model's geometry frame comes from (bones, bind poses,
// scene transforms) — output stays in the caller's stdout, never a file.
const devToolModelMaxDepth = 12

func (dt *devTool) cmdModel(v *vpk, args []string) int {
	if devToolHelpRequested(args) {
		return dt.printUsageLine("model")
	}
	pos, _, code := dt.decodeArgs("model", args)
	if code != 0 {
		return code
	}
	data, found, err := v.read(pos + "_c")
	if err != nil {
		dt.errorf("model: %v\n", err)
		return 1
	}
	if !found {
		dt.errorf("model: %s_c not in VPK\n", pos)
		return 1
	}
	blocks, err := source2.ParseResource(data)
	if err != nil {
		dt.errorf("model: %s: %v\n", pos, err)
		return 1
	}
	dt.printf("%s: %d blocks\n", pos, len(blocks))
	for _, b := range blocks {
		dt.printf("  block %s %d bytes\n", b.Type, len(b.Data))
	}
	for _, b := range blocks {
		switch b.Type {
		case "DATA", "CTRL", "MDAT", "PHYS", "ANIM", "AGRP", "REDI", "NTRO":
		default:
			continue
		}
		kv, err := source2.Decode(b.Data)
		if err != nil {
			dt.printf("\n[%s] decode: %v\n", b.Type, err)
			continue
		}
		dt.printf("\n[%s] kv3 v%d\n", b.Type, kv.Version)
		dt.dumpModelTree(kv.Root, "  ", 0)
	}
	return 0
}

// dumpModelTree prints a decoded KV3 value, depth-limited and with arrays
// truncated, keys sorted for a stable listing.
func (dt *devTool) dumpModelTree(x any, indent string, depth int) {
	switch t := x.(type) {
	case map[string]any:
		keys := make([]string, 0, len(t))
		for k := range t {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			val := t[k]
			if depth >= devToolModelMaxDepth {
				dt.printf("%s%s: ...\n", indent, k)
				continue
			}
			switch vv := val.(type) {
			case map[string]any, []any:
				dt.printf("%s%s:\n", indent, k)
				dt.dumpModelTree(vv, indent+"  ", depth+1)
			default:
				dt.printf("%s%s: %s\n", indent, k, modelScalar(val))
			}
		}
	case []any:
		if line, ok := modelInline(t); ok {
			dt.printf("%s%s\n", indent, line)
			return
		}
		dt.printf("%s[%d items]\n", indent, len(t))
		for i, e := range t {
			if i >= 3 {
				dt.printf("%s...\n", indent)
				break
			}
			switch e.(type) {
			case map[string]any, []any:
				dt.printf("%s- item %d:\n", indent, i)
				dt.dumpModelTree(e, indent+"    ", depth+1)
			default:
				dt.printf("%s- %s\n", indent, modelScalar(e))
			}
		}
	default:
		dt.printf("%s%s\n", indent, modelScalar(x))
	}
}

func modelScalar(x any) string {
	switch t := x.(type) {
	case []byte:
		return fmt.Sprintf("<%d bytes>", len(t))
	case string:
		return fmt.Sprintf("%q", t)
	case []float64:
		parts := make([]string, len(t))
		for i, f := range t {
			parts[i] = fmt.Sprintf("%g", f)
		}
		return "[" + strings.Join(parts, ", ") + "]"
	}
	return fmt.Sprintf("%v", x)
}

// modelInline renders a short list of plain scalars on one line, so a
// matrix or quaternion is read whole.
func modelInline(l []any) (string, bool) {
	if len(l) == 0 || len(l) > 16 {
		return "", false
	}
	parts := make([]string, len(l))
	for i, e := range l {
		switch e.(type) {
		case map[string]any, []any, []byte:
			return "", false
		}
		parts[i] = modelScalar(e)
	}
	return "[" + strings.Join(parts, ", ") + "]", true
}
