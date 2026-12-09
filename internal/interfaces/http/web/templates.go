package web

import (
	"fmt"
	"html/template"
	"io"
	"io/fs"
	"path"
	"regexp"
	"strings"
	"sync"
)

// Templates loads every template file of a directory tree into one set, named
// by its path without the extension ("admin/partials/row"), so templates can
// call one another with {{template "name" .}}.
type Templates struct {
	fsys   fs.FS
	ext    string
	funcs  template.FuncMap
	reload bool

	mu     sync.RWMutex
	set    *template.Template
	loaded bool
}

// NewTemplates returns an engine reading the files ending in ext from fsys.
func NewTemplates(fsys fs.FS, ext string) *Templates {
	return &Templates{fsys: fsys, ext: ext, funcs: template.FuncMap{}}
}

// AddFunc makes fn available to the templates. Add every function before the
// first Render.
func (t *Templates) AddFunc(name string, fn any) *Templates {
	t.funcs[name] = fn
	return t
}

// Reload makes the engine read the files again on every render, for development.
func (t *Templates) Reload(on bool) *Templates {
	t.reload = on
	return t
}

// embed is how a layout places the view it wraps; it is rewritten to a field
// the renderer fills in, so the layout needs no per-render function.
var embedCall = regexp.MustCompile(`\{\{-?\s*embed\s*-?\}\}`)

const embedKey = "_embed"

// Load reads the templates.
func (t *Templates) Load() error {
	set := template.New("root").Funcs(t.funcs)
	err := fs.WalkDir(t.fsys, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(p, t.ext) {
			return nil
		}
		src, err := fs.ReadFile(t.fsys, p)
		if err != nil {
			return err
		}
		name := strings.TrimSuffix(path.Clean(p), t.ext)
		body := embedCall.ReplaceAllString(string(src), "{{ ."+embedKey+" }}")
		if _, err := set.New(name).Parse(body); err != nil {
			return fmt.Errorf("template %s: %w", name, err)
		}
		return nil
	})
	if err != nil {
		return err
	}
	t.mu.Lock()
	t.set, t.loaded = set, true
	t.mu.Unlock()
	return nil
}

// Render writes the template name. With layouts, the view is rendered first and
// handed to the innermost layout as {{embed}}, and each layout to the next one.
// Layouts need the data to be a map.
func (t *Templates) Render(w io.Writer, name string, data any, layouts ...string) error {
	t.mu.RLock()
	loaded := t.loaded
	t.mu.RUnlock()
	if t.reload || !loaded {
		if err := t.Load(); err != nil {
			return err
		}
	}
	t.mu.RLock()
	set := t.set
	t.mu.RUnlock()

	view := set.Lookup(name)
	if view == nil {
		return fmt.Errorf("render: template %s does not exist", name)
	}
	var wrap []string
	for _, l := range layouts {
		if l != "" {
			wrap = append(wrap, l)
		}
	}
	if len(wrap) == 0 {
		return view.Execute(w, data)
	}
	m, ok := data.(map[string]any)
	if !ok {
		return fmt.Errorf("render: layouts need map data, got %T", data)
	}
	var inner template.HTML
	var sb strings.Builder
	if err := view.Execute(&sb, m); err != nil {
		return err
	}
	inner = template.HTML(sb.String())
	for i, l := range wrap {
		lay := set.Lookup(l)
		if lay == nil {
			return fmt.Errorf("render: LayoutName %s does not exist", l)
		}
		with := make(map[string]any, len(m)+1)
		for k, v := range m {
			with[k] = v
		}
		with[embedKey] = inner
		if i == len(wrap)-1 {
			return lay.Execute(w, with)
		}
		sb.Reset()
		if err := lay.Execute(&sb, with); err != nil {
			return err
		}
		inner = template.HTML(sb.String())
	}
	return nil
}
