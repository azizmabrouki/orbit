package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"go.yaml.in/yaml/v4"
)

const (
	repoPath   = "/repos/octo/orbit"
	mainSHA    = "aaaa000000000000000000000000000000000001"
	mainTree   = "bbbb000000000000000000000000000000000001"
	helloPR    = "https://github.com/octo/orbit/pull/7"
	helloBody  = `{"name":"hello-orbit","team":"platform","image":"ghcr.io/octo/hello","tag":"30aad4c"}`
	helloRef   = "refs/heads/portal/create-app/hello-orbit"
	helloQuery = "head=octo%3Aportal%2Fcreate-app%2Fhello-orbit&state=open"
)

// The requests that open a pull request, in order, after the token's two.
const (
	readMain     = "GET " + repoPath + "/branches/main"
	checkApp     = "GET " + repoPath + "/contents/gitops/apps/hello-orbit?ref=" + mainSHA
	checkBranch  = "GET " + repoPath + "/git/ref/heads/portal/create-app/hello-orbit"
	createTree   = "POST " + repoPath + "/git/trees"
	createCommit = "POST " + repoPath + "/git/commits"
	createRef    = "POST " + repoPath + "/git/refs"
	createPull   = "POST " + repoPath + "/pulls"
	listPulls    = "GET " + repoPath + "/pulls?" + helloQuery
)

// fakeRepo is the repository behind a fakeGitHub. It knows only the requests
// above: anything else, such as a merge or a delete, fails the test.
type fakeRepo struct {
	*fakeGitHub

	mu       sync.Mutex
	onMain   map[string]bool   // applications
	files    map[string]string // on main, by path below gitops/apps
	commits  map[string]string // full SHA by the name GitHub finds it with
	branches map[string]string
	pulls    int
	bodies   map[string]map[string]any // last body of each POST
	requests []string
	// answers replaces the answer to a request: its status and body. $ECHO in
	// the body becomes the credential sent.
	answers map[string]fakeAnswer
	// before runs, unlocked, before a request is handled.
	before func(request string)
}

type fakeAnswer struct {
	status int
	body   string
}

func newFakeRepo(t *testing.T) *fakeRepo {
	r := &fakeRepo{
		fakeGitHub: newFakeGitHub(t),
		onMain:     map[string]bool{"orbit-demo": true},
		files:      map[string]string{},
		commits:    map[string]string{},
		branches:   map[string]string{"refs/heads/main": mainSHA},
		bodies:     map[string]map[string]any{},
		answers:    map[string]fakeAnswer{},
	}
	r.override = r.serve
	return r
}

