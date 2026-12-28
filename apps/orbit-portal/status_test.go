package main

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

const testToken = "test-token-not-a-secret"

// fakeAPIServer is a TLS server standing in for the Kubernetes API. It
// checks the request and answers with status and body.
func fakeAPIServer(t *testing.T, status int, body string) *httptest.Server {
	t.Helper()
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/apis/argoproj.io/v1alpha1/namespaces/argocd/applications" {
			http.NotFound(w, r)
			return
		}
		if got := r.Header.Get("Authorization"); got != "Bearer "+testToken {
			t.Errorf("Authorization %q, want the bearer token", got)
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return srv
}

// serviceAccountFiles writes a token and the server's CA certificate as
// Kubernetes mounts them, and returns the directory.
func serviceAccountFiles(t *testing.T, srv *httptest.Server) string {
	t.Helper()
	dir := t.TempDir()
	ca := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw})
	if err := os.WriteFile(filepath.Join(dir, "ca.crt"), ca, 0o600); err != nil {
		t.Fatal(err)
	}
	// With a trailing newline, as some token files have.
	if err := os.WriteFile(filepath.Join(dir, "token"), []byte(testToken+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

// inCluster returns a getenv with the variables Kubernetes sets in a pod,
// pointing at srv.
func inCluster(t *testing.T, srv *httptest.Server) func(string) string {
	t.Helper()
	host, port, err := net.SplitHostPort(strings.TrimPrefix(srv.URL, "https://"))
	if err != nil {
		t.Fatal(err)
	}
	env := map[string]string{"KUBERNETES_SERVICE_HOST": host, "KUBERNETES_SERVICE_PORT": port}
	return func(k string) string { return env[k] }
}

func TestApplicationsFromTheKubernetesAPI(t *testing.T) {
	srv := fakeAPIServer(t, http.StatusOK, `{"kind":"ApplicationList","items":[
		{"metadata":{"name":"orbit-demo-dev"},"status":{
			"sync":{"status":"Synced","revisions":["d49db66c74cbf4b893f31f4fe9e1f21bc8d33bb8","d49db66c74cbf4b893f31f4fe9e1f21bc8d33bb8"]},
			"health":{"status":"Healthy"}}},
		{"metadata":{"name":"gateway"},"status":{
			"sync":{"status":"OutOfSync","revision":"19d56bb06792de90251f7f238e9ed7e9f24a1c00"},
			"health":{"status":"Progressing"}}},
		{"metadata":{"name":"new-app-dev"}}
	]}`)
	status, reason := newInClusterStatus(inCluster(t, srv), serviceAccountFiles(t, srv))
	if status == nil {
		t.Fatalf("no status source: %s", reason)
	}

	got, err := status(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]envStatus{
		"orbit-demo-dev": {Sync: "Synced", Health: "Healthy", Revision: "d49db66c74cbf4b893f31f4fe9e1f21bc8d33bb8"},
		"gateway":        {Sync: "OutOfSync", Health: "Progressing", Revision: "19d56bb06792de90251f7f238e9ed7e9f24a1c00"},
		"new-app-dev":    {},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestKubernetesAPIErrorNamesNoToken(t *testing.T) {
	srv := fakeAPIServer(t, http.StatusForbidden, `{"kind":"Status","message":"forbidden"}`)
	status, _ := newInClusterStatus(inCluster(t, srv), serviceAccountFiles(t, srv))

	_, err := status(context.Background())
	if err == nil {
		t.Fatal("no error for 403")
	}
	if want := "list Applications: 403 Forbidden"; err.Error() != want {
		t.Errorf("error %q, want %q", err, want)
	}
	if strings.Contains(err.Error(), testToken) {
		t.Error("the error holds the token")
	}
}

func TestKubernetesAPIBadJSON(t *testing.T) {
	srv := fakeAPIServer(t, http.StatusOK, `not json`)
	status, _ := newInClusterStatus(inCluster(t, srv), serviceAccountFiles(t, srv))
	if _, err := status(context.Background()); err == nil {
		t.Error("no error for a body that is not JSON")
	}
}

func TestUntrustedCertificateFails(t *testing.T) {
	srv := fakeAPIServer(t, http.StatusOK, `{"items":[]}`)
	saDir := serviceAccountFiles(t, srv)
	// Replace the CA with another one: the API server is not trusted.
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "another CA"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		IsCA:                  true,
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageCertSign,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	ca := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	if err := os.WriteFile(filepath.Join(saDir, "ca.crt"), ca, 0o600); err != nil {
		t.Fatal(err)
	}

	status, reason := newInClusterStatus(inCluster(t, srv), saDir)
	if status == nil {
		t.Fatalf("no status source: %s", reason)
	}
	if _, err := status(context.Background()); err == nil {
		t.Error("no error for an untrusted certificate")
	}
}

func TestNotInACluster(t *testing.T) {
	srv := fakeAPIServer(t, http.StatusOK, `{"items":[]}`)
	saDir := serviceAccountFiles(t, srv)
	getenv := inCluster(t, srv)

	tests := []struct {
		name   string
		getenv func(string) string
		saDir  string
		reason string
	}{
		{"no Kubernetes variables", func(string) string { return "" }, saDir, "not running in a Kubernetes cluster"},
		{"no token", getenv, t.TempDir(), "no service account token mounted"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			status, reason := newInClusterStatus(tt.getenv, tt.saDir)
			if status != nil {
				t.Error("got a status source")
			}
			if reason != tt.reason {
				t.Errorf("reason %q, want %q", reason, tt.reason)
			}
		})
	}
}
