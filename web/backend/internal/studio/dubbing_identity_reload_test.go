package studio

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestQualificationIdentityReloadsCertificateAndToken(t *testing.T) {
	type identity struct {
		cert, key []byte
		parsed    *x509.Certificate
	}
	makeIdentity := func(serial int64) identity {
		t.Helper()
		key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		tpl := &x509.Certificate{SerialNumber: big.NewInt(serial), Subject: pkix.Name{CommonName: "qualification"}, NotBefore: time.Now().Add(-time.Minute), NotAfter: time.Now().Add(time.Hour), KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}}
		der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
		if err != nil {
			t.Fatal(err)
		}
		parsed, err := x509.ParseCertificate(der)
		if err != nil {
			t.Fatal(err)
		}
		priv, err := x509.MarshalPKCS8PrivateKey(key)
		if err != nil {
			t.Fatal(err)
		}
		return identity{pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: priv}), parsed}
	}
	first, second := makeIdentity(1), makeIdentity(2)
	roots := x509.NewCertPool()
	roots.AddCert(first.parsed)
	roots.AddCert(second.parsed)
	tokens := []string{strings.Repeat("a", 32), strings.Repeat("b", 32)}
	var current atomic.Int64
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		i := current.Load()
		if r.TLS == nil || len(r.TLS.PeerCertificates) != 1 || r.TLS.PeerCertificates[0].SerialNumber.Int64() != i+1 || r.Header.Get("Authorization") != "Bearer "+tokens[i] {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	server.TLS = &tls.Config{ClientAuth: tls.RequireAndVerifyClientCert, ClientCAs: roots, MinVersion: tls.VersionTLS12}
	server.StartTLS()
	defer server.Close()
	dir := t.TempDir()
	tokenFile := filepath.Join(dir, "token")
	caFile := filepath.Join(dir, "ca")
	certFile := filepath.Join(dir, "cert")
	keyFile := filepath.Join(dir, "key")
	write := func(path string, data []byte) {
		t.Helper()
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(caFile, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw}))
	write(tokenFile, []byte(tokens[0]))
	write(certFile, first.cert)
	write(keyFile, first.key)
	identityFiles := qualificationMTLSIdentity{Address: server.URL, TokenFile: tokenFile, CAFile: caFile, CertFile: certFile, KeyFile: keyFile}
	old, err := identityFiles.client()
	if err != nil {
		t.Fatal(err)
	}
	resp, err := old.do(context.Background(), "GET", "/", nil, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	write(tokenFile, []byte(tokens[1]))
	write(certFile, second.cert)
	write(keyFile, second.key)
	current.Store(1)
	if _, err = old.do(context.Background(), "GET", "/", nil, 0, nil); err == nil {
		t.Fatal("stale identity accepted")
	}
	old.HTTP.CloseIdleConnections()
	fresh, err := identityFiles.client()
	if err != nil {
		t.Fatal(err)
	}
	defer fresh.HTTP.CloseIdleConnections()
	resp, err = fresh.do(context.Background(), "GET", "/", nil, 0, nil)
	if err != nil {
		t.Fatal("reloaded identity", err)
	}
	resp.Body.Close()
}