func (f *fakeRepo) serve(w http.ResponseWriter, r *http.Request) bool {
	if r.URL.Path == installationPath || r.URL.Path == accessTokensPath {
		return false
	}
	request := r.Method + " " + r.URL.RequestURI()
	if f.before != nil {
		f.before(request)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests = append(f.requests, request)
	if got := r.Header.Get("Authorization"); got != "Bearer ghs_test_1" {
		f.t.Errorf("%s: not sent with the installation token", request)
	}
	if a, ok := f.answers[request]; ok {
		w.WriteHeader(a.status)
		fmt.Fprint(w, strings.ReplaceAll(a.body, "$ECHO", r.Header.Get("Authorization")))
		return true
	}

	reply := func(status int, format string, args ...any) bool {
		w.WriteHeader(status)
		fmt.Fprintf(w, format, args...)
		return true
	}
	notFound := func() bool { return reply(404, `{"message":"Not Found"}`) }
	contents := "GET " + repoPath + "/contents/gitops/apps/"
	refs := "GET " + repoPath + "/git/ref/"
	commits := "GET " + repoPath + "/commits/"
	switch {
	case request == readMain:
		return reply(200, `{"commit":{"sha":%q,"commit":{"tree":{"sha":%q}}}}`, mainSHA, mainTree)
	case strings.HasPrefix(request, contents) && strings.HasSuffix(request, "?ref="+mainSHA):
		path := strings.TrimSuffix(strings.TrimPrefix(request, contents), "?ref="+mainSHA)
		if content, ok := f.files[path]; ok {
			return reply(200, `{"type":"file","encoding":"base64","content":%q}`, githubBase64(content))
		}
		if !f.onMain[path] {
			return notFound()
		}
		return reply(200, `[{"name":"orbit.yaml"}]`)
	case strings.HasPrefix(request, refs):
		sha, ok := f.branches["refs/"+strings.TrimPrefix(request, refs)]
		if !ok {
			return notFound()
		}
		return reply(200, `{"object":{"sha":%q}}`, sha)
	case strings.HasPrefix(request, commits):
		sha, ok := f.commits[strings.TrimPrefix(request, commits)]
		if !ok {
			return reply(422, `{"message":"No commit found for SHA"}`)
		}
		return reply(200, `{"sha":%q}`, sha)
	case request == listPulls, request == listPromotions:
		if f.pulls == 0 {
			return reply(200, `[]`)
		}
		return reply(200, `[{"number":7,"html_url":%q}]`, helloPR)
	}

	body := map[string]any{}
	if r.Method == http.MethodPost {
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			f.t.Errorf("%s: %v", request, err)
		}
		f.bodies[request] = body
	}
	switch request {
	case createTree:
		return reply(201, `{"sha":"tree-1"}`)
	case createCommit:
		return reply(201, `{"sha":"commit-1"}`)
	case createRef:
		ref, _ := body["ref"].(string)
		if _, ok := f.branches[ref]; ok {
			return reply(422, `{"message":"Reference already exists"}`)
		}
		f.branches[ref], _ = body["sha"].(string)
		return reply(201, `{"ref":%q}`, ref)
	case createPull:
		f.pulls++
		return reply(201, `{"number":7,"html_url":%q}`, helloPR)
	}
	f.t.Errorf("unexpected request %s", request)
	return notFound()
}

// githubBase64 encodes content as GitHub does, in lines of 60 characters.
func githubBase64(content string) string {
	var lines strings.Builder
	for line := range slices.Chunk([]byte(base64.StdEncoding.EncodeToString([]byte(content))), 60) {
		lines.Write(append(line, '\n'))
	}
	return lines.String()
}

// post sends body to POST /api/apps and returns the answer and the logs.
func (f *fakeRepo) post(body string) (*httptest.ResponseRecorder, string) {
	return postTo(f.app(), body)
}

