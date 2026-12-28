package tools

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"

	"github.com/basebandit/kai"
	"github.com/basebandit/kai/cluster"
	"github.com/mark3labs/mcp-go/mcp"
)

// ServiceFactory is an interface for creating service operators
type ServiceFactory interface {
	NewService(params kai.ServiceParams) kai.ServiceOperator
}

// DefaultServiceFactory implements the ServiceFactory interface
type DefaultServiceFactory struct{}

// NewDefaultServiceFactory creates a new DefaultServiceFactory
func NewDefaultServiceFactory() *DefaultServiceFactory {
	return &DefaultServiceFactory{}
}

// NewService creates a new service operator
func (f *DefaultServiceFactory) NewService(params kai.ServiceParams) kai.ServiceOperator {
	ports := make([]cluster.ServicePort, 0, len(params.Ports))
	for _, p := range params.Ports {
		ports = append(ports, cluster.ServicePort{
			Name:       p.Name,
			Port:       p.Port,
			TargetPort: p.TargetPort,
			NodePort:   p.NodePort,
			Protocol:   p.Protocol,
		})
	}

	return &cluster.Service{
		Name:            params.Name,
		Namespace:       params.Namespace,
		Labels:          params.Labels,
		Selector:        params.Selector,
		Type:            params.Type,
		Ports:           ports,
		ClusterIP:       params.ClusterIP,
		ExternalIPs:     params.ExternalIPs,
		ExternalName:    params.ExternalName,
		SessionAffinity: params.SessionAffinity,
		Page:            params.Page,
	}
}

// RegisterServiceTools registers all service-related tools with the server
func RegisterServiceTools(s kai.ServerInterface, cm kai.ClusterManager) {
	factory := NewDefaultServiceFactory()
	RegisterServiceToolsWithFactory(s, cm, factory)
}

// RegisterServiceToolsWithFactory registers all service-related tools with the server using the provided factory
func RegisterServiceToolsWithFactory(s kai.ServerInterface, cm kai.ClusterManager, factory ServiceFactory) {
	listServiceTool := mcp.NewTool("list_services",
		mcp.WithDescription("List services"),
		readOnlyAnnotation("List services"), pagingParams(),
		mcp.WithBoolean("all_namespaces"),
		mcp.WithString("namespace",
			mcp.Description(descNamespace),
		),
		mcp.WithString("label_selector",
			mcp.Description(descLabelSelector),
		),
	)

	s.AddTool(listServiceTool, listServicesHandler(cm, factory))

	getServiceTool := mcp.NewTool("get_service",
		mcp.WithDescription("Get details of a service"),
		readOnlyAnnotation("Get service"),
		mcp.WithString("name",
			mcp.Required(),
		),
		mcp.WithString("namespace",
			mcp.Description(descNamespace),
		),
	)

	s.AddTool(getServiceTool, getServiceHandler(cm, factory))

	createServiceTool := mcp.NewTool("create_service",
		mcp.WithDescription("Create a service"),
		creationAnnotation("Create service"),
		mcp.WithString("name",
			mcp.Required(),
		),
		mcp.WithString("namespace",
			mcp.Description(descNamespace),
		),
		mcp.WithString("type",
			mcp.Description("Service type (ClusterIP, NodePort, LoadBalancer, ExternalName)"),
		),
		mcp.WithObject("selector",
			mcp.Description("Pod selector as key-value pairs to route traffic to"),
		),
		mcp.WithArray("ports",
			mcp.Required(),
			mcp.Description("Objects with port, and optionally name, targetPort, nodePort and protocol"),
			mcp.Items(map[string]any{"type": "object"}),
		),
		mcp.WithObject("labels"),
		mcp.WithString("cluster_ip",
			mcp.Description("ClusterIP to assign to the service (leave empty for auto-assignment)"),
		),
		mcp.WithArray("external_ips",
			mcp.Description("External IPs for the service"),
			mcp.WithStringItems(),
		),
		mcp.WithString("external_name",
			mcp.Description("External name for ExternalName service type"),
		),
		mcp.WithString("session_affinity",
			mcp.Description("Session affinity (None, ClientIP)"),
		),
	)

	s.AddTool(createServiceTool, createServiceHandler(cm, factory))

	deleteServiceTool := mcp.NewTool("delete_service",
		mcp.WithDescription("Delete services by name or labels"),
		destructiveAnnotation("Delete service"),
		mcp.WithString("name",
			mcp.Description("Required unless labels is set"),
		),
		mcp.WithObject("labels",
			mcp.Description("Deletes every matching service. Ignored when name is set"),
		),
		mcp.WithString("namespace",
			mcp.Description(descNamespace),
		),
	)

	s.AddTool(deleteServiceTool, deleteServiceHandler(cm, factory))

	updateServiceTool := mcp.NewTool("update_service",
		mcp.WithDescription("Update an existing service"),
		idempotentMutationAnnotation("Update service"),
		mcp.WithString("name",
			mcp.Required(),
		),
		mcp.WithString("namespace",
			mcp.Description(descNamespace),
		),
		mcp.WithString("type",
			mcp.Description("Service type (ClusterIP, NodePort, LoadBalancer, ExternalName)"),
		),
		mcp.WithObject("labels",
			mcp.Description(descUpdateLabels),
		),
		mcp.WithObject("selector",
			mcp.Description("Replaces the existing selector"),
		),
		mcp.WithArray("ports",
			mcp.Description("Objects with port, and optionally name, targetPort, nodePort and protocol. Replaces all existing ports"),
			mcp.Items(map[string]any{"type": "object"}),
		),
		mcp.WithString("cluster_ip",
			mcp.Description("ClusterIP address"),
		),
		mcp.WithArray("external_ips",
			mcp.Description("External IP addresses"),
			mcp.WithStringItems(),
		),
		mcp.WithString("external_name",
			mcp.Description("External name for ExternalName service type"),
		),
		mcp.WithString("session_affinity",
			mcp.Description("Session affinity (None or ClientIP)"),
		),
	)

	s.AddTool(updateServiceTool, updateServiceHandler(cm, factory))

	patchServiceTool := mcp.NewTool("patch_service",
		mcp.WithDescription("Apply a partial update to an existing service"),
		idempotentMutationAnnotation("Patch service"),
		mcp.WithString("name",
			mcp.Required(),
		),
		mcp.WithString("namespace",
			mcp.Description(descNamespace),
		),
		mcp.WithObject("patch",
			mcp.Required(),
			mcp.Description("Any of labels, selector, type and externalIPs, at the top level. Labels and selector are merged with the existing ones"),
		),
	)

	s.AddTool(patchServiceTool, patchServiceHandler(cm, factory))
}

