package tools

import (
	"cmp"
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/basebandit/kai"
	"github.com/basebandit/kai/cluster"
	"github.com/mark3labs/mcp-go/mcp"
)

type PodFactory interface {
	NewPod(params kai.PodParams) kai.PodOperator
}

type DefaultPodFactory struct{}

func (f *DefaultPodFactory) NewPod(params kai.PodParams) kai.PodOperator {
	return &cluster.Pod{
		Name:             params.Name,
		Image:            params.Image,
		Namespace:        params.Namespace,
		ContainerName:    params.ContainerName,
		ContainerPort:    params.ContainerPort,
		ImagePullPolicy:  params.ImagePullPolicy,
		ImagePullSecrets: params.ImagePullSecrets,
		RestartPolicy:    params.RestartPolicy,
		ServiceAccount:   params.ServiceAccountName,
		Command:          params.Command,
		Args:             params.Args,
		NodeSelector:     params.NodeSelector,
		Labels:           params.Labels,
		Env:              params.Env,
		Page:             params.Page,
	}
}

func RegisterPodTools(s kai.ServerInterface, cm kai.ClusterManager) {
	factory := &DefaultPodFactory{}
	RegisterPodToolsWithFactory(s, cm, factory)
}

func RegisterPodToolsWithFactory(s kai.ServerInterface, cm kai.ClusterManager, factory PodFactory) {
	createPodTool := mcp.NewTool("create_pod",
		mcp.WithDescription("Create a pod"),
		creationAnnotation("Create pod"),
		mcp.WithString("name",
			mcp.Required(),
		),
		mcp.WithString("namespace",
			mcp.Description(descNamespace),
		),
		mcp.WithString("image",
			mcp.Required(),
			mcp.Description("Container image to use for the pod"),
		),
		mcp.WithArray("command",
			mcp.Description(descCommand),
			mcp.WithStringItems(),
		),
		mcp.WithArray("args",
			mcp.WithStringItems(),
		),
		mcp.WithObject("labels"),
		mcp.WithString("container_name",
			mcp.Description("Name of the container (defaults to pod name)"),
		),
		mcp.WithString("container_port",
			mcp.Description(descContainerPort),
		),
		mcp.WithObject("env"),
		mcp.WithArray("image_pull_secrets",
			mcp.WithStringItems(),
		),
		mcp.WithString("image_pull_policy",
			mcp.Description(descPullPolicyValues),
		),
		mcp.WithString("restart_policy",
			mcp.Description("Restart policy for the pod (Always, OnFailure, Never)"),
		),
		mcp.WithObject("node_selector",
			mcp.Description("Node selector as key-value pairs"),
		),
		mcp.WithString("service_account",
			mcp.Description("Service account to use for the pod"),
		),
	)

	s.AddTool(createPodTool, createPodHandler(cm, factory))

	listPodTools := mcp.NewTool("list_pods",
		mcp.WithDescription("List pods"),
		readOnlyAnnotation("List pods"), pagingParams(),
		mcp.WithBoolean("all_namespaces"),
		mcp.WithString("namespace",
			mcp.Description(descNamespace),
		),
		mcp.WithString("label_selector",
			mcp.Description(descLabelSelector),
		),
		mcp.WithString("field_selector",
			mcp.Description("Field selector to filter pods"),
		),
	)

	s.AddTool(listPodTools, listPodsHandler(cm, factory))

	getPodTool := mcp.NewTool("get_pod",
		mcp.WithDescription("Get details of a pod"),
		readOnlyAnnotation("Get pod"),
		mcp.WithString("name",
			mcp.Required(),
		),
		mcp.WithString("namespace",
			mcp.Description(descNamespace),
		),
	)

	s.AddTool(getPodTool, getPodHandler(cm, factory))

	deletePodTool := mcp.NewTool("delete_pod",
		mcp.WithDescription("Delete a pod by name"),
		destructiveAnnotation("Delete pod"),
		mcp.WithString("name",
			mcp.Required(),
		),
		mcp.WithString("namespace",
			mcp.Description(descNamespace),
		),
		mcp.WithBoolean("force",
			mcp.Description("Force deletes the pod if set to true"),
		),
	)

	s.AddTool(deletePodTool, deletePodHandler(cm, factory))

	streamLogsTool := mcp.NewTool("stream_logs",
		mcp.WithDescription("Get the latest logs of a container"),
		readOnlyAnnotation("Stream pod logs"),
		mcp.WithString("pod",
			mcp.Required(),
		),
		mcp.WithString("container",
			mcp.Description("Name of the container (defaults to the first container)"),
		),
		mcp.WithString("namespace",
			mcp.Description(descNamespace),
		),
		mcp.WithNumber("tail",
			mcp.Description("Number of latest lines (default 100)"),
		),
		mcp.WithBoolean("previous",
			mcp.Description("Read the previous instance, for example after a crash"),
		),
		mcp.WithString("since",
			mcp.Description("Only logs newer than this, such as 5m or 3h"),
		),
	)

	s.AddTool(streamLogsTool, streamLogsHandler(cm, factory))
}

