package tools

import (
	"cmp"
	"context"
	"errors"

	"github.com/basebandit/kai"
	"github.com/mark3labs/mcp-go/mcp"
)

const (
	errMissingName          = "required parameter 'name' is missing"
	errMissingImage         = "required parameter 'image' is missing"
	errMissingPod           = "required parameter 'pod' is missing"
	errMissingPorts         = "required parameter 'ports' is missing"
	errMissingLabels        = "parameter 'labels' must be an object"
	errEmptyName            = "parameter 'name' must be a non-empty string"
	errEmptyImage           = "parameter 'image' must be a non-empty string"
	errEmptyPod             = "parameter 'pod' must be a non-empty string"
	errEmptyPorts           = "parameter 'ports' must be a non-empty array"
	errEmptyLabels          = "parameter 'labels' must be a non-empty object"
	errNoUpdateParams       = "at least one field to update must be specified"
	errNoNameOrLabelsParams = "either 'name' or 'labels' parameter must be provided"
)

// toolHandler is an alias, so handlers stay plain functions to the MCP library.
type toolHandler = func(context.Context, mcp.CallToolRequest) (*mcp.CallToolResult, error)

// nameFromRequest returns the "name" argument, which must not be empty.
func nameFromRequest(request mcp.CallToolRequest) (string, error) {
	if request.GetArguments()["name"] == nil {
		return "", errors.New(errMissingName)
	}
	name := request.GetString("name", "")
	if name == "" {
		return "", errors.New(errEmptyName)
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
