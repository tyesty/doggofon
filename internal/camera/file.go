package camera

import (
	"context"
	"path/filepath"
	"slices"
)

// File plays recordings from one folder, for tests. Without a folder nothing can be added.
type File struct{ Dir string }

func (f File) Info() Info {
	names := f.names()
	return Info{Kind: "file", Icon: IconFilm, Hidden: len(names) == 0, Fields: []Field{{Key: "url", Type: Choice, Options: names}}}
}

func (f File) names() []string {
	if f.Dir == "" {
		return nil
	}
	files, _ := filepath.Glob(filepath.Join(f.Dir, "*.mp4"))
	for i, p := range files {
		files[i] = filepath.Base(p)
	}
	return files
}

func (f File) Check(_ context.Context, c Config) (Config, error) {
	if !slices.Contains(f.names(), c["url"]) {
		return nil, Invalid("bad_file")
	}
	return Config{"url": filepath.Join(f.Dir, c["url"])}, nil
}

func (File) Source(c Config) (Source, error) {
	if c["url"] == "" {
		return Source{}, Invalid("bad_file")
	}
	return Source{File: c["url"]}, nil
}
