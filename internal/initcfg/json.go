package initcfg

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"

	"aip/internal/adapter"
)

// jsonFormat merges top-level keys of a JSON object file.
type jsonFormat struct{}

func init() { Register("json", jsonFormat{}) }

func readJSON(path string) (map[string]any, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return map[string]any{}, nil
	}
	if err != nil {
		return nil, err
	}
	m := map[string]any{}
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	return m, nil
}

func (jsonFormat) Apply(target, source string, ic adapter.InitConfig) error {
	data, err := readJSON(target)
	if err != nil {
		return err
	}
	if len(ic.CopyFromDefault) > 0 {
		defaults, err := readJSON(source)
		if err != nil {
			return err
		}
		for _, k := range ic.CopyFromDefault {
			if v, ok := defaults[k]; ok {
				data[k] = v
			}
		}
	}
	for k, v := range ic.Set {
		data[k] = v
	}
	buf, _ := json.MarshalIndent(data, "", "  ")
	return os.WriteFile(target, buf, 0o600)
}

func (jsonFormat) Missing(target string, ic adapter.InitConfig) []string {
	data, err := readJSON(target)
	var missing []string
	for k, v := range ic.Set {
		if err != nil || fmt.Sprint(data[k]) != fmt.Sprint(v) {
			missing = append(missing, k)
		}
	}
	return missing
}
