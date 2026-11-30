package plan

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// The package.json and ui.lock.json edits are made on the file's own text, inside the span of
// the top-level key they concern, so the formatting and the order of keys stay as they were.

// topLevel is the byte span of each top-level value of a JSON object.
func topLevel(raw []byte) (map[string][2]int, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	t, err := dec.Token()
	if err != nil {
		return nil, err
	}
	if d, ok := t.(json.Delim); !ok || d != '{' {
		return nil, errors.New("not a JSON object")
	}
	spans := map[string][2]int{}
	for dec.More() {
		kt, err := dec.Token()
		if err != nil {
			return nil, err
		}
		key, _ := kt.(string)
		var v json.RawMessage
		if err := dec.Decode(&v); err != nil {
			return nil, err
		}
		end := int(dec.InputOffset())
		spans[key] = [2]int{end - len(v), end}
	}
	return spans, nil
}

var surfaceDepRe = regexp.MustCompile(`("@hollis-labs/surface-[a-z0-9-]+"\s*:\s*")([^"]*)(")`)

// versionSpecRe is a dependency spec that names a version (exact or a range on one), which
// is what set_line moves; "workspace:*", "file:..", tags and URLs are left alone.
var versionSpecRe = regexp.MustCompile(`^(?:[\^~]|>=|=)?\s*v?\d+\.\d+\.\d+(?:-[0-9A-Za-z.-]+)?$`)

// setNPMPins sets every @hollis-labs/surface-* dependency and devDependency that names a
// version to exactly version. It returns the edited file and what moved.
func setNPMPins(raw []byte, version string) ([]byte, []string, error) {
	spans, err := topLevel(raw)
	if err != nil {
		return nil, nil, err
	}
	type span struct{ from, to int }
	var todo []span
	for _, sec := range []string{"dependencies", "devDependencies"} {
		if s, ok := spans[sec]; ok {
			todo = append(todo, span{s[0], s[1]})
		}
	}
	// Edit from the end so the earlier spans stay where they are.
	if len(todo) == 2 && todo[0].from < todo[1].from {
		todo[0], todo[1] = todo[1], todo[0]
	}
	var moved []string
	out := raw
	for _, s := range todo {
		part := out[s.from:s.to]
		edited := surfaceDepRe.ReplaceAllFunc(part, func(m []byte) []byte {
			sub := surfaceDepRe.FindSubmatch(m)
			spec := string(sub[2])
			if !versionSpecRe.MatchString(strings.TrimSpace(spec)) || spec == version {
				return m
			}
			name := strings.SplitN(string(sub[1]), `"`, 3)[1]
			moved = append(moved, fmt.Sprintf("%s %s -> %s", name, spec, version))
			return append(append(append([]byte{}, sub[1]...), version...), sub[3]...)
		})
		out = append(append(append([]byte{}, out[:s.from]...), edited...), out[s.to:]...)
	}
	if !json.Valid(out) {
		return nil, nil, errors.New("the edited package.json is not valid JSON")
	}
	return out, moved, nil
}

// setLockRef sets ui.lock.json's top-level "ref".
func setLockRef(raw []byte, ref string) ([]byte, string, error) {
	spans, err := topLevel(raw)
	if err != nil {
		return nil, "", err
	}
	s, ok := spans["ref"]
	if !ok {
		return nil, "", errors.New("ui.lock.json has no ref")
	}
	var old string
	if err := json.Unmarshal(raw[s[0]:s[1]], &old); err != nil {
		return nil, "", fmt.Errorf("ui.lock.json ref: %w", err)
	}
	val, _ := json.Marshal(ref)
	out := append(append(append([]byte{}, raw[:s[0]]...), val...), raw[s[1]:]...)
	return out, old, nil
}

// scripts is a package.json's scripts.
func scripts(raw []byte) map[string]string {
	var p struct {
		Scripts map[string]string `json:"scripts"`
	}
	_ = json.Unmarshal(raw, &p)
	if p.Scripts == nil {
		return map[string]string{}
	}
	return p.Scripts
}
