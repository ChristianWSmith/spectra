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
}

// AnnotationImage is one picture a record holds, in the record's order (annotation_media_refs,
// with the picture's row). The bytes are served by hash, never in the record.
type AnnotationImage struct {
	SHA256 string `json:"sha256"`
	Mime   string `json:"mime"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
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
