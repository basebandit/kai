package kai

import (
	"context"
	"net"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestDedicatedMetricsListener(t *testing.T) {
	addr := freeAddr(t)
	s := NewServer(WithMetricsAddr(addr))
	base, _ := startServer(t, s.ServeStreamableHTTP)

	assert.Equal(t, http.StatusNotFound, call(t, http.MethodGet, base+"/metrics", nil).StatusCode)
	assert.Equal(t, http.StatusOK, call(t, http.MethodGet, "http://"+addr+"/metrics", nil).StatusCode)

	assert.NoError(t, s.Shutdown(context.Background()))
	_, err := net.Dial("tcp", addr)
	assert.Error(t, err, "metrics listener must close on shutdown")
}
