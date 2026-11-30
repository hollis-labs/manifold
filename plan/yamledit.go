package plan

import (
	"bytes"
	"errors"
	"fmt"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/hollis-labs/manifold/inventory"
)

// The surface.yaml edits. yaml.v3's Node API finds what to change (the key, its value, the
// sequence item and the lines they span); the edit is made on the file's own lines, so every
// comment, blank line, quote style and the order of keys stay as they were. The result is
// parsed again and checked.

// editManifest applies the surface.yaml changes to raw.
func editManifest(raw []byte, changes []Change) ([]byte, []string, error) {
	var notes []string
	for _, c := range changes {
		var err error
		switch c.Kind {
		case KindSetField:
			raw, err = setField(raw, c.Field, c.Value)
		case KindAddModule:
			raw, err = addModule(raw, c.Module)
		case KindRemoveModule:
			raw, err = removeModule(raw, c.Module)
		default:
			continue
		}
		if err != nil {
			return nil, notes, fmt.Errorf("%s: %w", Describe(c), err)
		}
		notes = append(notes, Describe(c))
	}
	// What was written must read back as asked.
	m, err := inventory.ParseSurfaceYAML(raw)
	if err != nil {
		return nil, notes, fmt.Errorf("the edited surface.yaml does not parse: %w", err)
	}
	has := map[string]bool{}
	for _, r := range m.Modules {
		has[r.ID] = true
	}
	for _, c := range changes {
		switch {
		case c.Kind == KindSetField && c.Field == "title" && m.Title != c.Value,
			c.Kind == KindSetField && c.Field == "addr" && m.Addr != c.Value,
			c.Kind == KindAddModule && !has[c.Module],
			c.Kind == KindRemoveModule && has[c.Module]:
			return nil, notes, fmt.Errorf("the edited surface.yaml does not say %s", Describe(c))
		}
	}
	return raw, notes, nil
}

// lines is a file as lines without their newlines, and whether it ended with one.
type lines struct {
	ls      []string
	trailNL bool
}

func splitLines(raw []byte) lines {
	s := string(raw)
	l := lines{trailNL: strings.HasSuffix(s, "\n")}
	s = strings.TrimSuffix(s, "\n")
	if s == "" && !l.trailNL {
		return l
	}
	l.ls = strings.Split(s, "\n")
	return l
}

func (l lines) bytes() []byte {
	s := strings.Join(l.ls, "\n")
	if l.trailNL || len(l.ls) > 0 {
		s += "\n"
	}
	return []byte(s)
}

// insert puts new lines after line index at (-1 for the top).
func (l *lines) insert(at int, add ...string) {
	out := make([]string, 0, len(l.ls)+len(add))
	out = append(out, l.ls[:at+1]...)
	out = append(out, add...)
	out = append(out, l.ls[at+1:]...)
	l.ls = out
}

// root is the document's top mapping.
func root(raw []byte) (*yaml.Node, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return nil, err
	}
	if doc.Kind != yaml.DocumentNode || len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		return nil, errors.New("surface.yaml is not a mapping")
	}
	return doc.Content[0], nil
}

// lookup is a mapping's key node and value node, or nils.
func lookup(m *yaml.Node, key string) (*yaml.Node, *yaml.Node) {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return m.Content[i], m.Content[i+1]
		}
	}
	return nil, nil
}

// lastLine is the last line (1-based) n spans.
func lastLine(n *yaml.Node) int {
	end := n.Line
	for _, c := range n.Content {
		if l := lastLine(c); l > end {
			end = l
		}
	}
	return end
}

// scalar renders v as a YAML scalar on one line, quoted when it has to be.
func scalar(v string) (string, error) {
	out, err := yaml.Marshal(v)
	if err != nil {
		return "", err
	}
	s := strings.TrimSuffix(string(out), "\n")
	if strings.Contains(s, "\n") {
		return "", fmt.Errorf("%q does not fit on one line", v)
	}
	return s, nil
}

// setField sets a top-level scalar, keeping its line comment; a missing key goes after app:.
func setField(raw []byte, field, value string) ([]byte, error) {
	m, err := root(raw)
	if err != nil {
		return nil, err
	}
	val, err := scalar(value)
	if err != nil {
		return nil, err
	}
	l := splitLines(raw)
	k, v := lookup(m, field)
	if k == nil {
		ak, av := lookup(m, "app")
		if ak == nil {
			return nil, errors.New("surface.yaml has no app: key")
		}
		indent := strings.Repeat(" ", ak.Column-1)
		l.insert(lastLine(av)-1, indent+field+": "+val)
		return l.bytes(), nil
	}
	if v.Kind != yaml.ScalarNode || v.Style&(yaml.LiteralStyle|yaml.FoldedStyle) != 0 || v.Line != k.Line {
		return nil, fmt.Errorf("%s is not a one-line scalar; edit it by hand", field)
	}
	i := v.Line - 1
	line := l.ls[i]
	if v.Column-1 > len(line) {
		return nil, fmt.Errorf("%s: unexpected layout", field)
	}
	next := line[:v.Column-1] + val
	if v.LineComment != "" {
		// Keep the comment and the space in front of it as they were.
		gap := " "
		if at := strings.LastIndex(line, v.LineComment); at > v.Column-1 {
			before := line[v.Column-1 : at]
			gap = before[len(strings.TrimRight(before, " \t")):]
		}
		next += gap + v.LineComment
	}
	l.ls[i] = next
	return l.bytes(), nil
}

