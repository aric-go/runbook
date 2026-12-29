package version

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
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

// EnsureVersion returns content unchanged when it already has a top-level
// "version" member. Otherwise it inserts "version": "<initial>" right after the
// "name" member (or after the first member / the opening brace), preserving
// every other byte and the document's indentation and line endings.
func EnsureVersion(content, initial string) (string, Version, error) {
	if v, err := Current(content); err == nil {
		return content, v, nil
	}
	quoted, err := json.Marshal(initial)
	if err != nil {
		return "", Version{}, err
	}
	updated, err := insertVersion(content, string(quoted))
	if err != nil {
		return "", Version{}, err
	}
	v, err := Current(updated)
	if err != nil {
		return "", Version{}, err
	}
	return updated, v, nil
}

func insertVersion(content, literal string) (string, error) {
	data := []byte(content)
	dec := json.NewDecoder(bytes.NewReader(data))
	tok, err := dec.Token()
	if err != nil {
		return "", fmt.Errorf("invalid JSON: %w", err)
	}
	if d, ok := tok.(json.Delim); !ok || d != '{' {
		return "", fmt.Errorf("expected a JSON object")
	}
	objStart := int(dec.InputOffset())

	targetEnd := -1 // end of the "name" value, preferred insertion point
	firstEnd := -1  // end of the first member's value
	members := 0

	for dec.More() {
		keyTok, err := dec.Token()
		if err != nil {
			return "", fmt.Errorf("invalid JSON key: %w", err)
		}
		key, ok := keyTok.(string)
		if !ok {
			return "", fmt.Errorf("expected a JSON object key")
		}
		valTok, err := dec.Token()
		if err != nil {
			return "", fmt.Errorf("invalid value for key %q: %w", key, err)
		}
		if d, ok := valTok.(json.Delim); ok && (d == '{' || d == '[') {
			if err := skipContainer(dec); err != nil {
				return "", fmt.Errorf("invalid value for key %q: %w", key, err)
			}
		}
		end := int(dec.InputOffset())
		if members == 0 {
			firstEnd = end
		}
		if key == "name" {
			targetEnd = end
		}
		members++
	}
	if _, err := dec.Token(); err != nil {
		return "", fmt.Errorf("invalid JSON: %w", err)
	}

	if members == 0 {
		return content[:objStart] + `"version": ` + literal + content[objStart:], nil
	}
	if targetEnd < 0 {
		targetEnd = firstEnd
	}

	// Mirror the whitespace between "{" and the first key to keep indentation
	// and line endings identical to the rest of the document.
	i := objStart
	for i < len(data) && (data[i] == ' ' || data[i] == '\t' || data[i] == '\r' || data[i] == '\n') {
		i++
	}
	prefix := string(data[objStart:i])
	newline, indent := "", ""
	if idx := strings.LastIndex(prefix, "\n"); idx >= 0 {
		newline = "\n"
		if idx > 0 && prefix[idx-1] == '\r' {
			newline = "\r\n"
		}
		indent = prefix[idx+1:]
	}
	insert := "," + newline + indent + `"version": ` + literal
	return content[:targetEnd] + insert + content[targetEnd:], nil
}
