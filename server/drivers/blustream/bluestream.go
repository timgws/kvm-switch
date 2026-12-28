package blustream

import (
	"encoding/json"
	"log"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/timgws/kvm-switch/server/drivers"
	"github.com/timgws/kvm-switch/server/serialdiscovery"
)

var EnableDebugMode = false

// Reading keeps track of where the statemachine is in reading the `status` command from the BlueStream.
type Reading int

const (
	NotReadingStatus Reading = iota
	ReadingModel
	ReadingVersion
	WaitingInput
	ReadingInput
	ReadingOutput
)

// BlustreamConfig holds the device-specific configuration.
type BlustreamConfig struct {
	SerialDevice string
	SerialBaud   int
	AutoDiscover bool
	Match        serialdiscovery.Match

	ShortName string
	Name      string
}

// BlustreamInput represents a HDMI/DVI/USB-C input on a given Blustream matrix
type BlustreamInput struct {
	*drivers.Input
	Edid string
}

// BlustreamOutput represents a HDMI/DVI/USB-C input on a given Blustream matrix
type BlustreamOutput struct {
	*drivers.Output
	Edid string
}

// BlustreamState holds state about the current instance of a Blustream device.
type BlustreamState struct {
	CurrentDevice int

	Model          string
	ModelName      string
	CurrentVersion string

	readingInputNumber  int
	readingOutputNumber int
}

// BlustreamMatrix has been developed with a cmx44ab
// https://www.blustream.com.au/cmx44ab
// should work for a few other similar devices, but YMMV.
type BlustreamMatrix struct {
	*drivers.Driver
	drivers.OutputMatrix

	config BlustreamConfig
	// isRunning defines whether we are connected to the rs232 port from the device, and it is working as expected.
	isRunning bool

	// StartAttempted defines if we have attempted to start connecting to the serial port, but the device has not init.
	StartAttempted bool

	// HasError is true if the device and/or connection has an error.
	HasError bool

	// Error contains the error of the device
	// WARNING: Error may not contain text! Check HasError.
	Error error

	// NumOfInputs: The number of inputs present on the device
	NumOfInputs int
	// NumOfOutputs: The number of outputs present on the device
	NumOfOutputs int

	// messages are commands that need to be sent down the channel to the serial device.
	messages chan string

	manager drivers.SerialManager

	mu      sync.Mutex // protects port lists and the pending swap
	pending *matrixSwap

	state          BlustreamState
	statusIncoming bool
	statusStarted  bool
	statusReading  Reading
	modelSet       bool

	// updatedInputs show inputs that have recently been updated (eg, new HDMI device coming online).
	updatedInputs []int

	// Inputs are a list of all the Driver.Inputs that are present on the matrix.
	Inputs []BlustreamInput

	// Outputs are a list of all the Driver.Outputs that are present on the matrix.
	Outputs []BlustreamOutput
}

// NewInstance create a new instance of a Blustream device.
func NewInstance() *BlustreamMatrix {
	return NewInstanceWithConfig(BlustreamConfig{
		SerialDevice: "/dev/tty.usbserial-141130",
		SerialBaud:   57600,
		ShortName:    "matrix",
		Name:         "Blustream",
	})
}

func NewInstanceWithConfig(cfg BlustreamConfig) *BlustreamMatrix {
	if cfg.SerialBaud == 0 {
		cfg.SerialBaud = 57600
	}
	if cfg.ShortName == "" {
		cfg.ShortName = "matrix"
	}
	if cfg.Name == "" {
		cfg.Name = "Blustream"
	}

	return &BlustreamMatrix{
		isRunning: false,
		Driver: &drivers.Driver{
			Name:      cfg.Name,
			ShortName: cfg.ShortName,
		},
		config: BlustreamConfig{
			SerialDevice: cfg.SerialDevice,
			SerialBaud:   cfg.SerialBaud,
			AutoDiscover: cfg.AutoDiscover,
			Match:        cfg.Match,
			ShortName:    cfg.ShortName,
			Name:         cfg.Name,
		},
		state: BlustreamState{},
	}
}

// SupportsInitState is always false because these (and most other devices) do not support querying state.
// A boy can dream.
func (d *BlustreamMatrix) SupportsInitState() bool {
	return true
}

func (d *BlustreamMatrix) GetShortName() string {
	return d.ShortName
}

func (d *BlustreamMatrix) DriverName() string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.Name
}

func (d *BlustreamMatrix) IsRunning() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.isRunning
}

func (d *BlustreamMatrix) LastError() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.Error
}

func (d *BlustreamMatrix) MarshalJSON() ([]byte, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	type snapshot BlustreamMatrix
	return json.Marshal((*snapshot)(d))
}

