package catalog

import (
	"errors"
	"fmt"
	"strings"

	"gopkg.in/yaml.v3"
)

// presetDoc is the part of a Folio preset.yaml the catalog reads.
type presetDoc struct {
	ID          string      `yaml:"id"`
	Version     scalar      `yaml:"version"`
	Description string      `yaml:"description"`
	LayerOnly   bool        `yaml:"layer_only"`
	Composes    []composeOf `yaml:"composes"`
	Inputs      []inputDoc  `yaml:"inputs"`
}

// composeOf is one entry of composes: a mapping with an id, or a bare id.
type composeOf struct{ ID string }

func (c *composeOf) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind == yaml.ScalarNode {
		c.ID = n.Value
		return nil
	}
	var m struct {
		ID string `yaml:"id"`
	}
	if err := n.Decode(&m); err != nil {
		return err
	}
	c.ID = m.ID
	return nil
}

type inputDoc struct {
	Name        string    `yaml:"name"`
	Type        string    `yaml:"type"`
	Required    bool      `yaml:"required"`
	Default     yaml.Node `yaml:"default"`
	Description string    `yaml:"description"`
	Values      []scalar  `yaml:"values"`
	Enum        []scalar  `yaml:"enum"`
}

// scalar is any YAML scalar read as its text (a version written 1.0 stays "1.0").
type scalar string

func (s *scalar) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind != yaml.ScalarNode {
		return fmt.Errorf("line %d: want a scalar", n.Line)
	}
	*s = scalar(n.Value)
	return nil
}

// ParsePreset reads a preset.yaml. dirName is the directory it is in, the id when the file
// names none. Source, Repo, Path and Ref are the caller's to set.
func ParsePreset(raw []byte, dirName string) (Preset, error) {
	var d presetDoc
	if err := yaml.Unmarshal(raw, &d); err != nil {
		return Preset{}, fmt.Errorf("preset.yaml: %w", err)
	}
	if d.ID == "" {
		d.ID = dirName
	}
	if d.ID == "" {
		return Preset{}, errors.New("preset.yaml: no id")
	}
	p := Preset{
		ID: d.ID, Version: string(d.Version), Description: strings.TrimSpace(d.Description), LayerOnly: d.LayerOnly,
		Composes: []string{}, Inputs: []Input{},
	}
	for _, c := range d.Composes {
		if c.ID != "" {
			p.Composes = append(p.Composes, c.ID)
		}
	}
	for _, in := range d.Inputs {
		if in.Name == "" {
			continue
		}
		out := Input{Name: in.Name, Type: in.Type, Required: in.Required, Description: strings.TrimSpace(in.Description)}
		if out.Type == "" {
			out.Type = "string"
		}
		if !in.Default.IsZero() {
			var v any
			if err := in.Default.Decode(&v); err != nil {
				return Preset{}, fmt.Errorf("preset.yaml: input %s default: %w", in.Name, err)
			}
			out.Default = v
		}
		for _, v := range append(in.Values, in.Enum...) {
			out.Enum = append(out.Enum, string(v))
		}
		p.Inputs = append(p.Inputs, out)
	}
	return p, nil
}

// RequiredInputs are the names of the inputs marked required.
func (p Preset) RequiredInputs() []string {
	out := []string{}
	for _, in := range p.Inputs {
		if in.Required {
			out = append(out, in.Name)
		}
	}
	return out
}