// addModule appends id to modules:, in the style of the items already there.
func addModule(raw []byte, id string) ([]byte, error) {
	m, err := root(raw)
	if err != nil {
		return nil, err
	}
	l := splitLines(raw)
	k, v := lookup(m, "modules")
	switch {
	case k == nil:
		indent := strings.Repeat(" ", m.Content[0].Column-1)
		l.ls = append(l.ls, indent+"modules:", indent+"  - "+id)
		return l.bytes(), nil
	case v.Kind == yaml.SequenceNode && v.Style&yaml.FlowStyle == 0 && len(v.Content) > 0:
		last := v.Content[len(v.Content)-1]
		first := v.Content[0]
		// The "  - " in front of the first item is how this file writes an item.
		prefix := l.ls[first.Line-1][:first.Column-1]
		if strings.TrimSpace(prefix) != "-" {
			return nil, errors.New("modules: unexpected layout; edit it by hand")
		}
		l.insert(lastLine(last)-1, prefix+id)
		return l.bytes(), nil
	case (v.Kind == yaml.SequenceNode && len(v.Content) == 0) || (v.Kind == yaml.ScalarNode && v.Tag == "!!null"):
		// "modules: []" or "modules:" with nothing: the key's line becomes a block sequence.
		if v.Line != k.Line && v.Kind == yaml.SequenceNode {
			return nil, errors.New("modules: unexpected layout; edit it by hand")
		}
		indent := strings.Repeat(" ", k.Column-1)
		line := indent + "modules:"
		if k.LineComment != "" || v.LineComment != "" {
			line += " " + strings.TrimSpace(k.LineComment+" "+v.LineComment)
		}
		l.ls[k.Line-1] = line
		l.insert(k.Line-1, indent+"  - "+id)
		return l.bytes(), nil
	case v.Kind == yaml.SequenceNode:
		// A flow sequence ([a, b]) on its key's line: rewrite that line.
		if lastLine(v) != k.Line {
			return nil, errors.New("modules: a flow sequence over several lines; edit it by hand")
		}
		items := make([]string, 0, len(v.Content)+1)
		for _, it := range v.Content {
			if it.Kind != yaml.ScalarNode {
				return nil, errors.New("modules: a flow sequence of mappings; edit it by hand")
			}
			s, _ := scalar(it.Value)
			items = append(items, s)
		}
		items = append(items, id)
		line := l.ls[k.Line-1][:v.Column-1] + "[" + strings.Join(items, ", ") + "]"
		if v.LineComment != "" {
			line += " " + v.LineComment
		}
		l.ls[k.Line-1] = line
		return l.bytes(), nil
	}
	return nil, errors.New("modules is not a list")
}

// removeModule drops id's item (a plain id or a mapping with id:) from modules:.
func removeModule(raw []byte, id string) ([]byte, error) {
	m, err := root(raw)
	if err != nil {
		return nil, err
	}
	l := splitLines(raw)
	k, v := lookup(m, "modules")
	if k == nil || v.Kind != yaml.SequenceNode {
		return nil, errors.New("surface.yaml has no modules list")
	}
	idx := -1
	for i, it := range v.Content {
		name := it.Value
		if it.Kind == yaml.MappingNode {
			if _, iv := lookup(it, "id"); iv != nil {
				name = iv.Value
			}
		}
		if name == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		return nil, fmt.Errorf("modules has no %s", id)
	}
	if v.Style&yaml.FlowStyle != 0 {
		if lastLine(v) != k.Line {
			return nil, errors.New("modules: a flow sequence over several lines; edit it by hand")
		}
		var items []string
		for i, it := range v.Content {
			if i == idx {
				continue
			}
			s, _ := scalar(it.Value)
			items = append(items, s)
		}
		line := l.ls[k.Line-1][:v.Column-1] + "[" + strings.Join(items, ", ") + "]"
		if v.LineComment != "" {
			line += " " + v.LineComment
		}
		l.ls[k.Line-1] = line
		return l.bytes(), nil
	}
	it := v.Content[idx]
	from, to := it.Line-1, lastLine(it)-1
	if strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(l.ls[from][:it.Column-1]), "-")) != "" {
		return nil, errors.New("modules: unexpected layout; edit it by hand")
	}
	if len(v.Content) == 1 {
		// The last module: an empty list, as a flow sequence on the key's line.
		indent := strings.Repeat(" ", k.Column-1)
		l.ls[k.Line-1] = indent + "modules: []"
	}
	l.ls = append(l.ls[:from], l.ls[to+1:]...)
	return bytes.Clone(l.bytes()), nil
}
