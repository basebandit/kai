package tools

import (
	"context"
	"errors"
	"log/slog"
	"reflect"

	"github.com/basebandit/kai"
	"github.com/basebandit/kai/cluster"
	"github.com/mark3labs/mcp-go/mcp"
)

// DeploymentFactory is an interface for creating deployment operators
type DeploymentFactory interface {
	NewDeployment(params kai.DeploymentParams) kai.DeploymentOperator
}

// DefaultDeploymentFactory implements the DeploymentFactory interface
type DefaultDeploymentFactory struct{}

// NewDefaultDeploymentFactory creates a new DefaultDeploymentFactory
func NewDefaultDeploymentFactory() *DefaultDeploymentFactory {
	return &DefaultDeploymentFactory{}
}

// NewDeployment creates a new deployment operator
func (f *DefaultDeploymentFactory) NewDeployment(params kai.DeploymentParams) kai.DeploymentOperator {
	return &cluster.Deployment{
		Name:             params.Name,
		Image:            params.Image,
		Namespace:        params.Namespace,
		Replicas:         params.Replicas,
		Labels:           params.Labels,
		ContainerPort:    params.ContainerPort,
		Env:              params.Env,
		ImagePullPolicy:  params.ImagePullPolicy,
		ImagePullSecrets: params.ImagePullSecrets,
		Page:             params.Page,
	}
}

// RegisterDeploymentTools registers all deployment-related tools with the server
func RegisterDeploymentTools(s kai.ServerInterface, cm kai.ClusterManager) {
	factory := NewDefaultDeploymentFactory()
	RegisterDeploymentToolsWithFactory(s, cm, factory)
}

