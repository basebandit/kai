package tools

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/mark3labs/mcp-go/mcp"
)

// containerPortFromRequest accepts "8080", "8080/UDP" and the number 8080.
func containerPortFromRequest(request mcp.CallToolRequest) (string, error) {
	var port string
	switch v := request.GetArguments()["container_port"].(type) {
	case nil:
		return "", nil
	case string:
		port = v
	case float64:
		port = strconv.FormatFloat(v, 'f', -1, 64)
	default:
		return "", fmt.Errorf("invalid container_port: must be a string such as \"8080/UDP\"")
	}
	if port == "" {
		return "", nil
	}
	return port, validateContainerPort(port)
}

// validateContainerPort checks if the containerPort string has the correct format
// Returns true if valid, false if invalid
func validateContainerPort(port string) error {
	parts := strings.Split(port, "/")
	if len(parts) > 2 {
		return fmt.Errorf("invalid container port format: %s", port)
	}

	portNum, err := strconv.Atoi(parts[0])
	if err != nil || portNum <= 0 || portNum > 65535 {
		return fmt.Errorf("invalid port %q. Port must be a number between 1 and 65535", parts[0])
	}

	if len(parts) == 2 {
		protocol := strings.ToUpper(parts[1])
		if protocol != "TCP" && protocol != "UDP" && protocol != "SCTP" {
			return fmt.Errorf("invalid protocol: %s. Must be TCP, UDP, or SCTP", parts[1])
		}
	}

	return nil
}

const descImagePullPolicy = "Image pull policy (Always, IfNotPresent, Never)"

// validateImagePullPolicy checks if the image pull policy is one of "Always", "IfNotPresent", or "Never"
func validateImagePullPolicy(policy string) error {
	validPolicies := map[string]bool{
		"Always":       true,
		"IfNotPresent": true,
		"Never":        true,
	}
	if !validPolicies[policy] {
		return fmt.Errorf("invalid image_pull_policy: %s. Must be one of: Always, IfNotPresent, Never", policy)
	}
	return nil
}

func setImagePullPolicy(request mcp.CallToolRequest, dst *string) error {
	policy, ok := request.GetArguments()["image_pull_policy"].(string)
	if !ok {
		return nil
	}
	*dst = policy
	return validateImagePullPolicy(policy)
}

// validateRestartPolicy checks if the restart policy is one of "Always", "OnFailure", or "Never"
func validateRestartPolicy(policy string) error {
	validPolicies := map[string]bool{
		"Always":    true,
		"OnFailure": true,
		"Never":     true,
	}
	if !validPolicies[policy] {
		return fmt.Errorf("invalid restart_policy: %s. Must be one of: Always, OnFailure, Never", policy)
	}
	return nil
}

// validateSecretType validates if secret type is a known built-in kubernetes secret type
func validateSecretType(typeArg string) error {
	builtInTypes := []string{
		"Opaque",                              // arbitrary user-defined data
		"kubernetes.io/service-account-token", // ServiceAccount token
		"kubernetes.io/dockercfg",             // serialized ~/.dockercfg file
		"kubernetes.io/dockerconfigjson",      // serialized ~/.docker/config.json file
		"kubernetes.io/basic-auth",            // credentials for basic authentication
		"kubernetes.io/ssh-auth",              // credentials for SSH authentication
		"kubernetes.io/tls",                   // data for a TLS client or server
		"bootstrap.kubernetes.io/token",       // bootstrap token data
	}

	for _, builtInType := range builtInTypes {
		if typeArg == builtInType {
			return nil
		}
	}

	return fmt.Errorf("invalid secret type: %s. Must be one of: %s", typeArg, strings.Join(builtInTypes, ", "))
}

func validateReplicas(replicas float64) error {
	if replicas < 0 || replicas > math.MaxInt32 || replicas != math.Trunc(replicas) {
		return fmt.Errorf("invalid replicas: %v. Must be a whole number, 0 or more", replicas)
	}
	return nil
}