func (d *BlustreamMatrix) Start() bool {
	d.mu.Lock()
	d.StartAttempted = true
	d.mu.Unlock()
	return d.manager.Start(drivers.SerialDevice{
		Name:         d.ShortName,
		Path:         d.config.SerialDevice,
		Baud:         d.config.SerialBaud,
		AutoDiscover: d.config.AutoDiscover,
		Match:        d.config.Match,
		InitCommand:  "STATUS",
		Connected:    d.connected,
		Disconnected: d.disconnected,
		Response:     d.response,
	})
}

func (d *BlustreamMatrix) Shutdown() bool { return d.manager.Shutdown() }

func (d *BlustreamMatrix) connected(messages chan string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.messages = messages
	d.isRunning = false
	d.HasError, d.Error = false, nil
	d.state = BlustreamState{}
	d.modelSet = false
	d.statusIncoming = true
	d.statusStarted = true
	d.statusReading = ReadingModel
	d.Inputs, d.Outputs, d.updatedInputs = nil, nil, nil
	d.NumOfInputs, d.NumOfOutputs = 0, 0
}

func (d *BlustreamMatrix) disconnected(err error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.messages = nil
	d.isRunning = false
	d.HasError, d.Error = err != nil, err
	if d.pending != nil {
		close(d.pending.done)
		d.pending = nil
	}
}

func (d *BlustreamMatrix) GetStatus() {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.messages == nil {
		return
	}
	select {
	case d.messages <- "STATUS":
		d.statusIncoming = true
	default:
		log.Printf("[%s] command queue full", d.ShortName)
	}
}

type matrixSwap struct {
	output, input string
	done          chan struct{}
}

// SetOutput waits for the matching reply, with one deadline for queuing and confirmation.
func (d *BlustreamMatrix) SetOutput(outputName, inputName string) {
	d.mu.Lock()
	if d.pending != nil || d.messages == nil || d.GetInput(inputName) == nil {
		d.mu.Unlock()
		return
	}
	found := false
	for _, output := range d.Outputs {
		if output.OutputName == outputName {
			found = true
			break
		}
	}
	if !found {
		d.mu.Unlock()
		return
	}
	swap := &matrixSwap{outputName, inputName, make(chan struct{}, 1)}
	d.pending = swap
	messages := d.messages
	d.mu.Unlock()
	defer func() {
		d.mu.Lock()
		if d.pending == swap {
			d.pending = nil
		}
		d.mu.Unlock()
	}()

	timer := time.NewTimer(2 * time.Second)
	defer timer.Stop()
	cmd := "OUT" + outputName + "FR" + inputName
	select {
	case messages <- cmd:
	case <-swap.done:
		return
	case <-timer.C:
		log.Printf("[blustream] timed out queuing %s", cmd)
		return
	}
	select {
	case <-swap.done:
	case <-timer.C:
		log.Printf("[blustream] timed out waiting for %s", cmd)
	}
}

var swapReply = regexp.MustCompile(`^\[SUCCESS\]\s*Set output (\d+) connect from input (\d+)\.?\s*$`)

func (d *BlustreamMatrix) confirmSwap(msg string) {
	match := swapReply.FindStringSubmatch(msg)
	if match == nil {
		return
	}
	if swap := d.pending; swap != nil && swap.output == match[1] && swap.input == match[2] {
		select {
		case swap.done <- struct{}{}:
		default: // duplicate reply
		}
	}
}

// response processes one line while holding the same lock as status snapshots.
func (d *BlustreamMatrix) response(msg string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.state.ModelName != "" {
		msg = strings.TrimPrefix(msg, d.state.ModelName+"> ")
	}
	if strings.HasPrefix(msg, "[SUCCESS]") {
		d.confirmSwap(msg)
		return
	}
	if d.statusIncoming && msg == "STATUS" {
		d.statusReading = ReadingModel
		d.statusStarted = true
		d.statusIncoming = false
		return
	}
	if d.statusReading == NotReadingStatus || strings.TrimSpace(msg) == "" {
		return
	}
	if strings.HasPrefix(msg, "==") {
		if d.statusStarted {
			d.statusStarted = false
		} else {
			d.statusReading = NotReadingStatus
			d.statusIncoming = false
			d.NumOfOutputs = len(d.Outputs)
			d.isRunning = true
		}
		return
	}
	d.readStatus(msg)
}

// GetInput will return an input with a given name
func (d *BlustreamMatrix) GetInput(inputName string) *BlustreamInput {
	for i := range d.Inputs {
		if d.Inputs[i].InputName == inputName {
			return &d.Inputs[i]
		}
	}
	return nil
}

// debugLog will output something only if EnableDebugMode is true.
func debugLog(msg string, v ...interface{}) {
	if EnableDebugMode {
		log.Printf("[blustream]: "+msg, v...)
	}
}
