package tools

import (
	"testing"

	"github.com/basebandit/kai"
	"github.com/basebandit/kai/cluster"
	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// toolRecorder keeps the registered handlers by tool name.
type toolRecorder struct {
	kai.ServerInterface
	handlers map[string]server.ToolHandlerFunc
}

func (r toolRecorder) AddTool(tool mcp.Tool, handler server.ToolHandlerFunc) {
	r.handlers[tool.Name] = handler
}

func allTools(cm *cluster.Manager) map[string]server.ToolHandlerFunc {
	r := toolRecorder{handlers: map[string]server.ToolHandlerFunc{}}
	for _, register := range []func(kai.ServerInterface, kai.ClusterManager){
		RegisterApplyTools, RegisterConfigMapTools, RegisterContextTools, RegisterCronJobTools,
		RegisterCustomResourceTools, RegisterDeleteTools, RegisterDeploymentTools, RegisterEventTools,
		RegisterHealthTools, RegisterIngressTools, RegisterJobTools, RegisterNamespaceTools,
		RegisterNodeTools, RegisterPodTools, RegisterRBACTools, RegisterSecretTools,
		RegisterServiceTools, RegisterStorageTools,
	} {
		register(r, cm)
	}
	return r.handlers
}

// A client can only tell a failed call from a successful one by isError, so
// every tool has to set it. Without a cluster, every call fails.
func TestEveryToolReportsFailure(t *testing.T) {
	cm := cluster.New()
	valid := map[string]any{
		"name": "x", "namespace": "default", "manifest": "apiVersion: v1\nkind: ConfigMap\nmetadata: {name: x}",
		"image": "nginx", "schedule": "* * * * *", "pod": "x", "container": "x", "type": "ClusterIP",
		"replicas": 1.0, "data": map[string]any{"k": "v"}, "labels": map[string]any{"k": "v"},
		"ports":    []any{map[string]any{"port": 80.0}},
		"selector": map[string]any{"k": "v"}, "storage": "1Gi", "access_modes": []any{"ReadWriteOnce"},
		"rules": []any{map[string]any{"host": "h", "paths": []any{
			map[string]any{"path": "/", "service_name": "x", "service_port": 80.0},
		}}},
		"group": "example.com", "version": "v1", "resource": "widgets", "kind": "Widget",
		"path": "/does/not/exist", "context": "x", "old_name": "x", "new_name": "y",
	}
	// These describe Kai's own state, which exists without a cluster.
	local := map[string]bool{
		"list_contexts": true, "get_current_context": true, "set_namespace": true, "get_current_namespace": true,
	}

	for name, handler := range allTools(cm) {
		for kind, args := range map[string]map[string]any{"valid": valid, "empty": {}} {
			t.Run(name+"/"+kind, func(t *testing.T) {
				req := mcp.CallToolRequest{}
				req.Params.Name = name
				req.Params.Arguments = args
				result, err := handler(t.Context(), req)
				require.NoError(t, err, "a Go error means the server is broken")
				require.NotNil(t, result)
				if local[name] {
					return
				}
				assert.True(t, result.IsError, "%v", result.Content)
			})
		}
	}
}
