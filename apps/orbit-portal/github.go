package main

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"sync"
	"time"
)

const (
	githubAPIURL     = "https://api.github.com"
	githubAPIVersion = "2026-03-10"

	// A token needs two requests, so at most githubTokenTimeout: less than
	// the server's WriteTimeout, so the portal can still answer.
	githubRequestTimeout = 5 * time.Second
	githubTokenTimeout   = 10 * time.Second
	maxGitHubResponseLen = 1 << 20 // bytes

	// An installation token lasts an hour. It is replaced while it still has
	// tokenRenewBefore left, so a caller never gets one about to expire.
	tokenRenewBefore = 5 * time.Minute
	// After a failure, GitHub is not asked again for tokenRetryAfter: page
	// loads must not turn into a stream of failing requests.
	tokenRetryAfter = 30 * time.Second
)

// githubConfig is the portal's own GitHub App (ADR-0021): not the app CI
// uses. A nil *githubConfig means the portal is read-only.
type githubConfig struct {
	ClientID    string
	PrivateKey  *rsa.PrivateKey
	Owner, Repo string
}

// githubApp obtains installation tokens for the app, limited to the Orbit
// repository, and opens pull requests with them (pullrequest.go), using only
// the standard library. A nil *githubApp means no credential is configured.
// Its errors never hold the private key, the JWT or a token, so they can be
// logged.
type githubApp struct {
	cfg     githubConfig
	baseURL string
	http    *http.Client
	now     func() time.Time

	mu         sync.Mutex // held while a token is requested: one at a time
	cached     string
	expires    time.Time
	lastErr    error
	retryAfter time.Time
}

func newGitHubApp(cfg githubConfig) *githubApp {
	return &githubApp{
		cfg:     cfg,
		baseURL: githubAPIURL,
		http: &http.Client{
			Timeout: githubRequestTimeout,
			// GitHub redirects requests for a renamed repository. Report it
			// instead: GITHUB_REPOSITORY must name the repository.
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
		now: time.Now,
	}
}

// token returns the cached installation token, or a new one when there is
// none or it is about to expire.
func (a *githubApp) token(ctx context.Context) (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	now := a.now()
	if a.cached != "" && now.Before(a.expires.Add(-tokenRenewBefore)) {
		return a.cached, nil
	}
	if a.lastErr != nil && now.Before(a.retryAfter) {
		return "", a.lastErr
	}

	// The result is shared, so it must not depend on whether the browser
	// that happened to ask first is still waiting.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), githubTokenTimeout)
	defer cancel()
	token, expires, err := a.requestToken(ctx)
	if err != nil {
		a.lastErr, a.retryAfter = err, a.now().Add(tokenRetryAfter)
		return "", err
	}
	a.cached, a.expires, a.lastErr = token, expires, nil
	return token, nil
}

// requestToken finds the app's installation on the repository and requests a
// token for that repository and the two permissions the portal needs, even
// if the installation is granted more.
func (a *githubApp) requestToken(ctx context.Context) (string, time.Time, error) {
	jwt, err := a.signJWT()
	if err != nil {
		return "", time.Time{}, err
	}

	var installation struct {
		ID int64 `json:"id"`
	}
	path := "/repos/" + a.cfg.Owner + "/" + a.cfg.Repo + "/installation"
	if err := a.call(ctx, jwt, http.MethodGet, path, nil, http.StatusOK, &installation); err != nil {
		return "", time.Time{}, fmt.Errorf("find the GitHub App installation: %w", err)
	}
	if installation.ID == 0 {
		return "", time.Time{}, errors.New("find the GitHub App installation: the response has no id")
	}

	request := map[string]any{
		"repositories": []string{a.cfg.Repo},
		"permissions":  map[string]string{"contents": "write", "pull_requests": "write"},
	}
	var created struct {
		Token     string    `json:"token"`
		ExpiresAt time.Time `json:"expires_at"`
	}
	path = "/app/installations/" + strconv.FormatInt(installation.ID, 10) + "/access_tokens"
	if err := a.call(ctx, jwt, http.MethodPost, path, request, http.StatusCreated, &created); err != nil {
		return "", time.Time{}, fmt.Errorf("create a GitHub installation token: %w", err)
	}
	if created.Token == "" || created.ExpiresAt.IsZero() {
		return "", time.Time{}, errors.New("create a GitHub installation token: the response has no token or no expiry")
	}
	return created.Token, created.ExpiresAt, nil
}

// signJWT returns the short-lived JWT (RS256) that authenticates as the app.
func (a *githubApp) signJWT() (string, error) {
	now := a.now()
	claims, err := json.Marshal(map[string]any{
		"iss": a.cfg.ClientID,
		// GitHub rejects a JWT issued in the future or valid for more than
		// 10 minutes. Both limits leave a minute for clock drift.
		"iat": now.Add(-time.Minute).Unix(),
		"exp": now.Add(9 * time.Minute).Unix(),
	})
	if err != nil {
		return "", errors.New("cannot encode the GitHub App JWT")
	}
	enc := base64.RawURLEncoding
	unsigned := enc.EncodeToString([]byte(`{"alg":"RS256","typ":"JWT"}`)) + "." + enc.EncodeToString(claims)
	digest := sha256.Sum256([]byte(unsigned))
	signature, err := rsa.SignPKCS1v15(rand.Reader, a.cfg.PrivateKey, crypto.SHA256, digest[:])
	if err != nil {
		return "", errors.New("cannot sign the GitHub App JWT")
	}
	return unsigned + "." + enc.EncodeToString(signature), nil
}

// githubStatusError is an answer from GitHub with an unexpected HTTP status.
type githubStatusError int

func (e githubStatusError) Error() string {
	return fmt.Sprintf("HTTP %d %s", int(e), http.StatusText(int(e)))
}

// isStatus reports whether err is an answer from GitHub with that status.
func isStatus(err error, status int) bool {
	var got githubStatusError
	return errors.As(err, &got) && int(got) == status
}

// call sends one request to the GitHub API, with a JWT or a token as its
// credential, and decodes its JSON response into out, unless out is nil. An
// error holds the HTTP status at most, never a header or a body: the request
// carries the credential and a response may carry a token.
func (a *githubApp) call(ctx context.Context, credential, method, path string, in any, wantStatus int, out any) error {
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return errors.New("cannot encode the request")
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, a.baseURL+path, body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+credential)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", githubAPIVersion)
	req.Header.Set("User-Agent", "orbit-portal")
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := a.http.Do(req)
	if err != nil {
		return err // names the method and the URL, which hold no secret
	}
	defer resp.Body.Close()
	if resp.StatusCode != wantStatus {
		return githubStatusError(resp.StatusCode)
	}
	if out == nil {
		return nil
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxGitHubResponseLen)).Decode(out); err != nil {
		// Not the decoder's error: it can quote the response.
		return errors.New("the response is not the expected JSON")
	}
	return nil
}

// parsePrivateKey reads an RSA private key in PEM: PKCS #1, as GitHub
// generates it, or PKCS #8. The error says only what is wrong, never what
// the value holds.
func parsePrivateKey(value string) (*rsa.PrivateKey, error) {
	block, _ := pem.Decode([]byte(value))
	if block == nil {
		return nil, errors.New("not a PEM file")
	}
	if key, err := x509.ParsePKCS1PrivateKey(block.Bytes); err == nil {
		return key, nil
	}
	if parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes); err == nil {
		if key, ok := parsed.(*rsa.PrivateKey); ok {
			return key, nil
		}
	}
	return nil, errors.New("not an RSA private key")
}
