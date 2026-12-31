//go:build !linux

package capture

// unavailable is the capture source of the platforms this build does not capture on yet: every
// call reports ErrUnavailable, so the app says recording is not available and nothing opens.
type unavailable struct{}

// NewSystemSource returns the system's capture source. Here there is none.
func NewSystemSource() Source {
	return unavailable{}
}

// Devices reports ErrUnavailable.
func (unavailable) Devices() ([]Device, error) {
	return nil, ErrUnavailable
}

// Start reports ErrUnavailable.
func (unavailable) Start(string, func([]int16), func(error)) (Stream, error) {
	return nil, ErrUnavailable
}
