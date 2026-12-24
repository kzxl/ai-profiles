package task

import (
	"encoding/json"
	"slices"
	"strings"

	"aip/internal/adapter"
)

// sessionID returns the session id announced in the event stream.
func sessionID(id string, spec *adapter.EventField) string {
	if spec == nil {
		return ""
	}
	lines, err := Events(id, 0)
	if err != nil {
		return ""
	}
	for _, line := range lines {
		var ev map[string]any
		if json.Unmarshal([]byte(line), &ev) != nil {
			continue
		}
		if typ, _ := ev[spec.TypeField].(string); typ == spec.Type {
			if s := lookup(ev, spec.Path); s != "" {
				return s
			}
		}
	}
	return ""
}

// eventError returns the last error message found in the event stream.
func eventError(id string, spec *adapter.ErrorEvents) string {
	if spec == nil {
		return ""
	}
	lines, err := Events(id, 200)
	if err != nil {
		return ""
	}
	for i := len(lines) - 1; i >= 0; i-- {
		var ev map[string]any
		if json.Unmarshal([]byte(lines[i]), &ev) != nil {
			continue
		}
		if typ, _ := ev[spec.TypeField].(string); !slices.Contains(spec.Types, typ) {
			continue
		}
		for _, path := range spec.MessagePaths {
			if msg := lookup(ev, path); msg != "" {
				return msg
			}
		}
	}
	return ""
}

func lookup(m map[string]any, path string) string {
	var node any = m
	for _, part := range strings.Split(path, ".") {
		obj, ok := node.(map[string]any)
		if !ok {
			return ""
		}
		node = obj[part]
	}
	s, _ := node.(string)
	return s
}
