package tools

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/basebandit/kai"
	"github.com/basebandit/kai/cluster"
	"github.com/mark3labs/mcp-go/mcp"
)

// CronJobFactory is an interface for creating CronJob operators.
type CronJobFactory interface {
	NewCronJob(params kai.CronJobParams) kai.CronJobOperator
}

// DefaultCronJobFactory implements the CronJobFactory interface.
type DefaultCronJobFactory struct{}

// NewDefaultCronJobFactory creates a new DefaultCronJobFactory.
func NewDefaultCronJobFactory() *DefaultCronJobFactory {
	return &DefaultCronJobFactory{}
}

// NewCronJob creates a new CronJob operator.
func (f *DefaultCronJobFactory) NewCronJob(params kai.CronJobParams) kai.CronJobOperator {
	return &cluster.CronJob{
		Name:                       params.Name,
		Namespace:                  params.Namespace,
		Schedule:                   params.Schedule,
		Image:                      params.Image,
		Command:                    params.Command,
		Args:                       params.Args,
		RestartPolicy:              params.RestartPolicy,
		ConcurrencyPolicy:          params.ConcurrencyPolicy,
		Suspend:                    params.Suspend,
		SuccessfulJobsHistoryLimit: params.SuccessfulJobsHistoryLimit,
		FailedJobsHistoryLimit:     params.FailedJobsHistoryLimit,
		StartingDeadlineSeconds:    params.StartingDeadlineSeconds,
		BackoffLimit:               params.BackoffLimit,
		Labels:                     params.Labels,
		Env:                        params.Env,
		ImagePullPolicy:            params.ImagePullPolicy,
		ImagePullSecrets:           params.ImagePullSecrets,
		Page:                       params.Page,
	}
}

// RegisterCronJobTools registers all CronJob-related tools with the server.
func RegisterCronJobTools(s kai.ServerInterface, cm kai.ClusterManager) {
	factory := NewDefaultCronJobFactory()
	RegisterCronJobToolsWithFactory(s, cm, factory)
}

