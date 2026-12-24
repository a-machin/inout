package settings

import (
	"encoding/json"
	"strings"
)

// Raw is what f has for the setting called name, as it's written there, or nil
// when it has none or won't read.
func (f File) Raw(name string) json.RawMessage {
	data := f.data
	for _, part := range strings.Split(name, ".") {
		entries, err := parseObject(data)
		if err != nil {
			return nil
		}
		data = nil
		for _, e := range entries {
			if strings.EqualFold(e.key, part) {
				data = e.value // the last of two is the one that counts
			}
		}
	}
	if string(data) == "null" {
		return nil
	}
	return data
}
