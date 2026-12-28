package startech_kvm

import (
	"bytes"
	"log"
	"testing"
)

func TestResponseLogging(t *testing.T) {
	before := EnableDebugMode
	defer func() { EnableDebugMode = before }()
	var buf bytes.Buffer
	defer log.SetOutput(log.Writer())
	log.SetOutput(&buf)
	for _, enabled := range []bool{false, true} {
		EnableDebugMode = enabled
		buf.Reset()
		d := NewInstance()
		d.response("ERROR") // expected initialization reply
		d.response("SV431DVIUDDM F/W Version :H2K B4.1")
		d.response("CH2")
		if (buf.Len() > 0) != enabled {
			t.Errorf("debug=%v: logged %q", enabled, buf.String())
		}
		buf.Reset()
		d.response("ERROR")
		if buf.Len() == 0 {
			t.Error("device error was silent")
		}
	}
}
