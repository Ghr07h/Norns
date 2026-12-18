package config

import (
	"bytes"
	"encoding/json"
	"fmt"
	"path/filepath"

	"gopkg.in/yaml.v3"
)

// DecisionAdvisors accepts an empty string for conveniently disabling a template.
// Entries remain unnormalized until publication so merged LLM settings apply.
type DecisionAdvisor struct {
	File  string `yaml:"file" json:"file"`
	Model string `yaml:"model,omitempty" json:"model,omitempty"`
}
type DecisionAdvisors []DecisionAdvisor

func (a *DecisionAdvisors) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind == yaml.ScalarNode && node.Tag == "!!str" && node.Value == "" {
		*a = DecisionAdvisors{}
		return nil
	}
	if node.Kind != yaml.SequenceNode {
		return fmt.Errorf("AGENT_NORNS_DECISION_ADVISORS must be a list or empty string")
	}
	result := DecisionAdvisors{}
	for _, item := range node.Content {
		if item.Kind != yaml.MappingNode {
			return fmt.Errorf("advisor must be an object with file and optional model")
		}
		entry := DecisionAdvisor{}
		seen := map[string]bool{}
		for i := 0; i < len(item.Content); i += 2 {
			key, value := item.Content[i], item.Content[i+1]
			if key.Tag != "!!str" || seen[key.Value] || (key.Value != "file" && key.Value != "model") || value.Tag != "!!str" || value.Kind != yaml.ScalarNode {
				return fmt.Errorf("invalid advisor field %q: expected unique file/model string fields", key.Value)
			}
			seen[key.Value] = true
			if key.Value == "file" {
				entry.File = value.Value
			} else {
				entry.Model = value.Value
			}
		}
		if entry.File == "" || !filepath.IsAbs(entry.File) {
			return fmt.Errorf("advisor file must be an absolute path")
		}
		result = append(result, entry)
	}
	*a = result
	return nil
}
func (a *DecisionAdvisors) UnmarshalJSON(data []byte) error {
	// Check JSON syntax before using the same strict structural validation as YAML.
	if !json.Valid(data) {
		return fmt.Errorf("invalid advisor JSON")
	}
	var node yaml.Node
	if err := yaml.NewDecoder(bytes.NewReader(data)).Decode(&node); err != nil {
		return err
	}
	return a.UnmarshalYAML(node.Content[0])
}
