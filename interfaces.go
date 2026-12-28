package kai

import (
	"context"
	"time"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
	"k8s.io/apimachinery/pkg/api/meta"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes"
)

// ServerInterface defines the contract for an mcp server that can register and handle tools.
// Implementations of this interface can register tool handlers and serve MCP Call requests.
type ServerInterface interface {
	AddTool(mcp.Tool, server.ToolHandlerFunc)
	Serve(ctx context.Context) error
}

// ClusterManager defines the contract for managing Kubernetes clusters.
type ClusterManager interface {
	GetClient(string) (kubernetes.Interface, error)
	GetCurrentClient() (kubernetes.Interface, error)
	GetCurrentContext() string
	GetCurrentDynamicClient() (dynamic.Interface, error)
	GetCurrentNamespace() string
	GetCurrentRESTMapper() (meta.RESTMapper, error)
	GetDynamicClient(string) (dynamic.Interface, error)
	ListClusters() []string
	LoadKubeConfig(ctx context.Context, name, path string) error
	SetCurrentContext(string) error
	DeleteContext(string) error
	GetContextInfo(string) (*ContextInfo, error)
	RenameContext(string, string) error
	ListContexts() []*ContextInfo
	SetCurrentNamespace(string)
}

// NamespaceOperator defines the operations needed for namespace management
type NamespaceOperator interface {
	Create(ctx context.Context, cm ClusterManager) (string, error)
	Get(ctx context.Context, cm ClusterManager) (string, error)
	List(ctx context.Context, cm ClusterManager, labelSelector string) (string, error)
	Delete(ctx context.Context, cm ClusterManager) (string, error)
	Update(ctx context.Context, cm ClusterManager) (string, error)
}

// PodOperator defines the operations needed for pod management
type PodOperator interface {
	Create(ctx context.Context, cm ClusterManager) (string, error)
	Get(ctx context.Context, cm ClusterManager) (string, error)
	List(ctx context.Context, cm ClusterManager, limit int64, labelSelector, fieldSelector string) (string, error)
	Delete(ctx context.Context, cm ClusterManager, force bool) (string, error)
	StreamLogs(ctx context.Context, cm ClusterManager, tailLines int64, previous bool, since *time.Duration) (string, error)
}

// DeploymentOperator defines the operations needed for deployment management
type DeploymentOperator interface {
	Create(ctx context.Context, cm ClusterManager) (string, error)
	Get(ctx context.Context, cm ClusterManager) (string, error)
	Update(ctx context.Context, cm ClusterManager) (string, error)
	Describe(ctx context.Context, cm ClusterManager) (string, error)
	List(ctx context.Context, cm ClusterManager, allNamespaces bool, labelSelector string) (string, error)
	Delete(ctx context.Context, cm ClusterManager) (string, error)
	Scale(ctx context.Context, cm ClusterManager) (string, error)
	RolloutStatus(ctx context.Context, cm ClusterManager) (string, error)
	RolloutHistory(ctx context.Context, cm ClusterManager) (string, error)
	RolloutUndo(ctx context.Context, cm ClusterManager, revision int64) (string, error)
	RolloutRestart(ctx context.Context, cm ClusterManager) (string, error)
	RolloutPause(ctx context.Context, cm ClusterManager) (string, error)
	RolloutResume(ctx context.Context, cm ClusterManager) (string, error)
}

// ServiceOperator defines the operations needed for service management
type ServiceOperator interface {
	Create(ctx context.Context, cm ClusterManager) (string, error)
	Get(ctx context.Context, cm ClusterManager) (string, error)
	Delete(ctx context.Context, cm ClusterManager) (string, error)
	List(ctx context.Context, cm ClusterManager, allNamespaces bool, labelSelector string) (string, error)
	Update(ctx context.Context, cm ClusterManager) (string, error)
	Patch(ctx context.Context, cm ClusterManager, patchData map[string]interface{}) (string, error)
}

// ConfigMapOperator defines the operations needed for ConfigMap management
type ConfigMapOperator interface {
	Create(ctx context.Context, cm ClusterManager) (string, error)
	Get(ctx context.Context, cm ClusterManager) (string, error)
	List(ctx context.Context, cm ClusterManager, allNamespaces bool, labelSelector string) (string, error)
	Delete(ctx context.Context, cm ClusterManager) (string, error)
	Update(ctx context.Context, cm ClusterManager) (string, error)
}

// SecretOperator defines the operations needed for Secret management
type SecretOperator interface {
	Create(ctx context.Context, cm ClusterManager) (string, error)
	Get(ctx context.Context, cm ClusterManager) (string, error)
	List(ctx context.Context, cm ClusterManager, allNamespaces bool, labelSelector string) (string, error)
	Delete(ctx context.Context, cm ClusterManager) (string, error)
	Update(ctx context.Context, cm ClusterManager) (string, error)
}

// JobOperator defines the operations needed for Job management
type JobOperator interface {
	Create(ctx context.Context, cm ClusterManager) (string, error)
	Get(ctx context.Context, cm ClusterManager) (string, error)
	List(ctx context.Context, cm ClusterManager, allNamespaces bool, labelSelector string) (string, error)
	Delete(ctx context.Context, cm ClusterManager) (string, error)
	Update(ctx context.Context, cm ClusterManager) (string, error)
}

// CronJobOperator defines the operations needed for CronJob management
type CronJobOperator interface {
	Create(ctx context.Context, cm ClusterManager) (string, error)
	Get(ctx context.Context, cm ClusterManager) (string, error)
	List(ctx context.Context, cm ClusterManager, allNamespaces bool, labelSelector string) (string, error)
	Delete(ctx context.Context, cm ClusterManager) (string, error)
	Update(ctx context.Context, cm ClusterManager) (string, error)
	SetSuspended(ctx context.Context, cm ClusterManager, suspend bool) (string, error)
}

// IngressOperator defines the operations needed for Ingress management
type IngressOperator interface {
	Create(ctx context.Context, cm ClusterManager) (string, error)
	Get(ctx context.Context, cm ClusterManager) (string, error)
	List(ctx context.Context, cm ClusterManager, allNamespaces bool, labelSelector string) (string, error)
	Delete(ctx context.Context, cm ClusterManager) (string, error)
	Update(ctx context.Context, cm ClusterManager) (string, error)
}
