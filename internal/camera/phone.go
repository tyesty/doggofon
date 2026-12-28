package camera

import "context"

// Phone is a phone or tablet that films with the app or the web page.
type Phone struct{}

func (Phone) Info() Info { return Info{Kind: "browser", Icon: IconPhone, Publishes: true} }

func (Phone) Check(context.Context, Config) (Config, error) { return Config{}, nil }

func (Phone) Source(Config) (Source, error) { return Source{}, nil }
