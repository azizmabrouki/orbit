package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// envStatus is the live state of one application in one environment: its
// Argo CD Application's sync and health status, and the Git revision it is
// synced to.
type envStatus struct {
	Sync     string `json:"sync"`
	Health   string `json:"health"`
	Revision string `json:"revision,omitempty"`
}

// statusFunc returns the live status of every Orbit application, keyed by
// Argo CD Application name (<app>-<env>). A nil statusFunc, or an error,
// means the status is unavailable; the catalog is served either way.
type statusFunc func(ctx context.Context) (map[string]envStatus, error)

// The Argo CD namespace whose Application resources the portal reads, and
// the in-cluster service account files Kubernetes mounts in the pod when
// the chart's kubernetesApi opt-in is on (ADR-0020).
const (
	argocdNamespace       = "argocd"
	serviceAccountDir     = "/var/run/secrets/kubernetes.io/serviceaccount"
	kubeRequestTimeout    = 5 * time.Second
	maxApplicationListLen = 8 << 20 // bytes
)

// kubeClient lists Argo CD Applications through the Kubernetes API with the
// pod's service account token, using only the standard library: one GET on
// one resource does not need client-go. The token is read from its file on
// every request, because the kubelet rotates the projected token, and it is
// never logged or returned in an error.
type kubeClient struct {
	baseURL   string // https://host:port
	tokenFile string
	http      *http.Client
}

// newInClusterStatus returns the status source for a pod with a service
// account token, or nil and a reason when the portal is not running in a
// cluster (no KUBERNETES_SERVICE_HOST, no token or no CA certificate).
func newInClusterStatus(getenv func(string) string, saDir string) (statusFunc, string) {
	host, port := getenv("KUBERNETES_SERVICE_HOST"), getenv("KUBERNETES_SERVICE_PORT")
	if host == "" || port == "" {
		return nil, "not running in a Kubernetes cluster"
	}
	tokenFile := filepath.Join(saDir, "token")
	if _, err := os.Stat(tokenFile); err != nil {
		return nil, "no service account token mounted"
	}
	caPEM, err := os.ReadFile(filepath.Join(saDir, "ca.crt"))
	if err != nil {
		return nil, "no cluster CA certificate mounted"
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(caPEM) {
		return nil, "the cluster CA certificate cannot be parsed"
	}
	c := &kubeClient{
		baseURL:   "https://" + net.JoinHostPort(host, port),
		tokenFile: tokenFile,
		http: &http.Client{
			Timeout: kubeRequestTimeout,
			Transport: &http.Transport{
				TLSClientConfig: &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12},
			},
		},
	}
	return c.applications, ""
}

// applicationList is the part of an argoproj.io/v1alpha1 ApplicationList the
// portal reads: names, sync status, health status and synced revision.
type applicationList struct {
	Items []struct {
		Metadata struct {
			Name string `json:"name"`
		} `json:"metadata"`
		Status struct {
			Sync struct {
				Status   string `json:"status"`
				Revision string `json:"revision"`
				// A multi-source Application, as the apps ApplicationSet
				// generates, reports one revision per source.
				Revisions []string `json:"revisions"`
			} `json:"sync"`
			Health struct {
				Status string `json:"status"`
			} `json:"health"`
		} `json:"status"`
	} `json:"items"`
}

// applications lists the Applications in argocd, keyed by name.
func (c *kubeClient) applications(ctx context.Context) (map[string]envStatus, error) {
	token, err := os.ReadFile(c.tokenFile)
	if err != nil {
		return nil, errors.New("cannot read the service account token")
	}
	url := c.baseURL + "/apis/argoproj.io/v1alpha1/namespaces/" + argocdNamespace + "/applications"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(string(token)))
	req.Header.Set("Accept", "application/json")

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("list Applications: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		// Only the status: the body is the API server's, not needed here.
		return nil, fmt.Errorf("list Applications: %s", resp.Status)
	}

	var list applicationList
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxApplicationListLen)).Decode(&list); err != nil {
		return nil, fmt.Errorf("list Applications: decode: %w", err)
	}
	statuses := make(map[string]envStatus, len(list.Items))
	for _, item := range list.Items {
		s := item.Status
		revision := s.Sync.Revision
		if revision == "" && len(s.Sync.Revisions) > 0 {
			// The chart, the first source, is the Orbit repository.
			revision = s.Sync.Revisions[0]
		}
		statuses[item.Metadata.Name] = envStatus{
			Sync:     s.Sync.Status,
			Health:   s.Health.Status,
			Revision: revision,
		}
	}
	return statuses, nil
}
