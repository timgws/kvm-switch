package main

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/timgws/kvm-switch/server/config"
)

func TestEditorSave(t *testing.T) {
	t.Setenv("FENCE_EDITOR_TOKEN", "editor-only")
	path := filepath.Join(t.TempDir(), "custom.toml")
	before := "# keep this\r\n[server]\r\nauth_token = 'client'\r\n"
	after := "[tls]\r\nenabled = false # keep too\r\n"
	source := before + "[layout]\r\n[[layout.computers]]\r\nname='old'\r\n" + after
	if err := os.WriteFile(path, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	mux := newMux(newHub(), cfg)
	get := func(route string) string {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("GET", route, nil))
		return w.Body.String()
	}
	var state struct {
		Revision string
		CanSave  bool
	}
	data := get("/editor/data")
	if json.Unmarshal([]byte(data), &state) != nil || !state.CanSave || state.Revision == "" || strings.Contains(data, "editor-only") {
		t.Fatal(data)
	}
	save := func(token, body string, want int) {
		t.Helper()
		r := httptest.NewRequest("POST", "/editor/save", strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+token)
		r.Header.Set("If-Match", state.Revision)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("got %d want %d %s", w.Code, want, w.Body.String())
		}
	}
	draft := `{"Computers":[{"Name":"desk","Position":{"X":1,"Y":2},"Left":[{"Driver":"kvm","Action":"2"}]}]}`
	save("client", draft, 401)
	save("editor-only", "{}", 400)
	save("editor-only", draft, 200)
	save("editor-only", draft, 409)
	read := func(name string) string {
		b, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	saved := read(path)
	if !strings.HasPrefix(saved, before) || !strings.HasSuffix(saved, after) || read(path+".bak") != source {
		t.Fatal("unrelated settings or backup changed")
	}
	loaded, err := config.Load(path)
	if err != nil || loaded.Layout.Computers[0].Name != "desk" || !strings.Contains(get("/layout"), "desk") {
		t.Fatal("saved layout did not become active")
	}
	if pos := loaded.Layout.Computers[0].Position; pos == nil || pos.X != 1 || pos.Y != 2 {
		t.Fatal("machine position did not survive save and reload")
	}
	if err := json.Unmarshal([]byte(get("/editor/data")), &state); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(saved+"# manual edit"), 0600); err != nil {
		t.Fatal(err)
	}
	save("editor-only", draft, 409)
	if read(path) != saved+"# manual edit" {
		t.Fatal("external changes lost")
	}
}

func TestEditorSaveDisabledAndBackupFailure(t *testing.T) {
	path := filepath.Join(t.TempDir(), "server.toml")
	source := "[server]\nauth_token='client'\n"
	if err := os.WriteFile(path, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, token := range []string{"", "client"} {
		t.Setenv("FENCE_EDITOR_TOKEN", token)
		if newLayoutStore(cfg).token != "" {
			t.Fatal("editor writes should be disabled")
		}
	}
	t.Setenv("FENCE_EDITOR_TOKEN", "editor")
	store := newLayoutStore(cfg)
	if err := os.Mkdir(path+".bak", 0700); err != nil {
		t.Fatal(err)
	}
	generateLayout(cfg)
	previous := activeLayout.Load()
	w := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "/editor/save", nil)
	r.Header.Set("If-Match", store.revision)
	store.save(w, r, &config.LayoutConfig{}, []byte("[layout]\n"))
	got, err := os.ReadFile(path)
	if err != nil || w.Code != 500 || string(got) != source || activeLayout.Load() != previous {
		t.Fatal("backup failure should abort save")
	}
}

func TestReplaceLayoutBoundaries(t *testing.T) {
	prefix := "note = '''\n[layout]\n'''\n"
	section := "[layout]\n"
	got, err := replaceLayout([]byte(prefix), []byte(section))
	if err != nil || string(got) != prefix+section {
		t.Fatal("multiline string changed")
	}
	if _, err := replaceLayout([]byte("[layout]\n[server]\n[[layout.computers]]\n"), []byte(section)); err == nil {
		t.Fatal("accepted split layout")
	}
}