// RegisterCronJobToolsWithFactory registers all CronJob-related tools using the provided factory.
func RegisterCronJobToolsWithFactory(s kai.ServerInterface, cm kai.ClusterManager, factory CronJobFactory) {
	createCronJobTool := mcp.NewTool("create_cronjob",
		mcp.WithDescription("Create a CronJob"),
		creationAnnotation("Create cronjob"),
		mcp.WithString("name",
			mcp.Required(),
		),
		mcp.WithString("namespace",
			mcp.Description(descNamespace),
		),
		mcp.WithString("schedule",
			mcp.Required(),
			mcp.Description("Cron schedule expression (e.g., '*/5 * * * *' for every 5 minutes)"),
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
		mcp.WithString("concurrency_policy",
			mcp.Description("How to treat concurrent executions: Allow, Forbid, or Replace"),
		),
		mcp.WithBoolean("suspend",
			mcp.Description("Whether the CronJob is suspended"),
		),
		mcp.WithNumber("successful_jobs_history_limit",
			mcp.Description("Number of successful finished jobs to retain"),
		),
		mcp.WithNumber("failed_jobs_history_limit",
			mcp.Description("Number of failed finished jobs to retain"),
		),
		mcp.WithNumber("starting_deadline_seconds",
			mcp.Description("Deadline in seconds for starting the job if it misses scheduled time"),
		),
		mcp.WithNumber("backoff_limit",
			mcp.Description("Number of retries before marking the Job as failed"),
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
	s.AddTool(createCronJobTool, createCronJobHandler(cm, factory))

	getCronJobTool := mcp.NewTool("get_cronjob",
		mcp.WithDescription("Get details of a CronJob"),
		readOnlyAnnotation("Get cronjob"),
		mcp.WithString("name",
			mcp.Required(),
		),
		mcp.WithString("namespace",
			mcp.Description(descNamespace),
		),
	)
	s.AddTool(getCronJobTool, getCronJobHandler(cm, factory))

	listCronJobsTool := mcp.NewTool("list_cronjobs",
		mcp.WithDescription("List CronJobs"),
		readOnlyAnnotation("List cronjobs"), pagingParams(),
		mcp.WithBoolean("all_namespaces"),
		mcp.WithString("namespace",
			mcp.Description(descNamespace),
		),
		mcp.WithString("label_selector",
			mcp.Description(descLabelSelector),
		),
	)
	s.AddTool(listCronJobsTool, listCronJobsHandler(cm, factory))

	deleteCronJobTool := mcp.NewTool("delete_cronjob",
		mcp.WithDescription("Delete a CronJob"),
		destructiveAnnotation("Delete cronjob"),
		mcp.WithString("name",
			mcp.Required(),
		),
		mcp.WithString("namespace",
			mcp.Description(descNamespace),
		),
	)
	s.AddTool(deleteCronJobTool, deleteCronJobHandler(cm, factory))

	updateCronJobTool := mcp.NewTool("update_cronjob",
		mcp.WithDescription("Update an existing CronJob"),
		idempotentMutationAnnotation("Update cronjob"),
		mcp.WithString("name",
			mcp.Required(),
		),
		mcp.WithString("namespace",
			mcp.Description(descNamespace),
		),
		mcp.WithString("schedule",
			mcp.Description("Cron schedule expression (e.g., '*/5 * * * *')"),
		),
		mcp.WithObject("labels",
			mcp.Description(descUpdateLabels),
		),
		mcp.WithString("concurrency_policy",
			mcp.Description("Concurrency policy (Allow, Forbid, Replace)"),
		),
		mcp.WithNumber("successful_jobs_history_limit",
			mcp.Description("Number of successful jobs to retain"),
		),
		mcp.WithNumber("failed_jobs_history_limit",
			mcp.Description("Number of failed jobs to retain"),
		),
	)
	s.AddTool(updateCronJobTool, updateCronJobHandler(cm, factory))

	suspendCronJobTool := mcp.NewTool("suspend_cronjob",
		mcp.WithDescription("Suspend a CronJob to prevent it from creating new jobs"),
		idempotentMutationAnnotation("Suspend cronjob"),
		mcp.WithString("name",
			mcp.Required(),
		),
		mcp.WithString("namespace",
			mcp.Description(descNamespace),
		),
	)
	s.AddTool(suspendCronJobTool, suspendCronJobHandler(cm, factory))

	resumeCronJobTool := mcp.NewTool("resume_cronjob",
		mcp.WithDescription("Resume a suspended CronJob"),
		idempotentMutationAnnotation("Resume cronjob"),
		mcp.WithString("name",
			mcp.Required(),
		),
		mcp.WithString("namespace",
			mcp.Description(descNamespace),
		),
	)
	s.AddTool(resumeCronJobTool, resumeCronJobHandler(cm, factory))
}

func createCronJobHandler(cm kai.ClusterManager, factory CronJobFactory) toolHandler {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		slog.Debug("tool invoked", slog.String("tool", "create_cronjob"))

		name, err := nameFromRequest(request)
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}

		scheduleArg, ok := request.GetArguments()["schedule"]
		if !ok || scheduleArg == nil {
			return mcp.NewToolResultError("schedule is required"), nil
		}

		schedule, ok := scheduleArg.(string)
		if !ok || schedule == "" {
			return mcp.NewToolResultError("schedule cannot be empty"), nil
		}

		image, err := requiredString(request, "image")
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}

		namespace := namespaceFromRequest(request, cm)

		params := kai.CronJobParams{
			Name:      name,
			Namespace: namespace,
			Schedule:  schedule,
			Image:     image,
		}

		setArg(request, "command", &params.Command)
		setArg(request, "args", &params.Args)
		setArg(request, "restart_policy", &params.RestartPolicy)
		setArg(request, "concurrency_policy", &params.ConcurrencyPolicy)

		if suspendArg, ok := request.GetArguments()["suspend"].(bool); ok {
			params.Suspend = &suspendArg
		}

		params.SuccessfulJobsHistoryLimit = optionalInt[int32](request, "successful_jobs_history_limit")
		params.FailedJobsHistoryLimit = optionalInt[int32](request, "failed_jobs_history_limit")
		params.StartingDeadlineSeconds = optionalInt[int64](request, "starting_deadline_seconds")
		params.BackoffLimit = optionalInt[int32](request, "backoff_limit")
		setArg(request, "labels", &params.Labels)
		setArg(request, "env", &params.Env)
		setArg(request, "image_pull_policy", &params.ImagePullPolicy)
		setArg(request, "image_pull_secrets", &params.ImagePullSecrets)

		cronJob := factory.NewCronJob(params)
		result, err := cronJob.Create(ctx, cm)
		if err != nil {
			slog.Warn("failed to create CronJob",
				slog.String("name", name),
				slog.String("namespace", namespace),
				slog.String("error", err.Error()),
			)
			return mcp.NewToolResultError(fmt.Sprintf("Failed to create CronJob: %s", err.Error())), nil
		}

		return mcp.NewToolResultText(result), nil
	}
}

