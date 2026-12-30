package annotation

import (
	"crypto/rand"
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

// This file is the record's own rules: the commentary text, the tick, the mark
// array a save carries, and the refusals the save and delete paths answer with.
// The store runs them inside the write's admission, so the refusal a caller sees
// is the one the write checked.

// The stable refusal codes. The frontend matches the first word of a refusal's
// text against these names (lib/annotations/records.js), so they are part of the
// contract.
const (
	CodeNicknameRequired  = "nickname_required"
	CodeMatchUnidentified = "match_unidentified"
	CodeTickOutOfRange    = "tick_out_of_range"
	CodeRecordNotFound    = "record_not_found"
	CodeInvalidMark       = "invalid_mark"
	CodeCommentaryTooLong = "commentary_too_long"
	CodeCommentaryInvalid = "commentary_invalid"
	CodeTooManyRecords    = "too_many_records"
	CodeEmptyRecord       = "empty_record"
	CodeImageTooLarge     = "image_too_large"
	CodeImageTooManyPixel = "image_too_many_pixels"
	CodeImageUnsupported  = "image_unsupported"
	CodeImageUnreadable   = "image_unreadable"
	CodeImageAnimated     = "image_animated"
	CodeTooManyImages     = "too_many_images"
	CodeImageNotFound     = "image_not_found"
)

// MaxImagesPerNote is the most images one record may carry.
const MaxImagesPerNote = 4

// Refusal is a refused annotation write or read. Its text is the stable code.
// For invalid_mark the text carries the rule (one of this package's marks codes)
// and the index of the mark that broke it, after the code, separated by spaces,
// so the message alone (the binding passes no other field) names both.
type Refusal struct {
	Code  string
	Rule  string
	Index int
}

func (r *Refusal) Error() string {
	if r.Code == CodeInvalidMark {
		return fmt.Sprintf("%s %s %d", r.Code, r.Rule, r.Index)
	}
	return r.Code
}

// MaxCommentaryRunes is the most characters (runes) a record's commentary may hold.
const MaxCommentaryRunes = 2000

// MaxRecordsPerDocument is the most records one annotator may keep on one match.
const MaxRecordsPerDocument = 500

// CleanCommentary trims the commentary's ends and checks it: valid UTF-8, at most
// MaxCommentaryRunes characters, and no control characters but line feeds (a
// newline is kept, a tab or a carriage return is refused).
func CleanCommentary(text string) (string, error) {
	text = strings.TrimSpace(text)
	if !utf8.ValidString(text) {
		return "", &Refusal{Code: CodeCommentaryInvalid}
	}
	for _, r := range text {
		if r != '\n' && unicode.IsControl(r) {
			return "", &Refusal{Code: CodeCommentaryInvalid}
		}
	}
	if utf8.RuneCountInString(text) > MaxCommentaryRunes {
		return "", &Refusal{Code: CodeCommentaryTooLong}
	}
	return text, nil
}

// CheckTick refuses a tick outside [0, last]. last is the match's last tick.
func CheckTick(tick, last int) error {
	if tick < 0 || tick > last {
		return &Refusal{Code: CodeTickOutOfRange}
	}
	return nil
}

// DecodeMarks reads a save's mark array through Decode and turns its refusal into
// an invalid_mark refusal that names the rule and the index.
func DecodeMarks(data string) ([]Mark, error) {
	marks, err := Decode([]byte(data))
	if err != nil {
		var me *Error
		if errors.As(err, &me) {
			return nil, &Refusal{Code: CodeInvalidMark, Rule: string(me.Code), Index: me.Index}
		}
		return nil, err
	}
	return marks, nil
}

// CheckRecordContent refuses a record that has neither commentary, marks nor an
// image: a moment with nothing in it has nothing to show when playback reaches it.
func CheckRecordContent(commentary string, marks []Mark, images int) error {
	if commentary == "" && len(marks) == 0 && images == 0 {
		return &Refusal{Code: CodeEmptyRecord}
	}
	return nil
}

// NewRecordID returns a random RFC 4122 version 4 UUID for a new record.
func NewRecordID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("couldn't create the annotation id: %w", err)
	}
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16]), nil
}
