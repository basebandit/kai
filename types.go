package kai

// ContextInfo holds detailed information about the cluster.
type ContextInfo struct {
	Name       string
	Cluster    string
	User       string
	Namespace  string
	ServerURL  string
	ConfigPath string
	// SourceName is the context's name inside the kubeconfig at ConfigPath. It
	// differs from Name, which carries the load prefix and can be renamed.
	SourceName string
	IsActive   bool
}

// DeploymentParams holds all possible deployment configuration parameters
type DeploymentParams struct {
	Name             string
	Namespace        string
	Image            string
	Replicas         float64
	Labels           map[string]interface{}
	ContainerPort    string
	Env              map[string]interface{}
	ImagePullPolicy  string
	ImagePullSecrets []interface{}

	// Page selects which part of a List to return.
	Page Page
}

// PodParams holds all possible pod configuration parameters
type PodParams struct {
	Name               string
	Namespace          string
	Image              string
	Command            []interface{}
	Args               []interface{}
	Labels             map[string]interface{}
	ContainerName      string
	ContainerPort      string
	Env                map[string]interface{}
	ImagePullPolicy    string
	ImagePullSecrets   []interface{}
	RestartPolicy      string
	NodeSelector       map[string]interface{}
	ServiceAccountName string
	Volumes            []interface{}
	VolumeMounts       []interface{}

	// Page selects which part of a List to return.
	Page Page
}

// ServiceParams holds all possible service configuration parameters
type ServiceParams struct {
	Name            string
	Namespace       string
	Labels          map[string]interface{}
	Selector        map[string]interface{}
	Type            string
	Ports           []ServicePort
	ClusterIP       string
	ExternalIPs     []string
	ExternalName    string
	SessionAffinity string

	// Page selects which part of a List to return.
	Page Page
}

// ServicePort represents a service port configuration
type ServicePort struct {
	Name       string
	Port       int32
	TargetPort interface{} // Can be int32 or string
	NodePort   int32
	Protocol   string
}

// NamespaceParams holds all possible namespace configuration parameters
type NamespaceParams struct {
	Name        string
	Labels      map[string]interface{}
	Annotations map[string]interface{}
}

// ConfigMapParams holds all possible configmap configuration parameters
type ConfigMapParams struct {
	Name        string
	Namespace   string
	Data        map[string]interface{}
	BinaryData  map[string]interface{}
	Labels      map[string]interface{}
	Annotations map[string]interface{}

	// Page selects which part of a List to return.
	Page Page
}

// SecretParams holds all possible secret configuration parameters
type SecretParams struct {
	Name        string
	Namespace   string
	Type        string
	Data        map[string]interface{}
	StringData  map[string]interface{}
	Labels      map[string]interface{}
	Annotations map[string]interface{}

	// Page selects which part of a List to return.
	Page Page
}

// JobParams holds all possible job configuration parameters
type JobParams struct {
	Name             string
	Namespace        string
	Image            string
	Command          []interface{}
	Args             []interface{}
	RestartPolicy    string
	BackoffLimit     *int32
	Completions      *int32
	Parallelism      *int32
	Labels           map[string]interface{}
	Env              map[string]interface{}
	ImagePullPolicy  string
	ImagePullSecrets []interface{}

	// Page selects which part of a List to return.
	Page Page
}

// CronJobParams holds all possible cronjob configuration parameters
type CronJobParams struct {
	Name                       string
	Namespace                  string
	Schedule                   string
	Image                      string
	Command                    []interface{}
	Args                       []interface{}
	RestartPolicy              string
	ConcurrencyPolicy          string
	Suspend                    *bool
	SuccessfulJobsHistoryLimit *int32
	FailedJobsHistoryLimit     *int32
	StartingDeadlineSeconds    *int64
	BackoffLimit               *int32
	Labels                     map[string]interface{}
	Env                        map[string]interface{}
	ImagePullPolicy            string
	ImagePullSecrets           []interface{}

	// Page selects which part of a List to return.
	Page Page
}

// IngressParams holds all possible ingress configuration parameters
type IngressParams struct {
	Name             string
	Namespace        string
	IngressClassName string
	Labels           map[string]interface{}
	Annotations      map[string]interface{}
	Rules            []IngressRule
	TLS              []IngressTLS
	DefaultBackend   *IngressBackend

	// Page selects which part of a List to return.
	Page Page
}

// IngressRule represents an ingress rule configuration
type IngressRule struct {
	Host  string
	Paths []IngressPath
}

// IngressPath represents a path within an ingress rule
type IngressPath struct {
	Path        string
	PathType    string
	ServiceName string
	ServicePort interface{} // Can be int32 or string
}

// IngressTLS represents TLS configuration for an ingress
type IngressTLS struct {
	Hosts      []string
	SecretName string
}

// IngressBackend represents a default backend configuration
type IngressBackend struct {
	ServiceName string
	ServicePort interface{} // Can be int32 or string
}

// PVCParams holds all possible PersistentVolumeClaim configuration parameters
type PVCParams struct {
	Name             string
	Namespace        string
	StorageClassName string
	AccessModes      []string
	Storage          string // requested storage, e.g. "1Gi"
	VolumeMode       string // Filesystem or Block
	Labels           map[string]interface{}
	Annotations      map[string]interface{}
}

// Page selects a part of a long list. The zero value means the first page at the
// default size.
type Page struct {
	Limit    int64
	Continue string // token from the previous page
}
