package kai

import (
	"maps"
	"slices"
	"testing"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestToolFilters(t *testing.T) {
	tests := map[string]struct {
		opts    []ServerOption
		want    []string
		unknown string
	}{
		"none":                   {nil, []string{"delete", "get", "unmarked"}, ""},
		"read-only":              {[]ServerOption{WithReadOnly(true)}, []string{"get"}, ""},
		"enabled":                {[]ServerOption{WithEnabledTools("get", "delete")}, []string{"delete", "get"}, ""},
		"disabled wins":          {[]ServerOption{WithEnabledTools("get", "delete"), WithDisabledTools("delete")}, []string{"get"}, ""},
		"read-only wins":         {[]ServerOption{WithReadOnly(true), WithEnabledTools("delete")}, []string{}, ""},
		"misspelled entry":       {[]ServerOption{WithDisabledTools("delte")}, []string{"delete", "get", "unmarked"}, "delte"},
		"filtered tool is known": {[]ServerOption{WithReadOnly(true), WithDisabledTools("delete")}, []string{"get"}, ""},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			s := NewServer(tt.opts...)
			s.AddTool(mcp.NewTool("get", mcp.WithReadOnlyHintAnnotation(true)), nil)
			s.AddTool(mcp.NewTool("delete", mcp.WithReadOnlyHintAnnotation(false)), nil)
			unmarked := mcp.NewTool("unmarked")
			unmarked.Annotations.ReadOnlyHint = nil
			s.AddTool(unmarked, nil)

			assert.ElementsMatch(t, tt.want, slices.Collect(maps.Keys(s.Tools())))
			if tt.unknown == "" {
				require.NoError(t, s.CheckToolFilters())
			} else {
				require.ErrorContains(t, s.CheckToolFilters(), tt.unknown)
			}
		})
	}
}
