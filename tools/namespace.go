package tools

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/basebandit/kai"
	"github.com/basebandit/kai/cluster"
	"github.com/mark3labs/mcp-go/mcp"
)

func RegisterNamespaceTools(s kai.ServerInterface, cm kai.ClusterManager) {
	createNamespaceTool := mcp.NewTool("create_namespace",
		mcp.WithDescription("Create a new Kubernetes namespace"),
		creationAnnotation("Create namespace"),
		mcp.WithString("name",
			mcp.Required(),
			mcp.Description("Name of the namespace to create"),
		),
		mcp.WithObject("labels",
			mcp.Description("Labels to apply to the namespace"),
		),
		mcp.WithObject("annotations",
			mcp.Description("Annotations to apply to the namespace"),
		),
	)
	s.AddTool(createNamespaceTool, createNamespaceHandler(cm))

	getNamespaceTool := mcp.NewTool("get_namespace",
		mcp.WithDescription("Get detailed information about a specific namespace"),
		readOnlyAnnotation("Get namespace"),
		mcp.WithString("name",
			mcp.Required(),
			mcp.Description("Name of the namespace to get"),
		),
	)
	s.AddTool(getNamespaceTool, getNamespaceHandler(cm))

	listNamespacesTool := mcp.NewTool("list_namespaces",
		mcp.WithDescription("List all namespaces in the cluster"),
		readOnlyAnnotation("List namespaces"), pagingParams(),
		mcp.WithString("label_selector",
			mcp.Description("Label selector to filter namespaces (e.g., 'env=prod,tier=backend')"),
		),
	)
	s.AddTool(listNamespacesTool, listNamespacesHandler(cm))

	deleteNamespaceTool := mcp.NewTool("delete_namespace",
		mcp.WithDescription("Delete a namespace or namespaces matching label selector"),
		destructiveAnnotation("Delete namespace"),
		mcp.WithString("name",
			mcp.Description("Name of the namespace to delete"),
		),
		mcp.WithObject("labels",
			mcp.Description("Label selector to delete multiple namespaces"),
		),
	)
	s.AddTool(deleteNamespaceTool, deleteNamespaceHandler(cm))

	updateNamespaceTool := mcp.NewTool("update_namespace",
		mcp.WithDescription("Update an existing namespace"),
		idempotentMutationAnnotation("Update namespace"),
		mcp.WithString("name",
			mcp.Required(),
			mcp.Description("Name of the namespace to update"),
		),
		mcp.WithObject("labels",
			mcp.Description("Labels to add or update"),
		),
		mcp.WithObject("annotations",
			mcp.Description("Annotations to add or update"),
		),
	)
	s.AddTool(updateNamespaceTool, updateNamespaceHandler(cm))
}

func createNamespaceHandler(cm kai.ClusterManager) func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		slog.Debug("tool invoked", slog.String("tool", "create_namespace"))

		nameArg, ok := request.GetArguments()["name"]
		if !ok || nameArg == nil {
			return mcp.NewToolResultError(errMissingName), nil
		}

		name, ok := nameArg.(string)
		if !ok || name == "" {
			return mcp.NewToolResultError(errEmptyName), nil
		}

		namespace := cluster.Namespace{
			Name: name,
		}

		if labelsArg, ok := request.GetArguments()["labels"].(map[string]interface{}); ok {
			namespace.Labels = labelsArg
		}

		if annotationsArg, ok := request.GetArguments()["annotations"].(map[string]interface{}); ok {
			namespace.Annotations = annotationsArg
		}

		result, err := namespace.Create(ctx, cm)
		if err != nil {
			slog.Warn("failed to create namespace",
				slog.String("name", name),
				slog.String("error", err.Error()),
			)
			return mcp.NewToolResultError(fmt.Sprintf("Failed to create namespace: %s", err.Error())), nil
		}

		return mcp.NewToolResultText(result), nil
	}
}

func getNamespaceHandler(cm kai.ClusterManager) func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		slog.Debug("tool invoked", slog.String("tool", "get_namespace"))

		nameArg, ok := request.GetArguments()["name"]
		if !ok || nameArg == nil {
			return mcp.NewToolResultError(errMissingName), nil
		}

		name, ok := nameArg.(string)
		if !ok || name == "" {
			return mcp.NewToolResultError(errEmptyName), nil
		}

		namespace := cluster.Namespace{
			Name: name,
		}

		result, err := namespace.Get(ctx, cm)
		if err != nil {
			slog.Warn("failed to get namespace",
				slog.String("name", name),
				slog.String("error", err.Error()),
			)
			return mcp.NewToolResultError(fmt.Sprintf("Failed to get namespace: %s", err.Error())), nil
		}

		return mcp.NewToolResultText(result), nil
	}
}

func listNamespacesHandler(cm kai.ClusterManager) func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		slog.Debug("tool invoked", slog.String("tool", "list_namespaces"))

		labelSelector := ""
		if selectorArg, ok := request.GetArguments()["label_selector"].(string); ok {
			labelSelector = selectorArg
		}

		namespace := cluster.Namespace{Page: pageFromRequest(request)}

		result, err := namespace.List(ctx, cm, labelSelector)
		if err != nil {
			slog.Warn("failed to list namespaces",
				slog.String("label_selector", labelSelector),
				slog.String("error", err.Error()),
			)
			return mcp.NewToolResultError(fmt.Sprintf("Failed to list namespaces: %s", err.Error())), nil
		}

		return mcp.NewToolResultText(result), nil
	}
}

func deleteNamespaceHandler(cm kai.ClusterManager) func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		slog.Debug("tool invoked", slog.String("tool", "delete_namespace"))

		namespace := cluster.Namespace{Page: pageFromRequest(request)}

		if nameArg, ok := request.GetArguments()["name"].(string); ok && nameArg != "" {
			namespace.Name = nameArg
		}

		if labelsArg, ok := request.GetArguments()["labels"].(map[string]interface{}); ok {
			namespace.Labels = labelsArg
		}

		if namespace.Name == "" && len(namespace.Labels) == 0 {
			return mcp.NewToolResultError("Either namespace name or label selector must be provided"), nil
		}

		result, err := namespace.Delete(ctx, cm)
		if err != nil {
			slog.Warn("failed to delete namespace",
				slog.String("name", namespace.Name),
				slog.String("error", err.Error()),
			)
			return mcp.NewToolResultError(fmt.Sprintf("Failed to delete namespace: %s", err.Error())), nil
		}

		return mcp.NewToolResultText(result), nil
	}
}

func updateNamespaceHandler(cm kai.ClusterManager) func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		nameArg, ok := request.GetArguments()["name"]
		if !ok || nameArg == nil {
			return mcp.NewToolResultError(errMissingName), nil
		}

		name, ok := nameArg.(string)
		if !ok || name == "" {
			return mcp.NewToolResultError(errEmptyName), nil
		}

		namespace := cluster.Namespace{
			Name: name,
		}

		if labelsArg, ok := request.GetArguments()["labels"].(map[string]interface{}); ok {
			namespace.Labels = labelsArg
		}

		if annotationsArg, ok := request.GetArguments()["annotations"].(map[string]interface{}); ok {
			namespace.Annotations = annotationsArg
		}

		result, err := namespace.Update(ctx, cm)
		if err != nil {
			return mcp.NewToolResultError(fmt.Sprintf("Failed to update namespace: %s", err.Error())), nil
		}

		return mcp.NewToolResultText(result), nil
	}
}
