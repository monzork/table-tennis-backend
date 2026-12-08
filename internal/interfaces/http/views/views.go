// Package views serves the HTML templates to the template engine.
package views

import (
	"bytes"
	"io"
	"io/fs"
	"net/http"
	"os"
	"regexp"
	"strings"
)

var indentation = regexp.MustCompile(`\n[ \t]+`)

// Templates reads the .html files under dir with their indentation removed. It
// is about a quarter of a long page's size, and is done once, when the engine
// loads them. No template has a <pre> or <textarea>, where it would show.
func Templates(dir string) http.FileSystem {
	return http.FS(trimmed{os.DirFS(dir)})
}

type trimmed struct{ dir fs.FS }

func (t trimmed) Open(name string) (fs.File, error) {
	f, err := t.dir.Open(name)
	if err != nil || !strings.HasSuffix(name, ".html") {
		return f, err
	}
	data, err := io.ReadAll(f)
	if err != nil {
		return nil, err
	}
	return &file{File: f, Reader: bytes.NewReader(indentation.ReplaceAll(data, []byte("\n")))}, nil
}

// file is a template's trimmed content under the original file's details.
type file struct {
	fs.File
	*bytes.Reader
}

func (f *file) Read(p []byte) (int, error) { return f.Reader.Read(p) }

func (f *file) Stat() (fs.FileInfo, error) {
	info, err := f.File.Stat()
	if err != nil {
		return nil, err
	}
	return sized{info, f.Size()}, nil
}

type sized struct {
	fs.FileInfo
	size int64
}

func (s sized) Size() int64 { return s.size }
