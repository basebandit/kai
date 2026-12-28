package cluster

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/basebandit/kai"
	"k8s.io/apimachinery/pkg/api/meta"
	"k8s.io/client-go/discovery"
	"k8s.io/client-go/discovery/cached/memory"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/restmapper"
	"k8s.io/client-go/tools/clientcmd"
)

// Manager maintains connections to Kubernetes clusters. It is safe for
// concurrent use: HTTP transports serve tool calls in parallel.
type Manager struct {
	// mu guards every field below it up to requestTimeout. It is never held
	// across a call to a Kubernetes API server.
	mu               sync.RWMutex
	kubeconfigs      map[string]string
	restConfigs      map[string]*rest.Config
	clients          map[string]kubernetes.Interface
	dynamicClients   map[string]dynamic.Interface
	restMappers      map[string]meta.RESTMapper
	contexts         map[string]*kai.ContextInfo
	currentContext   string
	currentNamespace string

	requestTimeout time.Duration
	userAgent      string
	qps            float32
	burst          int
	guard          guard

	// pfMu guards the port-forward fields.
	pfMu       sync.RWMutex
	pfSessions map[string]*PortForwardSession
	pfCounter  int
}

// Option configures a Manager.
type Option func(*Manager)

// WithRequestTimeout sets the per-request timeout applied to every Kubernetes
// API client created by the Manager. Zero or negative values are ignored and
// the 30 s default is kept.
func WithRequestTimeout(d time.Duration) Option {
	return func(cm *Manager) {
		if d > 0 {
			cm.requestTimeout = d
		}
	}
}

// New creates a new cluster Manager. Without options the default request
// timeout is 30 seconds.
func New(opts ...Option) *Manager {
	cm := &Manager{
		kubeconfigs:      make(map[string]string),
		restConfigs:      make(map[string]*rest.Config),
		clients:          make(map[string]kubernetes.Interface),
		dynamicClients:   make(map[string]dynamic.Interface),
		restMappers:      make(map[string]meta.RESTMapper),
		contexts:         make(map[string]*kai.ContextInfo),
		currentNamespace: "default",
		requestTimeout:   30 * time.Second,
		pfSessions:       make(map[string]*PortForwardSession),
	}
	for _, opt := range opts {
		opt(cm)
	}
	return cm
}

// RequestTimeout returns the per-request timeout configured on this Manager.
func (cm *Manager) RequestTimeout() time.Duration {
	return cm.requestTimeout
}

// LoadInClusterConfig loads the in-cluster Kubernetes configuration
// This is used when kai is running inside a Kubernetes pod
func (cm *Manager) LoadInClusterConfig(ctx context.Context, name string) error {
	if name == "" {
		name = "in-cluster"
	}

	if cm.hasContext(name) {
		return fmt.Errorf("context %s already exists", name)
	}

	config, err := rest.InClusterConfig()
	if err != nil {
		return fmt.Errorf("failed to load in-cluster config: %w", err)
	}

	clients, err := cm.clientsForConfig(config)
	if err != nil {
		return err
	}

	if err := testConnection(ctx, clients.typed); err != nil {
		return err
	}

	// Detect the namespace from the service account namespace file
	namespace := detectInClusterNamespace("")

	contextInfo := &kai.ContextInfo{
		Name:       name,
		Cluster:    "in-cluster",
		User:       "service-account",
		Namespace:  namespace,
		ServerURL:  config.Host,
		ConfigPath: "",
		IsActive:   true,
	}

	cm.mu.Lock()
	defer cm.mu.Unlock()

	if _, exists := cm.contexts[name]; exists {
		return fmt.Errorf("context %s already exists", name)
	}

	cm.kubeconfigs[name] = ""
	cm.restConfigs[name] = config
	cm.clients[name] = clients.typed
	cm.dynamicClients[name] = clients.dynamic
	cm.restMappers[name] = clients.mapper
	cm.contexts[name] = contextInfo
	cm.currentContext = name

	slog.Info("in-cluster config loaded",
		slog.String("context", name),
		slog.String("server", config.Host),
	)

	return nil
}

// WithUserAgent sets the client name that API server audit logs record.
func WithUserAgent(userAgent string) Option {
	return func(cm *Manager) {
		cm.userAgent = userAgent
	}
}

// WithRateLimit caps the requests per second sent to each cluster, with bursts
// of up to burst. client-go's defaults (5 and 10) suit a single controller, not
// a server that several agents share.
func WithRateLimit(qps float32, burst int) Option {
	return func(cm *Manager) {
		cm.qps = qps
		cm.burst = burst
	}
}

