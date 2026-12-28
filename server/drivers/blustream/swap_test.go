package blustream

import (
	"testing"
	"time"

	"github.com/timgws/kvm-switch/server/drivers"
)

func TestUnknownPortsReturnImmediately(t *testing.T) {
	done := make(chan struct{})
	d := NewInstance()
	d.messages = make(chan string, 1)
	go func() {
		d.SetOutput("01", "03")
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(500 * time.Millisecond):
		t.Fatal("waiting without sending a command")
	}
}

func testMatrix() *BlustreamMatrix {
	d := NewInstance()
	d.Inputs = []BlustreamInput{{Input: &drivers.Input{InputName: "03"}}}
	d.Outputs = []BlustreamOutput{{Output: &drivers.Output{OutputName: "01"}}}
	d.messages = make(chan string, 1)
	return d
}

func TestMissingReplyAllowsRetry(t *testing.T) {
	d := testMatrix()
	done := make(chan struct{})
	go func() {
		d.SetOutput("01", "03")
		d.SetOutput("01", "03")
		close(done)
	}()
	for i := 0; i < 2; i++ {
		select {
		case cmd := <-d.messages:
			if cmd != "OUT01FR03" {
				t.Fatal(cmd)
			}
		case <-time.After(3 * time.Second):
			t.Fatalf("missing command %d", i+1)
		}
	}
	d.response("[SUCCESS]Set output 02 connect from input 03.")
	select {
	case <-done:
		t.Fatal("unrelated reply completed the swap")
	case <-time.After(50 * time.Millisecond):
	}
	d.response("[SUCCESS]Set output 01 connect from input 03.")
	select {
	case <-done:
	case <-time.After(500 * time.Millisecond):
		t.Fatal("matching reply did not complete the swap")
	}
}