func listServicesHandler(cm kai.ClusterManager, factory ServiceFactory) toolHandler {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		slog.Debug("tool invoked", slog.String("tool", "list_services"))

		namespace, allNamespaces := listScopeFromRequest(request, cm)

		labelSelector := request.GetString("label_selector", "")

		params := kai.ServiceParams{
			Namespace: namespace, // will be used if allNamespaces is false
			Page:      pageFromRequest(request),
		}
		service := factory.NewService(params)

		resultText, err := service.List(ctx, cm, allNamespaces, labelSelector)
		if err != nil {
			slog.Warn("failed to list services",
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

func getServiceHandler(cm kai.ClusterManager, factory ServiceFactory) toolHandler {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		slog.Debug("tool invoked", slog.String("tool", "get_service"))

		name, err := nameFromRequest(request)
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}

		namespace := namespaceFromRequest(request, cm)

		params := kai.ServiceParams{
			Name:      name,
			Namespace: namespace,
		}

		service := factory.NewService(params)

		resultText, err := service.Get(ctx, cm)
		if err != nil {
			slog.Warn("failed to get service",
				slog.String("name", name),
				slog.String("namespace", namespace),
				slog.String("error", err.Error()),
			)
			return mcp.NewToolResultError(err.Error()), nil
		}

		return mcp.NewToolResultText(resultText), nil
	}
}

func createServiceHandler(cm kai.ClusterManager, factory ServiceFactory) toolHandler {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		slog.Debug("tool invoked", slog.String("tool", "create_service"))

		params, err := newServiceParams(request, cm)
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}

		service := factory.NewService(params)
		result, err := service.Create(ctx, cm)
		if err != nil {
			slog.Warn("failed to create service",
				slog.String("name", params.Name),
				slog.String("namespace", params.Namespace),
				slog.String("error", err.Error()),
			)
			return mcp.NewToolResultError(err.Error()), nil
		}

		return mcp.NewToolResultText(result), nil
	}
}

