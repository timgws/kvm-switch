package main

import (
	"net/http/httptest"
	"testing"

	"github.com/timgws/kvm-switch/server/config"
)

func TestLayoutRoute(t *testing.T) {
	mux := newMux(newHub(), &config.Config{})
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("GET", "/layout", nil))
	if w.Code != 200 {
		t.Fatalf("GET /layout returned %d", w.Code)
	}
}
