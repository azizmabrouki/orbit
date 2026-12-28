package main

import (
	"bytes"
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

// testKey returns a key generated for this test run: no key is committed.
var testKey = sync.OnceValue(func() *rsa.PrivateKey {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		panic(err)
	}
	return key
})

// pkcs1PEM encodes key as GitHub does.
func pkcs1PEM(key *rsa.PrivateKey) string {
	return string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)}))
}

func pkcs8PEM(t *testing.T, key any) string {
	t.Helper()
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))
}

const (
	installationPath = "/repos/octo/orbit/installation"
	accessTokensPath = "/app/installations/42/access_tokens"
)

// fakeGitHub stands in for the GitHub API. It issues tokens "ghs_test_1",
// "ghs_test_2" and so on, each valid for an hour of the test's clock.
type fakeGitHub struct {
	t   *testing.T
	srv *httptest.Server
	// override, when set, answers instead for the paths it returns true for.
	override func(w http.ResponseWriter, r *http.Request) bool

	mu     sync.Mutex
	clock  time.Time
	issued int
	calls  []string // method and path of each request
	jwts   []string
	bodies []string // of the token requests
}

func newFakeGitHub(t *testing.T) *fakeGitHub {
	t.Helper()
	f := &fakeGitHub{t: t, clock: time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)}
	f.srv = httptest.NewServer(f)
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeGitHub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	f.mu.Lock()
	f.calls = append(f.calls, r.Method+" "+r.URL.Path)
	f.jwts = append(f.jwts, strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
	f.mu.Unlock()
	r.Body = io.NopCloser(bytes.NewReader(body)) // for override

	if got := r.Header.Get("X-GitHub-Api-Version"); got != githubAPIVersion {
		f.t.Errorf("X-GitHub-Api-Version %q, want %q", got, githubAPIVersion)
	}
	if f.override != nil && f.override(w, r) {
		return
	}
	switch r.Method + " " + r.URL.Path {
	case "GET " + installationPath:
		fmt.Fprint(w, `{"id":42}`)
	case "POST " + accessTokensPath:
		f.mu.Lock()
		f.issued++
		f.bodies = append(f.bodies, string(body))
		token, expires := fmt.Sprintf("ghs_test_%d", f.issued), f.clock.Add(time.Hour)
		f.mu.Unlock()
		w.WriteHeader(http.StatusCreated)
		fmt.Fprintf(w, `{"token":%q,"expires_at":%q}`, token, expires.Format(time.RFC3339))
	default:
		http.NotFound(w, r)
	}
}

func (f *fakeGitHub) now() time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.clock
}

func (f *fakeGitHub) advance(d time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.clock = f.clock.Add(d)
}

func (f *fakeGitHub) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

func (f *fakeGitHub) app() *githubApp {
	a := newGitHubApp(githubConfig{ClientID: "Iv23test", PrivateKey: testKey(), Owner: "octo", Repo: "orbit"})
	a.baseURL = f.srv.URL
	a.now = f.now
	return a
}

// secrets returns what must never appear in a log, an error or a response:
// the key's PEM lines, and every JWT and token seen so far.
func (f *fakeGitHub) secrets() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	secrets := append([]string{"ghs_test", "PRIVATE KEY"}, f.jwts...)
	for line := range strings.Lines(pkcs1PEM(testKey())) {
		secrets = append(secrets, strings.TrimSpace(line))
	}
	return secrets
}

func (f *fakeGitHub) assertNoSecret(where, text string) {
	f.t.Helper()
	for _, s := range f.secrets() {
		if s != "" && strings.Contains(text, s) {
			f.t.Errorf("%s holds a secret", where)
			return
		}
	}
}

