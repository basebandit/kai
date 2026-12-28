package main

import (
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