// LoadKubeConfig loads the kubeconfig at path into the manager. An empty path
// follows kubectl: the files listed in KUBECONFIG are merged, and without that
// variable ~/.kube/config is used.
func (cm *Manager) LoadKubeConfig(ctx context.Context, name, path string) error {
	if err := validateInputs(name, path); err != nil {
		return err
	}

	rules, err := loadingRules(path)
	if err != nil {
		return err
	}

	if cm.hasContext(name) {
		return fmt.Errorf("context %s already exists", name)
	}

	contexts, currentContext, err := readKubeconfigContexts(rules)
	if err != nil {
		return err
	}

	loaded, err := cm.clientsForContexts(rules, contexts, currentContext)
	if err != nil {
		return err
	}
	current, ok := loaded[currentContext]
	if !ok {
		return fmt.Errorf("kubeconfig %s has no usable current-context", rulesPath(rules))
	}
	if err := testConnection(ctx, current.typed); err != nil {
		return err
	}

	cm.mu.Lock()
	defer cm.mu.Unlock()

	for sourceName, clients := range loaded {
		uniqueName := fmt.Sprintf("%s-%s", name, sourceName)
		if _, exists := cm.contexts[uniqueName]; exists {
			continue
		}
		contextInfo := contexts[sourceName]
		contextInfo.Name = uniqueName
		cm.kubeconfigs[uniqueName] = rulesPath(rules)
		cm.restConfigs[uniqueName] = clients.config
		cm.clients[uniqueName] = clients.typed
		cm.dynamicClients[uniqueName] = clients.dynamic
		cm.restMappers[uniqueName] = clients.mapper
		cm.contexts[uniqueName] = contextInfo
	}

	if cm.currentContext == "" {
		cm.currentContext = fmt.Sprintf("%s-%s", name, currentContext)
		cm.contexts[cm.currentContext].IsActive = true
	}

	return nil
}

// clientsForContexts gives each context its own clients. Sharing one set across
// the file would send every request to whichever cluster current-context pointed
// at. It skips contexts that do not work, except the current one.
func (cm *Manager) clientsForContexts(
	rules *clientcmd.ClientConfigLoadingRules,
	contexts map[string]*kai.ContextInfo,
	currentContext string,
) (map[string]*contextClients, error) {
	loaded := make(map[string]*contextClients, len(contexts))
	for name := range contexts {
		clients, err := cm.createClients(rules, name)
		switch {
		case err == nil:
			loaded[name] = clients
		case name == currentContext:
			return nil, err
		default:
			slog.Warn("skipping unusable kubeconfig context",
				slog.String("context", name),
				slog.String("error", err.Error()),
			)
		}
	}
	return loaded, nil
}

func (cm *Manager) hasContext(name string) bool {
	cm.mu.RLock()
	defer cm.mu.RUnlock()

	_, exists := cm.contexts[name]
	return exists
}

// DeleteContext removes a context from the manager
func (cm *Manager) DeleteContext(name string) error {
	cm.mu.Lock()
	defer cm.mu.Unlock()

	if _, exists := cm.contexts[name]; !exists {
		slog.Debug("context not found for deletion", slog.String("context", name))
		return fmt.Errorf("context %s not found", name)
	}

	delete(cm.contexts, name)
	delete(cm.clients, name)
	delete(cm.dynamicClients, name)
	delete(cm.restMappers, name)
	delete(cm.kubeconfigs, name)
	delete(cm.restConfigs, name)

	if cm.currentContext == name {
		cm.currentContext = ""
		// Fall back to the first remaining context by name so the outcome does
		// not depend on map iteration order.
		if remaining := slices.Sorted(maps.Keys(cm.contexts)); len(remaining) > 0 {
			cm.currentContext = remaining[0]
			cm.contexts[remaining[0]].IsActive = true
		}
	}

	slog.Info("context deleted", slog.String("context", name), slog.String("current", cm.currentContext))
	return nil
}

// GetContextInfo returns detailed information about a specific context
func (cm *Manager) GetContextInfo(name string) (*kai.ContextInfo, error) {
	cm.mu.RLock()
	defer cm.mu.RUnlock()

	contextInfo, exists := cm.contexts[name]
	if !exists {
		return nil, fmt.Errorf("context %s not found", name)
	}

	contextCopy := *contextInfo
	return &contextCopy, nil
}

