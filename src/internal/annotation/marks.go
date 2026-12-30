// Package annotation holds the telestration mark format: the JSON array a
// record stores as marks_json. This package is the
// authority for it: Decode refuses hostile input, Encode refuses anything
// that would not decode, and frontend/src/lib/annotations/marks.js runs the
// same rules over the same fixture (frontend/test/fixtures/annotation-marks.json).
//
// Coordinates are world units (CS2 Z-up); the pack layer id names the radar
// panel a mark belongs to. Nothing about time is stored: a mark has no start,
// end or duration. The arrowhead of a line is never stored; it is derived
// when drawn.
package annotation

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"regexp"
)

// The caps and bounds of the format. Each value is a recommendation,
// frozen with the format.
const (
	MaxMarks        = 50
	MaxEncodedBytes = 64 << 10
	MaxCoord        = 16384
	MaxShapeSize    = 4096
)

// Code is a stable rule name. The rule names are part of the error contract:
// they are the same strings the JS validator reports.
type Code string

const (
	CodeTooLarge     Code = "marks.too_large"
	CodeMalformed    Code = "marks.malformed"
	CodeTooMany      Code = "marks.too_many"
	CodeNotObject    Code = "marks.not_object"
	CodeUnknownKind  Code = "marks.unknown_kind"
	CodeUnknownField Code = "marks.unknown_field"
	CodeMissingField Code = "marks.missing_field"
	CodeBadType      Code = "marks.bad_type"
	CodeBadID        Code = "marks.bad_id"
	CodeDuplicateID  Code = "marks.duplicate_id"
	CodeBadLayer     Code = "marks.bad_layer"
	CodeBadColor     Code = "marks.bad_color"
	CodeBadPoint     Code = "marks.bad_point"
	CodePointCount   Code = "marks.point_count"
	CodeZeroLength   Code = "marks.zero_length"
	CodeBadRadius    Code = "marks.bad_radius"
	CodeBadSize      Code = "marks.bad_size"
	CodeBadLabel     Code = "marks.bad_label"
)

// Error names the broken rule and the index of the mark that broke it. Index
// is -1 for a rule about the whole array (size, count, not an array).
type Error struct {
	Code  Code
	Index int
	Field string
}

func (e *Error) Error() string {
	if e.Field == "" {
		return fmt.Sprintf("annotation marks[%d]: %s", e.Index, e.Code)
	}
	return fmt.Sprintf("annotation marks[%d].%s: %s", e.Index, e.Field, e.Code)
}

// Mark is one telestration mark. Only the fields of its kind are meaningful:
// Curved and Arrow and Points for a line, Center and Radius for a circle,
// Center and Size for a cross, square or triangle, At and Text for a label.
type Mark struct {
	ID     string
	Kind   string
	Layer  string
	Color  string
	Curved bool
	Arrow  bool
	Points [][2]float64
	Center [2]float64
	Radius float64
	Size   float64
	At     [2]float64
	Text   string
}

// Kinds and the fields each one carries (in addition to the four common
// fields). A field outside this table is refused as unknown; a field inside
// it is required.
var kindFields = map[string][]string{
	"line":     {"curved", "arrow", "points"},
	"circle":   {"center", "radius"},
	"cross":    {"center", "size"},
	"square":   {"center", "size"},
	"triangle": {"center", "size"},
	"label":    {"at", "text"},
}

var commonFields = []string{"id", "kind", "layer", "color"}

var (
	uuidPattern  = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
	layerPattern = regexp.MustCompile(`^[a-z0-9_]{1,32}$`)
	labelPattern = regexp.MustCompile(`^([0-9]{1,2}|[A-Za-z])$`)
)

var colorKeys = map[string]bool{"c1": true, "c2": true, "c3": true, "c4": true, "c5": true, "c6": true}

// wire is the decoding shape. Pointers tell an absent field from a zero one;
// the unknown and missing checks run on the raw object first.
type wire struct {
	ID     *string      `json:"id"`
	Kind   *string      `json:"kind"`
	Layer  *string      `json:"layer"`
	Color  *string      `json:"color"`
	Curved *bool        `json:"curved"`
	Arrow  *bool        `json:"arrow"`
	Points *[][]float64 `json:"points"`
	Center *[]float64   `json:"center"`
	Radius *float64     `json:"radius"`
	Size   *float64     `json:"size"`
	At     *[]float64   `json:"at"`
	Text   *string      `json:"text"`
}

