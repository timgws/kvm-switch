package main

import (
	"encoding/json"
	"flag"
	"log"
	"net/http"
	"strings"
	"sync/atomic"

	"github.com/timgws/kvm-switch/server/config"
	"github.com/timgws/kvm-switch/server/drivers"
	"github.com/timgws/kvm-switch/server/drivers/blustream"
	"github.com/timgws/kvm-switch/server/drivers/startech_kvm"
	"github.com/timgws/kvm-switch/server/serialdiscovery"
)

var EnableDebugMode = true

var configPath = flag.String("config", "config.toml", "path to server config.toml")
var addr = flag.String("addr", "", "http service address (overrides config.server.addr)")

type allDrivers struct {
	Drivers []drivers.DriverInterface
}

var Drivers allDrivers
var activeLayout atomic.Pointer[Layout]

func main() {
	flag.Parse()

	cfg, err := config.Load(*configPath)
	if err != nil {
		log.Fatalf("failed to load config: %v", err)
	}

	listenAddr := cfg.Server.Addr
	if *addr != "" {
		listenAddr = *addr
	}

	setDebugMode(cfg)
	registerDrivers(cfg)
	startDrivers()

	hub := newHub()
	mux := newMux(hub, cfg)
	go hub.run()

	if err := http.ListenAndServe(listenAddr, mux); err != nil {
		log.Printf("Failed to start server: %v", err)
	}
}

func newMux(hub *Hub, cfg *config.Config) *http.ServeMux {
	mux := http.NewServeMux()
	generateLayout(cfg)
	registerEditor(mux, cfg)

	// Basic endpoints
	mux.HandleFunc("GET /", serveHome)
	mux.HandleFunc("GET /layout", serveLayout)
	mux.HandleFunc("GET /driverStatus", serveDriverStatus)
	mux.HandleFunc("POST /refreshStatus", serveRefreshStatus)
	mux.HandleFunc("POST /swap/{driver}/{input}/{output}", serveSwap)
	mux.HandleFunc("POST /action/{name}/{direction}", serveAction)

	mux.HandleFunc("GET /ws", func(w http.ResponseWriter, r *http.Request) {
		serveWs(hub, w, r, cfg)
	})

	return mux
}

func setDebugMode(cfg *config.Config) {
	EnableDebugMode = cfg.Server.Debug

	startech_kvm.EnableDebugMode = cfg.Server.Debug
	blustream.EnableDebugMode = cfg.Server.Debug

	for _, part := range cfg.Server.DebugModules {
		module, disabled := strings.CutPrefix(part, "!")
		shouldDebug := !disabled

		switch module {
		case "server":
			EnableDebugMode = shouldDebug
		case "startech_kvm":
			startech_kvm.EnableDebugMode = shouldDebug
		case "blustream":
			blustream.EnableDebugMode = shouldDebug
		}
	}
}

func debugLog(format string, args ...any) {
	if EnableDebugMode {
		log.Printf(format, args...)
	}
}

// generateLayout generates a layout from configuration.
func generateLayout(cfg *config.Config) {
	layout := buildLayoutFromConfig(cfg)
	activeLayout.Store(layout)
	if EnableDebugMode {
		data, _ := json.Marshal(layout)
		log.Printf("Layout JSON: %s", data)
	}
}

func buildLayoutFromConfig(cfg *config.Config) *Layout {
	l := &Layout{}
	if cfg.Layout == nil {
		return l
	}
	for _, c := range cfg.Layout.Computers {
		l.Computers = append(l.Computers, Computer{
			Name: c.Name,
			Directions: Directions{
				Left:   convertActions(c.Left),
				Right:  convertActions(c.Right),
				Top:    convertActions(c.Top),
				Bottom: convertActions(c.Bottom),
			},
		})
	}
	return l
}

func convertActions(in []config.ActionConfig) []Action {
	out := make([]Action, 0, len(in))
	for _, a := range in {
		out = append(out, Action{
			DriverName:    a.Driver,
			PerformAction: a.Action,
		})
	}
	return out
}

// registerDrivers goes through the provided config, and prepares drivers required for the layout.
func registerDrivers(cfg *config.Config) {
	Drivers.Drivers = nil

	for _, dcfg := range cfg.Drivers {
		switch dcfg.Type {
		case "startech_kvm":
			drv := startech_kvm.NewInstanceWithConfig(startech_kvm.StartechConfig{
				SerialDevice: dcfg.SerialDevice,
				SerialBaud:   dcfg.Baud,
				AutoDiscover: dcfg.AutoDiscover,
				Match: serialdiscovery.Match{
					VID: dcfg.USBVID, PID: dcfg.USBPID,
					SerialNumber:    dcfg.SerialNumber,
					ProductContains: dcfg.ProductContains,
				},
				ShortName: dcfg.ShortName,
				Name:      dcfg.Name,
			})
			Drivers.Drivers = append(Drivers.Drivers, drv)

		case "blustream":
			drv := blustream.NewInstanceWithConfig(blustream.BlustreamConfig{
				SerialDevice: dcfg.SerialDevice,
				SerialBaud:   dcfg.Baud,
				AutoDiscover: dcfg.AutoDiscover,
				Match: serialdiscovery.Match{
					VID: dcfg.USBVID, PID: dcfg.USBPID,
					SerialNumber:    dcfg.SerialNumber,
					ProductContains: dcfg.ProductContains,
				},
				ShortName: dcfg.ShortName,
				Name:      dcfg.Name,
			})
			Drivers.Drivers = append(Drivers.Drivers, drv)

		default:
			log.Fatalf("unknown driver type: %q", dcfg.Type)
		}
	}
}

// startDrivers will start all registered drivers.
func startDrivers() {
	for _, driver := range Drivers.Drivers {
		starting := driver.Start()
		if EnableDebugMode {
			log.Printf("Started driver: %s (attempted=%t)", driver.DriverName(), starting)
		}
		if driver.LastError() != nil {
			log.Printf("[%s]: ERROR: %v", driver.DriverName(), driver.LastError())
		}
	}
}

// findDriver will return an instance of a driver with the given shortName that the driver was configured with.
func findDriver(shortName string) drivers.DriverInterface {
	for _, driver := range Drivers.Drivers {
		if driver.GetShortName() == shortName {
			return driver
		}

		switch d := driver.(type) {
		default:
		case drivers.Driver:
			if d.ShortName == shortName {
				return &d
			}
		}
	}
	return nil
}