// RenameContext renames an existing context
func (cm *Manager) RenameContext(oldName, newName string) error {
	cm.mu.Lock()
	defer cm.mu.Unlock()

	if oldName == newName {
		return errors.New("old and new context names cannot be the same")
	}

	contextInfo, exists := cm.contexts[oldName]
	if !exists {
		return fmt.Errorf("context %s not found", oldName)
	}

	if _, exists := cm.contexts[newName]; exists {
		return fmt.Errorf("context %s already exists", newName)
	}

	contextInfo.Name = newName
	cm.contexts[newName] = contextInfo
	cm.clients[newName] = cm.clients[oldName]
	cm.dynamicClients[newName] = cm.dynamicClients[oldName]
	cm.restMappers[newName] = cm.restMappers[oldName]
	cm.kubeconfigs[newName] = cm.kubeconfigs[oldName]
	cm.restConfigs[newName] = cm.restConfigs[oldName]

	delete(cm.contexts, oldName)
	delete(cm.clients, oldName)
	delete(cm.dynamicClients, oldName)
	delete(cm.restMappers, oldName)
	delete(cm.kubeconfigs, oldName)
	delete(cm.restConfigs, oldName)

	if cm.currentContext == oldName {
		cm.currentContext = newName
	}

	return nil
}

// ListContexts returns all available contexts
func (cm *Manager) ListContexts() []*kai.ContextInfo {
	cm.mu.RLock()
	defer cm.mu.RUnlock()

	contexts := make([]*kai.ContextInfo, 0, len(cm.contexts))
	for _, contextInfo := range cm.contexts {
		contextCopy := *contextInfo
		contexts = append(contexts, &contextCopy)
	}
	sort.Slice(contexts, func(i, j int) bool {
		return contexts[i].Name < contexts[j].Name
	})
	return contexts
}

// GetClient returns the Kubernetes client for a specific cluster
func (cm *Manager) GetClient(clusterName string) (kubernetes.Interface, error) {
	cm.mu.RLock()
	defer cm.mu.RUnlock()

	client, exists := cm.clients[clusterName]
	if !exists {
		return nil, fmt.Errorf("cluster %s not found", clusterName)
	}
	return client, nil
}

// GetDynamicClient returns the dynamic client for a specific cluster
func (cm *Manager) GetDynamicClient(clusterName string) (dynamic.Interface, error) {
	cm.mu.RLock()
	defer cm.mu.RUnlock()

	client, exists := cm.dynamicClients[clusterName]
	if !exists {
		return nil, fmt.Errorf("cluster %s not found", clusterName)
	}
	return client, nil
}

// GetCurrentClient returns the client for the current context
func (cm *Manager) GetCurrentClient() (kubernetes.Interface, error) {
	cm.mu.RLock()
	defer cm.mu.RUnlock()

	if len(cm.clients) == 0 {
		return nil, errors.New("no clusters configured - use the load_kubeconfig tool first")
	}

	if client, exists := cm.clients[cm.currentContext]; exists {
		return client, nil
	}

	return nil, errors.New("no active context - use the switch_context tool first")
}

// GetCurrentDynamicClient returns the dynamic client for the current context
func (cm *Manager) GetCurrentDynamicClient() (dynamic.Interface, error) {
	cm.mu.RLock()
	defer cm.mu.RUnlock()

	if len(cm.dynamicClients) == 0 {
		return nil, errors.New("no clusters configured - use the load_kubeconfig tool first")
	}

	if client, exists := cm.dynamicClients[cm.currentContext]; exists {
		return client, nil
	}

	return nil, errors.New("no active context - use the switch_context tool first")
}

// SetCurrentNamespace sets the current namespace
func (cm *Manager) SetCurrentNamespace(namespace string) {
	cm.mu.Lock()
	defer cm.mu.Unlock()

	if namespace == "" {
		namespace = "default"
	}
	cm.currentNamespace = namespace
}

// GetCurrentNamespace returns the current namespace
func (cm *Manager) GetCurrentNamespace() string {
	cm.mu.RLock()
	defer cm.mu.RUnlock()

	return cm.currentNamespace
}

// ListClusters returns a list of all configured clusters
func (cm *Manager) ListClusters() []string {
	cm.mu.RLock()
	defer cm.mu.RUnlock()

	clusters := make([]string, 0, len(cm.clients))
	for name := range cm.clients {
		clusters = append(clusters, name)
	}
	return clusters
}

