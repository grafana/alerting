package v0mimir1

import (
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strconv"
)

// normalizeJSONDetailNumbers converts numbers from stored settings to native
// scalars for templating and export. It mutates the freshly decoded maps and slices.
func normalizeJSONDetailNumbers(value any) any {
	switch v := value.(type) {
	case map[string]any:
		for key, item := range v {
			v[key] = normalizeJSONDetailNumbers(item)
		}
	case []any:
		for i, item := range v {
			v[i] = normalizeJSONDetailNumbers(item)
		}
	case json.Number:
		if n, err := v.Int64(); err == nil {
			return n
		}
		if n, err := strconv.ParseUint(v.String(), 10, 64); err == nil {
			return n
		}
		if n, err := v.Float64(); err == nil {
			return n
		}
		return v.String()
	}
	return value
}

// NormalizeYAMLDetails converts nested YAML maps with string keys to JSON objects.
// On error it returns the original map. It does not modify its input.
func NormalizeYAMLDetails(details map[string]any) (map[string]any, error) {
	value, _, err := normalizeYAMLDetail(details)
	if err != nil {
		return details, err
	}
	return value.(map[string]any), nil
}

// normalizeYAMLDetail recursively converts YAML map[any]any values to
// JSON-compatible map[string]any values and rejects non-string keys.
// The changed flag lets callers reuse unchanged maps and slices and copy
// only containers that need updates, without modifying the input.
func normalizeYAMLDetail(value any) (any, bool, error) {
	switch v := value.(type) {
	case map[string]any:
		var result map[string]any
		for k, item := range v {
			normalized, changed, err := normalizeYAMLDetail(item)
			if err != nil {
				return nil, false, err
			}
			if changed {
				if result == nil {
					result = maps.Clone(v)
				}
				result[k] = normalized
			}
		}
		if result != nil {
			return result, true, nil
		}
	case map[any]any:
		if v == nil {
			return map[string]any(nil), true, nil
		}
		result := make(map[string]any, len(v))
		for k, item := range v {
			key, ok := k.(string)
			if !ok {
				return nil, false, errors.New("details object keys must be strings; quote keys that YAML resolves as other types")
			}
			normalized, _, err := normalizeYAMLDetail(item)
			if err != nil {
				return nil, false, err
			}
			result[key] = normalized
		}
		return result, true, nil
	case []any:
		var result []any
		for i, item := range v {
			normalized, changed, err := normalizeYAMLDetail(item)
			if err != nil {
				return nil, false, err
			}
			if changed {
				if result == nil {
					result = slices.Clone(v)
				}
				result[i] = normalized
			}
		}
		if result != nil {
			return result, true, nil
		}
	}
	return value, false, nil
}