func postTo(github *githubApp, body string) (*httptest.ResponseRecorder, string) {
	var logs bytes.Buffer
	h := newHandler(handlerConfig{Apps: files(nil), Web: files(nil), GitHub: github, Logger: slog.New(slog.NewJSONHandler(&logs, nil))})
	req := httptest.NewRequest(http.MethodPost, "http://localhost/api/apps", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec, logs.String()
}

func assertAnswer(t *testing.T, rec *httptest.ResponseRecorder, status int, body string) {
	t.Helper()
	if rec.Code != status {
		t.Errorf("status %d, want %d", rec.Code, status)
	}
	if got := strings.TrimSpace(rec.Body.String()); got != body {
		t.Errorf("body\n%s\nwant\n%s", got, body)
	}
}

func TestCreateApp(t *testing.T) {
	f := newFakeRepo(t)
	rec, logs := f.post(helloBody)

	assertAnswer(t, rec, http.StatusCreated, `{"number":7,"url":"`+helloPR+`"}`)
	want := []string{readMain, checkApp, checkBranch, createTree, createCommit, createRef, createPull}
	if !reflect.DeepEqual(f.requests, want) {
		t.Errorf("requests\n%s\nwant\n%s", strings.Join(f.requests, "\n"), strings.Join(want, "\n"))
	}

	const title = "feat(hello-orbit): add the application to dev"
	file := func(path, content string) any {
		return map[string]any{"path": path, "mode": "100644", "type": "blob", "content": content}
	}
	pull := f.bodies[createPull]
	description, _ := pull["body"].(string)
	delete(pull, "body")
	for request, want := range map[string]map[string]any{
		createTree: {"base_tree": mainTree, "tree": []any{
			file("gitops/apps/hello-orbit/orbit.yaml", "name: hello-orbit\nteam: platform\nimage:\n  repository: ghcr.io/octo/hello\n"),
			file("gitops/apps/hello-orbit/env/dev.yaml", "image:\n  tag: \"30aad4c\"\n"),
		}},
		createCommit: {"message": title, "tree": "tree-1", "parents": []any{mainSHA}},
		createRef:    {"ref": helloRef, "sha": "commit-1"},
		createPull:   {"title": title, "head": "portal/create-app/hello-orbit", "base": "main"},
	} {
		if got := f.bodies[request]; !reflect.DeepEqual(got, want) {
			t.Errorf("%s: body\n%v\nwant\n%v", request, got, want)
		}
	}
	for _, want := range []string{
		"| Name | `hello-orbit` |", "| Team | `platform` |", "| Image | `ghcr.io/octo/hello` |", "| Tag | `30aad4c` |",
		"| Port | `8080` |", "| Size | `small` |", "| Route through the Gateway | `no` |",
		"Opened by the Orbit portal", "Not checked", "exist", "public",
	} {
		if !strings.Contains(description, want) {
			t.Errorf("the pull request's body lacks %q:\n%s", want, description)
		}
	}

	if !strings.Contains(logs, helloPR) {
		t.Errorf("logs %s, want the pull request", logs)
	}
	f.assertNoSecret("the response", rec.Body.String())
	f.assertNoSecret("the log", logs)
}

func TestManifests(t *testing.T) {
	const dev = "image:\n  tag: \"30aad4c\"\n"
	base := newApp{name: "shop", team: "web", image: "ghcr.io/octo/shop", tag: "30aad4c", port: 8080, size: "small"}
	const required = "name: shop\nteam: web\nimage:\n  repository: ghcr.io/octo/shop\n"
	with := func(change func(*newApp)) newApp {
		a := base
		change(&a)
		return a
	}
	tests := []struct {
		name       string
		app        newApp
		orbit, dev string
	}{
		{"defaults are left out", base, required, dev},
		{"port", with(func(a *newApp) { a.port = 3000 }), required + "service:\n  port: 3000\n", dev},
		{"size", with(func(a *newApp) { a.size = "large" }), required + "resources:\n  size: large\n", dev},
		{"route", with(func(a *newApp) { a.route = true }), required + "route:\n  enabled: true\n", dev},
		{"everything", with(func(a *newApp) { a.port, a.size, a.route = 3000, "medium", true }),
			required + "service:\n  port: 3000\nroute:\n  enabled: true\nresources:\n  size: medium\n", dev},
		{"tag that looks like an integer", with(func(a *newApp) { a.tag = "1234567" }), required, "image:\n  tag: \"1234567\"\n"},
		{"tag that looks like a float", with(func(a *newApp) { a.tag = "1234e56" }), required, "image:\n  tag: \"1234e56\"\n"},
		{"words YAML gives a meaning", with(func(a *newApp) { a.name, a.team = "on", "null" }),
			"name: 'on'\nteam: 'null'\nimage:\n  repository: ghcr.io/octo/shop\n", dev},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			orbit, dev, err := tt.app.manifests()
			if err != nil {
				t.Fatal(err)
			}
			if string(orbit) != tt.orbit {
				t.Errorf("orbit.yaml\n%s\nwant\n%s", orbit, tt.orbit)
			}
			if string(dev) != tt.dev {
				t.Errorf("env/dev.yaml\n%s\nwant\n%s", dev, tt.dev)
			}
		})
	}
}

