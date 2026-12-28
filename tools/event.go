package tools

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/basebandit/kai"
	"github.com/basebandit/kai/cluster"
	"github.com/mark3labs/mcp-go/mcp"
)

// RegisterEventTools registers event query tools.
func RegisterEventTools(s kai.ServerInterface, cm kai.ClusterManager) {
	listEventsTool := mcp.NewTool("list_events",
		mcp.WithDescription("List Kubernetes events, optionally filtered by namespace, type or involved object"),
		readOnlyAnnotation("List events"),
		mcp.WithString("namespace",
			mcp.Description(descNamespace),
		),
		mcp.WithBoolean("all_namespaces"),
		mcp.WithString("type",
			mcp.Description("Filter by event type: 'Warning' or 'Normal'"),
		),
		mcp.WithString("involved_object",
			mcp.Description("Filter to events about a specific object by name (e.g. a pod name)"),
		),
		mcp.WithNumber("limit",
			mcp.Description("Number of latest events (default 100)"),
		),
	)
	s.AddTool(listEventsTool, listEventsHandler(cm))
}

func listEventsHandler(cm kai.ClusterManager) toolHandler {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		slog.Debug("tool invoked", slog.String("tool", "list_events"))

		event := cluster.Event{}

		setArg(request, "namespace", &event.Namespace)
		setArg(request, "all_namespaces", &event.AllNamespaces)
		setArg(request, "type", &event.Type)
		setArg(request, "involved_object", &event.InvolvedObject)
		if limit, ok := request.GetArguments()["limit"].(float64); ok {
			event.Limit = int64(limit)
		}

		result, err := event.List(ctx, cm)
		if err != nil {
			slog.Warn("failed to list events", slog.String("error", err.Error()))
			return mcp.NewToolResultError(fmt.Sprintf("Failed to list events: %s", err.Error())), nil
		}

		return mcp.NewToolResultText(result), nil
	}
}
