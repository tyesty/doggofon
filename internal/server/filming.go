package server

import (
	"sync"
	"time"
)

// filmingFor is how long a device still counts as filming after its last picture, so that a short
// break in the connection does not make it ring next to the dog.
const filmingFor = 2 * time.Minute

// filming remembers with which sign-in the devices film.
type filming struct {
	mu      sync.Mutex
	signins map[string]string // by camera
}

func (f *filming) set(camera, signin string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.signins == nil {
		f.signins = map[string]string{}
	}
	f.signins[camera] = signin
}

// IsFilming tells whether the device with this sign-in films right now. Such a device lies next to
// the dog, and nobody is there to read a message.
func (s *Server) IsFilming(signin string) bool {
	s.filming.mu.Lock()
	var cameras []string
	for id, v := range s.filming.signins {
		if v == signin && v != "" {
			cameras = append(cameras, id)
		}
	}
	s.filming.mu.Unlock()
	for _, id := range cameras {
		if s.hub.Filming(id, filmingFor) {
			return true
		}
	}
	return false
}
