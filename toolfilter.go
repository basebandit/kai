package kai

import (
	"slices"

	"github.com/mark3labs/mcp-go/mcp"
)

// WithReadOnly registers only tools annotated as read-only.
func WithReadOnly(readOnly bool) ServerOption {
	return func(c *serverConfig) {
		c.readOnly = readOnly
	}
}

// WithEnabledTools registers only the named tools. An empty list enables all.
func WithEnabledTools(names ...string) ServerOption {
	return func(c *serverConfig) {
		c.enabledTools = names
	}
}

// WithDisabledTools never registers the named tools. It wins over
// WithEnabledTools.
func WithDisabledTools(names ...string) ServerOption {
	return func(c *serverConfig) {
		c.disabledTools = names
	}
}

func (c *serverConfig) allowsTool(tool mcp.Tool) bool {
	if c.readOnly && (tool.Annotations.ReadOnlyHint == nil || !*tool.Annotations.ReadOnlyHint) {
		return false
	}
	if slices.Contains(c.disabledTools, tool.Name) {
		return false
	}
	return len(c.enabledTools) == 0 || slices.Contains(c.enabledTools, tool.Name)
}
