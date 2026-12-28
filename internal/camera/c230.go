package camera

// C230 is the Tapo C230 by TP-Link. It is an ONVIF camera; what is special about the model
// belongs here.
type C230 struct{ ONVIF }

// NewC230 knows that Tapo cameras answer on port 2020.
func NewC230() C230 { return C230{ONVIF{Ports: []int{2020}}} }

// Can is the same for every C230: it has a motor and stores places.
func (C230) Can(Config) (Can, bool) { return Can{Move: true, Places: true}, true }

func (C230) Info() Info {
	return Info{Kind: "tapo_c230", Icon: IconCamera, Fields: onvifFields("192.168.1.20")}
}
