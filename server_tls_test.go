package kai

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"math/big"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// writeCert stores a self-signed certificate for 127.0.0.1 and returns the paths
// of its files and a pool that trusts it.
func writeCert(t *testing.T) (certFile, keyFile string, roots *x509.CertPool) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		IPAddresses:  []net.IP{net.IPv4(127, 0, 0, 1)},
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	require.NoError(t, err)
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	require.NoError(t, err)

	dir := t.TempDir()
	certFile, keyFile = filepath.Join(dir, "tls.crt"), filepath.Join(dir, "tls.key")
	require.NoError(t, os.WriteFile(certFile, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600))
	require.NoError(t, os.WriteFile(keyFile, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER}), 0o600))

	cert, err := x509.ParseCertificate(der)
	require.NoError(t, err)
	roots = x509.NewCertPool()
	roots.AddCert(cert)
	return certFile, keyFile, roots
}

func TestServesHTTPSOnly(t *testing.T) {
	certFile, keyFile, roots := writeCert(t)
	s := NewServer(WithTLS(certFile, keyFile))
	addr := freeAddr(t)
	done := make(chan error, 1)
	go func() { done <- s.ServeStreamableHTTP(t.Context(), addr) }()

	get := func(scheme string, maxVersion uint16) (int, error) {
		client := &http.Client{Transport: &http.Transport{
			DisableKeepAlives: true,
			TLSClientConfig:   &tls.Config{RootCAs: roots, MaxVersion: maxVersion}, // #nosec G402 -- old versions must be refused
		}}
		resp, err := client.Get(scheme + "://" + addr + "/healthz")
		if err != nil {
			return 0, err
		}
		return resp.StatusCode, resp.Body.Close()
	}
	require.Eventually(t, func() bool {
		status, err := get("https", 0)
		return err == nil && status == http.StatusOK
	}, 5*time.Second, 10*time.Millisecond)

	status, err := get("http", 0)
	require.NoError(t, err)
	assert.Equal(t, http.StatusBadRequest, status)

	_, err = get("https", tls.VersionTLS11)
	assert.Error(t, err)

	require.NoError(t, s.Shutdown(context.Background()))
	assert.NoError(t, <-done)
}

func TestUnreadableCertificateRefusesToStart(t *testing.T) {
	s := NewServer(WithTLS("missing.crt", "missing.key"))
	assert.ErrorContains(t, s.ServeStreamableHTTP(t.Context(), freeAddr(t)), "failed to load TLS certificates")
	assert.False(t, s.ready.Load())
}
