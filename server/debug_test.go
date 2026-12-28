package main

import (
	"bytes"
	"log"
	"net/http/httptest"
	"testing"

	"github.com/timgws/kvm-switch/server/config"
	"github.com/timgws/kvm-switch/server/drivers/blustream"
	"github.com/timgws/kvm-switch/server/drivers/startech_kvm"
)

func TestDebugOverrides(t *testing.T) {
	flags := func() [3]bool {
		return [3]bool{EnableDebugMode, startech_kvm.EnableDebugMode, blustream.EnableDebugMode}
	}
	before := flags()
	defer func() {
		EnableDebugMode, startech_kvm.EnableDebugMode, blustream.EnableDebugMode = before[0], before[1], before[2]
	}()
	for _, tc := range []struct {
		debug   bool
		modules []string
		want    [3]bool
	}{
		{true, []string{"!server"}, [3]bool{false, true, true}},
		{true, []string{"!startech_kvm"}, [3]bool{true, false, true}},
		{true, []string{"!blustream"}, [3]bool{true, true, false}},
		{false, []string{"blustream", "startech_kvm"}, [3]bool{false, true, true}},
		{false, []string{"server", "!server", "server"}, [3]bool{true, false, false}},
	} {
		setDebugMode(&config.Config{Server: config.ServerConfig{Debug: tc.debug, DebugModules: tc.modules}})
		if got := flags(); got != tc.want {
			t.Errorf("debug=%v modules=%v: got %v want %v", tc.debug, tc.modules, got, tc.want)
		}
	}
}

func TestLayoutRequestLogging(t *testing.T) {
	before := EnableDebugMode
	defer func() { EnableDebugMode = before }()
	var buf bytes.Buffer
	defer log.SetOutput(log.Writer())
	log.SetOutput(&buf)
	for _, enabled := range []bool{false, true} {
		EnableDebugMode = enabled
		buf.Reset()
		serveLayout(httptest.NewRecorder(), httptest.NewRequest("GET", "/layout", nil))
		if bytes.Contains(buf.Bytes(), []byte("/layout")) != enabled {
			t.Errorf("debug=%v: logged %q", enabled, buf.String())
		}
	}
}
