package main

import (
	"encoding/json"
	"github.com/timgws/kvm-switch/server/config"
	"github.com/timgws/kvm-switch/server/drivers/blustream"
	"github.com/timgws/kvm-switch/server/drivers/startech_kvm"
	"log"
	"testing"
)

func TestLayoutDirection(t *testing.T) {
	layout := testLayout(t)
	actions, err := layout.FindActions("home-computer", "left")

	if len(*actions) > 0 {
		t.Logf("Found %d actions...", len(*actions))
	}

	if err != nil {
		t.Fatalf("There was an error: %s", err)
	}
}

func TestLayoutWithDriver(t *testing.T) {
	Drivers.Drivers = append(Drivers.Drivers, blustream.NewInstance())
	Drivers.Drivers = append(Drivers.Drivers, startech_kvm.NewInstance())

	layout := testLayout(t)

	actions, _ := layout.FindActions("home-computer", "left")
	k, _ := json.Marshal(actions)
	log.Printf("%s", k)

	actions, err := layout.FindActions("home-computer", "right")
	k, _ = json.Marshal(actions)
	log.Printf("%s %s", k, err)

	//layout.Effect(actions)
}

func testLayout(t *testing.T) *Layout {
	t.Helper()
	return buildLayoutFromConfig(&config.Config{
		Layout: &config.LayoutConfig{Computers: []config.ComputerConfig{{
			Name: "home-computer",
			Left: []config.ActionConfig{{Driver: "kvm", Action: "2"}},
			Right: []config.ActionConfig{{Driver: "matrix", Action: "01-03"}},
		}}},
	})
}
