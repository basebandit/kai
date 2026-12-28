package kai

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestToolCallsAreCounted(t *testing.T) {
	results := map[string]func() (*mcp.CallToolResult, error){
		"works":   func() (*mcp.CallToolResult, error) { return mcp.NewToolResultText("ok"), nil },
		"refuses": func() (*mcp.CallToolResult, error) { return mcp.NewToolResultError("no"), nil },
		"breaks":  func() (*mcp.CallToolResult, error) { return nil, errors.New("boom") },
	}
	callAll := func(s *Server) {
		for name, result := range results {
			s.AddTool(mcp.NewTool(name), func(context.Context, mcp.CallToolRequest) (*mcp.CallToolResult, error) {
				return result()
			})
			s.mcpServer.HandleMessage(t.Context(),
				[]byte(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"`+name+`"}}`))
		}
	}

	counted := func(s *Server) map[string]float64 {
		families, err := s.metrics.registry.Gather()
		require.NoError(t, err)
		got := map[string]float64{}
		for _, family := range families {
			if family.GetName() != "kai_requests_total" {
				continue
			}
			for _, metric := range family.GetMetric() {
				labels := map[string]string{}
				for _, label := range metric.GetLabel() {
					labels[label.GetName()] = label.GetValue()
				}
				got[labels["tool"]+" "+labels["status"]] = metric.GetCounter().GetValue()
			}
		}
		return got
	}

	s := NewServer()
	callAll(s)
	assert.Equal(t, map[string]float64{"works success": 1, "refuses error": 1, "breaks error": 1}, counted(s))

	off := NewServer(WithMetrics(false))
	callAll(off)
	assert.Empty(t, counted(off))
}

func TestServerOptions(t *testing.T) {
	s := NewServer(WithVersion("1.2.3"), WithRequestTimeout(time.Minute))
	assert.Equal(t, "1.2.3", s.cfg.version)
	assert.Equal(t, time.Minute, s.GetRequestTimeout())
}
