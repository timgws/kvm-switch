package startech_kvm

import (
	"encoding/json"
	"log"
	"strconv"
	"strings"
	"sync"

	"github.com/timgws/kvm-switch/server/drivers"
	"github.com/timgws/kvm-switch/server/serialdiscovery"
)

var EnableDebugMode = false

type StartechConfig struct {
	SerialDevice string
	SerialBaud   int
	AutoDiscover bool
	Match        serialdiscovery.Match

	ShortName string
	Name      string
}

type StartechState struct {
	CurrentDevice int
}

// StartechKvm has been developed with a SV431DVIUDDM
// https://www.startech.com/en-au/server-management/sv431dviuddm
// should work for a few other similar devices, but YMMV.
type StartechKvm struct {
	drivers.Driver
	drivers.OutputSingle

	config    StartechConfig
	isRunning bool

	StartAttempted bool
	HasError       bool
	Error          error

	NumOfInputs  int
	NumOfOutputs int

	messages chan string
	mu       sync.Mutex
	manager  drivers.SerialManager

	state      StartechState
	firstError bool
}

func NewInstance() *StartechKvm {
	return NewInstanceWithConfig(StartechConfig{
		SerialDevice: "/dev/tty.usbserial-141140",
		SerialBaud:   115200,
		ShortName:    "kvm",
		Name:         "Startech SV431DVIUDDM",
	})
}

func NewInstanceWithConfig(cfg StartechConfig) *StartechKvm {
	if cfg.SerialBaud == 0 {
		cfg.SerialBaud = 115200
	}
	if cfg.ShortName == "" {
		cfg.ShortName = "kvm"
	}
	if cfg.Name == "" {
		cfg.Name = "Startech SV431DVIUDDM"
	}

	return &StartechKvm{
		isRunning: false,
		Driver: drivers.Driver{
			Name:      cfg.Name,
			ShortName: cfg.ShortName,
		},
		config: StartechConfig{
			SerialDevice: cfg.SerialDevice,
			SerialBaud:   cfg.SerialBaud,
			AutoDiscover: cfg.AutoDiscover,
			Match:        cfg.Match,
			ShortName:    cfg.ShortName,
			Name:         cfg.Name,
		},
		NumOfInputs:  4,
		NumOfOutputs: 1,
		firstError:   true,
		state:        StartechState{},
	}
}

// SupportsInitState is always false because these (and most other devices) do not support querying state.
// A boy can dream.
func (d *StartechKvm) SupportsInitState() bool {
	return false
}

func (d *StartechKvm) DriverName() string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.Name
}

func (d *StartechKvm) IsRunning() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.isRunning
}

func (d *StartechKvm) LastError() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.Error
}

func (d *StartechKvm) MarshalJSON() ([]byte, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	type snapshot StartechKvm
	return json.Marshal((*snapshot)(d))
}

func (d *StartechKvm) Start() bool {
	d.mu.Lock()
	d.StartAttempted = true
	d.mu.Unlock()
	return d.manager.Start(drivers.SerialDevice{
		Debug:        EnableDebugMode,
		Name:         d.ShortName,
		Path:         d.config.SerialDevice,
		Baud:         d.config.SerialBaud,
		AutoDiscover: d.config.AutoDiscover,
		Match:        d.config.Match,
		InitCommand:  "HI!",
		Connected:    d.connected,
		Disconnected: d.disconnected,
		Response:     d.response,
	})
}

func (d *StartechKvm) Shutdown() bool { return d.manager.Shutdown() }

func (d *StartechKvm) connected(messages chan string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.messages = messages
	d.isRunning = true
	d.HasError, d.Error = false, nil
	d.firstError = true
	d.state = StartechState{}
}

func (d *StartechKvm) disconnected(err error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.messages = nil
	d.isRunning = false
	d.HasError, d.Error = err != nil, err
}

func (d *StartechKvm) GetShortName() string { return d.ShortName }
func (d *StartechKvm) GetStatus()           {}

func (d *StartechKvm) SetOutput(inputName string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.messages == nil {
		return
	}
	select {
	case d.messages <- "K1P" + inputName:
	default:
		log.Printf("[%s] command queue full", d.ShortName)
	}
}

func (d *StartechKvm) response(msg string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if EnableDebugMode {
		log.Printf("[%s] received %q", d.ShortName, msg)
	}

	if msg == "ERROR" {
		if !d.firstError {
			d.HasError = true
			log.Printf("[%s] device returned ERROR", d.ShortName)
		} else {
			// The initial HI! probe deliberately elicits ERROR.
			d.firstError = false
		}
		return
	}

	if strings.Contains(msg, "F/W Version") {
		// unlike Blustream, we only get to know the device when it boots.
		// SV431DVIUDDM F/W Version :H2K B4.1
		version := strings.Split(msg, " ")
		if len(version) == 5 {
			fwVersion := strings.Replace(strings.Join(version[3:], " "), ":", "", 1)
			d.Driver.Name = "Startech.com " + version[0] + fwVersion
			if EnableDebugMode {
				log.Printf("[%s] driver name: %s", d.ShortName, d.Driver.Name)
			}
		}
	}

	if len(msg) == 3 {
		if msg[:2] == "CH" {
			chn, err := strconv.Atoi(msg[2:])
			if err != nil {
				d.HasError = true
				d.Error = err
			}

			d.state.CurrentDevice = chn
		}
	}
}
