package main

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sync"

	"github.com/pelletier/go-toml/v2/unstable"
	"github.com/timgws/kvm-switch/server/config"
)

type layoutStore struct {
	mu                    sync.Mutex
	path, token, revision string
	digest                [32]byte
	layout                *config.LayoutConfig
}

func newRevision() string {
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		panic(err)
	}
	return fmt.Sprintf(`"%x"`, id)
}

func newLayoutStore(cfg *config.Config) *layoutStore {
	path, digest := cfg.Source()
	token := os.Getenv("FENCE_EDITOR_TOKEN")
	if path == "" || token == cfg.Server.AuthToken {
		token = ""
	}
	return &layoutStore{path: path, digest: digest, token: token, layout: cfg.Layout, revision: newRevision()}
}

func (s *layoutStore) save(w http.ResponseWriter, r *http.Request, draft *config.LayoutConfig, section []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if r.Header.Get("If-Match") != s.revision {
		http.Error(w, "Another layout was saved. Download your draft and reload before editing again.", 409)
		return
	}
	info, err := os.Lstat(s.path)
	if err != nil || !info.Mode().IsRegular() {
		http.Error(w, "Saving requires a regular config file.", 500)
		return
	}
	original, err := os.ReadFile(s.path)
	if err != nil {
		http.Error(w, "Cannot read the config file.", 500)
		return
	}
	if sha256.Sum256(original) != s.digest {
		http.Error(w, "Config changed on disk. Download your draft and restart Fence before editing again.", 409)
		return
	}
	next, err := replaceLayout(original, section)
	if err != nil {
		http.Error(w, "Cannot safely replace this layout. Download it for manual installation.", 422)
		return
	}
	cfg, err := config.Parse(next)
	if err != nil || cfg.Layout == nil {
		http.Error(w, "Combined configuration failed validation. No changes saved.", 422)
		return
	}
	revision := newRevision()
	if err := writeAtomic(s.path+".bak", original, 0600); err != nil {
		http.Error(w, "Could not back up the config. Check directory permissions.", 500)
		return
	}
	if err := writeAtomic(s.path, next, info.Mode().Perm()); err != nil {
		http.Error(w, "Could not replace the config. Check directory permissions.", 500)
		return
	}
	s.digest, s.revision, s.layout = sha256.Sum256(next), revision, draft
	activeLayout.Store(buildLayoutFromConfig(cfg))
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(struct{ Revision string }{revision})
}

// Locate actual table headers, ignoring bracketed text in strings and arrays.
// Only replace a single contiguous family of layout tables.
func replaceLayout(original, section []byte) ([]byte, error) {
	var p unstable.Parser
	p.Reset(original)
	start, end := -1, -1
	for p.NextExpression() {
		node := p.Expression()
		if node.Kind != unstable.Table && node.Kind != unstable.ArrayTable {
			continue
		}
		key := node.Key()
		key.Next()
		first := key.Node()
		line := bytes.LastIndexByte(original[:first.Raw.Offset], '\n') + 1
		if string(first.Data) == "layout" {
			if end >= 0 {
				return nil, errors.New("split layout")
			}
			if start < 0 {
				start = line
			}
		} else if start >= 0 && end < 0 {
			end = line
		}
	}
	if err := p.Error(); err != nil {
		return nil, err
	}
	if start < 0 {
		start = len(original)
	}
	if end < 0 {
		end = len(original)
	}
	nl := []byte("\n")
	if bytes.Contains(original, []byte("\r\n")) {
		nl = []byte("\r\n")
		section = bytes.ReplaceAll(section, []byte("\n"), nl)
	}
	var out bytes.Buffer
	out.Write(original[:start])
	if start > 0 && original[start-1] != '\n' {
		out.Write(nl)
	}
	out.Write(section)
	out.Write(original[end:])
	return out.Bytes(), nil
}

func writeAtomic(path string, data []byte, mode os.FileMode) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".fence-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(data); err == nil {
		err = f.Chmod(mode)
	}
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
