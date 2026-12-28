package cluster

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"

	corev1 "k8s.io/api/core/v1"
)

// Assistants often send 8080 where Kubernetes wants "8080", so these helpers
// convert such values instead of dropping them.

// toString writes anything but a string as JSON: fmt would turn 1000000 into 1e+06.
func toString(value interface{}) string {
	switch v := value.(type) {
	case nil:
		return ""
	case string:
		return v
	}
	text, err := json.Marshal(value)
	if err != nil {
		return fmt.Sprint(value)
	}
	return string(text)
}

func convertToStringMap(input map[string]interface{}) map[string]string {
	if input == nil {
		return nil
	}
	result := make(map[string]string, len(input))
	for k, v := range input {
		result[k] = toString(v)
	}
	return result
}

func convertToStringSlice(input []interface{}) []string {
	if input == nil {
		return nil
	}
	result := make([]string, 0, len(input))
	for _, v := range input {
		result = append(result, toString(v))
	}
	return result
}

func convertToEnvVars(input map[string]interface{}) []corev1.EnvVar {
	if input == nil {
		return nil
	}
	result := make([]corev1.EnvVar, 0, len(input))
	for _, name := range slices.Sorted(maps.Keys(input)) {
		result = append(result, corev1.EnvVar{Name: name, Value: toString(input[name])})
	}
	return result
}

// convertToLocalObjectReferences skips entries that cannot be a Secret's name.
func convertToLocalObjectReferences(input []interface{}) []corev1.LocalObjectReference {
	if input == nil {
		return nil
	}
	result := make([]corev1.LocalObjectReference, 0, len(input))
	for _, v := range input {
		if name, ok := v.(string); ok && name != "" {
			result = append(result, corev1.LocalObjectReference{Name: name})
		}
	}
	return result
}
