package tools

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/basebandit/kai"
	"github.com/basebandit/kai/cluster"
	"github.com/mark3labs/mcp-go/mcp"
)

// IngressFactory is an interface for creating Ingress operators.
type IngressFactory interface {
	NewIngress(params kai.IngressParams) kai.IngressOperator
}

// DefaultIngressFactory implements the IngressFactory interface.
type DefaultIngressFactory struct{}

// NewDefaultIngressFactory creates a new DefaultIngressFactory.
func NewDefaultIngressFactory() *DefaultIngressFactory {
	return &DefaultIngressFactory{}
}

// NewIngress creates a new Ingress operator.
func (f *DefaultIngressFactory) NewIngress(params kai.IngressParams) kai.IngressOperator {
	return &cluster.Ingress{
		Name:             params.Name,
		Namespace:        params.Namespace,
		IngressClassName: params.IngressClassName,
		Labels:           params.Labels,
		Annotations:      params.Annotations,
		Rules:            params.Rules,
		TLS:              params.TLS,
		DefaultBackend:   params.DefaultBackend,
		Page:             params.Page,
	}
}

// RegisterIngressTools registers all Ingress-related tools with the server.
func RegisterIngressTools(s kai.ServerInterface, cm kai.ClusterManager) {
	factory := NewDefaultIngressFactory()
	RegisterIngressToolsWithFactory(s, cm, factory)
}

// RegisterIngressToolsWithFactory registers all Ingress-related tools using the provided factory.
func RegisterIngressToolsWithFactory(s kai.ServerInterface, cm kai.ClusterManager, factory IngressFactory) {
	createIngressTool := mcp.NewTool("create_ingress",
		mcp.WithDescription("Create an Ingress for HTTP/HTTPS routing"),
		creationAnnotation("Create ingress"),
		mcp.WithString("name",
			mcp.Required(),
		),
		mcp.WithString("namespace",
			mcp.Description(descNamespace),
		),
		mcp.WithString("ingress_class",
			mcp.Description("Ingress class name (e.g., 'nginx', 'traefik')"),
		),
		mcp.WithArray("rules",
			mcp.Description("Ingress rules as array of objects with 'host' and 'paths'. Each path has 'path', 'path_type' (Prefix/Exact), 'service_name', and 'service_port'"),
			mcp.Items(map[string]any{"type": "object"}),
		),
		mcp.WithObject("default_backend",
			mcp.Description("Default backend as an object with 'service_name' and 'service_port'. Provide this if no rules are specified"),
		),
		mcp.WithArray("tls",
			mcp.Description("TLS configuration as array of objects with 'hosts' (array) and 'secret_name'"),
			mcp.Items(map[string]any{"type": "object"}),
		),
		mcp.WithObject("labels"),
		mcp.WithObject("annotations",
			mcp.Description("Annotations to apply to the Ingress (e.g., for ingress controller configuration)"),
		),
	)
	s.AddTool(createIngressTool, createIngressHandler(cm, factory))

	getIngressTool := mcp.NewTool("get_ingress",
		mcp.WithDescription("Get details of an Ingress"),
		readOnlyAnnotation("Get ingress"),
		mcp.WithString("name",
			mcp.Required(),
		),
		mcp.WithString("namespace",
			mcp.Description(descNamespace),
		),
	)
	s.AddTool(getIngressTool, getIngressHandler(cm, factory))

	listIngressesTool := mcp.NewTool("list_ingresses",
		mcp.WithDescription("List Ingresses"),
		readOnlyAnnotation("List ingresses"), pagingParams(),
		mcp.WithBoolean("all_namespaces"),
		mcp.WithString("namespace",
			mcp.Description(descNamespace),
		),
		mcp.WithString("label_selector",
			mcp.Description(descLabelSelector),
		),
	)
	s.AddTool(listIngressesTool, listIngressesHandler(cm, factory))

	updateIngressTool := mcp.NewTool("update_ingress",
		mcp.WithDescription("Update an existing Ingress"),
		idempotentMutationAnnotation("Update ingress"),
		mcp.WithString("name",
			mcp.Required(),
		),
		mcp.WithString("namespace",
			mcp.Description(descNamespace),
		),
		mcp.WithString("ingress_class",
			mcp.Description("New Ingress class name"),
		),
		mcp.WithArray("rules",
			mcp.Description("New Ingress rules (replaces existing rules)"),
			mcp.Items(map[string]any{"type": "object"}),
		),
		mcp.WithObject("default_backend",
			mcp.Description("Default backend as an object with 'service_name' and 'service_port'"),
		),
		mcp.WithArray("tls",
			mcp.Description("New TLS configuration (replaces existing TLS)"),
			mcp.Items(map[string]any{"type": "object"}),
		),
		mcp.WithObject("labels",
			mcp.Description("Labels to add/update on the Ingress"),
		),
		mcp.WithObject("annotations",
			mcp.Description("Annotations to add/update on the Ingress"),
		),
	)
	s.AddTool(updateIngressTool, updateIngressHandler(cm, factory))

	deleteIngressTool := mcp.NewTool("delete_ingress",
		mcp.WithDescription("Delete an Ingress"),
		destructiveAnnotation("Delete ingress"),
		mcp.WithString("name",
			mcp.Required(),
		),
		mcp.WithString("namespace",
			mcp.Description(descNamespace),
		),
	)
	s.AddTool(deleteIngressTool, deleteIngressHandler(cm, factory))
}

