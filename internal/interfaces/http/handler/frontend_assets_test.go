package handler_test

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

// A blanket rename once turned Tailwind's pointer-events-* into
// pointer-tournaments-*, which silently styles nothing.
func TestNoRenamedTailwindPointerEvents(t *testing.T) {
	bad := regexp.MustCompile(`tournaments-(none|auto)`)
	for _, root := range []string{"../templates", "../../../../static"} {
		filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			if b, _ := os.ReadFile(p); bad.Match(b) {
				t.Errorf("%s contains %q; the class is pointer-events-*", p, bad.Find(b))
			}
			return nil
		})
	}
}
