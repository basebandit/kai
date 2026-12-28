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
		mcp.WithDescription("Create a new CronJob in the specified namespace"),
		creationAnnotation("Create cronjob"),
		mcp.WithString("name",
			mcp.Required(),
			mcp.Description("Name of the CronJob"),
		),
		mcp.WithString("namespace",
			mcp.Description("Namespace for the CronJob (defaults to current namespace)"),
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
			mcp.Description("Command to run in the container (overrides entrypoint)"),
		),
		mcp.WithArray("args",
			mcp.Description("Arguments to pass to the command"),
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
		mcp.WithObject("labels",
			mcp.Description("Labels to apply to the CronJob"),
		),
		mcp.WithObject("env",
			mcp.Description("Environment variables as key-value pairs"),
		),
		mcp.WithString("image_pull_policy",
			mcp.Description(descImagePullPolicy),
		),
		mcp.WithArray("image_pull_secrets",
			mcp.Description("Image pull secrets for private registries"),
		),
	)
	s.AddTool(createCronJobTool, createCronJobHandler(cm, factory))

	getCronJobTool := mcp.NewTool("get_cronjob",
		mcp.WithDescription("Get information about a specific CronJob"),
		readOnlyAnnotation("Get cronjob"),
		mcp.WithString("name",
			mcp.Required(),
			mcp.Description("Name of the CronJob"),
		),
		mcp.WithString("namespace",
			mcp.Description("Namespace of the CronJob (defaults to current namespace)"),
		),
	)
	s.AddTool(getCronJobTool, getCronJobHandler(cm, factory))

	listCronJobsTool := mcp.NewTool("list_cronjobs",
		mcp.WithDescription("List CronJobs in the current namespace or across all namespaces"),
		readOnlyAnnotation("List cronjobs"), pagingParams(),
		mcp.WithBoolean("all_namespaces",
			mcp.Description("Whether to list CronJobs across all namespaces"),
		),
		mcp.WithString("namespace",
			mcp.Description("Specific namespace to list CronJobs from (defaults to current namespace)"),
		),
		mcp.WithString("label_selector",
			mcp.Description("Label selector to filter CronJobs (e.g., 'app=nginx,env=prod')"),
		),
	)
	s.AddTool(listCronJobsTool, listCronJobsHandler(cm, factory))

	deleteCronJobTool := mcp.NewTool("delete_cronjob",
		mcp.WithDescription("Delete a CronJob from the specified namespace"),
		destructiveAnnotation("Delete cronjob"),
		mcp.WithString("name",
			mcp.Required(),
			mcp.Description("Name of the CronJob to delete"),
		),
		mcp.WithString("namespace",
			mcp.Description("Namespace of the CronJob (defaults to current namespace)"),
		),
	)
	s.AddTool(deleteCronJobTool, deleteCronJobHandler(cm, factory))

	updateCronJobTool := mcp.NewTool("update_cronjob",
		mcp.WithDescription("Update an existing CronJob"),
		idempotentMutationAnnotation("Update cronjob"),
		mcp.WithString("name",
			mcp.Required(),
			mcp.Description("Name of the CronJob to update"),
		),
		mcp.WithString("namespace",
			mcp.Description("Namespace of the CronJob (defaults to current namespace)"),
		),
		mcp.WithString("schedule",
			mcp.Description("Cron schedule expression (e.g., '*/5 * * * *')"),
		),
		mcp.WithObject("labels",
			mcp.Description("Labels to add or update"),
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
			mcp.Description("Name of the CronJob to suspend"),
		),
		mcp.WithString("namespace",
			mcp.Description("Namespace of the CronJob (defaults to current namespace)"),
		),
	)
	s.AddTool(suspendCronJobTool, suspendCronJobHandler(cm, factory))

	resumeCronJobTool := mcp.NewTool("resume_cronjob",
		mcp.WithDescription("Resume a suspended CronJob"),
		idempotentMutationAnnotation("Resume cronjob"),
		mcp.WithString("name",
			mcp.Required(),
			mcp.Description("Name of the CronJob to resume"),
		),
		mcp.WithString("namespace",
			mcp.Description("Namespace of the CronJob (defaults to current namespace)"),
		),
	)
	s.AddTool(resumeCronJobTool, resumeCronJobHandler(cm, factory))
}