// TestRulesMatchTheChart compares every rule and default with the chart. The
// whole definition of each field is compared, so a rule added to the schema
// fails here too.
func TestRulesMatchTheChart(t *testing.T) {
	const chart = "../../helm/orbit-app/"
	data, err := os.ReadFile(chart + "values.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	type node = map[string]any
	var schema node
	if err := json.Unmarshal(data, &schema); err != nil {
		t.Fatal(err)
	}
	// rules returns the definition of the property at path, without its text.
	rules := func(path ...string) node {
		n := schema
		for _, p := range path {
			properties, _ := n["properties"].(node)
			n, _ = properties[p].(node)
		}
		n = maps.Clone(n)
		delete(n, "description")
		return n
	}
	number := func(n int) any { return float64(n) } // as JSON decodes it
	var sizeList []any
	for _, s := range sizes {
		sizeList = append(sizeList, s)
	}

	for _, tt := range []struct {
		path []string
		want node
	}{
		{[]string{"name"}, node{"type": "string", "pattern": namePattern.String(), "maxLength": number(maxNameLength)}},
		{[]string{"team"}, node{"type": "string", "pattern": namePattern.String(), "maxLength": number(maxTeamLength)}},
		{[]string{"image", "repository"}, node{"type": "string", "pattern": imagePattern.String()}},
		{[]string{"image", "tag"}, node{"type": "string", "pattern": tagPattern.String()}},
		{[]string{"service", "port"}, node{"type": "integer", "minimum": number(minPort), "maximum": number(maxPort), "default": number(defaultPort)}},
		{[]string{"metrics", "port"}, node{"type": "integer", "minimum": number(minPort), "maximum": number(maxPort), "default": number(defaultMetricsPort)}},
		{[]string{"resources", "size"}, node{"type": "string", "enum": sizeList, "default": defaultSize}},
		{[]string{"route", "enabled"}, node{"type": "boolean", "default": false}},
	} {
		if got := rules(tt.path...); !reflect.DeepEqual(got, tt.want) {
			t.Errorf("%s: the schema says\n%v\nthe portal\n%v", strings.Join(tt.path, "."), got, tt.want)
		}
	}

	// The portal sets every required value; the platform sets environment.
	for _, tt := range []struct {
		got  any
		want []any
	}{
		{schema["required"], []any{"name", "team", "image", "environment"}},
		{rules("image")["required"], []any{"repository", "tag"}},
		{rules("service")["required"], nil},
		{rules("resources")["required"], nil},
		{rules("route")["required"], nil},
	} {
		if got, _ := tt.got.([]any); !reflect.DeepEqual(got, tt.want) {
			t.Errorf("required %v, want %v", got, tt.want)
		}
	}

	// Helm takes the defaults from values.yaml, not from the schema.
	var values struct {
		Service   struct{ Port int }     `yaml:"service"`
		Metrics   struct{ Port int }     `yaml:"metrics"`
		Resources struct{ Size string }  `yaml:"resources"`
		Route     struct{ Enabled bool } `yaml:"route"`
	}
	data, err = os.ReadFile(chart + "values.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if err := yaml.Load(data, &values); err != nil {
		t.Fatal(err)
	}
	if values.Service.Port != defaultPort || values.Metrics.Port != defaultMetricsPort ||
		values.Resources.Size != defaultSize || values.Route.Enabled {
		t.Errorf("the chart's defaults are %+v", values)
	}
}

func TestFieldErrors(t *testing.T) {
	const (
		nameRule  = "must be lowercase letters, digits and '-', starting with a letter and not ending with '-', at most 40 characters"
		teamRule  = "must be lowercase letters, digits and '-', starting with a letter and not ending with '-', at most 63 characters"
		imageRule = "must be a lowercase repository with its registry and without a tag, such as ghcr.io/owner/app"
		tagRule   = "must be a Git commit SHA: 7 to 40 lowercase hexadecimal characters"
		portRule  = "must be between 1024 and 65535"
	)
	tests := []struct {
		name   string
		change map[string]any // over a valid request; nil removes the field
		want   map[string]string
	}{
		{"longest values", map[string]any{"name": strings.Repeat("a", 40), "team": strings.Repeat("a", 63), "tag": strings.Repeat("a", 40)}, nil},
		{"every optional field", map[string]any{"port": 1024, "size": "medium", "route": true}, nil},
		{"registry with a port", map[string]any{"image": "registry.local:5000/a/b_c"}, nil},
		{"optional fields null", map[string]any{"port": json.RawMessage("null"), "size": json.RawMessage("null"), "route": json.RawMessage("null")}, nil},

		{"nothing required", map[string]any{"name": nil, "team": nil, "image": nil, "tag": nil},
			map[string]string{"name": "is required", "team": "is required", "image": "is required", "tag": "is required"}},
		{"name too long", map[string]any{"name": strings.Repeat("a", 41)}, map[string]string{"name": nameRule}},
		{"name in capitals", map[string]any{"name": "Shop"}, map[string]string{"name": nameRule}},
		{"name starts with a digit", map[string]any{"name": "1shop"}, map[string]string{"name": nameRule}},
		{"name ends with a dash", map[string]any{"name": "shop-"}, map[string]string{"name": nameRule}},
		{"name is a path", map[string]any{"name": "../../.github"}, map[string]string{"name": nameRule}},
		{"name with a query", map[string]any{"name": "shop?ref=x"}, map[string]string{"name": nameRule}},
		{"name with a line break", map[string]any{"name": "shop\n"}, map[string]string{"name": nameRule}},
		{"name with YAML", map[string]any{"name": "shop\nsecrets: {}"}, map[string]string{"name": nameRule}},
		{"team too long", map[string]any{"team": strings.Repeat("a", 64)}, map[string]string{"team": teamRule}},
		{"team with a space", map[string]any{"team": "my team"}, map[string]string{"team": teamRule}},
		{"image with a tag", map[string]any{"image": "ghcr.io/octo/shop:latest"}, map[string]string{"image": imageRule}},
		{"image with a digest", map[string]any{"image": "ghcr.io/octo/shop@sha256:abc"}, map[string]string{"image": imageRule}},
		{"image without a registry", map[string]any{"image": "shop"}, map[string]string{"image": imageRule}},
		{"image is a URL", map[string]any{"image": "https://ghcr.io/octo/shop"}, map[string]string{"image": imageRule}},
		{"image with Markdown", map[string]any{"image": "ghcr.io/octo/shop` @octo"}, map[string]string{"image": imageRule}},
		{"tag latest", map[string]any{"tag": "latest"}, map[string]string{"tag": tagRule}},
		{"tag too short", map[string]any{"tag": "30aad4"}, map[string]string{"tag": tagRule}},
		{"tag too long", map[string]any{"tag": strings.Repeat("a", 41)}, map[string]string{"tag": tagRule}},
		{"tag is a number", map[string]any{"tag": 1234567}, map[string]string{"tag": "must be text"}},
		{"port too low", map[string]any{"port": 1023}, map[string]string{"port": portRule}},
		{"port zero", map[string]any{"port": 0}, map[string]string{"port": portRule}},
		{"port too high", map[string]any{"port": 65536}, map[string]string{"port": portRule}},
		{"port of the metrics", map[string]any{"port": 9090}, map[string]string{"port": "must not be 9090, the port of /metrics"}},
		{"port not whole", map[string]any{"port": 80.5}, map[string]string{"port": "must be a whole number"}},
		{"port is text, and a wrong team", map[string]any{"port": "8080", "team": "-"},
			map[string]string{"port": "must be a whole number", "team": teamRule}},
		{"size unknown", map[string]any{"size": "huge"}, map[string]string{"size": "must be small, medium or large"}},
		{"size empty", map[string]any{"size": ""}, map[string]string{"size": "must be small, medium or large"}},
		{"route is text", map[string]any{"route": "yes"}, map[string]string{"route": "must be true or false"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			request := map[string]any{"name": "shop", "team": "web", "image": "ghcr.io/octo/shop", "tag": "30aad4c"}
			for field, value := range tt.change {
				if value == nil {
					delete(request, field)
				} else {
					request[field] = value
				}
			}
			body, err := json.Marshal(request)
			if err != nil {
				t.Fatal(err)
			}
			f := newFakeRepo(t)
			rec, _ := f.post(string(body))
			if tt.want == nil {
				if rec.Code != http.StatusCreated {
					t.Errorf("status %d, want 201: %s", rec.Code, rec.Body)
				}
				return
			}
			var got struct {
				Error  string
				Fields map[string]string
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
				t.Fatal(err)
			}
			if rec.Code != http.StatusBadRequest || got.Error != "some fields are not valid" || !reflect.DeepEqual(got.Fields, tt.want) {
				t.Errorf("status %d, error %q, fields\n%v\nwant\n%v", rec.Code, got.Error, got.Fields, tt.want)
			}
			if n := f.callCount(); n != 0 {
				t.Errorf("%d requests to GitHub for an invalid application", n)
			}
		})
	}
}

func TestBodyErrors(t *testing.T) {
	const notObject = `{"error":"the body must be one JSON object with only name, team, image, tag, port, size and route"}`
	tests := []struct {
		name, contentType, body string
		status                  int
		want                    string
	}{
		{"JSON with a charset", "application/json; charset=utf-8", helloBody, 201, `{"number":7,"url":"` + helloPR + `"}`},
		{"a form", "application/x-www-form-urlencoded", "name=shop", 415, `{"error":"the body must be application/json"}`},
		{"no content type", "", helloBody, 415, `{"error":"the body must be application/json"}`},
		{"too large", "application/json", `{"name":"` + strings.Repeat("a", maxRequestLen) + `"}`, 413, `{"error":"the body is too large"}`},
		{"spaces after it, too large", "application/json", helloBody + strings.Repeat(" ", maxRequestLen), 413, `{"error":"the body is too large"}`},
		{"empty", "application/json", "", 400, notObject},
		{"not JSON", "application/json", "name: shop", 400, notObject},
		{"cut short", "application/json", helloBody[:20], 400, notObject},
		{"an array", "application/json", "[" + helloBody + "]", 400, notObject},
		{"two objects", "application/json", helloBody + helloBody, 400, notObject},
		{"secrets", "application/json", strings.Replace(helloBody, "{", `{"secrets":{"keys":["TOKEN"]},`, 1), 400, notObject},
		{"env", "application/json", strings.Replace(helloBody, "{", `{"env":{},`, 1), 400, notObject},
		{"gitSync", "application/json", strings.Replace(helloBody, "{", `{"gitSync":{"enabled":true},`, 1), 400, notObject},
		{"kubernetesApi", "application/json", strings.Replace(helloBody, "{", `{"kubernetesApi":{"enabled":true},`, 1), 400, notObject},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newFakeRepo(t)
			h := newHandler(handlerConfig{Apps: files(nil), Web: files(nil), GitHub: f.app(), Logger: slog.New(slog.DiscardHandler)})
			req := httptest.NewRequest(http.MethodPost, "http://localhost/api/apps", strings.NewReader(tt.body))
			if tt.contentType != "" {
				req.Header.Set("Content-Type", tt.contentType)
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			assertAnswer(t, rec, tt.status, tt.want)
			if n := f.callCount(); tt.status != 201 && n != 0 {
				t.Errorf("%d requests to GitHub", n)
			}
		})
	}
}

