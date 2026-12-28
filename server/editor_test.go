package main

import (
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/pelletier/go-toml/v2"
	"github.com/timgws/kvm-switch/server/config"
)

func TestEditor(t *testing.T) {
	cfg := &config.Config{
		Server:  config.ServerConfig{AuthToken: "private-token"},
		Drivers: []config.DriverConfig{{ShortName: "video", Type: "blustream", SerialDevice: "private-path"}, {ShortName: "usb", Type: "startech_kvm"}},
		Layout:  &config.LayoutConfig{Computers: []config.ComputerConfig{{Name: "home"}}},
	}
	mux := newMux(newHub(), cfg)
	request := func(method, path, body string, status int) string {
		t.Helper()
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader(body)))
		if w.Code != status {
			t.Fatalf("%s returned %d, expected %d: %s", path, w.Code, status, w.Body.String())
		}
		return w.Body.String()
	}
	request("GET", "/editor/", "", 200)
	data := request("GET", "/editor/data", "", 200)
	if strings.Contains(data, "private-") || !strings.Contains(data, "home") || !strings.Contains(data, "video") {
		t.Fatal(data)
	}
	draft := `{"Computers":[{"Name":"desk","Right":[{"Driver":"video","Action":"01-03"},{"Driver":"usb","Action":"4"}]}]}`
	result := request("POST", "/editor/export", draft, 200)
	const expected = `[layout]
    [[layout.computers]]
    name = "desk"
    right = [
        { driver = "video", action = "01-03" },
        { driver = "usb", action = "4" }
    ]
`
	if result != expected {
		t.Fatalf("unexpected layout export:\n%s", result)
	}
	var parsed config.Config
	if err := toml.Unmarshal([]byte(result), &parsed); err != nil {
		t.Fatal(err)
	}
	if parsed.Layout == nil || len(parsed.Layout.Computers) != 1 {
		t.Fatal(result)
	}
	actions := parsed.Layout.Computers[0].Right
	if len(actions) != 2 || actions[0].Action != "01-03" || actions[1].Action != "4" || cfg.Layout.Computers[0].Name != "home" {
		t.Fatal(result)
	}
	for _, bad := range []string{strings.Replace(draft, "video", "missing", 1), strings.Replace(draft, "01-03", "03", 1), strings.Replace(draft, "4", "4-5", 1), `{"Computers":[{"Name":"a"},{"Name":"a"}]}`, `{}`, draft + draft} {
		request("POST", "/editor/export", bad, 400)
	}
}

func TestEmptyLayoutForEditor(t *testing.T) {
	if len(buildLayoutFromConfig(&config.Config{}).Computers) != 0 {
		t.Fatal("expected an empty layout")
	}
}

func TestEditorLayoutRoundTrip(t *testing.T) {
	action := []config.ActionConfig{{Driver: "usb\"\\", Action: "2"}}
	layout := config.LayoutConfig{Computers: []config.ComputerConfig{
		{Name: "desk \"A\"\t\x7f", Left: action, Top: action},
		{Name: "desk B", Position: &config.EditorPosition{X: 2, Y: 1}, Bottom: action},
	}}
	data := formatLayout(layout)
	var parsed config.Config
	if err := toml.Unmarshal(data, &parsed); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(parsed.Layout, &layout) {
		t.Fatalf("layout changed during export:\n%s", data)
	}
}