func TestTokenRequest(t *testing.T) {
	f := newFakeGitHub(t)
	token, err := f.app().token(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if token != "ghs_test_1" {
		t.Errorf("token %q", token)
	}
	if want := []string{"GET " + installationPath, "POST " + accessTokensPath}; !reflect.DeepEqual(f.calls, want) {
		t.Errorf("calls %q, want %q", f.calls, want)
	}

	// The repository and the two permissions, and nothing else.
	var got map[string]any
	if err := json.Unmarshal([]byte(f.bodies[0]), &got); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{
		"repositories": []any{"orbit"},
		"permissions":  map[string]any{"contents": "write", "pull_requests": "write"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("token request %v, want %v", got, want)
	}

	for _, jwt := range f.jwts {
		assertJWT(t, jwt, f.clock)
	}
}

// assertJWT checks the header, the claims and the signature, as GitHub does.
func assertJWT(t *testing.T, jwt string, now time.Time) {
	t.Helper()
	parts := strings.Split(jwt, ".")
	if len(parts) != 3 {
		t.Fatalf("the JWT has %d parts, want 3", len(parts))
	}
	decoded := make([][]byte, 3)
	for i, p := range parts {
		b, err := base64.RawURLEncoding.DecodeString(p)
		if err != nil {
			t.Fatalf("JWT part %d: %v", i, err)
		}
		decoded[i] = b
	}
	if got := string(decoded[0]); got != `{"alg":"RS256","typ":"JWT"}` {
		t.Errorf("header %s", got)
	}
	var claims struct {
		Iss      string
		Iat, Exp int64
	}
	if err := json.Unmarshal(decoded[1], &claims); err != nil {
		t.Fatal(err)
	}
	if claims.Iss != "Iv23test" {
		t.Errorf("iss %q, want the client ID", claims.Iss)
	}
	if want := now.Add(-time.Minute).Unix(); claims.Iat != want {
		t.Errorf("iat %d, want %d", claims.Iat, want)
	}
	if want := now.Add(9 * time.Minute).Unix(); claims.Exp != want {
		t.Errorf("exp %d, want %d", claims.Exp, want)
	}
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if err := rsa.VerifyPKCS1v15(&testKey().PublicKey, crypto.SHA256, digest[:], decoded[2]); err != nil {
		t.Errorf("signature: %v", err)
	}
}

func TestTokenIsCachedAndRenewed(t *testing.T) {
	f := newFakeGitHub(t)
	a := f.app()
	steps := []struct {
		advance time.Duration
		want    string
	}{
		{0, "ghs_test_1"},
		{54 * time.Minute, "ghs_test_1"}, // 6 minutes left
		{time.Minute, "ghs_test_2"},      // 5 minutes left
		{54 * time.Minute, "ghs_test_2"},
		{2 * time.Hour, "ghs_test_3"}, // long expired
	}
	for i, s := range steps {
		f.advance(s.advance)
		got, err := a.token(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if got != s.want {
			t.Errorf("step %d: token %q, want %q", i, got, s.want)
		}
	}
}

func TestConcurrentCallersShareOneToken(t *testing.T) {
	f := newFakeGitHub(t)
	a := f.app()
	var wg sync.WaitGroup
	for range 20 {
		wg.Go(func() {
			if got, err := a.token(context.Background()); err != nil || got != "ghs_test_1" {
				t.Errorf("token %q, error %v", got, err)
			}
		})
	}
	wg.Wait()
	if n := f.callCount(); n != 2 {
		t.Errorf("%d requests to GitHub, want 2", n)
	}
}

func TestCallerLeavingDoesNotFailTheToken(t *testing.T) {
	f := newFakeGitHub(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := f.app().token(ctx); err != nil {
		t.Errorf("error %v, want a token for the next caller", err)
	}
}

func TestGitHubErrors(t *testing.T) {
	// Every failing answer also echoes the credentials it was sent, and a
	// token: none of it may reach the error, the log or the response.
	answer := func(path string, status int, body string) func(http.ResponseWriter, *http.Request) bool {
		return func(w http.ResponseWriter, r *http.Request) bool {
			if r.URL.Path != path {
				return false
			}
			w.WriteHeader(status)
			fmt.Fprint(w, strings.ReplaceAll(body, "$ECHO", r.Header.Get("Authorization")+" ghs_test_leak"))
			return true
		}
	}
	const (
		find    = "find the GitHub App installation: "
		create  = "create a GitHub installation token: "
		message = `{"message":"$ECHO"}`
	)
	tests := []struct {
		name     string
		override func(http.ResponseWriter, *http.Request) bool
		want     string
	}{
		{"key or client ID refused", answer(installationPath, 401, message), find + "HTTP 401 Unauthorized"},
		{"app not installed", answer(installationPath, 404, message), find + "HTTP 404 Not Found"},
		{"installation not JSON", answer(installationPath, 200, "$ECHO"), find + "the response is not the expected JSON"},
		{"installation without id", answer(installationPath, 200, message), find + "the response has no id"},
		{"suspended", answer(accessTokensPath, 403, message), create + "HTTP 403 Forbidden"},
		{"installation gone", answer(accessTokensPath, 404, message), create + "HTTP 404 Not Found"},
		{"permission not granted", answer(accessTokensPath, 422, message), create + "HTTP 422 Unprocessable Entity"},
		{"GitHub down", answer(accessTokensPath, 503, message), create + "HTTP 503 Service Unavailable"},
		{"token of another type", answer(accessTokensPath, 201, `{"token":["$ECHO"]}`), create + "the response is not the expected JSON"},
		{"expiry not a time", answer(accessTokensPath, 201, `{"token":"ghs_test_leak","expires_at":"$ECHO"}`), create + "the response is not the expected JSON"},
		{"no token", answer(accessTokensPath, 201, message), create + "the response has no token or no expiry"},
		{"no expiry", answer(accessTokensPath, 201, `{"token":"ghs_test_leak"}`), create + "the response has no token or no expiry"},
		{"response too large", answer(installationPath, 200, `{"x":"`+strings.Repeat("x", maxGitHubResponseLen)+`","id":42}`), find + "the response is not the expected JSON"},
		{"repository renamed", func(w http.ResponseWriter, r *http.Request) bool {
			if r.URL.Path == installationPath {
				http.Redirect(w, r, "/repositories/1/installation", http.StatusMovedPermanently)
				return true
			}
			return false
		}, find + "HTTP 301 Moved Permanently"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newFakeGitHub(t)
			f.override = tt.override
			a := f.app()

			_, err := a.token(context.Background())
			if err == nil {
				t.Fatal("no error")
			}
			if err.Error() != tt.want {
				// Not printed: it may hold what it must not.
				f.assertNoSecret("the error", err.Error())
				t.Fatalf("unexpected error, want %q", tt.want)
			}

			body, logs := selfService(t, a)
			if body != `{"status":"unavailable"}` {
				t.Error("the response is not the unavailable status")
			}
			if !strings.Contains(logs, "self-service unavailable") {
				t.Error("the failure is not logged")
			}
			f.assertNoSecret("the response", body)
			f.assertNoSecret("the log", logs)
		})
	}
}

// selfService requests GET /api/self-service and returns the body and logs.
func selfService(t *testing.T, github *githubApp) (body, logs string) {
	t.Helper()
	var buf bytes.Buffer
	rec := httptest.NewRecorder()
	newHandler(handlerConfig{Apps: files(nil), Web: files(nil), GitHub: github, Logger: slog.New(slog.NewJSONHandler(&buf, nil))}).
		ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "http://localhost/api/self-service", nil))
	if rec.Code != http.StatusOK {
		t.Errorf("status %d, want 200", rec.Code)
	}
	return strings.TrimSpace(rec.Body.String()), buf.String()
}

func TestSelfServiceReady(t *testing.T) {
	f := newFakeGitHub(t)
	body, logs := selfService(t, f.app())
	if body != `{"status":"ready"}` {
		t.Error("the response is not the ready status")
	}
	f.assertNoSecret("the response", body)
	f.assertNoSecret("the log", logs)
}

func TestFailureIsRetriedLater(t *testing.T) {
	f := newFakeGitHub(t)
	down := true
	f.override = func(w http.ResponseWriter, _ *http.Request) bool {
		if down {
			w.WriteHeader(http.StatusBadGateway)
		}
		return down
	}
	a := f.app()
	for range 3 {
		if _, err := a.token(context.Background()); err == nil {
			t.Fatal("no error while GitHub is down")
		}
	}
	if n := f.callCount(); n != 1 {
		t.Errorf("%d requests while GitHub is down, want 1", n)
	}

	down = false
	f.advance(tokenRetryAfter)
	if got, err := a.token(context.Background()); err != nil || got != "ghs_test_1" {
		t.Errorf("after recovery: token %q, error %v", got, err)
	}
}

func TestGitHubTimeoutLeavesThePortalUp(t *testing.T) {
	f := newFakeGitHub(t)
	reached, release := make(chan struct{}), make(chan struct{})
	f.override = func(http.ResponseWriter, *http.Request) bool {
		close(reached)
		<-release
		return true
	}
	t.Cleanup(func() { close(release) }) // before the server's Close, which waits
	a := f.app()
	a.http.Timeout = 300 * time.Millisecond

	apps := files(map[string]string{"shop/orbit.yaml": "team: web\n"})
	h := newHandler(handlerConfig{Apps: apps, Web: files(nil), GitHub: a, Logger: slog.New(slog.DiscardHandler)})
	request := func(path string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "http://localhost"+path, nil))
		return rec
	}

	done := make(chan string)
	go func() { done <- strings.TrimSpace(request("/api/self-service").Body.String()) }()
	<-reached
	for _, path := range []string{"/healthz", "/readyz", "/api/apps"} {
		if rec := request(path); rec.Code != http.StatusOK {
			t.Errorf("%s while GitHub hangs: %d, want 200", path, rec.Code)
		}
	}
	select {
	case body := <-done:
		if body != `{"status":"unavailable"}` {
			t.Errorf("body %s, want unavailable", body)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no answer after the timeout")
	}
}

