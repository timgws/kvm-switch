package main

import (
	"bytes"
	"embed"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"

	"github.com/timgws/kvm-switch/server/config"
)

//go:embed editor/*
var editorFiles embed.FS

type editorDriver struct {
	ShortName string
	Type      string
}

func registerEditor(mux *http.ServeMux, cfg *config.Config) {
	drivers := make([]editorDriver, 0, len(cfg.Drivers))
	types := map[string]string{}
	for _, d := range cfg.Drivers {
		drivers = append(drivers, editorDriver{d.ShortName, d.Type})
		types[d.ShortName] = d.Type
	}
	store := newLayoutStore(cfg)
	mux.Handle("GET /editor/", http.FileServer(http.FS(editorFiles)))
	mux.HandleFunc("GET /editor/data", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		store.mu.Lock()
		layout, revision := store.layout, store.revision
		store.mu.Unlock()
		json.NewEncoder(w).Encode(struct {
			Revision string
			CanSave  bool
			Layout   *config.LayoutConfig
			Drivers  []editorDriver
		}{revision, store.token != "", layout, drivers})
	})
	handleDraft := func(save bool) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if save && !authorizeRequest(r, store.token) {
				http.Error(w, "Check your editor token.", 401)
				return
			}
			var draft config.LayoutConfig
			decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
			decoder.DisallowUnknownFields()
			if decoder.Decode(&draft) != nil || decoder.Decode(new(any)) != io.EOF {
				http.Error(w, "Expected a single layout up to 1 MiB.", 400)
				return
			}
			if err := validateDraft(draft, types); err != nil {
				http.Error(w, err.Error(), 400)
				return
			}
			data := formatLayout(draft)
			if save {
				store.save(w, r, &draft, data)
				return
			}
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			w.Write(data)
		}
	}
	mux.HandleFunc("POST /editor/export", handleDraft(false))
	mux.HandleFunc("POST /editor/save", handleDraft(true))
}

var portPattern = regexp.MustCompile(`^[1-9][0-9]*$`)
var matrixPattern = regexp.MustCompile(`^(0[1-9]|[1-9][0-9])-(0[1-9]|[1-9][0-9])$`)

func validateDraft(layout config.LayoutConfig, types map[string]string) error {
	if len(layout.Computers) == 0 {
		return fmt.Errorf("add a machine first")
	}
	seen := map[string]bool{}
	for i, c := range layout.Computers {
		if c.Name == "" || strings.TrimSpace(c.Name) != c.Name || strings.ContainsAny(c.Name, "\r\n\x00") {
			return fmt.Errorf("check the name of machine %d", i+1)
		}
		if seen[c.Name] {
			return fmt.Errorf("duplicate machine name %q", c.Name)
		}
		seen[c.Name] = true
		for _, edge := range computerEdges(c) {
			for j, a := range edge.actions {
				valid := false
				switch types[a.Driver] {
				case "startech_kvm":
					valid = portPattern.MatchString(a.Action)
				case "blustream":
					valid = matrixPattern.MatchString(a.Action)
				}
				if !valid {
					return fmt.Errorf("%s, %s edge, step %d — check the driver and port numbers", c.Name, edge.name, j+1)
				}
			}
		}
	}
	return nil
}

type editorEdge struct {
	name    string
	actions []config.ActionConfig
}

func computerEdges(c config.ComputerConfig) []editorEdge {
	return []editorEdge{
		{"left", c.Left}, {"right", c.Right}, {"top", c.Top}, {"bottom", c.Bottom},
	}
}

// JSON string escapes are valid in TOML basic strings. TOML also forbids raw DEL.
func tomlString(value string) string {
	quoted, _ := json.Marshal(value)
	return strings.ReplaceAll(string(quoted), "\x7f", "\\u007f")
}

// Match config.toml's inline action tables instead of emitting a table per step.
func formatLayout(layout config.LayoutConfig) []byte {
	var out bytes.Buffer
	out.WriteString("[layout]\n")
	for i, c := range layout.Computers {
		if i > 0 {
			out.WriteByte('\n')
		}
		out.WriteString("    [[layout.computers]]\n")
		fmt.Fprintf(&out, "    name = %s\n", tomlString(c.Name))
		if p := c.Position; p != nil {
			fmt.Fprintf(&out, "    position = { x = %d, y = %d }\n", p.X, p.Y)
		}
		for _, edge := range computerEdges(c) {
			if len(edge.actions) == 0 {
				continue
			}
			fmt.Fprintf(&out, "    %s = [\n", edge.name)
			for j, action := range edge.actions {
				if j > 0 {
					out.WriteString(",\n")
				}
				fmt.Fprintf(&out, "        { driver = %s, action = %s }", tomlString(action.Driver), tomlString(action.Action))
			}
			out.WriteString("\n    ]\n")
		}
	}
	return out.Bytes()
}
