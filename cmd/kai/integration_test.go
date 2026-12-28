//go:build integration

package main

import (
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/mark3labs/mcp-go/client"
	"github.com/mark3labs/mcp-go/client/transport"
	"github.com/mark3labs/mcp-go/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const integrationToken = "integration-token"

// TestIntegrationBinary starts the built program and uses it the way an
// assistant does. It needs an API server but no nodes:
//
//	KAI_TEST_KUBECONFIG=/path/to/kubeconfig go test -tags integration ./cmd/kai
func TestIntegrationBinary(t *testing.T) {
	kubeconfig := os.Getenv("KAI_TEST_KUBECONFIG")
	if kubeconfig == "" {
		t.Skip("KAI_TEST_KUBECONFIG is not set")
	}
	binary := filepath.Join(t.TempDir(), "kai")
	if runtime.GOOS == "windows" {
		binary += ".exe"
	}
	out, err := exec.Command("go", "build", "-o", binary, ".").CombinedOutput() // #nosec G204
	require.NoError(t, err, string(out))

	for name, connect := range map[string]func(*testing.T, string, string) *client.Client{
		"stdio": connectStdio,
		"http":  connectHTTP,
	} {
		t.Run(name, func(t *testing.T) { useKai(t, connect(t, binary, kubeconfig), "kai-it-"+name) })
	}
}

func connectStdio(t *testing.T, binary, kubeconfig string) *client.Client {
	c, err := client.NewStdioMCPClient(binary, nil, "-kubeconfig", kubeconfig)
	require.NoError(t, err)
	// Close reports a broken pipe: it closes Kai's stderr before Kai logs that it stopped.
	t.Cleanup(func() { _ = c.Close() })
	return c
}

func connectHTTP(t *testing.T, binary, kubeconfig string) *client.Client {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	addr := l.Addr().String()
	require.NoError(t, l.Close())

	cmd := exec.Command(binary, "-kubeconfig", kubeconfig, "-transport", "streamable-http", "-sse-addr", addr) // #nosec G204 G702
	cmd.Env = append(os.Environ(), "KAI_AUTH_TOKEN="+integrationToken)
	cmd.Stderr = t.Output()
	require.NoError(t, cmd.Start())
	t.Cleanup(func() {
		_ = cmd.Process.Kill() // Windows has no SIGTERM to send
		_ = cmd.Wait()
	})
	require.Eventually(t, func() bool {
		resp, err := http.Get("http://" + addr + "/readyz") // #nosec G107
		if err != nil {
			return false
		}
		_ = resp.Body.Close()
		return resp.StatusCode == http.StatusOK
	}, 30*time.Second, 100*time.Millisecond)

	c, err := client.NewStreamableHttpClient("http://"+addr+"/mcp",
		transport.WithHTTPHeaders(map[string]string{"Authorization": "Bearer " + integrationToken}))
	require.NoError(t, err)
	require.NoError(t, c.Start(t.Context()))
	t.Cleanup(func() { _ = c.Close() })
	return c
}

func useKai(t *testing.T, c *client.Client, namespace string) {
	var initialize mcp.InitializeRequest
	initialize.Params.ProtocolVersion = mcp.LATEST_PROTOCOL_VERSION
	initialize.Params.ClientInfo = mcp.Implementation{Name: "integration", Version: "1"}
	_, err := c.Initialize(t.Context(), initialize)
	require.NoError(t, err)

	call := func(tool string, args map[string]any) (text string, failed bool) {
		var request mcp.CallToolRequest
		request.Params.Name, request.Params.Arguments = tool, args
		result, err := c.CallTool(t.Context(), request)
		require.NoError(t, err, tool)
		var sb strings.Builder
		for _, content := range result.Content {
			if c, ok := content.(mcp.TextContent); ok {
				sb.WriteString(c.Text)
			}
		}
		return sb.String(), result.IsError
	}
	mustCall := func(tool string, args map[string]any) string {
		text, failed := call(tool, args)
		require.False(t, failed, "%s: %s", tool, text)
		return text
	}

	mustCall("create_namespace", map[string]any{"name": namespace})
	defer mustCall("delete_namespace", map[string]any{"name": namespace})

	mustCall("create_secret", map[string]any{"name": "s", "namespace": namespace, "string_data": map[string]any{"password": "hunter2"}})
	assert.NotContains(t, mustCall("get_secret", map[string]any{"name": "s", "namespace": namespace}), "hunter2")

	// Windows line endings, as an editor there would write them.
	mustCall("apply_yaml", map[string]any{"namespace": namespace,
		"manifest": "apiVersion: v1\r\nkind: ConfigMap\r\nmetadata:\r\n  name: settings\r\ndata:\r\n  mode: fast\r\n"})
	assert.Contains(t, mustCall("get_configmap", map[string]any{"name": "settings", "namespace": namespace}), "mode")

	mustCall("create_deployment", map[string]any{"name": "web", "namespace": namespace, "image": "nginx", "replicas": 2})
	mustCall("scale_deployment", map[string]any{"name": "web", "namespace": namespace, "replicas": 3})
	assert.Contains(t, mustCall("list_deployments", map[string]any{"namespace": namespace}), "web")

	text, failed := call("get_pod", map[string]any{"name": "missing", "namespace": namespace})
	assert.True(t, failed)
	assert.Contains(t, text, "not found")
}