func createPodHandler(cm kai.ClusterManager, factory PodFactory) toolHandler {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		slog.Debug("tool invoked", slog.String("tool", "create_pod"))

		params, err := newPodParams(request, cm)
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}

		pod := factory.NewPod(params)
		result, err := pod.Create(ctx, cm)
		if err != nil {
			slog.Warn("failed to create Pod",
				slog.String("name", params.Name),
				slog.String("namespace", params.Namespace),
				slog.String("error", err.Error()),
			)
			return mcp.NewToolResultError(err.Error()), nil
		}

		return mcp.NewToolResultText(result), nil
	}
}

func newPodParams(request mcp.CallToolRequest, cm kai.ClusterManager) (kai.PodParams, error) {
	name, err := nameFromRequest(request)
	if err != nil {
		return kai.PodParams{}, err
	}
	image, err := requiredString(request, "image")
	if err != nil {
		return kai.PodParams{}, err
	}
	namespace := namespaceFromRequest(request, cm)
	port, err := containerPortFromRequest(request)
	if err != nil {
		return kai.PodParams{}, err
	}

	params := kai.PodParams{
		Name:               name,
		Namespace:          namespace,
		Image:              image,
		ContainerName:      cmp.Or(request.GetString("container_name", ""), name),
		ContainerPort:      port,
		RestartPolicy:      "Always",
		ServiceAccountName: request.GetString("service_account", ""),
	}
	setArg(request, "command", &params.Command)
	setArg(request, "args", &params.Args)
	setArg(request, "labels", &params.Labels)
	setArg(request, "env", &params.Env)
	setArg(request, "image_pull_secrets", &params.ImagePullSecrets)
	setArg(request, "node_selector", &params.NodeSelector)
	if err := setImagePullPolicy(request, &params.ImagePullPolicy); err != nil {
		return kai.PodParams{}, err
	}
	setArg(request, "restart_policy", &params.RestartPolicy)
	return params, validateRestartPolicy(params.RestartPolicy)
}