func createIngressHandler(cm kai.ClusterManager, factory IngressFactory) toolHandler {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		slog.Debug("tool invoked", slog.String("tool", "create_ingress"))

		params, err := newIngressParams(request, cm)
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}

		ingress := factory.NewIngress(params)
		result, err := ingress.Create(ctx, cm)
		if err != nil {
			slog.Warn("failed to create Ingress",
				slog.String("name", params.Name),
				slog.String("namespace", params.Namespace),
				slog.String("error", err.Error()),
			)
			return mcp.NewToolResultError(fmt.Sprintf("Failed to create Ingress: %s", err.Error())), nil
		}

		return mcp.NewToolResultText(result), nil
	}
}

func newIngressParams(request mcp.CallToolRequest, cm kai.ClusterManager) (kai.IngressParams, error) {
	if _, err := nameFromRequest(request); err != nil {
		return kai.IngressParams{}, err
	}

	args := request.GetArguments()
	_, hasRules := args["rules"]
	_, hasDefaultBackend := args["default_backend"]
	if !hasRules && !hasDefaultBackend {
		return kai.IngressParams{}, errors.New("required parameter 'rules' or 'default_backend' is missing")
	}
	if rules, _ := args["rules"].([]interface{}); len(rules) == 0 && !hasDefaultBackend {
		return kai.IngressParams{}, errors.New("parameter 'rules' must be a non-empty array")
	}

	return ingressParamsFromRequest(request, cm)
}

// ingressParamsFromRequest reads the arguments that create and update share.
func ingressParamsFromRequest(request mcp.CallToolRequest, cm kai.ClusterManager) (kai.IngressParams, error) {
	name, err := nameFromRequest(request)
	if err != nil {
		return kai.IngressParams{}, err
	}

	params := kai.IngressParams{
		Name:      name,
		Namespace: namespaceFromRequest(request, cm),
	}
	setArg(request, "ingress_class", &params.IngressClassName)
	setArg(request, "labels", &params.Labels)
	setArg(request, "annotations", &params.Annotations)

	args := request.GetArguments()
	if rules, ok := args["rules"].([]interface{}); ok && len(rules) > 0 {
		if params.Rules, err = parseIngressRules(rules); err != nil {
			return params, fmt.Errorf("invalid rules: %w", err)
		}
	}
	if backend, ok := args["default_backend"]; ok {
		if params.DefaultBackend, err = parseIngressBackend(backend); err != nil {
			return params, fmt.Errorf("invalid default backend: %w", err)
		}
	}
	if tls, ok := args["tls"].([]interface{}); ok {
		if params.TLS, err = parseIngressTLS(tls); err != nil {
			return params, fmt.Errorf("invalid TLS configuration: %w", err)
		}
	}
	return params, nil
}

func getIngressHandler(cm kai.ClusterManager, factory IngressFactory) toolHandler {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		slog.Debug("tool invoked", slog.String("tool", "get_ingress"))

		name, err := nameFromRequest(request)
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}

		namespace := namespaceFromRequest(request, cm)

		params := kai.IngressParams{
			Name:      name,
			Namespace: namespace,
		}

		ingress := factory.NewIngress(params)
		result, err := ingress.Get(ctx, cm)
		if err != nil {
			slog.Warn("failed to get Ingress",
				slog.String("name", name),
				slog.String("namespace", namespace),
				slog.String("error", err.Error()),
			)
			return mcp.NewToolResultError(fmt.Sprintf("Failed to get Ingress: %s", err.Error())), nil
		}

		return mcp.NewToolResultText(result), nil
	}
}

func listIngressesHandler(cm kai.ClusterManager, factory IngressFactory) toolHandler {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		slog.Debug("tool invoked", slog.String("tool", "list_ingresses"))

		namespace, allNamespaces := listScopeFromRequest(request, cm)

		labelSelector := request.GetString("label_selector", "")

		params := kai.IngressParams{
			Namespace: namespace,
			Page:      pageFromRequest(request),
		}

		ingress := factory.NewIngress(params)
		result, err := ingress.List(ctx, cm, allNamespaces, labelSelector)
		if err != nil {
			slog.Warn("failed to list Ingresses",
				slog.Bool("all_namespaces", allNamespaces),
				slog.String("namespace", namespace),
				slog.String("label_selector", labelSelector),
				slog.String("error", err.Error()),
			)
			return mcp.NewToolResultError(fmt.Sprintf("Failed to list Ingresses: %s", err.Error())), nil
		}

		return mcp.NewToolResultText(result), nil
	}
}

