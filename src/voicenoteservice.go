package main

import (
	"errors"
	"fmt"
	"os"
	"sync"

	"github.com/wailsapp/wails/v3/pkg/services/kvstore"

	"github.com/ChristianWSmith/spectra/internal/capture"
	"github.com/ChristianWSmith/spectra/internal/data"
)

// The purposes a recording can have. A voice note is stored through the annotation media; the
// settings test is played back once and never stored.
const (
	recordingNote = "note"
	recordingTest = "test"
)

// VoiceNoteService records from the owner's input device (internal/capture): a voice note on a
// note's editor, and the settings test. One recording runs at a time. Recording is never started
// by anything but these calls, and every stop, discard or quit releases the device.
type VoiceNoteService struct {
	kvs  *kvstore.KVStoreService
	pics *AnnotationMediaService
	rec  *capture.Recorder

	mu      sync.Mutex // guards purpose
	purpose string
}

// AudioInputSettings is the input device setting as Settings shows it. Device is the stored
// preference ("" is the system default); Missing is set when that device is not connected now, so
// recordings use the default until it returns.
type AudioInputSettings struct {
	Device    string           `json:"device"`
	Devices   []capture.Device `json:"devices"`
	Missing   bool             `json:"missing"`
	Available bool             `json:"available"`
}

// RecordingStart says which device a recording opened. FellBack is set when the preferred device
// was not connected and the default was used instead.
type RecordingStart struct {
	Device   string `json:"device"`
	FellBack bool   `json:"fellBack"`
}

// RecordingStatus is what a running recording shows: its purpose, elapsed time and level (0..1).
type RecordingStatus struct {
	Recording bool    `json:"recording"`
	Purpose   string  `json:"purpose"`
	ElapsedMs int64   `json:"elapsedMs"`
	Level     float64 `json:"level"`
	Error     string  `json:"error"`
}

// NewVoiceNoteService returns the service over the system's capture source.
func NewVoiceNoteService(kvs *kvstore.KVStoreService, pics *AnnotationMediaService) *VoiceNoteService {
	return &VoiceNoteService{kvs: kvs, pics: pics, rec: capture.NewRecorder(capture.NewSystemSource())}
}