func newServiceParams(request mcp.CallToolRequest, cm kai.ClusterManager) (kai.ServiceParams, error) {
	name, err := nameFromRequest(request)
	if err != nil {
		return kai.ServiceParams{}, err
	}

	if request.GetArguments()["ports"] == nil {
		return kai.ServiceParams{}, errors.New(errMissingPorts)
	}
	portsArg, _ := request.GetArguments()["ports"].([]interface{})
	if len(portsArg) == 0 {
		return kai.ServiceParams{}, errors.New(errEmptyPorts)
	}
	ports, err := parseServicePorts(portsArg)
	if err != nil {
		return kai.ServiceParams{}, fmt.Errorf("invalid ports configuration: %w", err)
	}

	params := kai.ServiceParams{
		Name:            name,
		Namespace:       namespaceFromRequest(request, cm),
		Ports:           ports,
		Type:            cmp.Or(request.GetString("type", ""), "ClusterIP"),
		ClusterIP:       request.GetString("cluster_ip", ""),
		ExternalName:    request.GetString("external_name", ""),
		SessionAffinity: request.GetString("session_affinity", ""),
	}
	setArg(request, "selector", &params.Selector)
	setArg(request, "labels", &params.Labels)
	for _, ip := range optionalStrings(request, "external_ips") {
		if ip != "" {
			params.ExternalIPs = append(params.ExternalIPs, ip)
		}
	}

	return params, validateServiceParams(params)
}

func validateServiceParams(params kai.ServiceParams) error {
	switch params.Type {
	case "ClusterIP", "NodePort", "LoadBalancer", "ExternalName":
	default:
		return fmt.Errorf("invalid service type: %s", params.Type)
	}

	switch params.SessionAffinity {
	case "", "None", "ClientIP":
	default:
		return fmt.Errorf("invalid session affinity: %s", params.SessionAffinity)
	}

	if params.Type == "ExternalName" && params.ExternalName == "" {
		return errors.New("ExternalName must be specified for ExternalName service type")
	}
	return nil
}

func deleteServiceHandler(cm kai.ClusterManager, factory ServiceFactory) toolHandler {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		slog.Debug("tool invoked", slog.String("tool", "delete_service"))

		params, err := serviceToDelete(request, cm)
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}

		service := factory.NewService(params)
		result, err := service.Delete(ctx, cm)
		if err != nil {
			slog.Warn("failed to delete service",
				slog.String("name", params.Name),
				slog.String("namespace", params.Namespace),
				slog.String("error", err.Error()),
			)
			return mcp.NewToolResultError(err.Error()), nil
		}

		return mcp.NewToolResultText(result), nil
	}
}

// serviceToDelete selects by name, by labels, or by both.
func serviceToDelete(request mcp.CallToolRequest, cm kai.ClusterManager) (kai.ServiceParams, error) {
	params := kai.ServiceParams{Namespace: namespaceFromRequest(request, cm)}

	args := request.GetArguments()
	_, hasName := args["name"]
	_, hasLabels := args["labels"]
	if !hasName && !hasLabels {
		return params, errors.New(errNoNameOrLabelsParams)
	}

	if args["name"] != nil {
		setArg(request, "name", &params.Name)
		if params.Name == "" {
			return params, errors.New(errEmptyName)
		}
	}

	if args["labels"] != nil {
		labels, ok := args["labels"].(map[string]interface{})
		if !ok {
			return params, errors.New(errMissingLabels)
		}
		if len(labels) == 0 {
			return params, errors.New(errEmptyLabels)
		}
		params.Labels = labels
	}

	return params, nil
}

func parseServicePorts(items []interface{}) ([]kai.ServicePort, error) {
	ports := make([]kai.ServicePort, 0, len(items))
	for i, item := range items {
		port, err := parseServicePort(item)
		if err != nil {
			return nil, fmt.Errorf("port %d: %w", i, err)
		}
		ports = append(ports, port)
	}
	return ports, nil
}

