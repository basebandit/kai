package tools

import (
	"context"
	"testing"

	"github.com/basebandit/kai"
	"github.com/basebandit/kai/testmocks"
	"github.com/mark3labs/mcp-go/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

func TestContainerPortFromRequest(t *testing.T) {
	for _, tt := range []struct {
		arg     interface{}
		want    string
		wantErr string
	}{
		{nil, "", ""},
		{"", "", ""},
		{"53/udp", "53/udp", ""},
		{float64(8080), "8080", ""},
		{float64(80.5), "80.5", "invalid port"},
		{true, "", "must be a string"},
	} {
		var request mcp.CallToolRequest
		request.Params.Arguments = map[string]any{"container_port": tt.arg}
		got, err := containerPortFromRequest(request)
		assert.Equal(t, tt.want, got)
		if tt.wantErr == "" {
			assert.NoError(t, err)
		} else {
			assert.ErrorContains(t, err, tt.wantErr)
		}
	}
}

func TestDeploymentToolsRefuseReplicasTheyCannotSet(t *testing.T) {
	cm := testmocks.NewMockClusterManager()
	cm.On("GetCurrentNamespace").Return(defaultNamespace)
	factory := NewDefaultDeploymentFactory()

	for name, tt := range map[string]struct {
		handler  func(kai.ClusterManager, DeploymentFactory) func(context.Context, mcp.CallToolRequest) (*mcp.CallToolResult, error)
		replicas float64
		want     string
	}{
		"create with a fraction": {createDeploymentHandler, 1.5, "whole number"},
		"update with a fraction": {updateDeploymentHandler, 1.5, "whole number"},
		"update below zero":      {updateDeploymentHandler, -1, "whole number"},
		"update to zero":         {updateDeploymentHandler, 0, "use scale_deployment"},
		"scale with a fraction":  {scaleDeploymentHandler, 1.9, "whole number"},
	} {
		t.Run(name, func(t *testing.T) {
			var request mcp.CallToolRequest
			request.Params.Arguments = map[string]any{"name": "web", "image": "nginx", "replicas": tt.replicas}
			result, err := tt.handler(cm, factory)(t.Context(), request)
			require.NoError(t, err)
			assert.True(t, result.IsError)
			assert.Contains(t, result.Content[0].(mcp.TextContent).Text, tt.want)
		})
	}
}

func TestCreatePodPassesNumbersInCommand(t *testing.T) {
	cm := testmocks.NewMockClusterManager()
	cm.On("GetCurrentNamespace").Return(defaultNamespace)
	factory, pod := &testmocks.MockPodFactory{}, testmocks.NewMockPod(kai.PodParams{})
	pod.On("Create", mock.Anything, cm).Return("created", nil)
	factory.On("NewPod", mock.MatchedBy(func(p kai.PodParams) bool {
		return assert.ObjectsAreEqual([]interface{}{"sleep", float64(3600)}, p.Command)
	})).Return(pod)

	var request mcp.CallToolRequest
	request.Params.Arguments = map[string]any{
		"name": "web", "image": "nginx", "command": []interface{}{"sleep", float64(3600)},
	}
	result, err := createPodHandler(cm, factory)(t.Context(), request)
	require.NoError(t, err)
	assert.False(t, result.IsError)
}
