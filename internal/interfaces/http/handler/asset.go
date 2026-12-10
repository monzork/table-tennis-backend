package handler

import (
	"fmt"
	"os"
	"path/filepath"
)

// AssetURL is the URL of a file under ./static with a version taken from the
// file itself (size and modification time), so a changed stylesheet or script
// is fetched again without anyone bumping a number by hand. A file that can't
// be found keeps its plain URL.
//
// The file is looked up under the working directory first, which is where the
// server serves ./static from, then next to the executable, so a server started
// from another directory still versions its assets.
func AssetURL(path string) string {
	url := "/static/" + path
	roots := []string{"static"}
	if exe, err := os.Executable(); err == nil {
		roots = append(roots, filepath.Join(filepath.Dir(exe), "static"))
	}
	for _, root := range roots {
		if fi, err := os.Stat(filepath.Join(root, filepath.FromSlash(path))); err == nil {
			return fmt.Sprintf("%s?v=%x%x", url, fi.ModTime().Unix(), fi.Size())
		}
	}
	return url
}
