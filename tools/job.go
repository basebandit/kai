package tools

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/basebandit/kai"
	"github.com/basebandit/kai/cluster"
	"github.com/mark3labs/mcp-go/mcp"
)

// JobFactory is an interface for creating Job operators.
type JobFactory interface {
	NewJob(params kai.JobParams) kai.JobOperator
}

// DefaultJobFactory implements the JobFactory interface.
type DefaultJobFactory struct{}

// NewDefaultJobFactory creates a new DefaultJobFactory.
func NewDefaultJobFactory() *DefaultJobFactory {
	return &DefaultJobFactory{}
}

// NewJob creates a new Job operator.
func (f *DefaultJobFactory) NewJob(params kai.JobParams) kai.JobOperator {
	return &cluster.Job{
		Name:             params.Name,
		Namespace:        params.Namespace,
		Image:            params.Image,
		Command:          params.Command,
		Args:             params.Args,
		RestartPolicy:    params.RestartPolicy,
		BackoffLimit:     params.BackoffLimit,
		Completions:      params.Completions,
		Parallelism:      params.Parallelism,
		Labels:           params.Labels,
		Env:              params.Env,
		ImagePullPolicy:  params.ImagePullPolicy,
		ImagePullSecrets: params.ImagePullSecrets,
		Page:             params.Page,
	}
}

// RegisterJobTools registers all Job-related tools with the server.
func RegisterJobTools(s kai.ServerInterface, cm kai.ClusterManager) {
	factory := NewDefaultJobFactory()
	RegisterJobToolsWithFactory(s, cm, factory)
}

// RegisterJobToolsWithFactory registers all Job-related tools using the provided factory.
func RegisterJobToolsWithFactory(s kai.ServerInterface, cm kai.ClusterManager, factory JobFactory) {
	createJobTool := mcp.NewTool("create_job",
		mcp.WithDescription("Create a Job"),
		creationAnnotation("Create job"),
		mcp.WithString("name",
			mcp.Required(),
		),
		mcp.WithString("namespace",
			mcp.Description(descNamespace),
		),
		mcp.WithString("image",
			mcp.Required(),
			mcp.Description("Container image to run"),
		),
		mcp.WithArray("command",
			mcp.Description(descCommand),
			mcp.WithStringItems(),
		),
		mcp.WithArray("args",
			mcp.WithStringItems(),
		),
		mcp.WithString("restart_policy",
			mcp.Description("Restart policy for the pod (OnFailure, Never)"),
		),
		mcp.WithNumber("backoff_limit",
			mcp.Description("Number of retries before marking the Job as failed"),
		),
		mcp.WithNumber("completions",
			mcp.Description("Number of successful pod completions needed"),
		),
		mcp.WithNumber("parallelism",
			mcp.Description("Maximum number of pods running in parallel"),
		),
		mcp.WithObject("labels"),
		mcp.WithObject("env"),
		mcp.WithString("image_pull_policy",
			mcp.Description(descImagePullPolicy),
		),
		mcp.WithArray("image_pull_secrets",
			mcp.WithStringItems(),
		),
	)
	s.AddTool(createJobTool, createJobHandler(cm, factory))

	getJobTool := mcp.NewTool("get_job",
		mcp.WithDescription("Get details of a Job"),
		readOnlyAnnotation("Get job"),
		mcp.WithString("name",
			mcp.Required(),
		),
		mcp.WithString("namespace",
			mcp.Description(descNamespace),
		),
	)
	s.AddTool(getJobTool, getJobHandler(cm, factory))

	listJobsTool := mcp.NewTool("list_jobs",
		mcp.WithDescription("List Jobs"),
		readOnlyAnnotation("List jobs"), pagingParams(),
		mcp.WithBoolean("all_namespaces"),
		mcp.WithString("namespace",
			mcp.Description(descNamespace),
		),
		mcp.WithString("label_selector",
			mcp.Description(descLabelSelector),
		),
	)
	s.AddTool(listJobsTool, listJobsHandler(cm, factory))

	deleteJobTool := mcp.NewTool("delete_job",
		mcp.WithDescription("Delete a Job"),
		destructiveAnnotation("Delete job"),
		mcp.WithString("name",
			mcp.Required(),
		),
		mcp.WithString("namespace",
			mcp.Description(descNamespace),
		),
	)
	s.AddTool(deleteJobTool, deleteJobHandler(cm, factory))

	updateJobTool := mcp.NewTool("update_job",
		mcp.WithDescription("Update an existing Job (limited to mutable fields like labels and parallelism)"),
		idempotentMutationAnnotation("Update job"),
		mcp.WithString("name",
			mcp.Required(),
		),
		mcp.WithString("namespace",
			mcp.Description(descNamespace),
		),
		mcp.WithObject("labels",
			mcp.Description(descUpdateLabels),
		),
		mcp.WithNumber("parallelism",
			mcp.Description("Number of pods to run in parallel"),
		),
	)
	s.AddTool(updateJobTool, updateJobHandler(cm, factory))
}