// SetCurrentContext sets the current context and updates the kubeconfig file
func (cm *Manager) SetCurrentContext(contextName string) error {
	cm.mu.Lock()
	defer cm.mu.Unlock()

	if _, exists := cm.clients[contextName]; !exists {
		slog.Debug("context not found", slog.String("context", contextName))
		return fmt.Errorf("cluster %s not found", contextName)
	}

	previousContext := cm.currentContext
	next := cm.contexts[contextName]

	// Persist first: if the write fails the active context must not change.
	// In-cluster contexts have no kubeconfig to update.
	if next != nil && next.ConfigPath != "" {
		if err := updateKubeconfigCurrentContext(next.SourceName, cmp.Or(cm.kubeconfigs[contextName], next.ConfigPath)); err != nil {
			return fmt.Errorf("failed to update kubeconfig file: %w", err)
		}
	}

	if previous, exists := cm.contexts[previousContext]; exists {
		previous.IsActive = false
	}
	if next != nil {
		next.IsActive = true
	}
	cm.currentContext = contextName

	slog.Info("context switched",
		slog.String("from", previousContext),
		slog.String("to", contextName),
	)
	return nil
}

// GetCurrentContext returns the current context name
func (cm *Manager) GetCurrentContext() string {
	cm.mu.RLock()
	defer cm.mu.RUnlock()

	return cm.currentContext
}

// validateInputs checks if the provided inputs are valid
func validateInputs(name, path string) error {
	if name == "" {
		return errors.New("cluster name cannot be empty")
	}
	return nil
}

// loadingRules returns the kubeconfig loading rules for path, or kubectl's
// default rules when path is empty.
func loadingRules(path string) (*clientcmd.ClientConfigLoadingRules, error) {
	if path != "" {
		if err := validateFile(path); err != nil {
			return nil, err
		}
		return &clientcmd.ClientConfigLoadingRules{ExplicitPath: path}, nil
	}

	rules := clientcmd.NewDefaultClientConfigLoadingRules()
	if !slices.ContainsFunc(rules.Precedence, func(p string) bool { return validateFile(p) == nil }) {
		return nil, fmt.Errorf("no kubeconfig found at %s", rulesPath(rules))
	}
	return rules, nil
}

// rulesPath renders the files behind rules in KUBECONFIG form.
func rulesPath(rules *clientcmd.ClientConfigLoadingRules) string {
	if rules.ExplicitPath != "" {
		return rules.ExplicitPath
	}
	return strings.Join(rules.Precedence, string(filepath.ListSeparator))
}

// readKubeconfigContexts returns the contexts rules load, keyed by their name in
// the kubeconfig, along with the current-context.
func readKubeconfigContexts(rules *clientcmd.ClientConfigLoadingRules) (map[string]*kai.ContextInfo, string, error) {
	rawConfig, err := rules.Load()
	if err != nil {
		return nil, "", fmt.Errorf("error reading kubeconfig file: %w", err)
	}

	contexts := make(map[string]*kai.ContextInfo, len(rawConfig.Contexts))
	for contextName, context := range rawConfig.Contexts {
		cluster, exists := rawConfig.Clusters[context.Cluster]
		if !exists {
			continue // Skip contexts with missing clusters
		}

		contexts[contextName] = &kai.ContextInfo{
			Name:       contextName,
			SourceName: contextName,
			Cluster:    context.Cluster,
			User:       context.AuthInfo,
			Namespace:  context.Namespace,
			ServerURL:  cluster.Server,
			ConfigPath: context.LocationOfOrigin,
		}
	}

	return contexts, rawConfig.CurrentContext, nil
}

// updateKubeconfigCurrentContext sets current-context the way kubectl does.
// configPath is a file, or several in KUBECONFIG form. sourceName must match a
// context name exactly.
func updateKubeconfigCurrentContext(sourceName, configPath string) error {
	rules := &clientcmd.ClientConfigLoadingRules{ExplicitPath: configPath}
	if files := filepath.SplitList(configPath); len(files) > 1 {
		rules = &clientcmd.ClientConfigLoadingRules{Precedence: files}
	}

	config, err := rules.Load()
	if err != nil {
		return fmt.Errorf("error reading kubeconfig file: %w", err)
	}

	if _, exists := config.Contexts[sourceName]; !exists {
		return fmt.Errorf("context %s not found in kubeconfig", sourceName)
	}

	config.CurrentContext = sourceName

	// Paths were resolved on load; relativize them so they are not seen as edits.
	if err := clientcmd.ModifyConfig(rules, *config, true); err != nil {
		return fmt.Errorf("error writing kubeconfig file: %w", err)
	}

	return nil
}

// contextClients holds everything needed to talk to one context's cluster.
type contextClients struct {
	config  *rest.Config
	typed   kubernetes.Interface
	dynamic dynamic.Interface
	mapper  meta.RESTMapper
}