func TestTokenTimeoutFitsTheServer(t *testing.T) {
	if w := newServer(nil, slog.New(slog.DiscardHandler)).WriteTimeout; githubTokenTimeout+createTimeout >= w {
		t.Errorf("a token and a pull request, %s, must fit in WriteTimeout %s", githubTokenTimeout+createTimeout, w)
	}
}

func TestGitHubConfig(t *testing.T) {
	for name, key := range map[string]string{
		"PKCS #1": pkcs1PEM(testKey()),
		"PKCS #8": pkcs8PEM(t, testKey()),
	} {
		t.Run(name, func(t *testing.T) {
			cfg, err := loadConfig(env(map[string]string{
				"GITHUB_APP_CLIENT_ID":   "Iv23test",
				"GITHUB_APP_PRIVATE_KEY": key,
				"GITHUB_REPOSITORY":      "octo/orbit",
			}))
			if err != nil {
				t.Fatal("unexpected error") // not printed: it may hold the key
			}
			got := cfg.GitHub
			if got == nil || got.ClientID != "Iv23test" || got.Owner != "octo" || got.Repo != "orbit" || !got.PrivateKey.Equal(testKey()) {
				t.Error("the configuration does not match the variables")
			}
		})
	}
}

func TestGitHubConfigErrors(t *testing.T) {
	key := pkcs1PEM(testKey())
	ecKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	const id, secret, repo = "GITHUB_APP_CLIENT_ID", "GITHUB_APP_PRIVATE_KEY", "GITHUB_REPOSITORY"
	tests := []struct {
		name string
		vars map[string]string
		want string
	}{
		{"only the client ID", map[string]string{id: "Iv23test"},
			secret + ", " + repo + ": must be set when " + id + " is set"},
		{"only the key", map[string]string{secret: key},
			id + ", " + repo + ": must be set when " + secret + " is set"},
		{"no key", map[string]string{id: "Iv23test", repo: "octo/orbit"},
			secret + ": must be set when " + id + ", " + repo + " is set"},
		{"key not PEM", map[string]string{id: "Iv23test", secret: strings.ReplaceAll(key, "-----", ""), repo: "octo/orbit"},
			secret + ": not a PEM file"},
		{"key truncated", map[string]string{id: "Iv23test", secret: "-----BEGIN RSA PRIVATE KEY-----\nMIIEpAIB\n-----END RSA PRIVATE KEY-----\n", repo: "octo/orbit"},
			secret + ": not an RSA private key"},
		{"key not RSA", map[string]string{id: "Iv23test", secret: pkcs8PEM(t, ecKey), repo: "octo/orbit"},
			secret + ": not an RSA private key"},
		{"repository without owner", map[string]string{id: "Iv23test", secret: key, repo: "orbit"},
			repo + ": must be owner/name"},
		{"repository is a URL", map[string]string{id: "Iv23test", secret: key, repo: "https://github.com/octo/orbit"},
			repo + ": must be owner/name"},
		{"repository is a path", map[string]string{id: "Iv23test", secret: key, repo: "octo/.."},
			repo + ": must be owner/name"},
		{"key in the wrong variable", map[string]string{id: "Iv23test", secret: "octo/orbit", repo: key},
			secret + ": not a PEM file\n" + repo + ": must be owner/name"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var logs syncBuffer
			if code := run(context.Background(), env(tt.vars), &logs); code != 1 {
				t.Errorf("exit code %d, want 1", code)
			}
			var entry struct{ Error string }
			if err := json.Unmarshal([]byte(logs.String()), &entry); err != nil {
				t.Fatal("the log is not one JSON line")
			}
			// Compared, not printed: it may hold what it must not.
			if entry.Error != tt.want {
				t.Errorf("unexpected error, want %q", tt.want)
			}
		})
	}
}