func createJobHandler(cm kai.ClusterManager, factory JobFactory) toolHandler {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		slog.Debug("tool invoked", slog.String("tool", "create_job"))

		name, err := nameFromRequest(request)
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}

		image, err := requiredString(request, "image")
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}

		namespace := namespaceFromRequest(request, cm)

		params := kai.JobParams{
			Name:      name,
			Namespace: namespace,
			Image:     image,
		}

		setArg(request, "command", &params.Command)
		setArg(request, "args", &params.Args)
		setArg(request, "restart_policy", &params.RestartPolicy)
		params.BackoffLimit = optionalInt[int32](request, "backoff_limit")
		params.Completions = optionalInt[int32](request, "completions")
		params.Parallelism = optionalInt[int32](request, "parallelism")
		setArg(request, "labels", &params.Labels)
		setArg(request, "env", &params.Env)
		setArg(request, "image_pull_policy", &params.ImagePullPolicy)
		setArg(request, "image_pull_secrets", &params.ImagePullSecrets)

		job := factory.NewJob(params)
		result, err := job.Create(ctx, cm)
		if err != nil {
			slog.Warn("failed to create Job",
				slog.String("name", name),
				slog.String("namespace", namespace),
				slog.String("error", err.Error()),
			)
			return mcp.NewToolResultError(fmt.Sprintf("Failed to create Job: %s", err.Error())), nil
		}

		return mcp.NewToolResultText(result), nil
	}
}

func getJobHandler(cm kai.ClusterManager, factory JobFactory) toolHandler {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		slog.Debug("tool invoked", slog.String("tool", "get_job"))

		name, err := nameFromRequest(request)
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}

		namespace := namespaceFromRequest(request, cm)

		params := kai.JobParams{
			Name:      name,
			Namespace: namespace,
		}

		job := factory.NewJob(params)
		result, err := job.Get(ctx, cm)
		if err != nil {
			slog.Warn("failed to get Job",
				slog.String("name", name),
				slog.String("namespace", namespace),
				slog.String("error", err.Error()),
			)
			return mcp.NewToolResultError(fmt.Sprintf("Failed to get Job: %s", err.Error())), nil
		}

		return mcp.NewToolResultText(result), nil
	}
}

func listJobsHandler(cm kai.ClusterManager, factory JobFactory) toolHandler {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		slog.Debug("tool invoked", slog.String("tool", "list_jobs"))

		namespace, allNamespaces := listScopeFromRequest(request, cm)

		labelSelector := request.GetString("label_selector", "")

		params := kai.JobParams{
			Namespace: namespace,
			Page:      pageFromRequest(request),
		}

		job := factory.NewJob(params)
		result, err := job.List(ctx, cm, allNamespaces, labelSelector)
		if err != nil {
			slog.Warn("failed to list Jobs",
				slog.Bool("all_namespaces", allNamespaces),
				slog.String("namespace", namespace),
				slog.String("label_selector", labelSelector),
				slog.String("error", err.Error()),
			)
			return mcp.NewToolResultError(fmt.Sprintf("Failed to list Jobs: %s", err.Error())), nil
		}

		return mcp.NewToolResultText(result), nil
	}
}

func deleteJobHandler(cm kai.ClusterManager, factory JobFactory) toolHandler {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		slog.Debug("tool invoked", slog.String("tool", "delete_job"))

		name, err := nameFromRequest(request)
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}

		namespace := namespaceFromRequest(request, cm)

		params := kai.JobParams{
			Name:      name,
			Namespace: namespace,
		}

		job := factory.NewJob(params)
		result, err := job.Delete(ctx, cm)
		if err != nil {
			slog.Warn("failed to delete Job",
				slog.String("name", name),
				slog.String("namespace", namespace),
				slog.String("error", err.Error()),
			)
			return mcp.NewToolResultError(fmt.Sprintf("Failed to delete Job: %s", err.Error())), nil
		}

		return mcp.NewToolResultText(result), nil
	}
}

func updateJobHandler(cm kai.ClusterManager, factory JobFactory) toolHandler {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		name, err := nameFromRequest(request)
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}

		namespace := namespaceFromRequest(request, cm)

		params := kai.JobParams{
			Name:      name,
			Namespace: namespace,
		}

		setArg(request, "labels", &params.Labels)
		params.Parallelism = optionalInt[int32](request, "parallelism")

		job := factory.NewJob(params)
		result, err := job.Update(ctx, cm)
		if err != nil {
			return mcp.NewToolResultError(fmt.Sprintf("Failed to update Job: %s", err.Error())), nil
		}

		return mcp.NewToolResultText(result), nil
	}
}