func createCronJobHandler(cm kai.ClusterManager, factory CronJobFactory) func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		slog.Debug("tool invoked", slog.String("tool", "create_cronjob"))

		nameArg, ok := request.GetArguments()["name"]
		if !ok || nameArg == nil {
			return mcp.NewToolResultError(errMissingName), nil
		}

		name, ok := nameArg.(string)
		if !ok || name == "" {
			return mcp.NewToolResultError(errEmptyName), nil
		}

		scheduleArg, ok := request.GetArguments()["schedule"]
		if !ok || scheduleArg == nil {
			return mcp.NewToolResultError("schedule is required"), nil
		}

		schedule, ok := scheduleArg.(string)
		if !ok || schedule == "" {
			return mcp.NewToolResultError("schedule cannot be empty"), nil
		}

		imageArg, ok := request.GetArguments()["image"]
		if !ok || imageArg == nil {
			return mcp.NewToolResultError(errMissingImage), nil
		}

		image, ok := imageArg.(string)
		if !ok || image == "" {
			return mcp.NewToolResultError(errEmptyImage), nil
		}

		namespace := cm.GetCurrentNamespace()
		if namespaceArg, ok := request.GetArguments()["namespace"].(string); ok && namespaceArg != "" {
			namespace = namespaceArg
		}

		params := kai.CronJobParams{
			Name:      name,
			Namespace: namespace,
			Schedule:  schedule,
			Image:     image,
		}

		if commandArg, ok := request.GetArguments()["command"].([]interface{}); ok {
			params.Command = commandArg
		}

		if argsArg, ok := request.GetArguments()["args"].([]interface{}); ok {
			params.Args = argsArg
		}

		if restartPolicyArg, ok := request.GetArguments()["restart_policy"].(string); ok && restartPolicyArg != "" {
			params.RestartPolicy = restartPolicyArg
		}

		if concurrencyPolicyArg, ok := request.GetArguments()["concurrency_policy"].(string); ok && concurrencyPolicyArg != "" {
			params.ConcurrencyPolicy = concurrencyPolicyArg
		}

		if suspendArg, ok := request.GetArguments()["suspend"].(bool); ok {
			params.Suspend = &suspendArg
		}

		if successfulJobsHistoryLimitArg, ok := request.GetArguments()["successful_jobs_history_limit"].(float64); ok {
			limit := int32(successfulJobsHistoryLimitArg)
			params.SuccessfulJobsHistoryLimit = &limit
		}

		if failedJobsHistoryLimitArg, ok := request.GetArguments()["failed_jobs_history_limit"].(float64); ok {
			limit := int32(failedJobsHistoryLimitArg)
			params.FailedJobsHistoryLimit = &limit
		}

		if startingDeadlineSecondsArg, ok := request.GetArguments()["starting_deadline_seconds"].(float64); ok {
			deadline := int64(startingDeadlineSecondsArg)
			params.StartingDeadlineSeconds = &deadline
		}

		if backoffLimitArg, ok := request.GetArguments()["backoff_limit"].(float64); ok {
			backoffLimit := int32(backoffLimitArg)
			params.BackoffLimit = &backoffLimit
		}

		if labelsArg, ok := request.GetArguments()["labels"].(map[string]interface{}); ok {
			params.Labels = labelsArg
		}

		if envArg, ok := request.GetArguments()["env"].(map[string]interface{}); ok {
			params.Env = envArg
		}

		if imagePullPolicyArg, ok := request.GetArguments()["image_pull_policy"].(string); ok && imagePullPolicyArg != "" {
			params.ImagePullPolicy = imagePullPolicyArg
		}

		if imagePullSecretsArg, ok := request.GetArguments()["image_pull_secrets"].([]interface{}); ok {
			params.ImagePullSecrets = imagePullSecretsArg
		}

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

func getCronJobHandler(cm kai.ClusterManager, factory CronJobFactory) func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		slog.Debug("tool invoked", slog.String("tool", "get_cronjob"))

		nameArg, ok := request.GetArguments()["name"]
		if !ok || nameArg == nil {
			return mcp.NewToolResultError(errMissingName), nil
		}

		name, ok := nameArg.(string)
		if !ok || name == "" {
			return mcp.NewToolResultError(errEmptyName), nil
		}

		namespace := cm.GetCurrentNamespace()
		if namespaceArg, ok := request.GetArguments()["namespace"].(string); ok && namespaceArg != "" {
			namespace = namespaceArg
		}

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

