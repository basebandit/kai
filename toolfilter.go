package kai

import (
	"fmt"
	"slices"
	"strings"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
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

// CheckToolFilters reports names in the enabled and disabled lists that match
// no tool. Call it once every tool has been added: a misspelled entry in the
// disabled list would otherwise leave that tool available.
func (s *Server) CheckToolFilters() error {
	var unknown []string
	for _, name := range slices.Concat(s.cfg.enabledTools, s.cfg.disabledTools) {
		if !slices.Contains(s.knownTools, name) {
			unknown = append(unknown, name)
		}
	}
	if len(unknown) > 0 {
		return fmt.Errorf("unknown tools in enable/disable list: %s", strings.Join(unknown, ", "))
	}
	return nil
}

// Tools returns the registered tools by name.
func (s *Server) Tools() map[string]*server.ServerTool {
	return s.mcpServer.ListTools()
}