// GetAudioInput returns the stored input device and the devices listed now.
func (v *VoiceNoteService) GetAudioInput() (AudioInputSettings, error) {
	pref, _ := v.kvs.Get(prefsAudioInputKey).(string)
	out := AudioInputSettings{Device: pref, Devices: []capture.Device{}}
	devices, err := v.rec.Devices()
	if errors.Is(err, capture.ErrUnavailable) {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	out.Available = true
	out.Devices = devices
	out.Missing = pref != "" && !listedDevice(devices, pref)
	return out, nil
}

// SetAudioInputDevice stores the input device ("" for the system default). A named device must be
// one the system lists now.
func (v *VoiceNoteService) SetAudioInputDevice(device string) error {
	if device != "" {
		devices, err := v.rec.Devices()
		if err != nil {
			return err
		}
		if !listedDevice(devices, device) {
			return capture.ErrDeviceNotFound
		}
	}
	return v.kvs.Set(prefsAudioInputKey, device)
}

// StartVoiceNote begins a voice note's recording from the input device.
func (v *VoiceNoteService) StartVoiceNote() (RecordingStart, error) {
	return v.start(recordingNote)
}

// StartTestRecording begins the settings test's recording. It is played back and then dropped.
func (v *VoiceNoteService) StartTestRecording() (RecordingStart, error) {
	return v.start(recordingTest)
}

// start opens the preferred device, or the default when the preferred one is not connected.
func (v *VoiceNoteService) start(purpose string) (RecordingStart, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	pref, _ := v.kvs.Get(prefsAudioInputKey).(string)
	devices, err := v.rec.Devices()
	if err != nil {
		return RecordingStart{}, err
	}
	dev, fellBack := pref, false
	if pref != "" && !listedDevice(devices, pref) {
		dev, fellBack = "", true
	}
	dir := data.TempDir()
	err = v.rec.Start(dir, dev)
	if errors.Is(err, capture.ErrDeviceNotFound) && dev != "" {
		dev, fellBack = "", true
		err = v.rec.Start(dir, dev)
	}
	if err != nil {
		return RecordingStart{}, err
	}
	v.purpose = purpose
	return RecordingStart{Device: deviceName(devices, dev), FellBack: fellBack}, nil
}

// Status reports the running recording.
func (v *VoiceNoteService) Status() RecordingStatus {
	st := v.rec.Status()
	v.mu.Lock()
	purpose := v.purpose
	v.mu.Unlock()
	out := RecordingStatus{Recording: st.Recording, Purpose: purpose, ElapsedMs: st.Elapsed.Milliseconds(), Level: st.Level}
	if st.Err != nil {
		out.Error = st.Err.Error()
	}
	return out
}

// VoiceNoteStop is a stored voice note. Lost is set when the microphone went away during the take:
// what was captured before the loss is stored all the same.
type VoiceNoteStop struct {
	SHA256  string  `json:"sha256"`
	Mime    string  `json:"mime"`
	Lost    bool    `json:"lost"`
	Seconds float64 `json:"seconds"`
}

// StopVoiceNote ends the voice note's recording and stores it as an annotation media file. The
// temporary recording is removed whether or not the store succeeds.
func (v *VoiceNoteService) StopVoiceNote() (VoiceNoteStop, error) {
	path, err := v.stop(recordingNote)
	lost := errors.Is(err, capture.ErrDeviceLost)
	if err != nil && (!lost || path == "") {
		return VoiceNoteStop{}, err
	}
	defer func() { _ = os.Remove(path) }()
	f, err := os.Open(path)
	if err != nil {
		return VoiceNoteStop{}, fmt.Errorf("couldn't save the recording: %w", err)
	}
	defer func() { _ = f.Close() }()
	info, err := v.pics.IngestAudio(f)
	if err != nil {
		return VoiceNoteStop{}, err
	}
	return VoiceNoteStop{SHA256: info.SHA256, Mime: info.Mime, Lost: lost, Seconds: info.Seconds}, nil
}

// StopTestRecording ends the settings test's recording and returns its WAV bytes for playback. The
// file is removed: a test recording is never stored.
func (v *VoiceNoteService) StopTestRecording() ([]byte, error) {
	path, err := v.stop(recordingTest)
	if path != "" {
		defer func() { _ = os.Remove(path) }()
	}
	if err != nil {
		return nil, err
	}
	return os.ReadFile(path)
}

// stop ends the running recording when its purpose is the one asked for. A lost device returns the
// kept take's path with capture.ErrDeviceLost.
func (v *VoiceNoteService) stop(purpose string) (string, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if !v.rec.Status().Recording {
		return "", capture.ErrNotRecording
	}
	if v.purpose != purpose {
		return "", capture.ErrNotRecording
	}
	path, _, err := v.rec.Stop()
	v.purpose = ""
	return path, err
}

// DiscardRecording ends the running recording without keeping it. Without one it does nothing.
func (v *VoiceNoteService) DiscardRecording() {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.rec.Discard()
	v.purpose = ""
}

// Close releases the device at quit: a recording in progress is dropped.
func (v *VoiceNoteService) Close() {
	v.DiscardRecording()
}

// listedDevice reports whether a device with this id is in devices.
func listedDevice(devices []capture.Device, id string) bool {
	return deviceIndex(devices, id) >= 0
}

// deviceName is the name of the device with this id, or "" for the default.
func deviceName(devices []capture.Device, id string) string {
	if i := deviceIndex(devices, id); i >= 0 {
		return devices[i].Name
	}
	return ""
}

func deviceIndex(devices []capture.Device, id string) int {
	for i, d := range devices {
		if d.ID == id {
			return i
		}
	}
	return -1
}