func listCronJobsHandler(cm kai.ClusterManager, factory CronJobFactory) func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		slog.Debug("tool invoked", slog.String("tool", "list_cronjobs"))

		var allNamespaces bool
		if allNamespacesArg, ok := request.GetArguments()["all_namespaces"].(bool); ok {
			allNamespaces = allNamespacesArg
		}

		var namespace string
		if !allNamespaces {
			if namespaceArg, ok := request.GetArguments()["namespace"].(string); ok && namespaceArg != "" {
				namespace = namespaceArg
			} else {
				namespace = cm.GetCurrentNamespace()
			}
		}

		var labelSelector string
		if labelSelectorArg, ok := request.GetArguments()["label_selector"].(string); ok {
			labelSelector = labelSelectorArg
		}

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

func deleteCronJobHandler(cm kai.ClusterManager, factory CronJobFactory) func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		slog.Debug("tool invoked", slog.String("tool", "delete_cronjob"))

		nameArg, ok := request.GetArguments()["name"]
		if !ok || nameArg == nil {
			return mcp.NewToolResultError(errMissingName), nil
		}

		name, ok := nameArg.(string)
		if !ok || name == "" {
			return mcp.NewToolResultError(errEmptyName), nil
		}

		namespace := cm.GetCurrentNamespace()
		if namespaceArg, ok := request.GetArguments()["namespace"].(string); ok && namespaceArg != "" {
			namespace = namespaceArg
		}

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

func updateCronJobHandler(cm kai.ClusterManager, factory CronJobFactory) func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		nameArg, ok := request.GetArguments()["name"]
		if !ok || nameArg == nil {
			return mcp.NewToolResultError(errMissingName), nil
		}

		name, ok := nameArg.(string)
		if !ok || name == "" {
			return mcp.NewToolResultError(errEmptyName), nil
		}

		namespace := cm.GetCurrentNamespace()
		if namespaceArg, ok := request.GetArguments()["namespace"].(string); ok && namespaceArg != "" {
			namespace = namespaceArg
		}

		params := kai.CronJobParams{
			Name:      name,
			Namespace: namespace,
		}

		if scheduleArg, ok := request.GetArguments()["schedule"].(string); ok && scheduleArg != "" {
			params.Schedule = scheduleArg
		}

		if labelsArg, ok := request.GetArguments()["labels"].(map[string]interface{}); ok {
			params.Labels = labelsArg
		}

		if concurrencyPolicyArg, ok := request.GetArguments()["concurrency_policy"].(string); ok && concurrencyPolicyArg != "" {
			params.ConcurrencyPolicy = concurrencyPolicyArg
		}

		if successfulJobsHistoryLimitArg, ok := request.GetArguments()["successful_jobs_history_limit"].(float64); ok {
			limit := int32(successfulJobsHistoryLimitArg)
			params.SuccessfulJobsHistoryLimit = &limit
		}

		if failedJobsHistoryLimitArg, ok := request.GetArguments()["failed_jobs_history_limit"].(float64); ok {
			limit := int32(failedJobsHistoryLimitArg)
			params.FailedJobsHistoryLimit = &limit
		}

		cronJob := factory.NewCronJob(params)
		result, err := cronJob.Update(ctx, cm)
		if err != nil {
			return mcp.NewToolResultError(fmt.Sprintf("Failed to update CronJob: %s", err.Error())), nil
		}

		return mcp.NewToolResultText(result), nil
	}
}

func suspendCronJobHandler(cm kai.ClusterManager, factory CronJobFactory) func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		nameArg, ok := request.GetArguments()["name"]
		if !ok || nameArg == nil {
			return mcp.NewToolResultError(errMissingName), nil
		}

		name, ok := nameArg.(string)
		if !ok || name == "" {
			return mcp.NewToolResultError(errEmptyName), nil
		}

		namespace := cm.GetCurrentNamespace()
		if namespaceArg, ok := request.GetArguments()["namespace"].(string); ok && namespaceArg != "" {
			namespace = namespaceArg
		}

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

func resumeCronJobHandler(cm kai.ClusterManager, factory CronJobFactory) func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		nameArg, ok := request.GetArguments()["name"]
		if !ok || nameArg == nil {
			return mcp.NewToolResultError(errMissingName), nil
		}

		name, ok := nameArg.(string)
		if !ok || name == "" {
			return mcp.NewToolResultError(errEmptyName), nil
		}

		namespace := cm.GetCurrentNamespace()
		if namespaceArg, ok := request.GetArguments()["namespace"].(string); ok && namespaceArg != "" {
			namespace = namespaceArg
		}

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
