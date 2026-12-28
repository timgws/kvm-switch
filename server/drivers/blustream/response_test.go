package blustream

import (
	"bytes"
	"log"
	"testing"
)

func TestMalformedSwapReplies(t *testing.T) {
	d := NewInstance()
	d.pending = &matrixSwap{output: "01", input: "03", done: make(chan struct{}, 1)}
	for _, line := range []string{
		"[SUCCESS]", "[SUCCESS]Invalid format", "[SUCCESS]Set output 01 connect from input",
		"[SUCCESS]Set output 01 connect from input 03garbage",
		"[SUCCESS]Set output 02 connect from input 03.",
	} {
		d.response(line)
		select {
		case <-d.pending.done:
			t.Errorf("unexpected confirmation for %q", line)
		default:
		}
	}
	d.response("[SUCCESS]Set output 01 connect from input 03.")
	select {
	case <-d.pending.done:
	default:
		t.Fatal("valid reply ignored after malformed input")
	}
}

func TestModelLogging(t *testing.T) {
	before := EnableDebugMode
	defer func() { EnableDebugMode = before }()
	var buf bytes.Buffer
	defer log.SetOutput(log.Writer())
	log.SetOutput(&buf)
	for _, enabled := range []bool{false, true} {
		EnableDebugMode = enabled
		buf.Reset()
		d := NewInstance()
		d.connected(make(chan string, 1))
		d.response("HDMI CMX44AB Status")
		if bytes.Contains(buf.Bytes(), []byte("CMX44AB")) != enabled {
			t.Errorf("debug=%v: logged %q", enabled, buf.String())
		}
	}
}