func TestCreateNeedsSelfService(t *testing.T) {
	rec, _ := postTo(nil, helloBody)
	assertAnswer(t, rec, http.StatusServiceUnavailable, `{"error":"self-service is not configured","status":"not configured"}`)

	f := newFakeRepo(t)
	serve := f.override
	f.override = func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path == accessTokensPath {
			w.WriteHeader(http.StatusForbidden)
			fmt.Fprintf(w, `{"message":%q}`, r.Header.Get("Authorization"))
			return true
		}
		return serve(w, r)
	}
	rec, logs := f.post(helloBody)
	assertAnswer(t, rec, http.StatusServiceUnavailable,
		`{"error":"self-service is unavailable: GitHub gave the portal no access","status":"unavailable"}`)
	if len(f.requests) != 0 {
		t.Errorf("requests %q without a token", f.requests)
	}
	f.assertNoSecret("the response", rec.Body.String())
	f.assertNoSecret("the log", logs)
}

func TestCreateIsGuarded(t *testing.T) {
	for name, tt := range map[string]struct {
		host, site string
		want       int
	}{
		"rebound name":   {"attacker.example", "same-origin", http.StatusMisdirectedRequest},
		"another origin": {"localhost", "cross-site", http.StatusForbidden},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFakeRepo(t)
			h := newHandler(handlerConfig{Apps: files(nil), Web: files(nil), GitHub: f.app(), Logger: slog.New(slog.DiscardHandler)})
			req := httptest.NewRequest(http.MethodPost, "http://"+tt.host+"/api/apps", strings.NewReader(helloBody))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Sec-Fetch-Site", tt.site)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != tt.want || f.callCount() != 0 {
				t.Errorf("status %d and %d requests to GitHub, want %d and none", rec.Code, f.callCount(), tt.want)
			}
		})
	}
}

