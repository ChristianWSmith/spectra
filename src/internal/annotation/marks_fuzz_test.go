package annotation

import (
	"encoding/json"
	"os"
	"testing"
)

// FuzzDecode runs under `go test` on its seed corpus only: every shared fixture
// case, plus the hostile inputs that once split the validators (nulls, bad
// nesting, out-of-range numbers, prototype-style kinds). Decode must never
// panic, and whatever it accepts, Encode must accept.
func FuzzDecode(f *testing.F) {
	raw, err := os.ReadFile(fixturePath)
	if err != nil {
		f.Fatalf("read shared fixture: %v", err)
	}
	var doc struct {
		Cases []fixtureCase `json:"cases"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		f.Fatalf("parse shared fixture: %v", err)
	}
	for _, c := range doc.Cases {
		f.Add([]byte(c.Marks))
	}
	for _, seed := range []string{
		``, `[`, `[]`, `null`, `{}`, `"[]"`, `[null]`, `[{}]`, `[{"kind":null}]`,
		`[{"kind":"__proto__"}]`, `[{"kind":"constructor"}]`,
		`[{"id":"0b6f6a7e-3c1d-4f5a-9b8e-1a2b3c4d5e01","kind":"circle","layer":"default","color":"c1","center":[1e999,0],"radius":1}]`,
		`[{"id":"0b6f6a7e-3c1d-4f5a-9b8e-1a2b3c4d5e01","kind":"circle","layer":"default","color":"c1","center":[0,0],"radius":0.004}]`,
		`[{"id":"0b6f6a7e-3c1d-4f5a-9b8e-1a2b3c4d5e01","kind":"line","layer":"default","color":"c1","curved":false,"arrow":true,"points":[[0,0],[0.001,0.001]]}]`,
		`[{"id":"0b6f6a7e-3c1d-4f5a-9b8e-1a2b3c4d5e01","kind":"circle","layer":"default","color":"c1","center":[0,0],"radius":1,"x":[[[[[[[1]]]]]]]}]`,
		`[{"id":"0b6f6a7e-3c1d-4f5a-9b8e-1a2b3c4d5e01","kind":"label","layer":"default","color":"c1","at":[0,0],"text":"]]]]"}]`,
		`[{"id":"0b6f6a7e-3c1d-4f5a-9b8e-1a2b3c4d5e01","kind":"label","layer":"default","color":"c1","at":[0,0],"text":"\"}"}]`,
		`[{"id":"0b6f6a7e-3c1d-4f5a-9b8e-1a2b3c4d5e01","kind":"circle","layer":"default","color":"c1","center":[0,0],"radius":4,"radius":6}]`,
		`[{"id":"0b6f6a7e-3c1d-4f5a-9b8e-1a2b3c4d5e01","kind":"line","layer":"default","color":"c1","curved":true,"arrow":true,"points":[[1],[null]]}]`,
	} {
		f.Add([]byte(seed))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		marks, err := Decode(data)
		if err != nil {
			return
		}
		if _, err := Encode(marks); err != nil {
			t.Fatalf("Decode accepted marks that Encode refuses: %v (input %q)", err, data)
		}
	})
}
