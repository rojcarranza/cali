package manifest

import (
	"fmt"
	"sort"

	"go.yaml.in/yaml/v3"

	"github.com/rojcarranza/cali/internal/source"
)

var (
	topFields   = map[string]bool{"version": true, "targets": true, "sources": true, "skills": true}
	skillFields = map[string]bool{"source": true, "ref": true, "targets": true, "requires": true, "load": true}
)

// ParseLenient reads a manifest that somebody else owns, such as a skills
// repo's cali.yaml that a newer cali may have extended (ADR 0013). It skips
// what it does not understand and says so in warnings: unknown fields, a skill
// whose source does not parse and a version other than 1. Only text that is
// not a YAML mapping at all is an error. Nothing is validated beyond that and
// nothing is written.
func ParseLenient(data []byte, o source.Options) (Manifest, []string, error) {
	var root yaml.Node
	if err := yaml.Unmarshal(data, &root); err != nil {
		return Manifest{}, nil, fmt.Errorf("parse: %w", err)
	}
	if root.Kind != yaml.DocumentNode || len(root.Content) != 1 || root.Content[0].Kind != yaml.MappingNode {
		return Manifest{}, nil, fmt.Errorf("parse: not a YAML mapping")
	}
	var warns []string
	top := root.Content[0]
	for i := 0; i+1 < len(top.Content); i += 2 {
		if k := top.Content[i]; !topFields[k.Value] {
			warns = append(warns, fmt.Sprintf("ignoring unknown field %s (line %d)", k.Value, k.Line))
		}
	}
	var m Manifest
	if v := valueOf(top, "version"); v != nil && v.Value != fmt.Sprint(currentVersion) {
		warns = append(warns, fmt.Sprintf("version %s, this cali reads version %d", v.Value, currentVersion))
	}
	for _, key := range []string{"targets", "sources"} {
		v := valueOf(top, key)
		if v == nil || v.Kind != yaml.SequenceNode {
			continue
		}
		for _, c := range v.Content {
			if key == "targets" {
				if c.Value == "claude" || c.Value == "copilot" {
					m.Targets = append(m.Targets, c.Value)
				}
				continue
			}
			if _, err := source.ParseWith(c.Value, o); err != nil {
				warns = append(warns, fmt.Sprintf("ignoring source %q (line %d): %v", c.Value, c.Line, err))
				continue
			}
			m.Sources = append(m.Sources, c.Value)
		}
	}
	m.Skills = map[string]Skill{}
	skills := valueOf(top, "skills")
	if skills == nil || skills.Kind != yaml.MappingNode {
		return m, warns, nil
	}
	for i := 0; i+1 < len(skills.Content); i += 2 {
		name, entry := skills.Content[i], skills.Content[i+1]
		if entry.Kind != yaml.MappingNode {
			warns = append(warns, fmt.Sprintf("ignoring skill %s (line %d): not a mapping", name.Value, name.Line))
			continue
		}
		for j := 0; j+1 < len(entry.Content); j += 2 {
			if k := entry.Content[j]; !skillFields[k.Value] {
				warns = append(warns, fmt.Sprintf("skill %s: ignoring unknown field %s (line %d)", name.Value, k.Value, k.Line))
			}
		}
		var s Skill
		if err := entry.Decode(&s); err != nil { // unknown fields are fine here: Decode is not strict
			warns = append(warns, fmt.Sprintf("ignoring skill %s (line %d): %v", name.Value, name.Line, err))
			continue
		}
		if !SkillNameValid(name.Value) {
			warns = append(warns, fmt.Sprintf("ignoring skill %q (line %d): not a valid skill name", name.Value, name.Line))
			continue
		}
		if _, err := source.ParseWith(s.Source, o); err != nil {
			warns = append(warns, fmt.Sprintf("ignoring skill %s (line %d): source: %v", name.Value, name.Line, err))
			continue
		}
		m.Skills[name.Value] = s
	}
	sort.Strings(warns)
	return m, warns, nil
}
