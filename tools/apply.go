package tools

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/basebandit/kai"
	"github.com/basebandit/kai/cluster"
	"github.com/mark3labs/mcp-go/mcp"
)

// RegisterApplyTools registers the apply_yaml tool for applying raw manifests.
func RegisterApplyTools(s kai.ServerInterface, cm kai.ClusterManager) {
	s.AddTool(mcp.NewTool(
		"apply_yaml",
		mcp.WithDescription("Apply one or more Kubernetes resources from a YAML/JSON manifest with server-side apply (like `kubectl apply --server-side -f`). Creates absent resources; on existing ones only the fields in the manifest change. Accepts any kind, including custom resources, and several documents separated by `---`. If some objects fail, the rest are still applied and each outcome is listed."),
		idempotentMutationAnnotation("Apply manifest"),
		mcp.WithString("manifest",
			mcp.Required(),
			mcp.Description("Raw YAML/JSON manifest text."),
		),
		mcp.WithString("namespace",
			mcp.Description("Default namespace for namespaced objects that omit metadata.namespace. Ignored for cluster-scoped kinds."),
		),
		mcp.WithBoolean("force",
			mcp.Description("Take over fields that another manager (such as Helm or a controller) set to a different value. Without it, such a conflict fails and names the owner (default false)."),
		),
	), applyYAMLHandler(cm))
}

func applyYAMLHandler(cm kai.ClusterManager) func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		slog.Debug("tool invoked", slog.String("tool", "apply_yaml"))

		manifest, ok := request.GetArguments()["manifest"].(string)
		if !ok || manifest == "" {
			return mcp.NewToolResultError("Required parameter 'manifest' is missing"), nil
		}

		apply := cluster.Apply{Manifest: manifest}
		if ns, ok := request.GetArguments()["namespace"].(string); ok {
			apply.Namespace = ns
		}

		if force, ok := request.GetArguments()["force"].(bool); ok {
			apply.Force = force
		}

		result, err := apply.Run(ctx, cm)
		if err != nil {
			return mcp.NewToolResultError(fmt.Sprintf("failed to apply manifest: %s", err.Error())), nil
		}
		return mcp.NewToolResultText(result), nil
	}
}