func listPodsHandler(cm kai.ClusterManager, factory PodFactory) toolHandler {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		slog.Debug("tool invoked", slog.String("tool", "list_pods"))

		allNamespaces, _ := request.GetArguments()["all_namespaces"].(bool)

		var namespace string
		if !allNamespaces {
			if namespaceArg, ok := request.GetArguments()["namespace"].(string); ok {
				namespace = namespaceArg
			} else {
				namespace = cm.GetCurrentNamespace()
			}
		}

		labelSelector := request.GetString("label_selector", "")

		fieldSelector := request.GetString("field_selector", "")

		limit := int64(0) // default to unlimited
		if limitArg, ok := request.GetArguments()["limit"].(float64); ok && limitArg > 0 {
			limit = int64(limitArg)
		}

		params := kai.PodParams{
			Namespace: namespace,
			Page:      pageFromRequest(request),
		}
		pod := factory.NewPod(params)

		resultText, err := pod.List(ctx, cm, limit, labelSelector, fieldSelector)
		if err != nil {
			slog.Warn("failed to list Pods",
				slog.Bool("all_namespaces", allNamespaces),
				slog.String("namespace", namespace),
				slog.String("label_selector", labelSelector),
				slog.String("field_selector", fieldSelector),
				slog.String("error", err.Error()),
			)
			return mcp.NewToolResultError(err.Error()), nil
		}

		return mcp.NewToolResultText(resultText), nil
	}
}

func getPodHandler(cm kai.ClusterManager, factory PodFactory) toolHandler {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		slog.Debug("tool invoked", slog.String("tool", "get_pod"))

		name, err := nameFromRequest(request)
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}

		namespace := namespaceFromRequest(request, cm)

		params := kai.PodParams{
			Name:      name,
			Namespace: namespace,
		}

		pod := factory.NewPod(params)

		resultText, err := pod.Get(ctx, cm)
		if err != nil {
			slog.Warn("failed to get Pod",
				slog.String("name", name),
				slog.String("namespace", namespace),
				slog.String("error", err.Error()),
			)
			return mcp.NewToolResultError(err.Error()), nil
		}

		return mcp.NewToolResultText(resultText), nil
	}
}

func deletePodHandler(cm kai.ClusterManager, factory PodFactory) toolHandler {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		slog.Debug("tool invoked", slog.String("tool", "delete_pod"))

		name, err := nameFromRequest(request)
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}

		namespace := namespaceFromRequest(request, cm)

		force, _ := request.GetArguments()["force"].(bool)

		params := kai.PodParams{
			Name:      name,
			Namespace: namespace,
		}

		pod := factory.NewPod(params)

		resultText, err := pod.Delete(ctx, cm, force)
		if err != nil {
			slog.Warn("failed to delete Pod",
				slog.String("name", name),
				slog.String("namespace", namespace),
				slog.Bool("force", force),
				slog.String("error", err.Error()),
			)
			return mcp.NewToolResultError(err.Error()), nil
		}

		return mcp.NewToolResultText(resultText), nil
	}
}

func streamLogsHandler(cm kai.ClusterManager, factory PodFactory) toolHandler {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		slog.Debug("tool invoked", slog.String("tool", "stream_pod_logs"))

		podName, err := requiredString(request, "pod")
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}

		namespace := namespaceFromRequest(request, cm)

		containerName := request.GetString("container", "")

		var tailLines int64 // Default to all lines
		if tailArg, ok := request.GetArguments()["tail"].(float64); ok {
			tailLines = int64(tailArg)
		}

		previous, _ := request.GetArguments()["previous"].(bool)

		var sinceDuration *time.Duration
		if sinceArg, ok := request.GetArguments()["since"].(string); ok && sinceArg != "" {
			duration, err := time.ParseDuration(sinceArg)
			if err != nil {
				return mcp.NewToolResultError(fmt.Sprintf("Failed to parse 'since' parameter: %v", err)), nil
			}
			sinceDuration = &duration
		}

		params := kai.PodParams{
			Name:          podName,
			Namespace:     namespace,
			ContainerName: containerName,
		}

		pod := factory.NewPod(params)

		resultText, err := pod.StreamLogs(ctx, cm, tailLines, previous, sinceDuration)

		if err != nil {
			slog.Warn("failed to stream pod logs",
				slog.String("pod", podName),
				slog.String("namespace", namespace),
				slog.String("container", containerName),
				slog.String("error", err.Error()),
			)
			return mcp.NewToolResultError(err.Error()), nil
		}
		return mcp.NewToolResultText(resultText), nil
	}
}
