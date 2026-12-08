package mappack

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/ChristianWSmith/spectra/internal/floors"
)

// cmdFloors builds a map's floor file (<map>.floors) from its install's
// collision geometry and writes it into -o. It is the same build the
// extraction runs per map, so the output is what the app would ship.
func (dt *devTool) cmdFloors(args []string) int {
	var want, out string
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch a {
		case "--map":
			if i+1 >= len(args) {
				dt.errorf("floors: --map needs a value\n")
				return 2
			}
			i++
			want = args[i]
		case "-o", "--out":
			if i+1 >= len(args) {
				dt.errorf("floors: %s needs a value\n", a)
				return 2
			}
			i++
			out = args[i]
		default:
			dt.errorf("floors: unexpected argument %q\n", a)
			return 2
		}
	}
	if want == "" {
		dt.errorf("floors: --map is required (one of: %s)\n", strings.Join(SupportedWorldCollisionMaps(), " "))
		return 2
	}
	if !supportedMaps[want] {
		dt.errorf("floors: %q is not a supported map (have: %s)\n",
			want, strings.Join(SupportedWorldCollisionMaps(), " "))
		return 1
	}
	cs2, err := devToolCS2Dir(dt.manual)
	if err != nil {
		dt.errorf("cs2find: %v\n", err)
		return 1
	}
	dir := out
	if dir == "" {
		dir = filepath.Join(os.TempDir(), "cs2find")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		dt.errorf("floors: %v\n", err)
		return 1
	}
	meshes, hulls, err := DecodeWorldShapes(cs2, want)
	if err != nil {
		dt.errorf("floors: %v\n", err)
		return 1
	}
	f, st, err := floors.Build(floors.Input{Meshes: meshes, Hulls: hulls})
	if err != nil {
		dt.errorf("floors: %s: %v\n", want, err)
		return 1
	}
	path := filepath.Join(dir, want+".floors")
	if err := floors.WriteFile(path, f); err != nil {
		dt.errorf("floors: %s: %v\n", want, err)
		return 1
	}
	fi, err := os.Stat(path)
	if err != nil {
		dt.errorf("floors: %v\n", err)
		return 1
	}
	dt.printf("%s: surfaces=%d standable=%d floors=%d bytes=%d seconds=%.2f\n  wrote %s\n",
		want, st.Surfaces, st.Standable, st.Floors, fi.Size(), st.Seconds, path)
	return 0
}
