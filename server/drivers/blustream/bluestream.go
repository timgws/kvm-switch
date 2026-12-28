package blustream

import (
	"encoding/json"
	"errors"
	"log"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/timgws/kvm-switch/server/drivers"
	"github.com/timgws/kvm-switch/server/serialdiscovery"
)

var EnableDebugMode = false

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

	inputs  []BlustreamInput
	outputs []BlustreamOutput
	section string
	timeout *time.Timer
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

	probe        *BlustreamState
	LastStatusAt *time.Time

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
	var message *string
	if d.Error != nil {
		msg := d.Error.Error()
		message = &msg
	}
	return json.Marshal(struct {
		*snapshot
		Connected, SerialOpen, Checking bool
		Error                           *string
	}{(*snapshot)(d), d.isRunning, d.messages != nil, d.probe != nil, message})
}

func (d *BlustreamMatrix) Start() bool {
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
	d.beginStatus()
}

func (d *BlustreamMatrix) clearStatus() {
	d.Name = d.config.Name
	d.isRunning = false
	d.Inputs, d.Outputs = nil, nil
	d.NumOfInputs, d.NumOfOutputs = 0, 0
}

func (d *BlustreamMatrix) disconnected(err error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.messages = nil
	if d.probe != nil {
		d.probe.timeout.Stop()
		d.probe = nil
	}
	d.clearStatus()
	d.HasError, d.Error = err != nil, err
	if d.pending != nil {
		close(d.pending.done)
		d.pending = nil
	}
}

func (d *BlustreamMatrix) GetStatus() {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.messages == nil || d.probe != nil {
		return
	}
	select {
	case d.messages <- "STATUS":
		d.beginStatus()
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
	debugLog("[%s] RX %q", d.ShortName, msg)
	msg = strings.TrimSpace(msg)
	if _, line, ok := strings.Cut(msg, ">"); ok {
		msg = strings.TrimSpace(line)
	}
	if strings.HasPrefix(msg, "[SUCCESS]") {
		d.confirmSwap(msg)
		return
	}
	if d.probe != nil && d.probe.readStatus(msg) {
		d.finishStatus(nil)
	}
}

// beginStatus starts a fresh snapshot even when command echo is disabled.
// The caller holds mu, as for finishStatus.
func (d *BlustreamMatrix) beginStatus() {
	debugLog("[%s] serial open, requesting STATUS", d.ShortName)
	probe := &BlustreamState{}
	d.probe = probe
	probe.timeout = time.AfterFunc(5*time.Second, func() {
		d.mu.Lock()
		defer d.mu.Unlock()
		if d.probe == probe {
			d.finishStatus(errors.New("no complete STATUS reply within 5s"))
		}
	})
}

func (d *BlustreamMatrix) finishStatus(err error) {
	p := d.probe
	p.timeout.Stop()
	d.probe = nil
	d.HasError, d.Error = err != nil, err
	if err != nil {
		d.clearStatus()
		log.Printf("[%s] %v", d.ShortName, err)
		return
	}
	d.Name = p.Model
	if p.CurrentVersion != "" {
		d.Name += " v" + p.CurrentVersion
	}
	d.Inputs, d.Outputs = p.inputs, p.outputs
	d.NumOfInputs, d.NumOfOutputs = len(p.inputs), len(p.outputs)
	now := time.Now().UTC()
	d.LastStatusAt = &now
	d.isRunning = true
	debugLog("[%s] connected to %s", d.ShortName, d.Name)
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
