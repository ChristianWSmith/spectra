package annotation

import (
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"
)

// fixturePath is the shared mark-validation fixture, also read by the JS test
// (frontend/src/lib/annotations/marks.test.js). Both validators must agree on it.
const fixturePath = "../../frontend/test/fixtures/annotation-marks.json"

type fixtureCase struct {
	Name      string          `json:"name"`
	Marks     json.RawMessage `json:"marks"`
	Code      string          `json:"code"`
	Index     int             `json:"index"`
	Canonical json.RawMessage `json:"canonical"`
}

func loadFixture(t *testing.T) []fixtureCase {
	t.Helper()
	raw, err := os.ReadFile(fixturePath)
	if err != nil {
		t.Fatalf("read shared fixture: %v", err)
	}
	var doc struct {
		Cases []fixtureCase `json:"cases"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("parse shared fixture: %v", err)
	}
	if len(doc.Cases) == 0 {
		t.Fatal("shared fixture has no cases")
	}
	return doc.Cases
}

// asError returns the *Error inside err, failing the test when there is none.
func asError(t *testing.T, err error) *Error {
	t.Helper()
	var ae *Error
	if !errors.As(err, &ae) {
		t.Fatalf("want *Error, got %T: %v", err, err)
	}
	return ae
}

func TestSharedFixtureValidVectors(t *testing.T) {
	for _, c := range loadFixture(t) {
		if c.Code != "" {
			continue
		}
		t.Run(c.Name, func(t *testing.T) {
			marks, err := Decode(c.Marks)
			if err != nil {
				t.Fatalf("Decode refused a valid case: %v", err)
			}
			enc, err := Encode(marks)
			if err != nil {
				t.Fatalf("Encode refused a valid case: %v", err)
			}
			if c.Canonical == nil {
				return
			}
			var got, want any
			if err := json.Unmarshal(enc, &got); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(c.Canonical, &want); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("canonical mismatch\n got: %s\nwant: %s", enc, c.Canonical)
			}
		})
	}
}

func TestSharedFixtureInvalidVectors(t *testing.T) {
	for _, c := range loadFixture(t) {
		if c.Code == "" {
			continue
		}
		t.Run(c.Name, func(t *testing.T) {
			_, err := Decode(c.Marks)
			ae := asError(t, err)
			if string(ae.Code) != c.Code || ae.Index != c.Index {
				t.Fatalf("got %s at %d, want %s at %d (%v)", ae.Code, ae.Index, c.Code, c.Index, err)
			}
		})
	}
}

func TestDecodeRefusesOversizedInputBeforeParsing(t *testing.T) {
	// Not JSON at all: the size gate must answer first, so the parser never runs.
	data := []byte(strings.Repeat("x", MaxEncodedBytes+1))
	_, err := Decode(data)
	if ae := asError(t, err); ae.Code != CodeTooLarge || ae.Index != -1 {
		t.Fatalf("got %+v, want too_large at -1", ae)
	}
}

func TestDecodeRefusesTooManyMarks(t *testing.T) {
	one := `{"id":"0b6f6a7e-3c1d-4f5a-9b8e-1a2b3c4d5e01","kind":"circle","layer":"default","color":"c1","center":[0,0],"radius":5}`
	data := []byte("[" + strings.Repeat(one+",", MaxMarks) + one + "]")
	_, err := Decode(data)
	if ae := asError(t, err); ae.Code != CodeTooMany {
		t.Fatalf("got %s, want too_many", ae.Code)
	}
}

func TestDecodeRefusesNonArray(t *testing.T) {
	for _, in := range []string{``, `null`, `{}`, `"[]"`, `[`} {
		_, err := Decode([]byte(in))
		if ae := asError(t, err); ae.Code != CodeMalformed {
			t.Fatalf("%q: got %s, want malformed", in, ae.Code)
		}
	}
}

func TestEncodeRoundsThenRefusesZeroLength(t *testing.T) {
	m := Mark{
		ID: "0b6f6a7e-3c1d-4f5a-9b8e-1a2b3c4d5e40", Kind: "line", Layer: "default", Color: "c1",
		Points: [][2]float64{{0, 0}, {0.001, 0.001}},
	}
	_, err := Encode([]Mark{m})
	if ae := asError(t, err); ae.Code != CodeZeroLength {
		t.Fatalf("got %s, want zero_length after rounding", ae.Code)
	}
}

func TestEncodeRefusesRadiusThatRoundsToZero(t *testing.T) {
	m := Mark{ID: "0b6f6a7e-3c1d-4f5a-9b8e-1a2b3c4d5e41", Kind: "circle", Layer: "default", Color: "c1", Radius: 0.004}
	_, err := Encode([]Mark{m})
	if ae := asError(t, err); ae.Code != CodeBadRadius {
		t.Fatalf("got %s, want bad_radius after rounding", ae.Code)
	}
}

func TestEncodeNeverWritesNegativeZero(t *testing.T) {
	m := Mark{ID: "0b6f6a7e-3c1d-4f5a-9b8e-1a2b3c4d5e42", Kind: "label", Layer: "default", Color: "c1",
		At: [2]float64{-0.001, 0}, Text: "1"}
	enc, err := Encode([]Mark{m})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(enc), "-0") {
		t.Fatalf("negative zero in %s", enc)
	}
}

func TestEncodeRefusesUnknownKindAndDuplicates(t *testing.T) {
	bad := Mark{ID: "0b6f6a7e-3c1d-4f5a-9b8e-1a2b3c4d5e43", Kind: "freehand", Layer: "default", Color: "c1"}
	if _, err := Encode([]Mark{bad}); asError(t, err).Code != CodeUnknownKind {
		t.Fatal("want unknown_kind from Encode")
	}
	ok := Mark{ID: "0b6f6a7e-3c1d-4f5a-9b8e-1a2b3c4d5e44", Kind: "circle", Layer: "default", Color: "c1", Radius: 2}
	if _, err := Encode([]Mark{ok, ok}); asError(t, err).Code != CodeDuplicateID {
		t.Fatal("want duplicate_id from Encode")
	}
}

func TestEncodeOmitsFieldsOfOtherKinds(t *testing.T) {
	m := Mark{ID: "0b6f6a7e-3c1d-4f5a-9b8e-1a2b3c4d5e45", Kind: "cross", Layer: "default", Color: "c2",
		Center: [2]float64{1, 2}, Size: 8}
	enc, err := Encode([]Mark{m})
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"radius", "points", "at", "text", "curved", "arrow", "start_tick", "end_tick"} {
		if strings.Contains(string(enc), `"`+field+`"`) {
			t.Fatalf("encoded cross carries %q: %s", field, enc)
		}
	}
}

func TestDecodeEncodeRoundTrip(t *testing.T) {
	in := []byte(`[
	  {"id":"0b6f6a7e-3c1d-4f5a-9b8e-1a2b3c4d5e50","kind":"line","layer":"lower","color":"c4","curved":true,"arrow":true,"points":[[0,0],[10,40],[20,0]]},
	  {"id":"0b6f6a7e-3c1d-4f5a-9b8e-1a2b3c4d5e51","kind":"label","layer":"default","color":"c6","at":[-3.5,7.25],"text":"A"}
	]`)
	marks, err := Decode(in)
	if err != nil {
		t.Fatal(err)
	}
	enc, err := Encode(marks)
	if err != nil {
		t.Fatal(err)
	}
	again, err := Decode(enc)
	if err != nil {
		t.Fatalf("re-decode of encoder output: %v", err)
	}
	if !reflect.DeepEqual(marks, again) {
		t.Fatalf("round trip changed the marks:\n%+v\n%+v", marks, again)
	}
}