func TestCreateConflicts(t *testing.T) {
	const (
		open     = `{"branch":"portal/create-app/hello-orbit","error":"a pull request for this application is already open","url":"` + helloPR + `"}`
		noPull   = `{"branch":"portal/create-app/hello-orbit","error":"the branch portal/create-app/hello-orbit already exists, without an open pull request the portal can see"}`
		otherSHA = "cccc000000000000000000000000000000000001"
	)
	tests := []struct {
		name  string
		setup func(*fakeRepo)
		want  string
	}{
		{"application on main", func(f *fakeRepo) { f.onMain["hello-orbit"] = true },
			`{"error":"the application hello-orbit already exists"}`},
		{"open pull request", func(f *fakeRepo) { f.branches[helloRef], f.pulls = otherSHA, 1 }, open},
		{"branch without a pull request", func(f *fakeRepo) { f.branches[helloRef] = otherSHA }, noPull},
		{"pull requests cannot be read", func(f *fakeRepo) {
			f.branches[helloRef] = otherSHA
			f.answers[listPulls] = fakeAnswer{500, "$ECHO"}
		}, noPull},
		{"branch created meanwhile", func(f *fakeRepo) {
			f.before = func(request string) {
				if request == createRef {
					f.mu.Lock()
					f.branches[helloRef], f.pulls = otherSHA, 1
					f.mu.Unlock()
				}
			}
		}, open},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newFakeRepo(t)
			tt.setup(f)
			rec, logs := f.post(helloBody)
			assertAnswer(t, rec, http.StatusConflict, tt.want)
			if sha, ok := f.branches[helloRef]; ok && sha != otherSHA {
				t.Errorf("the existing branch was moved to %s", sha)
			}
			if slices.Contains(f.requests, createPull) {
				t.Error("a pull request was requested")
			}
			f.assertNoSecret("the response", rec.Body.String())
			f.assertNoSecret("the log", logs)
		})
	}
}