// RegisterDeploymentToolsWithFactory registers all deployment-related tools with the server using the provided factory
func RegisterDeploymentToolsWithFactory(s kai.ServerInterface, cm kai.ClusterManager, factory DeploymentFactory) {
	listDeploymentTool := mcp.NewTool("list_deployments",
		mcp.WithDescription("List deployments"),
		readOnlyAnnotation("List deployments"), pagingParams(),
		mcp.WithBoolean("all_namespaces"),
		mcp.WithString("namespace",
			mcp.Description(descNamespace),
		),
		mcp.WithString("label_selector",
			mcp.Description(descLabelSelector),
		),
	)

	s.AddTool(listDeploymentTool, listDeploymentsHandler(cm, factory))

	describeDeploymentTool := mcp.NewTool("describe_deployment",
		mcp.WithDescription("Get details of a deployment"),
		readOnlyAnnotation("Describe deployment"),
		mcp.WithString("name",
			mcp.Required(),
		),
		mcp.WithString("namespace",
			mcp.Description(descNamespace),
		),
	)

	s.AddTool(describeDeploymentTool, describeDeploymentHandler(cm, factory))

	createDeploymentTool := mcp.NewTool("create_deployment",
		mcp.WithDescription("Create a deployment"),
		creationAnnotation("Create deployment"),
		mcp.WithString("name",
			mcp.Required(),
		),
		mcp.WithString("namespace",
			mcp.Description(descNamespace),
		),
		mcp.WithString("image",
			mcp.Required(),
			mcp.Description("Container image to use for the deployment"),
		),
		mcp.WithNumber("replicas",
			mcp.Description("Number of replicas (defaults to 1)"),
		),
		mcp.WithObject("labels",
			mcp.Description("Labels to apply to the deployment and pods"),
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
	)

	s.AddTool(createDeploymentTool, createDeploymentHandler(cm, factory))

	getDeploymentTool := mcp.NewTool("get_deployment",
		mcp.WithDescription("Get a short summary of a deployment"),
		readOnlyAnnotation("Get deployment"),
		mcp.WithString("name",
			mcp.Required(),
		),
		mcp.WithString("namespace",
			mcp.Description(descNamespace),
		),
	)

	s.AddTool(getDeploymentTool, getDeploymentHandler(cm, factory))

	updateDeploymentTool := mcp.NewTool("update_deployment",
		mcp.WithDescription("Update a deployment. Only the given fields change"),
		idempotentMutationAnnotation("Update deployment"),
		mcp.WithString("name",
			mcp.Required(),
		),
		mcp.WithString("namespace",
			mcp.Description(descNamespace),
		),
		mcp.WithString("image",
			mcp.Description("New image for the first container"),
		),
		mcp.WithNumber("replicas",
			mcp.Description("New number of replicas"),
		),
		mcp.WithObject("labels",
			mcp.Description("Labels to add or update on the deployment and pods"),
		),
		mcp.WithString("container_port",
			mcp.Description(descContainerPort),
		),
		mcp.WithObject("env",
			mcp.Description("Variables to add or overwrite in the first container"),
		),
		mcp.WithArray("image_pull_secrets",
			mcp.WithStringItems(),
		),
		mcp.WithString("image_pull_policy",
			mcp.Description(descPullPolicyValues),
		),
	)

	s.AddTool(updateDeploymentTool, updateDeploymentHandler(cm, factory))

	deleteDeploymentTool := mcp.NewTool("delete_deployment",
		mcp.WithDescription("Delete a deployment from the cluster"),
		destructiveAnnotation("Delete deployment"),
		mcp.WithString("name",
			mcp.Required(),
		),
		mcp.WithString("namespace",
			mcp.Description(descNamespace),
		),
	)

	s.AddTool(deleteDeploymentTool, deleteDeploymentHandler(cm, factory))

	scaleDeploymentTool := mcp.NewTool("scale_deployment",
		mcp.WithDescription("Scale a deployment to a specified number of replicas"),
		idempotentMutationAnnotation("Scale deployment"),
		mcp.WithString("name",
			mcp.Required(),
		),
		mcp.WithNumber("replicas",
			mcp.Required(),
			mcp.Description("Number of replicas to scale to"),
		),
		mcp.WithString("namespace",
			mcp.Description(descNamespace),
		),
	)

	s.AddTool(scaleDeploymentTool, scaleDeploymentHandler(cm, factory))

	rolloutStatusTool := mcp.NewTool("rollout_status_deployment",
		mcp.WithDescription("Check the rollout status of a deployment"),
		readOnlyAnnotation("Get rollout status"),
		mcp.WithString("name",
			mcp.Required(),
		),
		mcp.WithString("namespace",
			mcp.Description(descNamespace),
		),
	)

	s.AddTool(rolloutStatusTool, rolloutStatusHandler(cm, factory))

	rolloutHistoryTool := mcp.NewTool("rollout_history_deployment",
		mcp.WithDescription("View the rollout history of a deployment"),
		readOnlyAnnotation("Get rollout history"),
		mcp.WithString("name",
			mcp.Required(),
		),
		mcp.WithString("namespace",
			mcp.Description(descNamespace),
		),
	)

	s.AddTool(rolloutHistoryTool, rolloutHistoryHandler(cm, factory))

	rolloutUndoTool := mcp.NewTool("rollout_undo_deployment",
		mcp.WithDescription("Roll back a deployment to a previous revision"),
		destructiveAnnotation("Undo rollout"),
		mcp.WithString("name",
			mcp.Required(),
		),
		mcp.WithNumber("revision",
			mcp.Description("Number from rollout_history_deployment (default: the previous revision)"),
		),
		mcp.WithString("namespace",
			mcp.Description(descNamespace),
		),
	)

	s.AddTool(rolloutUndoTool, rolloutUndoHandler(cm, factory))

	rolloutRestartTool := mcp.NewTool("rollout_restart_deployment",
		mcp.WithDescription("Restart a deployment by recreating its pods"),
		creationAnnotation("Restart rollout"),
		mcp.WithString("name",
			mcp.Required(),
		),
		mcp.WithString("namespace",
			mcp.Description(descNamespace),
		),
	)

	s.AddTool(rolloutRestartTool, rolloutRestartHandler(cm, factory))

	rolloutPauseTool := mcp.NewTool("rollout_pause_deployment",
		mcp.WithDescription("Pause a deployment rollout"),
		idempotentMutationAnnotation("Pause rollout"),
		mcp.WithString("name",
			mcp.Required(),
		),
		mcp.WithString("namespace",
			mcp.Description(descNamespace),
		),
	)

	s.AddTool(rolloutPauseTool, rolloutPauseHandler(cm, factory))

	rolloutResumeTool := mcp.NewTool("rollout_resume_deployment",
		mcp.WithDescription("Resume a paused deployment rollout"),
		idempotentMutationAnnotation("Resume rollout"),
		mcp.WithString("name",
			mcp.Required(),
		),
		mcp.WithString("namespace",
			mcp.Description(descNamespace),
		),
	)

	s.AddTool(rolloutResumeTool, rolloutResumeHandler(cm, factory))
}

func getDeploymentHandler(cm kai.ClusterManager, factory DeploymentFactory) toolHandler {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		slog.Debug("tool invoked", slog.String("tool", "get_deployment"))

		name, err := nameFromRequest(request)
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}

		namespace := namespaceFromRequest(request, cm)

		params := kai.DeploymentParams{
			Name:      name,
			Namespace: namespace,
		}

		deployment := factory.NewDeployment(params)

		resultText, err := deployment.Get(ctx, cm)
		if err != nil {
			slog.Warn("failed to get deployment",
				slog.String("name", name),
				slog.String("namespace", namespace),
				slog.String("error", err.Error()),
			)
			return mcp.NewToolResultError(err.Error()), nil
		}

		return mcp.NewToolResultText(resultText), nil
	}
}

