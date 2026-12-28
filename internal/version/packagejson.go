package version

import (
	"bytes"
	"encoding/json"
	"fmt"
)

// locateVersion returns the byte span [start, end) of the JSON string value of
// the top-level "version" member, along with its decoded value. Nested "version"
// keys (e.g. inside dependencies or scripts) are ignored.
func locateVersion(data []byte) (int, int, string, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	tok, err := dec.Token()
	if err != nil {
		return 0, 0, "", fmt.Errorf("invalid JSON: %w", err)
	}
	if d, ok := tok.(json.Delim); !ok || d != '{' {
		return 0, 0, "", fmt.Errorf("expected a JSON object")
	}

	for dec.More() {
		keyTok, err := dec.Token()
		if err != nil {
			return 0, 0, "", fmt.Errorf("invalid JSON key: %w", err)
		}
		key, ok := keyTok.(string)
		if !ok {
			return 0, 0, "", fmt.Errorf("expected a JSON object key")
		}
		keyEnd := int(dec.InputOffset())

		valTok, err := dec.Token()
		if err != nil {
			return 0, 0, "", fmt.Errorf("invalid value for key %q: %w", key, err)
		}
		valEnd := int(dec.InputOffset())

		if key == "version" {
			value, ok := valTok.(string)
			if !ok {
				return 0, 0, "", fmt.Errorf(`"version" must be a string`)
			}
			// Between the key and the value there is only ':' and whitespace,
			// so the first quote after keyEnd opens the version string.
			rel := bytes.IndexByte(data[keyEnd:valEnd], '"')
			if rel < 0 {
				return 0, 0, "", fmt.Errorf("cannot locate the version literal")
			}
			return keyEnd + rel, valEnd, value, nil
		}

		if d, ok := valTok.(json.Delim); ok && (d == '{' || d == '[') {
			if err := skipContainer(dec); err != nil {
				return 0, 0, "", fmt.Errorf("invalid value for key %q: %w", key, err)
			}
		}
	}
	if _, err := dec.Token(); err != nil {
		return 0, 0, "", fmt.Errorf("invalid JSON: %w", err)
	}
	return 0, 0, "", fmt.Errorf(`no top-level "version" field found`)
}

func skipContainer(dec *json.Decoder) error {
	depth := 1
	for depth > 0 {
		tok, err := dec.Token()
		if err != nil {
			return err
		}
		if d, ok := tok.(json.Delim); ok {
			switch d {
			case '{', '[':
				depth++
			case '}', ']':
				depth--
			}
		}
	}
	return nil
}
