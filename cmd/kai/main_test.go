package main

import (
	"encoding/json"
	"runtime/debug"
	"testing"

	"github.com/basebandit/kai"
	"github.com/basebandit/kai/cluster"
	"github.com/mark3labs/mcp-go/server"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// listTools returns the registered tools by name.
func listTools(t *testing.T, opts ...kai.ServerOption) (*kai.Server, map[string]*server.ServerTool) {
	t.Helper()
	s := kai.NewServer(opts...)
	registerAllTools(s, cluster.New())
	return s, s.Tools()
}

func TestReadOnlyRegistersNoMutatingTool(t *testing.T) {
	_, all := listTools(t)
	_, readOnly := listTools(t, kai.WithReadOnly(true))

	require.NotEmpty(t, readOnly)
	assert.Less(t, len(readOnly), len(all))
	for name, tool := range readOnly {
		hint := tool.Tool.Annotations.ReadOnlyHint
		assert.True(t, hint != nil && *hint, name)
	}
	assert.Contains(t, readOnly, "list_pods")
	for _, name := range []string{"apply_yaml", "delete_yaml", "drain_node", "load_kubeconfig", "switch_context"} {
		assert.Contains(t, all, name)
		assert.NotContains(t, readOnly, name)
	}
}

func TestToolFilters(t *testing.T) {
	s, got := listTools(t, kai.WithEnabledTools("list_pods", "get_pod"), kai.WithDisabledTools("get_pod"))
	assert.Len(t, got, 1)
	assert.Contains(t, got, "list_pods")
	assert.NoError(t, s.CheckToolFilters())

	s, _ = listTools(t, kai.WithDisabledTools("drain_nodes"))
	assert.ErrorContains(t, s.CheckToolFilters(), "drain_nodes")
}

func TestSplitList(t *testing.T) {
	assert.Nil(t, splitList(""))
	assert.Equal(t, []string{"a", "b"}, splitList(" a, ,b,"))
}

func TestBuildVersion(t *testing.T) {
	module := func(version string) *debug.BuildInfo {
		return &debug.BuildInfo{Main: debug.Module{Version: version}}
	}
	assert.Equal(t, "1.2.3", buildVersion("1.2.3", module("v9.9.9")), "a release build sets the version")
	assert.Equal(t, "1.2.3", buildVersion("dev", module("v1.2.3")), "go install records it in the binary")
	assert.Equal(t, "dev", buildVersion("dev", module("(devel)")))
	assert.Equal(t, "dev", buildVersion("dev", nil))
}

// Some model APIs reject a tool with an array parameter that has no items schema.
func TestArrayParametersDeclareItems(t *testing.T) {
	_, all := listTools(t)
	for name, tool := range all {
		for param, schema := range tool.Tool.InputSchema.Properties {
			if property := schema.(map[string]any); property["type"] == "array" {
				assert.Contains(t, property, "items", "%s: %s", name, param)
			}
		}
	}
}

// Every session pays for the tool list in tokens before the first question.
func TestToolListStaysSmall(t *testing.T) {
	const maxBytes = 40_000 // about 10,000 tokens

	_, all := listTools(t)
	size := 0
	for _, tool := range all {
		schema, err := json.Marshal(tool.Tool.InputSchema)
		require.NoError(t, err)
		size += len(tool.Tool.Name) + len(tool.Tool.Description) + len(schema)
	}
	assert.LessOrEqual(t, size, maxBytes, "shorten descriptions before raising the limit")
	t.Logf("tool list: %d bytes", size)
}
