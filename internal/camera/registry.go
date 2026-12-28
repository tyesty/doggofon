package camera

import (
	"errors"
	"slices"
)

// ErrKind means that no driver knows this kind.
var ErrKind = errors.New("unknown kind of camera")

// Registry holds the drivers, in the order in which they are offered.
type Registry struct{ drivers []Driver }

// NewRegistry takes the drivers; every kind may only occur once.
func NewRegistry(drivers ...Driver) *Registry {
	var seen []string
	for _, d := range drivers {
		k := d.Info().Kind
		if k == "" || slices.Contains(seen, k) {
			panic("camera: kind " + k + " is empty or registered twice")
		}
		seen = append(seen, k)
	}
	return &Registry{drivers}
}

// Get finds the driver of a kind.
func (r *Registry) Get(kind string) (Driver, error) {
	for _, d := range r.drivers {
		if d.Info().Kind == kind {
			return d, nil
		}
	}
	return nil, ErrKind
}

// Info describes a kind; an unknown one, e.g. of an old recording, looks like any camera.
func (r *Registry) Info(kind string) Info {
	d, err := r.Get(kind)
	if err != nil {
		return Info{Kind: kind, Icon: IconCamera, Hidden: true}
	}
	return d.Info()
}

// Offered lists the kinds that can be added.
func (r *Registry) Offered() []Info {
	var list []Info
	for _, d := range r.drivers {
		if i := d.Info(); !i.Hidden {
			list = append(list, i)
		}
	}
	return list
}
