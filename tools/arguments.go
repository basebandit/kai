package tools

import (
	"cmp"
	"context"
	"errors"

	"github.com/basebandit/kai"
	"github.com/mark3labs/mcp-go/mcp"
)

const (
	errMissingName          = "Required parameter 'name' is missing"
	errMissingImage         = "Required parameter 'image' is missing"
	errMissingPod           = "Required parameter 'pod' is missing"
	errMissingPorts         = "Required parameter 'ports' is missing"
	errMissingLabels        = "Parameter 'labels' must be an object"
	errEmptyName            = "Parameter 'name' must be a non-empty string"
	errEmptyImage           = "Parameter 'image' must be a non-empty string"
	errEmptyPod             = "Parameter 'pod' must be a non-empty string"
	errEmptyPorts           = "Parameter 'ports' must be a non-empty array"
	errEmptyLabels          = "Parameter 'labels' must be a non-empty object"
	errNoUpdateParams       = "At least one field to update must be specified"
	errNoNameOrLabelsParams = "Either 'name' or 'labels' parameter must be provided"
)

// toolHandler is an alias, so handlers stay plain functions to the MCP library.
type toolHandler = func(context.Context, mcp.CallToolRequest) (*mcp.CallToolResult, error)

// nameFromRequest returns the "name" argument, which must not be empty.
func nameFromRequest(request mcp.CallToolRequest) (string, error) {
	if request.GetArguments()["name"] == nil {
		return "", errors.New(errMissingName) //nolint:staticcheck // a full sentence for the assistant
	}
	name := request.GetString("name", "")
	if name == "" {
		return "", errors.New(errEmptyName) //nolint:staticcheck // a full sentence for the assistant
	}
	return name, nil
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
