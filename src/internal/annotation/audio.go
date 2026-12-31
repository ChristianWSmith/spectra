package annotation

import (
	"bytes"
	"encoding/binary"
	"io"
)

// A voice note is one WAV file: 16 kHz, mono, signed 16-bit PCM, the canonical 44-byte header
// and nothing after the data chunk. It is stored under its SHA-256 like a picture, with kind
// 'audio' and the mime AudioMime. Only this layout is accepted, so the header's sizes can be
// checked against the file's length without parsing chunks.

// AudioMime is the mime type of a stored voice note.
const AudioMime = "audio/wav"

// AudioSampleRate is the sample rate every voice note is recorded and stored at.
const AudioSampleRate = 16000

// WAVHeaderSize is the length of the canonical header.
const WAVHeaderSize = 44

// AudioSeconds is the length of a voice note of size bytes: its data after the canonical header,
// at the sample rate, 16-bit mono. A file no longer than its header is 0 seconds.
func AudioSeconds(size int64) float64 {
	data := size - WAVHeaderSize
	if data <= 0 {
		return 0
	}
	return float64(data) / float64(AudioSampleRate*2)
}

// WAVHeader returns the canonical header for a data chunk of dataBytes bytes.
func WAVHeader(dataBytes uint32) []byte {
	out := make([]byte, WAVHeaderSize)
	copy(out[0:4], "RIFF")
	binary.LittleEndian.PutUint32(out[4:8], 36+dataBytes)
	copy(out[8:12], "WAVE")
	copy(out[12:16], "fmt ")
	binary.LittleEndian.PutUint32(out[16:20], 16)
	binary.LittleEndian.PutUint16(out[20:22], 1) // PCM
	binary.LittleEndian.PutUint16(out[22:24], 1) // mono
	binary.LittleEndian.PutUint32(out[24:28], AudioSampleRate)
	binary.LittleEndian.PutUint32(out[28:32], AudioSampleRate*2) // byte rate
	binary.LittleEndian.PutUint16(out[32:34], 2)                 // block align
	binary.LittleEndian.PutUint16(out[34:36], 16)                // bits per sample
	copy(out[36:40], "data")
	binary.LittleEndian.PutUint32(out[40:44], dataBytes)
	return out
}

// CheckWAV validates a voice note of total bytes whose first WAVHeaderSize bytes are head. The
// RIFF size must be total-8, the data size total-44, and the data a whole number of samples; every
// other field must be the canonical one. It returns the number of samples.
func CheckWAV(head []byte, total int64) (int64, error) {
	if len(head) < WAVHeaderSize || total < WAVHeaderSize {
		return 0, &Refusal{Code: CodeAudioUnreadable}
	}
	canonical := WAVHeader(0)
	if !bytes.Equal(head[0:4], canonical[0:4]) || !bytes.Equal(head[8:12], canonical[8:12]) ||
		!bytes.Equal(head[12:16], canonical[12:16]) || !bytes.Equal(head[36:40], canonical[36:40]) {
		return 0, &Refusal{Code: CodeAudioUnreadable}
	}
	for _, f := range [][2]int{{16, 20}, {20, 22}, {22, 24}, {24, 28}, {28, 32}, {32, 34}, {34, 36}} {
		if !bytes.Equal(head[f[0]:f[1]], canonical[f[0]:f[1]]) {
			return 0, &Refusal{Code: CodeAudioUnreadable}
		}
	}
	le := binary.LittleEndian
	data := int64(le.Uint32(head[40:44]))
	if int64(le.Uint32(head[4:8])) != total-8 || data != total-WAVHeaderSize || data%2 != 0 {
		return 0, &Refusal{Code: CodeAudioUnreadable}
	}
	return data / 2, nil
}

// ReadWAVHead reads the header of a voice note from r, which holds total bytes, and validates it.
func ReadWAVHead(r io.Reader, total int64) (int64, error) {
	head := make([]byte, WAVHeaderSize)
	if _, err := io.ReadFull(r, head); err != nil {
		return 0, &Refusal{Code: CodeAudioUnreadable}
	}
	return CheckWAV(head, total)
}
