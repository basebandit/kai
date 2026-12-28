package tools

import (
	"cmp"
	"context"
	"fmt"

	"github.com/basebandit/kai"
	"github.com/mark3labs/mcp-go/mcp"
)

const (
	errMissingPorts         = "required parameter 'ports' is missing"
	errMissingLabels        = "parameter 'labels' must be an object"
	errEmptyName            = "parameter 'name' must be a non-empty string"
	errEmptyPorts           = "parameter 'ports' must be a non-empty array"
	errEmptyLabels          = "parameter 'labels' must be a non-empty object"
	errNoUpdateParams       = "at least one field to update must be specified"
	errNoNameOrLabelsParams = "either 'name' or 'labels' parameter must be provided"
)

// Descriptions that several tools share.
const (
	descNamespace        = "Defaults to the current namespace"
	descLabelSelector    = "For example 'app=web,env=prod'"
	descUpdateLabels     = "Labels to add or update"
	descCommand          = "Overrides the image entrypoint"
	descContainerPort    = "Container port to expose (format: 'port' or 'port/protocol')"
	descPullPolicyValues = "Always, IfNotPresent or Never"
)

// toolHandler is an alias, so handlers stay plain functions to the MCP library.
type toolHandler = func(context.Context, mcp.CallToolRequest) (*mcp.CallToolResult, error)

// requiredString returns an argument that must be sent and not empty.
func requiredString(request mcp.CallToolRequest, key string) (string, error) {
	if request.GetArguments()[key] == nil {
		return "", fmt.Errorf("required parameter '%s' is missing", key)
	}
	value := request.GetString(key, "")
	if value == "" {
		return "", fmt.Errorf("parameter '%s' must be a non-empty string", key)
	}
	return value, nil
}

func nameFromRequest(request mcp.CallToolRequest) (string, error) {
	return requiredString(request, "name")
}

// setArg copies an optional argument to dst. Without the argument, or with one of
// another type, dst keeps its value.
func setArg[T any](request mcp.CallToolRequest, key string, dst *T) {
	if value, ok := request.GetArguments()[key].(T); ok {
		*dst = value
	}
}

// optionalInt returns nil when the argument is not a number. JSON numbers arrive
// as float64.
func optionalInt[T int32 | int64](request mcp.CallToolRequest, key string) *T {
	value, ok := request.GetArguments()[key].(float64)
	if !ok {
		return nil
	}
	return new(T(value))
}

// optionalStrings returns the strings of an array, and nil without the argument.
func optionalStrings(request mcp.CallToolRequest, key string) []string {
	items, ok := request.GetArguments()[key].([]interface{})
	if !ok {
		return nil
	}
	values := make([]string, 0, len(items))
	for _, item := range items {
		if value, ok := item.(string); ok {
			values = append(values, value)
		}
	}
	return values
}

// namespaceFromRequest falls back to the current namespace.
func namespaceFromRequest(request mcp.CallToolRequest, cm kai.ClusterManager) string {
	current := cm.GetCurrentNamespace()
	return cmp.Or(request.GetString("namespace", ""), current)
}

// listScopeFromRequest leaves the namespace empty when all of them are asked for.
func listScopeFromRequest(request mcp.CallToolRequest, cm kai.ClusterManager) (namespace string, all bool) {
	if all, _ := request.GetArguments()["all_namespaces"].(bool); all {
		return "", true
	}
	if namespace := request.GetString("namespace", ""); namespace != "" {
		return namespace, false
	}
	return cm.GetCurrentNamespace(), false
}
