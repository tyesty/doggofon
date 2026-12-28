package main

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"time"

	"github.com/tyesty/doggofon/internal/camera"
)

const (
	ptzNS    = "http://www.onvif.org/ver20/ptz/wsdl"
	schemaNS = "http://www.onvif.org/ver10/schema"
)

var position = regexp.MustCompile(`<[^<>]*PanTilt [^<>]*>`)

// tryMoves sends the same turn in several spellings and reports what the camera makes of each.
func tryMoves(ctx context.Context, d camera.ONVIF, c camera.Config) {
	var status int
	var answer string
	camera.SetTrace(func(_ string, s int, _, response []byte) { status, answer = s, trim(response) })
	defer camera.SetTrace(nil)
	ask := func(action, body string) error {
		status, answer = 0, ""
		return d.Ask(ctx, c, action, body)
	}
	where := func() string {
		if err := ask("", `<GetStatus xmlns="`+ptzNS+`"><ProfileToken>{profile}</ProfileToken></GetStatus>`); err != nil {
			return "unknown: " + err.Error()
		}
		if p := position.FindString(answer); p != "" {
			return p
		}
		return "not told: " + answer
	}
	for _, name := range []string{"GetNodes", "GetConfigurations"} {
		err := ask("", `<`+name+` xmlns="`+ptzNS+`"/>`)
		fmt.Printf("\n%s: %v\n%s\n", name, err, answer)
	}

	move := func(velocity, timeout string) string {
		return `<ContinuousMove xmlns="` + ptzNS + `"><ProfileToken>{profile}</ProfileToken><Velocity>` + velocity + `</Velocity>` + timeout + `</ContinuousMove>`
	}
	const (
		right = `<PanTilt xmlns="` + schemaNS + `" x="0.5" y="0"/>`
		left  = `<PanTilt xmlns="` + schemaNS + `" x="-0.5" y="0"/>`
		still = `<Zoom xmlns="` + schemaNS + `" x="0"/>`
	)
	tries := []struct{ name, action, body string }{
		{"no timeout", "", move(right, "")},
		{"whole seconds", "", move(left, "<Timeout>PT1S</Timeout>")},
		{"with action", ptzNS + "/ContinuousMove", move(right, "")},
		{"with zoom 0", "", move(left+still, "")},
		{"prefixes", "", `<tptz:ContinuousMove xmlns:tptz="` + ptzNS + `" xmlns:tt="` + schemaNS + `"><tptz:ProfileToken>{profile}</tptz:ProfileToken><tptz:Velocity><tt:PanTilt x="0.5" y="0"/></tptz:Velocity></tptz:ContinuousMove>`},
		{"with space", "", move(`<PanTilt xmlns="`+schemaNS+`" x="-0.5" y="0" space="http://www.onvif.org/ver10/tptz/PanTiltSpaces/VelocityGenericSpace"/>`, "")},
		{"relative", "", `<RelativeMove xmlns="` + ptzNS + `"><ProfileToken>{profile}</ProfileToken><Translation><PanTilt xmlns="` + schemaNS + `" x="0.1" y="0"/></Translation></RelativeMove>`},
		{"absolute", "", `<AbsoluteMove xmlns="` + ptzNS + `"><ProfileToken>{profile}</ProfileToken><Position><PanTilt xmlns="` + schemaNS + `" x="0" y="0"/></Position></AbsoluteMove>`},
	}
	fmt.Println("\nposition:", where())
	for i, t := range tries {
		err := ask(t.action, t.body)
		fmt.Printf("\n%d. %s: %v (%d)\n", i+1, t.name, err, status)
		if err != nil {
			fmt.Println("  ", answer)
		}
		time.Sleep(time.Second)
		if i < 6 { // the last two end by themselves
			if err := ask("", `<Stop xmlns="`+ptzNS+`"><ProfileToken>{profile}</ProfileToken><PanTilt>true</PanTilt><Zoom>false</Zoom></Stop>`); err != nil {
				fmt.Fprintln(os.Stderr, "   stop:", err)
			}
		}
		time.Sleep(1500 * time.Millisecond)
		fmt.Println("   position:", where())
	}
}
