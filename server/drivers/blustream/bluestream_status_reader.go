package blustream

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/timgws/kvm-switch/server/drivers"
)

var modelLine = regexp.MustCompile(`(?i)^(?:HDMI\s+)?(.+?)\s+status\s*:?$`)
var versionLine = regexp.MustCompile(`(?i)^(?:(?:fw|firmware)\s*)?version\s*[:=]?\s*v?([0-9].*)$`)

// readStatus returns true only at the end of a recognizable matrix report.
func (p *BlustreamState) readStatus(msg string) bool {
	fields := strings.Fields(msg)
	if len(fields) == 0 {
		return false
	}
	if strings.HasPrefix(msg, "==") {
		return p.Model != "" && len(p.inputs) > 0 && len(p.outputs) > 0
	}
	if m := modelLine.FindStringSubmatch(msg); m != nil {
		p.ModelName = m[1]
		p.Model = p.ModelName
		if !strings.HasPrefix(strings.ToLower(p.Model), "blustream") {
			p.Model = "Blustream " + p.Model
		}
		debugLog("STATUS model %s", p.Model)
		return false
	}
	if m := versionLine.FindStringSubmatch(msg); m != nil {
		p.CurrentVersion = m[1]
		return false
	}
	switch strings.ToLower(fields[0]) {
	case "input", "output":
		p.section = strings.ToLower(fields[0])
		return false
	}
	n, err := strconv.Atoi(fields[0])
	if err != nil || n < 1 {
		return false
	}
	switch p.section {
	case "input":
		if len(fields) >= 3 {
			p.inputs = append(p.inputs, BlustreamInput{Input: &drivers.Input{InputName: fields[0], Active: isActive(fields[2])}, Edid: fields[1]})
		}
	case "output":
		if len(fields) >= 4 {
			out := &drivers.Output{OutputName: fields[0], Active: isActive(fields[2]) && isActive(fields[3])}
			for i := range p.inputs {
				if p.inputs[i].InputName == fields[1] {
					out.Input = &p.inputs[i]
					break
				}
			}
			p.outputs = append(p.outputs, BlustreamOutput{Output: out, Edid: fields[1]})
		}
	}
	return false
}

func isActive(value string) bool {
	return strings.EqualFold(value, "on") || strings.EqualFold(value, "yes")
}