func listDeploymentsHandler(cm kai.ClusterManager, factory DeploymentFactory) toolHandler {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		slog.Debug("tool invoked", slog.String("tool", "list_deployments"))

		namespace, allNamespaces := listScopeFromRequest(request, cm)

		labelSelector := request.GetString("label_selector", "")

		params := kai.DeploymentParams{
			Namespace: namespace, // will be used if allNamespaces is false
			Page:      pageFromRequest(request),
		}

		deployment := factory.NewDeployment(params)
		resultText, err := deployment.List(ctx, cm, allNamespaces, labelSelector)
		if err != nil {
			slog.Warn("failed to list deployments",
				slog.Bool("all_namespaces", allNamespaces),
				slog.String("namespace", namespace),
				slog.String("label_selector", labelSelector),
				slog.String("error", err.Error()),
			)
			return mcp.NewToolResultError(err.Error()), nil
		}

		return mcp.NewToolResultText(resultText), nil
	}
}

func describeDeploymentHandler(cm kai.ClusterManager, factory DeploymentFactory) toolHandler {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		slog.Debug("tool invoked", slog.String("tool", "describe_deployment"))

		name, err := nameFromRequest(request)
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}

		namespace := namespaceFromRequest(request, cm)

		params := kai.DeploymentParams{
			Name:      name,
			Namespace: namespace,
		}

		deployment := factory.NewDeployment(params)

		resultText, err := deployment.Describe(ctx, cm)
		if err != nil {
			slog.Warn("failed to describe deployment",
				slog.String("name", name),
				slog.String("namespace", namespace),
				slog.String("error", err.Error()),
			)
			return mcp.NewToolResultError(err.Error()), nil
		}

		return mcp.NewToolResultText(resultText), nil
	}
}

func createDeploymentHandler(cm kai.ClusterManager, factory DeploymentFactory) toolHandler {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		slog.Debug("tool invoked", slog.String("tool", "create_deployment"))

		params, err := newDeploymentParams(request, cm)
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}

		deployment := factory.NewDeployment(params)
		result, err := deployment.Create(ctx, cm)
		if err != nil {
			slog.Warn("failed to create deployment",
				slog.String("name", params.Name),
				slog.String("namespace", params.Namespace),
				slog.String("error", err.Error()),
			)
			return mcp.NewToolResultError(err.Error()), nil
		}

		return mcp.NewToolResultText(result), nil
	}
}

func newDeploymentParams(request mcp.CallToolRequest, cm kai.ClusterManager) (kai.DeploymentParams, error) {
	name, err := nameFromRequest(request)
	if err != nil {
		return kai.DeploymentParams{}, err
	}
	image, err := requiredString(request, "image")
	if err != nil {
		return kai.DeploymentParams{}, err
	}

	params := kai.DeploymentParams{Name: name, Image: image, Replicas: 1}
	if err := setDeploymentArgs(request, &params); err != nil {
		return kai.DeploymentParams{}, err
	}
	params.Namespace = namespaceFromRequest(request, cm)
	return params, nil
}

// setDeploymentArgs reads the optional arguments that create and update share.
func setDeploymentArgs(request mcp.CallToolRequest, params *kai.DeploymentParams) error {
	setArg(request, "replicas", &params.Replicas)
	if err := validateReplicas(params.Replicas); err != nil {
		return err
	}

	port, err := containerPortFromRequest(request)
	if err != nil {
		return err
	}
	params.ContainerPort = port

	setArg(request, "labels", &params.Labels)
	setArg(request, "env", &params.Env)
	setArg(request, "image_pull_secrets", &params.ImagePullSecrets)
	return setImagePullPolicy(request, &params.ImagePullPolicy)
}

func updateDeploymentHandler(cm kai.ClusterManager, factory DeploymentFactory) toolHandler {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		slog.Debug("tool invoked", slog.String("tool", "update_deployment"))

		params, err := deploymentUpdateParams(request, cm)
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}

		deployment := factory.NewDeployment(params)
		result, err := deployment.Update(ctx, cm)
		if err != nil {
			slog.Warn("failed to update deployment",
				slog.String("name", params.Name),
				slog.String("namespace", params.Namespace),
				slog.String("error", err.Error()),
			)
			return mcp.NewToolResultError(err.Error()), nil
		}

		return mcp.NewToolResultText(result), nil
	}
}

func deploymentUpdateParams(request mcp.CallToolRequest, cm kai.ClusterManager) (kai.DeploymentParams, error) {
	name, err := nameFromRequest(request)
	if err != nil {
		return kai.DeploymentParams{}, err
	}
	// Zero replicas would read as "not sent" further down.
	if replicas, ok := request.GetArguments()["replicas"].(float64); ok && replicas == 0 {
		return kai.DeploymentParams{}, errors.New("update_deployment cannot set replicas to 0; use scale_deployment")
	}

	target := kai.DeploymentParams{Name: name, Namespace: namespaceFromRequest(request, cm)}
	params := target
	setArg(request, "image", &params.Image)
	if err := setDeploymentArgs(request, &params); err != nil {
		return params, err
	}
	if reflect.DeepEqual(params, target) {
		return params, errors.New(errNoUpdateParams)
	}
	return params, nil
}