// Decode parses and validates a marks array. The byte length is checked
// before anything is parsed.
func Decode(data []byte) ([]Mark, error) {
	if len(data) > MaxEncodedBytes {
		return nil, &Error{Code: CodeTooLarge, Index: -1}
	}
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || trimmed[0] != '[' {
		return nil, &Error{Code: CodeMalformed, Index: -1}
	}
	var raws []json.RawMessage
	if err := json.Unmarshal(trimmed, &raws); err != nil {
		return nil, &Error{Code: CodeMalformed, Index: -1}
	}
	if len(raws) > MaxMarks {
		return nil, &Error{Code: CodeTooMany, Index: -1}
	}
	marks := make([]Mark, 0, len(raws))
	for i, raw := range raws {
		m, err := decodeOne(raw, i)
		if err != nil {
			return nil, err
		}
		marks = append(marks, m)
	}
	if err := checkDuplicateIDs(marks); err != nil {
		return nil, err
	}
	return marks, nil
}

func decodeOne(raw json.RawMessage, index int) (Mark, error) {
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err != nil || obj == nil {
		return Mark{}, &Error{Code: CodeNotObject, Index: index}
	}
	var kind string
	kindRaw, ok := obj["kind"]
	if !ok {
		return Mark{}, &Error{Code: CodeMissingField, Index: index, Field: "kind"}
	}
	if err := json.Unmarshal(kindRaw, &kind); err != nil {
		return Mark{}, &Error{Code: CodeBadType, Index: index, Field: "kind"}
	}
	fields, known := kindFields[kind]
	if !known {
		return Mark{}, &Error{Code: CodeUnknownKind, Index: index, Field: "kind"}
	}
	allowed := make(map[string]bool, len(fields)+len(commonFields))
	for _, f := range commonFields {
		allowed[f] = true
	}
	for _, f := range fields {
		allowed[f] = true
	}
	for key := range obj {
		if !allowed[key] {
			return Mark{}, &Error{Code: CodeUnknownField, Index: index, Field: key}
		}
	}
	for _, f := range append(append([]string{}, commonFields...), fields...) {
		if _, present := obj[f]; !present {
			return Mark{}, &Error{Code: CodeMissingField, Index: index, Field: f}
		}
	}
	var w wire
	if err := json.Unmarshal(raw, &w); err != nil {
		return Mark{}, &Error{Code: CodeBadType, Index: index, Field: typeErrorField(err)}
	}
	return fromWire(&w, index)
}

// typeErrorField names the field whose JSON value had the wrong type.
func typeErrorField(err error) string {
	if ute, ok := err.(*json.UnmarshalTypeError); ok {
		return ute.Field
	}
	return ""
}

func fromWire(w *wire, index int) (Mark, error) {
	m := Mark{ID: *w.ID, Kind: *w.Kind, Layer: *w.Layer, Color: *w.Color}
	fail := func(code Code, field string) (Mark, error) {
		return Mark{}, &Error{Code: code, Index: index, Field: field}
	}
	switch m.Kind {
	case "line":
		m.Curved, m.Arrow = *w.Curved, *w.Arrow
		for _, p := range *w.Points {
			if len(p) != 2 {
				return fail(CodeBadPoint, "points")
			}
			m.Points = append(m.Points, [2]float64{p[0], p[1]})
		}
	case "circle", "cross", "square", "triangle":
		if len(*w.Center) != 2 {
			return fail(CodeBadPoint, "center")
		}
		m.Center = [2]float64{(*w.Center)[0], (*w.Center)[1]}
		if m.Kind == "circle" {
			m.Radius = *w.Radius
		} else {
			m.Size = *w.Size
		}
	case "label":
		if len(*w.At) != 2 {
			return fail(CodeBadPoint, "at")
		}
		m.At = [2]float64{(*w.At)[0], (*w.At)[1]}
		m.Text = *w.Text
	}
	if err := validateMark(m, index); err != nil {
		return Mark{}, err
	}
	return m, nil
}