func TestTwoRequestsForOneName(t *testing.T) {
	f := newFakeRepo(t)
	// Hold both at the creation of the branch, past every check.
	var arrived sync.WaitGroup
	arrived.Add(2)
	f.before = func(request string) {
		if request == createRef {
			arrived.Done()
			arrived.Wait()
		}
	}
	app := f.app()
	codes := make(chan int, 2)
	for range 2 {
		go func() {
			rec, _ := postTo(app, helloBody)
			codes <- rec.Code
		}()
	}
	var got []int
	for range 2 {
		select {
		case code := <-codes:
			got = append(got, code)
		case <-time.After(10 * time.Second):
			t.Fatal("no answer")
		}
	}
	slices.Sort(got)
	if want := []int{http.StatusCreated, http.StatusConflict}; !slices.Equal(got, want) {
		t.Errorf("statuses %v, want %v", got, want)
	}
	if f.pulls != 1 || len(f.branches) != 2 {
		t.Errorf("%d pull requests and branches %v, want one of each", f.pulls, f.branches)
	}
}

func TestCreateFailures(t *testing.T) {
	const (
		nothing  = `{"error":"GitHub did not accept the change. Nothing was created; try again later"}`
		noBranch = `{"branch":"portal/create-app/hello-orbit","error":"GitHub did not confirm the branch portal/create-app/hello-orbit, and no pull request was opened. Try again later"}`
		noPull   = `{"branch":"portal/create-app/hello-orbit","error":"the branch portal/create-app/hello-orbit was created, but GitHub did not confirm its pull request. Open it from that branch on GitHub, or delete the branch and try again"}`
	)
	const message = `{"message":"$ECHO"}`
	tests := []struct {
		request string
		answers []fakeAnswer
		want    string
	}{
		{readMain, []fakeAnswer{{404, message}, {200, message}, {200, "$ECHO"}}, nothing},
		{checkApp, []fakeAnswer{{403, message}, {500, message}}, nothing},
		{checkBranch, []fakeAnswer{{403, message}, {502, message}}, nothing},
		{createTree, []fakeAnswer{{403, message}, {422, message}, {201, message}}, nothing},
		{createCommit, []fakeAnswer{{409, message}, {500, message}, {201, "$ECHO"}}, nothing},
		// 422 with no such branch: refused for another reason.
		{createRef, []fakeAnswer{{403, message}, {422, message}, {500, message}}, noBranch},
		{createPull, []fakeAnswer{{403, message}, {422, message}, {500, message}, {201, message}, {201, "$ECHO"}}, noPull},
	}
	for _, tt := range tests {
		for _, answer := range tt.answers {
			t.Run(fmt.Sprintf("%s %d %s", tt.request, answer.status, answer.body), func(t *testing.T) {
				f := newFakeRepo(t)
				f.answers[tt.request] = answer
				rec, logs := f.post(helloBody)
				assertAnswer(t, rec, http.StatusBadGateway, tt.want)
				f.assertNoSecret("the response", rec.Body.String())
				f.assertNoSecret("the log", logs)
				if !strings.Contains(logs, "application not created") {
					t.Error("the failure is not logged")
				}
				_, created := f.branches[helloRef]
				if created != (tt.request == createPull) {
					t.Errorf("branch created: %t", created)
				}
				if f.pulls != 0 {
					t.Error("a pull request was opened")
				}
			})
		}
	}
}