func deleteDeploymentHandler(cm kai.ClusterManager, factory DeploymentFactory) toolHandler {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		name, err := nameFromRequest(request)
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}

		namespace := namespaceFromRequest(request, cm)

		params := kai.DeploymentParams{
			Name:      name,
			Namespace: namespace,
		}

		deployment := factory.NewDeployment(params)
		resultText, err := deployment.Delete(ctx, cm)
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}

		return mcp.NewToolResultText(resultText), nil
	}
}

func scaleDeploymentHandler(cm kai.ClusterManager, factory DeploymentFactory) toolHandler {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		name, err := nameFromRequest(request)
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}

		replicasArg, ok := request.GetArguments()["replicas"]
		if !ok || replicasArg == nil {
			return mcp.NewToolResultError("missing required parameter: replicas"), nil
		}

		replicas, ok := replicasArg.(float64)
		if !ok {
			return mcp.NewToolResultError("invalid replicas parameter: must be a number"), nil
		}
		if err := validateReplicas(replicas); err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}

		namespace := namespaceFromRequest(request, cm)

		params := kai.DeploymentParams{
			Name:      name,
			Namespace: namespace,
			Replicas:  replicas,
		}

		deployment := factory.NewDeployment(params)
		resultText, err := deployment.Scale(ctx, cm)
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}

		return mcp.NewToolResultText(resultText), nil
	}
}

func rolloutStatusHandler(cm kai.ClusterManager, factory DeploymentFactory) toolHandler {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		name, err := nameFromRequest(request)
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}

		namespace := namespaceFromRequest(request, cm)

		params := kai.DeploymentParams{
			Name:      name,
			Namespace: namespace,
		}

		deployment := factory.NewDeployment(params)
		resultText, err := deployment.RolloutStatus(ctx, cm)
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}

		return mcp.NewToolResultText(resultText), nil
	}
}

func rolloutHistoryHandler(cm kai.ClusterManager, factory DeploymentFactory) toolHandler {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		name, err := nameFromRequest(request)
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}

		namespace := namespaceFromRequest(request, cm)

		params := kai.DeploymentParams{
			Name:      name,
			Namespace: namespace,
		}

		deployment := factory.NewDeployment(params)
		resultText, err := deployment.RolloutHistory(ctx, cm)
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}

		return mcp.NewToolResultText(resultText), nil
	}
}

func rolloutUndoHandler(cm kai.ClusterManager, factory DeploymentFactory) toolHandler {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		name, err := nameFromRequest(request)
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}

		var revision int64
		if revisionArg, ok := request.GetArguments()["revision"].(float64); ok {
			revision = int64(revisionArg)
		}

		namespace := namespaceFromRequest(request, cm)

		params := kai.DeploymentParams{
			Name:      name,
			Namespace: namespace,
		}

		deployment := factory.NewDeployment(params)
		resultText, err := deployment.RolloutUndo(ctx, cm, revision)
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}

		return mcp.NewToolResultText(resultText), nil
	}
}

func rolloutRestartHandler(cm kai.ClusterManager, factory DeploymentFactory) toolHandler {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		name, err := nameFromRequest(request)
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}

		namespace := namespaceFromRequest(request, cm)

		params := kai.DeploymentParams{
			Name:      name,
			Namespace: namespace,
		}

		deployment := factory.NewDeployment(params)
		resultText, err := deployment.RolloutRestart(ctx, cm)
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}

		return mcp.NewToolResultText(resultText), nil
	}
}

func rolloutPauseHandler(cm kai.ClusterManager, factory DeploymentFactory) toolHandler {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		name, err := nameFromRequest(request)
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}

		namespace := namespaceFromRequest(request, cm)

		params := kai.DeploymentParams{
			Name:      name,
			Namespace: namespace,
		}

		deployment := factory.NewDeployment(params)
		resultText, err := deployment.RolloutPause(ctx, cm)
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}

		return mcp.NewToolResultText(resultText), nil
	}
}

func rolloutResumeHandler(cm kai.ClusterManager, factory DeploymentFactory) toolHandler {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		name, err := nameFromRequest(request)
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}

		namespace := namespaceFromRequest(request, cm)

		params := kai.DeploymentParams{
			Name:      name,
			Namespace: namespace,
		}

		deployment := factory.NewDeployment(params)
		resultText, err := deployment.RolloutResume(ctx, cm)
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}

		return mcp.NewToolResultText(resultText), nil
	}
}