// validateMark checks one mark's values against the rules. It assumes the
// kind is known and the fields are present (Decode checks that first).
func validateMark(m Mark, index int) error {
	fail := func(code Code, field string) error {
		return &Error{Code: code, Index: index, Field: field}
	}
	if !uuidPattern.MatchString(m.ID) {
		return fail(CodeBadID, "id")
	}
	if !layerPattern.MatchString(m.Layer) {
		return fail(CodeBadLayer, "layer")
	}
	if !colorKeys[m.Color] {
		return fail(CodeBadColor, "color")
	}
	switch m.Kind {
	case "line":
		want := 2
		if m.Curved {
			want = 3
		}
		if len(m.Points) != want {
			return fail(CodePointCount, "points")
		}
		for _, p := range m.Points {
			if !coordOK(p[0]) || !coordOK(p[1]) {
				return fail(CodeBadPoint, "points")
			}
		}
		for i := range m.Points {
			for j := i + 1; j < len(m.Points); j++ {
				if m.Points[i] == m.Points[j] {
					return fail(CodeZeroLength, "points")
				}
			}
		}
	case "circle":
		if !coordOK(m.Center[0]) || !coordOK(m.Center[1]) {
			return fail(CodeBadPoint, "center")
		}
		if !sizeOK(m.Radius) {
			return fail(CodeBadRadius, "radius")
		}
	case "cross", "square", "triangle":
		if !coordOK(m.Center[0]) || !coordOK(m.Center[1]) {
			return fail(CodeBadPoint, "center")
		}
		if !sizeOK(m.Size) {
			return fail(CodeBadSize, "size")
		}
	case "label":
		if !coordOK(m.At[0]) || !coordOK(m.At[1]) {
			return fail(CodeBadPoint, "at")
		}
		if !labelPattern.MatchString(m.Text) {
			return fail(CodeBadLabel, "text")
		}
	}
	return nil
}

func coordOK(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0) && math.Abs(v) <= MaxCoord
}

func sizeOK(v float64) bool {
	return !math.IsNaN(v) && v > 0 && v <= MaxShapeSize
}

func checkDuplicateIDs(marks []Mark) error {
	seen := make(map[string]bool, len(marks))
	for i, m := range marks {
		if seen[m.ID] {
			return &Error{Code: CodeDuplicateID, Index: i, Field: "id"}
		}
		seen[m.ID] = true
	}
	return nil
}

// round2 rounds a coordinate or size to two decimals. Negative zero becomes
// zero, so the stored text never carries a sign on nothing.
func round2(v float64) float64 {
	r := math.Round(v*100) / 100
	if r == 0 {
		return 0
	}
	return r
}

// Encode rounds every number to two decimals, validates the result, and
// returns the canonical marks array. Rounding happens before validation, so a
// value that rounds to zero length or to a zero radius is refused, not stored.
func Encode(marks []Mark) ([]byte, error) {
	if len(marks) > MaxMarks {
		return nil, &Error{Code: CodeTooMany, Index: -1}
	}
	out := make([]Mark, len(marks))
	for i, m := range marks {
		out[i] = roundMark(m)
		if err := validateKnownKind(out[i], i); err != nil {
			return nil, err
		}
	}
	if err := checkDuplicateIDs(out); err != nil {
		return nil, err
	}
	raw, err := json.Marshal(out)
	if err != nil {
		return nil, fmt.Errorf("annotation: encode marks: %w", err)
	}
	if len(raw) > MaxEncodedBytes {
		return nil, &Error{Code: CodeTooLarge, Index: -1}
	}
	return raw, nil
}

func validateKnownKind(m Mark, index int) error {
	if _, known := kindFields[m.Kind]; !known {
		return &Error{Code: CodeUnknownKind, Index: index, Field: "kind"}
	}
	return validateMark(m, index)
}

func roundMark(m Mark) Mark {
	r := m
	r.Points = nil
	for _, p := range m.Points {
		r.Points = append(r.Points, [2]float64{round2(p[0]), round2(p[1])})
	}
	r.Center = [2]float64{round2(m.Center[0]), round2(m.Center[1])}
	r.At = [2]float64{round2(m.At[0]), round2(m.At[1])}
	r.Radius = round2(m.Radius)
	r.Size = round2(m.Size)
	return r
}

// MarshalJSON writes the mark with only the fields of its kind, so an Encode
// never emits a field the decoder would refuse.
func (m Mark) MarshalJSON() ([]byte, error) {
	obj := map[string]any{"id": m.ID, "kind": m.Kind, "layer": m.Layer, "color": m.Color}
	switch m.Kind {
	case "line":
		obj["curved"] = m.Curved
		obj["arrow"] = m.Arrow
		pts := make([][]float64, 0, len(m.Points))
		for _, p := range m.Points {
			pts = append(pts, []float64{p[0], p[1]})
		}
		obj["points"] = pts
	case "circle":
		obj["center"] = m.Center[:]
		obj["radius"] = m.Radius
	case "cross", "square", "triangle":
		obj["center"] = m.Center[:]
		obj["size"] = m.Size
	case "label":
		obj["at"] = m.At[:]
		obj["text"] = m.Text
	}
	return json.Marshal(obj)
}
