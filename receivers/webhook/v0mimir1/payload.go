package v0mimir1

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"
)

// Payload holds the typed value. JSON settings store it as YAML source text,
// while upstream YAML stores the value itself.
type Payload struct {
	Value any
}

func (p Payload) MarshalJSON() ([]byte, error) {
	if p.Value == nil {
		return []byte("null"), nil
	}
	source, err := marshalPayload(p.Value)
	if err != nil {
		return nil, err
	}
	return json.Marshal(source)
}

func (p *Payload) UnmarshalJSON(data []byte) error {
	if len(data) > 0 && data[0] == '{' {
		value, err := parseJSONPayload(data)
		if err != nil {
			return err
		}
		p.Value = value
		return nil
	}
	var source string
	if err := json.Unmarshal(data, &source); err != nil {
		return err
	}
	value, err := parsePayload(source)
	if err != nil {
		return err
	}
	p.Value = value
	return nil
}

func (p Payload) MarshalYAML() (any, error) {
	return p.Value, nil
}

func (p *Payload) UnmarshalYAML(unmarshal func(any) error) error {
	return unmarshal(&p.Value)
}

// parsePayload reads one YAML document with Grafana's upstream import decoder.
func parsePayload(source string) (any, error) {
	decoder := yaml.NewDecoder(strings.NewReader(source))
	var payload any
	if err := decoder.Decode(&payload); err != nil {
		if errors.Is(err, io.EOF) {
			return nil, nil
		}
		return nil, fmt.Errorf("invalid webhook payload YAML: %w", err)
	}
	var extra yaml.Node
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		if err != nil {
			return nil, fmt.Errorf("invalid webhook payload YAML: %w", err)
		}
		return nil, errors.New("invalid webhook payload YAML: expected one document")
	}
	return payload, nil
}

// parseJSONPayload reads a settings object that the JSON decoder has validated.
func parseJSONPayload(data []byte) (any, error) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	var payload any
	if err := decoder.Decode(&payload); err != nil {
		return nil, fmt.Errorf("invalid webhook payload JSON: %w", err)
	}
	payload, err := convertJSONNumbers(payload)
	if err != nil {
		return nil, fmt.Errorf("invalid webhook payload JSON: %w", err)
	}
	return payload, nil
}

// Convert JSON number tokens to native numbers for YAML encoding and rendering.
// Do not round integer literals by decoding them through float64.
func convertJSONNumbers(value any) (any, error) {
	switch v := value.(type) {
	case map[string]any:
		for key, item := range v {
			converted, err := convertJSONNumbers(item)
			if err != nil {
				return nil, err
			}
			v[key] = converted
		}
	case []any:
		for i, item := range v {
			converted, err := convertJSONNumbers(item)
			if err != nil {
				return nil, err
			}
			v[i] = converted
		}
	case json.Number:
		if n, err := v.Int64(); err == nil {
			if int64(int(n)) == n {
				return int(n), nil
			}
			return n, nil
		}
		if n, err := strconv.ParseUint(v.String(), 10, 64); err == nil {
			return n, nil
		}
		if !strings.ContainsAny(v.String(), ".eE") {
			return nil, errors.New("integer out of range")
		}
		return v.Float64()
	}
	return value, nil
}

// marshalPayload encodes a typed upstream payload as YAML settings text.
func marshalPayload(payload any) (string, error) {
	data, err := yaml.Marshal(payload)
	if err != nil {
		return "", fmt.Errorf("failed to encode webhook payload YAML: %w", err)
	}
	text := string(data)
	// Distinct typed keys can get the same spelling during encoding. Reject
	// the resulting document before returning settings that cannot be loaded.
	if _, err := parsePayload(text); err != nil {
		return "", fmt.Errorf("failed to encode webhook payload YAML: %w", err)
	}
	return text, nil
}
