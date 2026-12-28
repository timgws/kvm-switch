package drivers

import (
	"bufio"
	"io"
	"log"
	"strings"
	"sync"
	"time"

	"github.com/timgws/kvm-switch/server/serialdiscovery"
	"go.bug.st/serial"
)

// SerialManager owns one device's retry loop. Each session has its own port,
// reader and command queue, so a reconnect never replays old requests.
type SerialManager struct {
	mu         sync.Mutex
	stop, done chan struct{}
}

type SerialDevice struct {
	Name, Path   string
	Baud         int
	AutoDiscover bool
	Match        serialdiscovery.Match
	InitCommand  string
	Connected    func(chan string)
	Disconnected func(error)
	Response     func(string)
}

func (m *SerialManager) Start(device SerialDevice) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.stop != nil {
		return false
	}
	m.stop, m.done = make(chan struct{}), make(chan struct{})
	go func() {
		defer close(m.done)
		delay := time.Second
		for {
			start := time.Now()
			err := device.session(m.stop)
			device.Disconnected(err)
			if err == nil {
				return
			}
			if time.Since(start) >= 30*time.Second {
				delay = time.Second
			}
			log.Printf("[%s] serial error: %v; retrying in %s", device.Name, err, delay)
			select {
			case <-m.stop:
				return
			case <-time.After(delay):
			}
			delay = min(delay*2, 30*time.Second)
		}
	}()
	return true
}

func (m *SerialManager) Shutdown() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.stop == nil {
		return false
	}
	close(m.stop)
	<-m.done
	m.stop = nil
	return true
}

func (d SerialDevice) session(stop <-chan struct{}) error {
	path, err := serialdiscovery.Resolve(d.Path, d.AutoDiscover, d.Match)
	if err != nil {
		return err
	}
	port, err := serial.Open(path, &serial.Mode{BaudRate: d.Baud})
	if err != nil {
		return err
	}
	var readerDone chan struct{}
	defer func() {
		port.Close()
		if readerDone != nil {
			<-readerDone
		}
	}()

	// Give the hardware time to settle before probing it.
	select {
	case <-stop:
		return nil
	case <-time.After(500 * time.Millisecond):
	}
	if err := writeCommand(port, d.InitCommand); err != nil {
		return err
	}

	commands := make(chan string, 64)
	d.Connected(commands)
	readErr := make(chan error, 1)
	readerDone = make(chan struct{})
	go func() {
		defer close(readerDone)
		scanner := bufio.NewScanner(port)
		for scanner.Scan() {
			d.Response(strings.Trim(scanner.Text(), "\x00"))
		}
		err := scanner.Err()
		if err == nil {
			err = io.EOF
		}
		readErr <- err
	}()
	// Closing the port interrupts the reader. Wait for it before starting a
	// new session so a late response cannot overwrite the new device state.
	for {
		select {
		case err := <-readErr:
			return err
		case <-stop:
			return nil
		case cmd := <-commands:
			if err := writeCommand(port, cmd); err != nil {
				return err
			}
		}
	}
}

func writeCommand(port io.Writer, cmd string) error {
	line := cmd + "\r\n"
	n, err := io.WriteString(port, line)
	if err == nil && n != len(line) {
		return io.ErrShortWrite
	}
	return err
}
