package server

import (
	"github.com/tyesty/doggofon/internal/camera"
	"github.com/tyesty/doggofon/internal/text"
)

// kindJSON is a kind of camera that can be added, with everything the form needs.
type kindJSON struct {
	Kind      string      `json:"kind"`
	Name      string      `json:"name"`
	Icon      camera.Icon `json:"icon"`
	Publishes bool        `json:"publishes"`
	Fields    []fieldJSON `json:"fields"`
}

type fieldJSON struct {
	Key         string           `json:"key"`
	Type        camera.FieldType `json:"type"`
	Label       string           `json:"label"`
	Help        string           `json:"help"`
	Placeholder string           `json:"placeholder"`
	Options     []string         `json:"options"`
	// Later fields appear when the answer to adding the camera asks for them.
	Later bool `json:"later"`
}

func (s *Server) cameraKinds(lang string) []kindJSON {
	out := []kindJSON{}
	for _, i := range s.opt.Cameras.Offered() {
		k := kindJSON{i.Kind, cameraKind(lang, i.Kind), i.Icon, i.Publishes, []fieldJSON{}}
		for _, f := range i.Fields {
			key := "camera." + i.Kind + "." + f.Key
			j := fieldJSON{Key: f.Key, Type: f.Type, Label: text.Get(lang, key), Placeholder: f.Placeholder, Later: f.Later, Options: append([]string{}, f.Options...)}
			if f.Help {
				j.Help = text.Get(lang, key+".help")
			}
			k.Fields = append(k.Fields, j)
		}
		out = append(out, k)
	}
	return out
}

// cameraKind names a kind; empty for one that Doggofon does not know any more.
func cameraKind(lang, kind string) string { return text.Get(lang, "camera."+kind) }
