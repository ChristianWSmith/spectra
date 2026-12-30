package annotation

import (
	"errors"
	"regexp"
	"strings"
	"testing"
)

func TestCleanCommentary(t *testing.T) {
	ok := map[string]string{
		"":                   "",
		"  rotate  ":         "rotate",
		"line one\nline two": "line one\nline two",
		"\n\nedge\n\n":       "edge",
		"ünïcode ok":         "ünïcode ok",
	}
	for in, want := range ok {
		got, err := CleanCommentary(in)
		if err != nil || got != want {
			t.Errorf("CleanCommentary(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	bad := map[string]string{
		"tab\tinside":      CodeCommentaryInvalid,
		"carriage\rreturn": CodeCommentaryInvalid,
		"bell\x07":         CodeCommentaryInvalid,
		"bad \xff utf-8":   CodeCommentaryInvalid,
		strings.Repeat("x", MaxCommentaryRunes+1): CodeCommentaryTooLong,
	}
	for in, want := range bad {
		if _, err := CleanCommentary(in); refusalOf(err) != want {
			t.Errorf("CleanCommentary(%.20q) = %v; want %s", in, err, want)
		}
	}
	if _, err := CleanCommentary(strings.Repeat("é", MaxCommentaryRunes)); err != nil {
		t.Errorf("a commentary of exactly %d characters refused: %v", MaxCommentaryRunes, err)
	}
}

func TestCheckTickBounds(t *testing.T) {
	if err := CheckTick(0, 1000); err != nil {
		t.Errorf("tick 0 refused: %v", err)
	}
	if err := CheckTick(1000, 1000); err != nil {
		t.Errorf("last tick refused: %v", err)
	}
	for _, tick := range []int{-1, 1001} {
		if refusalOf(CheckTick(tick, 1000)) != CodeTickOutOfRange {
			t.Errorf("tick %d not refused", tick)
		}
	}
}

func TestDecodeMarksNamesRuleAndIndex(t *testing.T) {
	marks, err := DecodeMarks(`[{"id":"6f1c2b3a-1111-4222-8333-444455556666","kind":"circle","layer":"default","color":"c2","center":[1.234,2],"radius":3}]`)
	if err != nil || len(marks) != 1 || marks[0].Center[0] != 1.23 {
		t.Fatalf("DecodeMarks = %+v, %v; want one circle rounded to 1.23", marks, err)
	}
	_, err = DecodeMarks(`[{"id":"6f1c2b3a-1111-4222-8333-444455556666","kind":"circle","layer":"default","color":"c9","center":[1,2],"radius":3}]`)
	var r *Refusal
	if !errors.As(err, &r) || r.Code != CodeInvalidMark || r.Rule != "marks.bad_color" || r.Index != 0 {
		t.Fatalf("bad colour refusal = %#v", err)
	}
	if got := err.Error(); got != "invalid_mark marks.bad_color 0" {
		t.Errorf("text = %q, want the code, rule and index", got)
	}
	if _, err := DecodeMarks(`not json`); refusalOf(err) != CodeInvalidMark {
		t.Errorf("malformed marks = %v, want invalid_mark", err)
	}
}

func TestCheckRecordContent(t *testing.T) {
	if err := CheckRecordContent("", nil, 0); refusalOf(err) != CodeEmptyRecord {
		t.Errorf("empty record = %v, want empty_record", err)
	}
	if err := CheckRecordContent("words", nil, 0); err != nil {
		t.Errorf("commentary only refused: %v", err)
	}
	if err := CheckRecordContent("", []Mark{{Kind: "circle"}}, 0); err != nil {
		t.Errorf("marks only refused: %v", err)
	}
}

func TestRefusalTextIsItsCode(t *testing.T) {
	if got := (&Refusal{Code: CodeNicknameRequired}).Error(); got != "nickname_required" {
		t.Errorf("text = %q", got)
	}
}

func TestNewRecordIDIsUUIDv4(t *testing.T) {
	re := regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
	seen := map[string]bool{}
	for i := 0; i < 50; i++ {
		id, err := NewRecordID()
		if err != nil || !re.MatchString(id) || seen[id] {
			t.Fatalf("NewRecordID = %q, %v", id, err)
		}
		seen[id] = true
	}
}

// refusalOf is the code of a *Refusal error ("" for anything else).
func refusalOf(err error) string {
	var r *Refusal
	if errors.As(err, &r) {
		return r.Code
	}
	return ""
}