// createClients builds clients for one named context of the kubeconfig behind
// rules.
func (cm *Manager) createClients(rules *clientcmd.ClientConfigLoadingRules, sourceName string) (*contextClients, error) {
	config, err := clientcmd.NewNonInteractiveDeferredLoadingClientConfig(
		rules,
		&clientcmd.ConfigOverrides{CurrentContext: sourceName},
	).ClientConfig()
	if err != nil {
		return nil, fmt.Errorf("error building config for context %s: %w", sourceName, err)
	}

	return cm.clientsForConfig(config)
}

// clientsForConfig applies the Manager's request settings to config and builds
// the typed and dynamic clients from it.
func (cm *Manager) clientsForConfig(config *rest.Config) (*contextClients, error) {
	config.Timeout = cm.requestTimeout
	if cm.userAgent != "" {
		config.UserAgent = cm.userAgent
	}
	if cm.qps > 0 {
		config.QPS = cm.qps
	}
	if cm.burst > 0 {
		config.Burst = cm.burst
	}
	cm.guard.wrap(config)

	clientset, err := kubernetes.NewForConfig(config)
	if err != nil {
		return nil, fmt.Errorf("error creating client: %w", err)
	}

	dynamicClient, err := dynamic.NewForConfig(config)
	if err != nil {
		return nil, fmt.Errorf("error creating dynamic client: %w", err)
	}

	// Discovery runs on first use and again when a kind is unknown, so kinds from
	// a newly installed CRD resolve without a reload.
	mapper := restmapper.NewDeferredDiscoveryRESTMapper(memory.NewMemCacheClient(clientset.Discovery()))

	return &contextClients{config: config, typed: clientset, dynamic: dynamicClient, mapper: mapper}, nil
}

// testConnection checks that the API server is reachable. It asks for the server
// version rather than listing a resource, so a narrowly scoped ServiceAccount
// can still start.
func testConnection(ctx context.Context, client kubernetes.Interface) error {
	version := discovery.ToServerVersionInterfaceWithContext(client.Discovery())
	if _, err := version.ServerVersionWithContext(ctx); err != nil {
		return fmt.Errorf("failed to connect to cluster: %w", err)
	}
	return nil
}

// validateFile checks if the file exists and is a regular file
func validateFile(path string) error {
	absPath, err := filepath.Abs(path)
	if err != nil {
		return fmt.Errorf("error resolving absolute path: %w", err)
	}

	fileInfo, err := os.Stat(absPath)
	if err != nil {
		return fmt.Errorf("error accessing file: %w", err)
	}
	if fileInfo.IsDir() {
		return errors.New("the provided path is a directory, not a file")
	}
	return nil
}

// detectInClusterNamespace reads the namespace from the service account namespace file
// when running inside a Kubernetes pod. Falls back to "default" if the file cannot be read.
// If customPath is provided and not empty, it will be used instead of the default Kubernetes path.
func detectInClusterNamespace(customPath string) string {
	namespaceFile := "/var/run/secrets/kubernetes.io/serviceaccount/namespace"
	if customPath != "" {
		namespaceFile = customPath
	}

	// #nosec G304 - This is a well-known Kubernetes service account file path
	data, err := os.ReadFile(namespaceFile)
	if err != nil {
		slog.Debug("failed to read namespace from service account file, using default",
			slog.String("file", namespaceFile),
			slog.String("error", err.Error()),
		)
		return "default"
	}

	namespace := strings.TrimSpace(string(data))
	if namespace == "" {
		slog.Debug("namespace file is empty, using default",
			slog.String("file", namespaceFile),
		)
		return "default"
	}

	return namespace
}

func ptr[T any](v T) *T {
	return &v
}

// GetCurrentRESTMapper returns the active context's mapper from kinds to API
// resources. It caches discovery across calls.
func (cm *Manager) GetCurrentRESTMapper() (meta.RESTMapper, error) {
	cm.mu.RLock()
	defer cm.mu.RUnlock()

	mapper, exists := cm.restMappers[cm.currentContext]
	if !exists || mapper == nil {
		return nil, errors.New("no active context - use the switch_context tool first")
	}
	return mapper, nil
}

// Ping reports whether the active cluster answers.
func (cm *Manager) Ping(ctx context.Context) error {
	client, err := cm.GetCurrentClient()
	if err != nil {
		return err
	}
	return client.Discovery().RESTClient().Get().AbsPath("/version").Do(ctx).Error()
}
