package models

import "time"

// AnnotationDocument is one annotator's notes on one match content (annotation_documents).
type AnnotationDocument struct {
	AnnotatorUUID     string    `json:"annotatorUuid"`
	AnnotatorNickname string    `json:"annotatorNickname"`
	MatchLabel        string    `json:"matchLabel"`
	CreatedAt         time.Time `json:"createdAt"`
	UpdatedAt         time.Time `json:"updatedAt"`
}

// AnnotationRecord is one moment of a document (annotation_records). Marks is the stored
// marks array as text (internal/annotation's canonical form); the service decodes it.
type AnnotationRecord struct {
	ID         string            `json:"id"`
	Tick       int               `json:"tick"`
	Commentary string            `json:"commentary"`
	Marks      string            `json:"marks"`
	CreatedAt  time.Time         `json:"createdAt"`
	UpdatedAt  time.Time         `json:"updatedAt"`
	Images     []AnnotationImage `json:"images"`
	Audio      []AnnotationImage `json:"audio"`
}

// AnnotationSet is one other annotator's document on a match with its records in order: notes
// another install exported and imported, shown read-only beside the local ones.
type AnnotationSet struct {
	Document AnnotationDocument `json:"document"`
	Records  []AnnotationRecord `json:"records"`
}

// AnnotationImage is one picture or voice note a record holds, in the record's order (annotation_media_refs,
// with the file's row). The bytes are served by hash, never in the record; Width and Height are 0
// for a voice note, and Seconds is 0 for a picture (a voice note's length, known before it plays).
type AnnotationImage struct {
	SHA256  string  `json:"sha256"`
	Mime    string  `json:"mime"`
	Width   int     `json:"width"`
	Height  int     `json:"height"`
	Seconds float64 `json:"seconds"`
}

// OrphanAnnotationDocument is a document whose match content no local match has (an imported
// bundle waiting for its demo). RecordCount is its number of records.
type OrphanAnnotationDocument struct {
	MatchHash         string    `json:"matchHash"`
	AnnotatorUUID     string    `json:"annotatorUuid"`
	AnnotatorNickname string    `json:"annotatorNickname"`
	RecordCount       int       `json:"recordCount"`
	CreatedAt         time.Time `json:"createdAt"`
	UpdatedAt         time.Time `json:"updatedAt"`
}
