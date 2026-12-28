package tools

const (
	// Common test resource names
	testPodName        = "test-pod"
	nonexistentPodName = "non-existent-pod"
	testSecretName     = "test-secret"
	testConfigMapName  = "test-configmap"

	// Namespace constants
	defaultNamespace = "default"
	testNamespace    = "test-namespace"

	// Image constants
	nginxPodName = "nginx-pod"
	nginxImage   = "nginx:latest"
	myAppImage   = "myapp:v1.2.3"

	// Secret type constants
	//#nosec G101 -- This is a Kubernetes secret type string, not a credential
	tlsSecretType = "kubernetes.io/tls"
	//#nosec G101 -- This is a Kubernetes secret type string, not a credential
	dockerSecretType  = "kubernetes.io/dockerconfigjson"
	invalidSecretType = "invalid/secret-type"

	// Format strings
	deploymentCreatedFmt = "Deployment %q created successfully in namespace %q with %d replica(s)"
	deleteSuccessMsgFmt  = "Successfully delete pod %q in namespace %q"

	// Configuration constants
	defaultContainerPort  = "8080/TCP"
	alwaysImagePullPolicy = "Always"
	registrySecretName    = "registry-secret"

	// Error messages
	errConnectionFailed = "connection failed"
	errQuotaExceeded    = "failed to create deployment: resource quota exceeded"
)

// Messages that requiredString builds.
const (
	errMissingName  = "required parameter 'name' is missing"
	errMissingImage = "required parameter 'image' is missing"
	errEmptyImage   = "parameter 'image' must be a non-empty string"
)