func getCronJobHandler(cm kai.ClusterManager, factory CronJobFactory) toolHandler {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		slog.Debug("tool invoked", slog.String("tool", "get_cronjob"))

		name, err := nameFromRequest(request)
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}

		namespace := namespaceFromRequest(request, cm)

		params := kai.CronJobParams{
			Name:      name,
			Namespace: namespace,
		}

		cronJob := factory.NewCronJob(params)
		result, err := cronJob.Get(ctx, cm)
		if err != nil {
			slog.Warn("failed to get CronJob",
				slog.String("name", name),
				slog.String("namespace", namespace),
				slog.String("error", err.Error()),
			)
			return mcp.NewToolResultError(fmt.Sprintf("Failed to get CronJob: %s", err.Error())), nil
		}

		return mcp.NewToolResultText(result), nil
	}
}

func listCronJobsHandler(cm kai.ClusterManager, factory CronJobFactory) toolHandler {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		slog.Debug("tool invoked", slog.String("tool", "list_cronjobs"))

		namespace, allNamespaces := listScopeFromRequest(request, cm)

		labelSelector := request.GetString("label_selector", "")

		params := kai.CronJobParams{
			Namespace: namespace,
			Page:      pageFromRequest(request),
		}

		cronJob := factory.NewCronJob(params)
		result, err := cronJob.List(ctx, cm, allNamespaces, labelSelector)
		if err != nil {
			slog.Warn("failed to list CronJobs",
				slog.Bool("all_namespaces", allNamespaces),
				slog.String("namespace", namespace),
				slog.String("label_selector", labelSelector),
				slog.String("error", err.Error()),
			)
			return mcp.NewToolResultError(fmt.Sprintf("Failed to list CronJobs: %s", err.Error())), nil
		}

		return mcp.NewToolResultText(result), nil
	}
}

func deleteCronJobHandler(cm kai.ClusterManager, factory CronJobFactory) toolHandler {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		slog.Debug("tool invoked", slog.String("tool", "delete_cronjob"))

		name, err := nameFromRequest(request)
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}

		namespace := namespaceFromRequest(request, cm)

		params := kai.CronJobParams{
			Name:      name,
			Namespace: namespace,
		}

		cronJob := factory.NewCronJob(params)
		result, err := cronJob.Delete(ctx, cm)
		if err != nil {
			slog.Warn("failed to delete CronJob",
				slog.String("name", name),
				slog.String("namespace", namespace),
				slog.String("error", err.Error()),
			)
			return mcp.NewToolResultError(fmt.Sprintf("Failed to delete CronJob: %s", err.Error())), nil
		}

		return mcp.NewToolResultText(result), nil
	}
}

func updateCronJobHandler(cm kai.ClusterManager, factory CronJobFactory) toolHandler {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		name, err := nameFromRequest(request)
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}

		namespace := namespaceFromRequest(request, cm)

		params := kai.CronJobParams{
			Name:      name,
			Namespace: namespace,
		}

		setArg(request, "schedule", &params.Schedule)
		setArg(request, "labels", &params.Labels)
		setArg(request, "concurrency_policy", &params.ConcurrencyPolicy)
		params.SuccessfulJobsHistoryLimit = optionalInt[int32](request, "successful_jobs_history_limit")
		params.FailedJobsHistoryLimit = optionalInt[int32](request, "failed_jobs_history_limit")

		cronJob := factory.NewCronJob(params)
		result, err := cronJob.Update(ctx, cm)
		if err != nil {
			return mcp.NewToolResultError(fmt.Sprintf("Failed to update CronJob: %s", err.Error())), nil
		}

		return mcp.NewToolResultText(result), nil
	}
}

func suspendCronJobHandler(cm kai.ClusterManager, factory CronJobFactory) toolHandler {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		name, err := nameFromRequest(request)
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}

		namespace := namespaceFromRequest(request, cm)

		params := kai.CronJobParams{
			Name:      name,
			Namespace: namespace,
		}

		cronJob := factory.NewCronJob(params)
		result, err := cronJob.SetSuspended(ctx, cm, true)
		if err != nil {
			return mcp.NewToolResultError(fmt.Sprintf("Failed to suspend CronJob: %s", err.Error())), nil
		}

		return mcp.NewToolResultText(result), nil
	}
}

func resumeCronJobHandler(cm kai.ClusterManager, factory CronJobFactory) toolHandler {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		name, err := nameFromRequest(request)
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}

		namespace := namespaceFromRequest(request, cm)

		params := kai.CronJobParams{
			Name:      name,
			Namespace: namespace,
		}

		cronJob := factory.NewCronJob(params)
		result, err := cronJob.SetSuspended(ctx, cm, false)
		if err != nil {
			return mcp.NewToolResultError(fmt.Sprintf("Failed to resume CronJob: %s", err.Error())), nil
		}

		return mcp.NewToolResultText(result), nil
	}
}