func updateIngressHandler(cm kai.ClusterManager, factory IngressFactory) toolHandler {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		slog.Debug("tool invoked", slog.String("tool", "update_ingress"))

		params, err := ingressParamsFromRequest(request, cm)
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}

		ingress := factory.NewIngress(params)
		result, err := ingress.Update(ctx, cm)
		if err != nil {
			slog.Warn("failed to update Ingress",
				slog.String("name", params.Name),
				slog.String("namespace", params.Namespace),
				slog.String("error", err.Error()),
			)
			return mcp.NewToolResultError(fmt.Sprintf("Failed to update Ingress: %s", err.Error())), nil
		}

		return mcp.NewToolResultText(result), nil
	}
}

func deleteIngressHandler(cm kai.ClusterManager, factory IngressFactory) toolHandler {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		slog.Debug("tool invoked", slog.String("tool", "delete_ingress"))

		name, err := nameFromRequest(request)
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}

		namespace := namespaceFromRequest(request, cm)

		params := kai.IngressParams{
			Name:      name,
			Namespace: namespace,
		}

		ingress := factory.NewIngress(params)
		result, err := ingress.Delete(ctx, cm)
		if err != nil {
			slog.Warn("failed to delete Ingress",
				slog.String("name", name),
				slog.String("namespace", namespace),
				slog.String("error", err.Error()),
			)
			return mcp.NewToolResultError(fmt.Sprintf("Failed to delete Ingress: %s", err.Error())), nil
		}

		return mcp.NewToolResultText(result), nil
	}
}

func parseIngressRules(items []interface{}) ([]kai.IngressRule, error) {
	rules := make([]kai.IngressRule, 0, len(items))
	for i, item := range items {
		fields, ok := item.(map[string]interface{})
		if !ok {
			return nil, fmt.Errorf("rule %d: must be an object", i)
		}
		pathItems, ok := fields["paths"].([]interface{})
		if !ok || len(pathItems) == 0 {
			return nil, fmt.Errorf("rule %d: 'paths' must be a non-empty array", i)
		}

		rule := kai.IngressRule{Paths: make([]kai.IngressPath, 0, len(pathItems))}
		if host, ok := fields["host"].(string); ok {
			rule.Host = host
		}
		for j, pathItem := range pathItems {
			path, err := parseIngressPath(pathItem)
			if err != nil {
				return nil, fmt.Errorf("rule %d, path %d: %w", i, j, err)
			}
			rule.Paths = append(rule.Paths, path)
		}
		rules = append(rules, rule)
	}
	return rules, nil
}

func parseIngressPath(item interface{}) (kai.IngressPath, error) {
	fields, ok := item.(map[string]interface{})
	if !ok {
		return kai.IngressPath{}, errors.New("must be an object")
	}

	path := kai.IngressPath{Path: "/", PathType: "Prefix"}
	if value, ok := fields["path"].(string); ok {
		path.Path = value
	}
	if value, ok := fields["path_type"].(string); ok {
		path.PathType = value
	}

	path.ServiceName, _ = fields["service_name"].(string)
	if path.ServiceName == "" {
		return kai.IngressPath{}, errors.New("'service_name' is required")
	}
	path.ServicePort = fields["service_port"]
	if path.ServicePort == nil {
		return kai.IngressPath{}, errors.New("'service_port' is required")
	}
	return path, nil
}

func parseIngressBackend(backendArg interface{}) (*kai.IngressBackend, error) {
	backendMap, ok := backendArg.(map[string]interface{})
	if !ok {
		return nil, fmt.Errorf("default_backend must be an object")
	}

	serviceName, ok := backendMap["service_name"].(string)
	if !ok || serviceName == "" {
		return nil, fmt.Errorf("default_backend: 'service_name' is required")
	}

	servicePort := backendMap["service_port"]
	if servicePort == nil {
		return nil, fmt.Errorf("default_backend: 'service_port' is required")
	}

	return &kai.IngressBackend{
		ServiceName: serviceName,
		ServicePort: servicePort,
	}, nil
}

func parseIngressTLS(tlsSlice []interface{}) ([]kai.IngressTLS, error) {
	tls := make([]kai.IngressTLS, 0, len(tlsSlice))

	for i, tlsItem := range tlsSlice {
		tlsMap, ok := tlsItem.(map[string]interface{})
		if !ok {
			return nil, fmt.Errorf("TLS %d: must be an object", i)
		}

		tlsConfig := kai.IngressTLS{}

		if hostsArg, ok := tlsMap["hosts"].([]interface{}); ok {
			hosts := make([]string, 0, len(hostsArg))
			for _, h := range hostsArg {
				if host, ok := h.(string); ok {
					hosts = append(hosts, host)
				}
			}
			tlsConfig.Hosts = hosts
		}

		if secretName, ok := tlsMap["secret_name"].(string); ok {
			tlsConfig.SecretName = secretName
		}

		tls = append(tls, tlsConfig)
	}

	return tls, nil
}
