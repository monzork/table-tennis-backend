package handler

import (
	"fmt"
	"os"
)

// AssetURL is the URL of a file under ./static with a version taken from the
// file itself (size and modification time), so a changed stylesheet or script
// is fetched again without anyone bumping a number by hand. A file that can't
// be found keeps its plain URL.
func AssetURL(path string) string {
	url := "/static/" + path
	fi, err := os.Stat("static/" + path)
	if err != nil {
		return url
	}
	return fmt.Sprintf("%s?v=%x%x", url, fi.ModTime().Unix(), fi.Size())
}
