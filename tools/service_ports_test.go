package tools

import (
	"testing"

	"github.com/basebandit/kai"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseServicePort(t *testing.T) {
	type fields = map[string]interface{}
	for name, tc := range map[string]struct {
		in   fields
		want kai.ServicePort
	}{
		"only a number":     {fields{"port": 80.0}, kai.ServicePort{Port: 80, TargetPort: int32(80), Protocol: "TCP"}},
		"numbers as text":   {fields{"port": "80", "targetPort": "8080", "nodePort": "30080"}, kai.ServicePort{Port: 80, TargetPort: int32(8080), NodePort: 30080, Protocol: "TCP"}},
		"integers":          {fields{"port": 80, "targetPort": 8080, "nodePort": 30080}, kai.ServicePort{Port: 80, TargetPort: int32(8080), NodePort: 30080, Protocol: "TCP"}},
		"a named target":    {fields{"name": "http", "port": 80.0, "targetPort": "web", "nodePort": 30080.0, "protocol": "udp"}, kai.ServicePort{Name: "http", Port: 80, TargetPort: "web", NodePort: 30080, Protocol: "udp"}},
		"an empty protocol": {fields{"port": 80.0, "targetPort": 8080.0, "protocol": ""}, kai.ServicePort{Port: 80, TargetPort: int32(8080), Protocol: "TCP"}},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := parseServicePort(tc.in)
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}

	for want, in := range map[string]fields{
		"required field 'port' is missing":         {},
		"invalid port number":                      {"port": "x"},
		"unsupported port type: bool":              {"port": true},
		"port number must be between 1 and 65535":  {"port": 0.0},
		"unsupported targetPort type: bool":        {"port": 80.0, "targetPort": true},
		"targetPort must be between 1 and 65535":   {"port": 80.0, "targetPort": 70000.0},
		"invalid nodePort":                         {"port": 80.0, "nodePort": "x"},
		"unsupported nodePort type: bool":          {"port": 80.0, "nodePort": true},
		"nodePort must be between 30000 and 32767": {"port": 80.0, "nodePort": 80.0},
		"invalid protocol: ICMP":                   {"port": 80.0, "protocol": "ICMP"},
	} {
		_, err := parseServicePort(in)
		assert.ErrorContains(t, err, want)
	}
}

func TestValidateServiceParams(t *testing.T) {
	assert.NoError(t, validateServiceParams(kai.ServiceParams{Type: "ExternalName", ExternalName: "db.example.com"}))
	assert.ErrorContains(t, validateServiceParams(kai.ServiceParams{Type: "ExternalName"}), "ExternalName must be specified")
	assert.ErrorContains(t, validateServiceParams(kai.ServiceParams{Type: "Other"}), "invalid service type: Other")
	assert.ErrorContains(t, validateServiceParams(kai.ServiceParams{Type: "ClusterIP", SessionAffinity: "Sticky"}), "invalid session affinity: Sticky")
}