func TestCreateWhenGitHubHangs(t *testing.T) {
	f := newFakeRepo(t)
	release := make(chan struct{})
	t.Cleanup(func() { close(release) }) // before the server's Close, which waits
	f.before = func(request string) {
		if request == createTree {
			<-release
		}
	}
	app := f.app()
	app.http.Timeout = 300 * time.Millisecond
	rec, logs := postTo(app, helloBody)
	assertAnswer(t, rec, http.StatusBadGateway, `{"error":"GitHub did not accept the change. Nothing was created; try again later"}`)
	f.assertNoSecret("the log", logs)
}

func TestBrowserLeavingDoesNotStopTheRequest(t *testing.T) {
	f := newFakeRepo(t)
	ctx, cancel := context.WithCancel(context.Background())
	f.before = func(request string) {
		if request == createRef {
			cancel()
		}
	}
	h := newHandler(handlerConfig{Apps: files(nil), Web: files(nil), GitHub: f.app(), Logger: slog.New(slog.NewJSONHandler(io.Discard, nil))})
	req := httptest.NewRequestWithContext(ctx, http.MethodPost, "http://localhost/api/apps", strings.NewReader(helloBody))
	req.Header.Set("Content-Type", "application/json")
	h.ServeHTTP(httptest.NewRecorder(), req)
	if f.pulls != 1 {
		t.Errorf("%d pull requests, want 1: the branch has none", f.pulls)
	}
}
