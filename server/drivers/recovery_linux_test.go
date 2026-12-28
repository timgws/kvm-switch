package drivers_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/timgws/kvm-switch/server/drivers"
	"github.com/timgws/kvm-switch/server/drivers/blustream"
	"github.com/timgws/kvm-switch/server/drivers/startech_kvm"
	"golang.org/x/sys/unix"
)

// Replace the symlink on reconnect, just like a stable /dev/serial/by-id path.
func attach(t *testing.T, path string) *os.File {
	t.Helper()
	f, err := os.OpenFile("/dev/ptmx", os.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		t.Skip(err)
	}
	t.Cleanup(func() { f.Close() })
	fd := int(f.Fd())
	if err := unix.IoctlSetPointerInt(fd, unix.TIOCSPTLCK, 0); err != nil {
		t.Fatal(err)
	}
	n, err := unix.IoctlGetInt(fd, unix.TIOCGPTN)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(fmt.Sprintf("/dev/pts/%d", n), path); err != nil {
		t.Fatal(err)
	}
	return f
}

func expectCommand(t *testing.T, f *os.File, want string) {
	t.Helper()
	var got []byte
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		p := []unix.PollFd{{Fd: int32(f.Fd()), Events: unix.POLLIN}}
		if _, err := unix.Poll(p, 100); err != nil && err != unix.EINTR {
			t.Fatal(err)
		}
		if p[0].Revents&unix.POLLIN == 0 {
			continue
		}
		var b [512]byte
		n, err := f.Read(b[:])
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, b[:n]...)
		if bytes.Contains(got, []byte("\r\n")) {
			break
		}
	}
	if string(got) != want+"\r\n" {
		t.Fatalf("expected %s, received %q", want, got)
	}
}

func waitFor(t *testing.T, check func() bool) {
	t.Helper()
	for until := time.Now().Add(3 * time.Second); time.Now().Before(until); {
		if check() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("driver did not reach expected state")
}

func TestSerialRecovery(t *testing.T) {
	for _, kind := range []string{"kvm", "matrix"} {
		t.Run(kind, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "serial")
			f := attach(t, path)
			var d drivers.DriverInterface
			initCmd, cmd := "HI!", "K1P2"
			var swap func()
			if kind == "kvm" {
				k := startech_kvm.NewInstanceWithConfig(startech_kvm.StartechConfig{SerialDevice: path})
				d = k
				swap = func() { k.SetOutput("2") }
			} else {
				m := blustream.NewInstanceWithConfig(blustream.BlustreamConfig{SerialDevice: path})
				d = m
				swap = func() { m.SetOutput("01", "03") }
				initCmd, cmd = "STATUS", "OUT01FR03"
			}
			if !d.Start() {
				t.Fatal(d.LastError())
			}
			defer d.Shutdown()
			initialize := func() {
				expectCommand(t, f, initCmd)
				reply := "ERROR\r\n"
				if kind == "matrix" {
					data, err := os.ReadFile("blustream/status-response.txt")
					if err != nil {
						t.Fatal(err)
					}
					reply = "STATUS\r\n" + string(data) + "\r\n"
				}
				if _, err := f.WriteString(reply); err != nil {
					t.Fatal(err)
				}
			}
			initialize()
			waitFor(t, d.IsRunning)
			pending := make(chan struct{})
			go func() { swap(); close(pending) }()
			expectCommand(t, f, cmd)
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			f.Close()
			select {
			case <-pending:
			case <-time.After(500 * time.Millisecond):
				t.Fatal("disconnect did not release pending switch")
			}
			waitFor(t, func() bool { return !d.IsRunning() && d.LastError() != nil })

			done := make(chan struct{})
			go func() {
				for i := 0; i < 100; i++ {
					swap()
				}
				d.GetStatus()
				close(done)
			}()
			select {
			case <-done:
			case <-time.After(300 * time.Millisecond):
				t.Fatal("offline driver blocked")
			}
			f = attach(t, path)
			initialize()
			waitFor(t, func() bool {
				if _, err := json.Marshal(d); err != nil {
					t.Fatal(err)
				}
				return d.IsRunning() && d.LastError() == nil
			})
			done = make(chan struct{})
			go func() { swap(); close(done) }()
			expectCommand(t, f, cmd)
			if kind == "matrix" {
				f.WriteString("[SUCCESS]Set output 01 connect from input 03.\r\n")
			}
			select {
			case <-done:
			case <-time.After(500 * time.Millisecond):
				t.Fatal("switch did not finish")
			}
		})
	}
}

func TestMissingPortAtStartup(t *testing.T) {
	path := filepath.Join(t.TempDir(), "serial")
	k := startech_kvm.NewInstanceWithConfig(startech_kvm.StartechConfig{SerialDevice: path})
	if !k.Start() {
		t.Fatal("failed to start manager")
	}
	defer k.Shutdown()
	waitFor(t, func() bool { return k.LastError() != nil })
	f := attach(t, path)
	expectCommand(t, f, "HI!")
	f.WriteString("ERROR\r\n")
	waitFor(t, func() bool { return k.IsRunning() && k.LastError() == nil })
}