func parseServicePort(item interface{}) (kai.ServicePort, error) {
	fields, ok := item.(map[string]interface{})
	if !ok {
		return kai.ServicePort{}, errors.New("must be an object")
	}

	number, err := parseServicePortNumber(fields["port"])
	if err != nil {
		return kai.ServicePort{}, err
	}
	targetPort, err := parseTargetPort(fields["targetPort"], number)
	if err != nil {
		return kai.ServicePort{}, err
	}
	nodePort, err := parseNodePort(fields["nodePort"])
	if err != nil {
		return kai.ServicePort{}, err
	}

	port := kai.ServicePort{Port: number, TargetPort: targetPort, NodePort: nodePort, Protocol: "TCP"}
	if name, ok := fields["name"].(string); ok {
		port.Name = name
	}
	if protocol, ok := fields["protocol"].(string); ok && protocol != "" {
		switch protocol {
		case "TCP", "UDP", "SCTP", "tcp", "udp", "sctp":
			port.Protocol = protocol
		default:
			return kai.ServicePort{}, fmt.Errorf("invalid protocol: %s", protocol)
		}
	}
	return port, nil
}

func parseServicePortNumber(value interface{}) (int32, error) {
	var number int32
	switch v := value.(type) {
	case nil:
		return 0, errors.New("required field 'port' is missing")
	case float64:
		number = int32(v)
	case int:
		number = int32(v)
	case string:
		n, err := strconv.ParseInt(v, 10, 32)
		if err != nil {
			return 0, fmt.Errorf("invalid port number: %w", err)
		}
		number = int32(n)
	default:
		return 0, fmt.Errorf("unsupported port type: %T", v)
	}

	if number <= 0 || number > 65535 {
		return 0, errors.New("port number must be between 1 and 65535")
	}
	return number, nil
}

// parseTargetPort returns a number, or the name of a container port.
func parseTargetPort(value interface{}, fallback int32) (interface{}, error) {
	var number float64
	switch v := value.(type) {
	case nil:
		return fallback, nil
	case float64:
		number = v
	case int:
		number = float64(v)
	case string:
		n, err := strconv.ParseInt(v, 10, 32)
		if err != nil {
			return v, nil
		}
		number = float64(n)
	default:
		return nil, fmt.Errorf("unsupported targetPort type: %T", v)
	}

	if number <= 0 || number > 65535 {
		return nil, errors.New("targetPort must be between 1 and 65535")
	}
	return int32(number), nil
}

func parseNodePort(value interface{}) (int32, error) {
	var number int32
	switch v := value.(type) {
	case nil:
		return 0, nil
	case float64:
		number = int32(v)
	case int:
		number = int32(v)
	case string:
		n, err := strconv.ParseInt(v, 10, 32)
		if err != nil {
			return 0, fmt.Errorf("invalid nodePort: %w", err)
		}
		number = int32(n)
	default:
		return 0, fmt.Errorf("unsupported nodePort type: %T", v)
	}

	// The API server's default range.
	if number < 30000 || number > 32767 {
		return 0, errors.New("nodePort must be between 30000 and 32767")
	}
	return number, nil
}

func updateServiceHandler(cm kai.ClusterManager, factory ServiceFactory) toolHandler {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		name, err := nameFromRequest(request)
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}

		namespace := namespaceFromRequest(request, cm)

		params := kai.ServiceParams{
			Name:      name,
			Namespace: namespace,
		}

		setArg(request, "type", &params.Type)
		setArg(request, "labels", &params.Labels)
		setArg(request, "selector", &params.Selector)

		if portsArg, ok := request.GetArguments()["ports"].([]interface{}); ok && len(portsArg) > 0 {
			ports, err := parseServicePorts(portsArg)
			if err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}
			params.Ports = ports
		}

		setArg(request, "cluster_ip", &params.ClusterIP)

		params.ExternalIPs = optionalStrings(request, "external_ips")

		setArg(request, "external_name", &params.ExternalName)
		setArg(request, "session_affinity", &params.SessionAffinity)

		service := factory.NewService(params)
		resultText, err := service.Update(ctx, cm)
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}

		return mcp.NewToolResultText(resultText), nil
	}
}

func patchServiceHandler(cm kai.ClusterManager, factory ServiceFactory) toolHandler {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		name, err := nameFromRequest(request)
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}

		patchArg, ok := request.GetArguments()["patch"]
		if !ok || patchArg == nil {
			return mcp.NewToolResultError("missing required parameter: patch"), nil
		}

		patchData, ok := patchArg.(map[string]interface{})
		if !ok {
			return mcp.NewToolResultError("patch parameter must be an object"), nil
		}

		namespace := namespaceFromRequest(request, cm)

		params := kai.ServiceParams{
			Name:      name,
			Namespace: namespace,
		}

		service := factory.NewService(params)
		resultText, err := service.Patch(ctx, cm, patchData)
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}

		return mcp.NewToolResultText(resultText), nil
	}
}
