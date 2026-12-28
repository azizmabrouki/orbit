package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	promoteBody   = `{"tag":"30aad4c"}`
	promoteBranch = "portal/promote/orbit-demo"
	promoteRef    = "refs/heads/" + promoteBranch

	demoDev  = "# orbit-demo in dev.\nimage:\n  tag: \"30aad4c\"\nreplicas: 1\n"
	demoProd = "# orbit-demo in prod. The image tag changes only\n# through a promotion.\nimage:\n  tag: \"4fac383\"\nreplicas: 2\nenv:\n  MESSAGE: Hello from prod\n"

	devSHA  = "30aad4c000000000000000000000000000000001"
	prodSHA = "4fac383000000000000000000000000000000001"
)

// The requests that open a promotion, in order, besides those of a creation.
const (
	readDev         = "GET " + repoPath + "/contents/gitops/apps/orbit-demo/env/dev.yaml?ref=" + mainSHA
	readProd        = "GET " + repoPath + "/contents/gitops/apps/orbit-demo/env/prod.yaml?ref=" + mainSHA
	checkDemo       = "GET " + repoPath + "/contents/gitops/apps/orbit-demo?ref=" + mainSHA
	findProdCommit  = "GET " + repoPath + "/commits/4fac383"
	findDevCommit   = "GET " + repoPath + "/commits/30aad4c"
	checkPromotion  = "GET " + repoPath + "/git/ref/heads/" + promoteBranch
	listPromotions  = "GET " + repoPath + "/pulls?head=octo%3Aportal%2Fpromote%2Forbit-demo&state=open"
	nothingPromoted = `{"error":"GitHub did not accept the change. Nothing was created; try again later"}`
)

// newPromoteRepo is a repository where orbit-demo can be promoted.
func newPromoteRepo(t *testing.T) *fakeRepo {
	f := newFakeRepo(t)
	f.files["orbit-demo/env/dev.yaml"] = demoDev
	f.files["orbit-demo/env/prod.yaml"] = demoProd
	f.commits["30aad4c"], f.commits["4fac383"] = devSHA, prodSHA
	return f
}

func liveStatus(statuses map[string]envStatus, err error) statusFunc {
	return func(context.Context) (map[string]envStatus, error) { return statuses, err }
}

// promote sends body to POST /api/apps/{name}/promote and returns the answer
// and the logs. name is sent as it is.
func promote(github *githubApp, live statusFunc, name, body string) (*httptest.ResponseRecorder, string) {
	var logs bytes.Buffer
	h := newHandler(handlerConfig{Apps: files(nil), Web: files(nil), GitHub: github, Status: live,
		Logger: slog.New(slog.NewJSONHandler(&logs, nil))})
	req := httptest.NewRequest(http.MethodPost, "http://localhost/api/apps/"+name+"/promote", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec, logs.String()
}

// assertNothingCreated checks that GitHub was asked only to read.
func (f *fakeRepo) assertNothingCreated() {
	f.t.Helper()
	for _, request := range f.requests {
		if !strings.HasPrefix(request, "GET ") {
			f.t.Errorf("request %s", request)
		}
	}
}

func TestPromote(t *testing.T) {
	f := newPromoteRepo(t)
	rec, logs := promote(f.app(), liveStatus(map[string]envStatus{
		"orbit-demo-dev":  {Sync: "Synced", Health: "Degraded"},
		"orbit-demo-prod": {Sync: "OutOfSync", Health: "Healthy"},
	}, nil), "orbit-demo", promoteBody)

	assertAnswer(t, rec, http.StatusCreated, `{"number":7,"url":"`+helloPR+`"}`)
	want := []string{readMain, readDev, readProd, findProdCommit, findDevCommit,
		checkPromotion, createTree, createCommit, createRef, createPull}
	if !reflect.DeepEqual(f.requests, want) {
		t.Errorf("requests\n%s\nwant\n%s", strings.Join(f.requests, "\n"), strings.Join(want, "\n"))
	}

	const title = "chore(orbit-demo): promote 30aad4c to prod"
	pull := f.bodies[createPull]
	description, _ := pull["body"].(string)
	delete(pull, "body")
	for request, want := range map[string]map[string]any{
		createTree: {"base_tree": mainTree, "tree": []any{map[string]any{
			"path": "gitops/apps/orbit-demo/env/prod.yaml", "mode": "100644", "type": "blob",
			"content": strings.Replace(demoProd, "4fac383", "30aad4c", 1),
		}}},
		createCommit: {"message": title, "tree": "tree-1", "parents": []any{mainSHA}},
		createRef:    {"ref": promoteRef, "sha": "commit-1"},
		createPull:   {"title": title, "head": promoteBranch, "base": "main"},
	} {
		if got := f.bodies[request]; !reflect.DeepEqual(got, want) {
			t.Errorf("%s: body\n%v\nwant\n%v", request, got, want)
		}
	}
	for _, want := range []string{
		"Promotes `orbit-demo` to prod", "| Now | `4fac383` |", "| After merging | `30aad4c` |",
		"https://github.com/octo/orbit/compare/4fac383...30aad4c",
		"when this was opened: `Synced`, `Degraded`.", "revert this pull request", "never merges",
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

func TestPromoteWithoutLiveStatus(t *testing.T) {
	for name, live := range map[string]statusFunc{
		"not in a cluster":   nil,
		"cannot be read":     liveStatus(nil, errors.New("list Applications: 403 Forbidden")),
		"no Application":     liveStatus(map[string]envStatus{"orbit-demo-prod": {Sync: "Synced", Health: "Healthy"}}, nil),
		"no status yet":      liveStatus(map[string]envStatus{"orbit-demo-dev": {}}, nil),
		"no health reported": liveStatus(map[string]envStatus{"orbit-demo-dev": {Sync: "Synced"}}, nil),
	} {
		t.Run(name, func(t *testing.T) {
			f := newPromoteRepo(t)
			rec, _ := promote(f.app(), live, "orbit-demo", promoteBody)
			if rec.Code != http.StatusCreated {
				t.Errorf("status %d, want 201: %s", rec.Code, rec.Body)
			}
			if body, _ := f.bodies[createPull]["body"].(string); !strings.Contains(body, "when this was opened: unknown.") {
				t.Errorf("the pull request's body does not say unknown:\n%s", body)
			}
		})
	}
}

func TestPromoteLinksOnlyCommits(t *testing.T) {
	for name, setup := range map[string]func(*fakeRepo){
		"prod's tag is no commit": func(f *fakeRepo) { delete(f.commits, "4fac383") },
		"dev's tag is no commit":  func(f *fakeRepo) { delete(f.commits, "30aad4c") },
		"a branch with that name": func(f *fakeRepo) { f.commits["30aad4c"] = mainSHA },
		"GitHub does not say":     func(f *fakeRepo) { f.answers[findProdCommit] = fakeAnswer{500, "$ECHO"} },
	} {
		t.Run(name, func(t *testing.T) {
			f := newPromoteRepo(t)
			setup(f)
			rec, _ := promote(f.app(), nil, "orbit-demo", promoteBody)
			if rec.Code != http.StatusCreated {
				t.Errorf("status %d, want 201: %s", rec.Code, rec.Body)
			}
			if body, _ := f.bodies[createPull]["body"].(string); strings.Contains(body, "/compare/") || !strings.Contains(body, "did not find both tags") {
				t.Errorf("the pull request's body:\n%s", body)
			}
		})
	}
}

func TestPromoteRefusals(t *testing.T) {
	const (
		dev, prod = "orbit-demo/env/dev.yaml", "orbit-demo/env/prod.yaml"
		noEnv     = ". The portal does not create an environment: add it in a pull request"
		open      = `{"branch":"portal/promote/orbit-demo","error":"a pull request for this application is already open","url":"` + helloPR + `"}`
		noPull    = `{"branch":"portal/promote/orbit-demo","error":"the branch portal/promote/orbit-demo already exists, without an open pull request the portal can see"}`
		otherSHA  = "cccc000000000000000000000000000000000001"
	)
	odd := func(file string) string {
		return `{"error":"gitops/apps/` + file + ` is not as the portal expects. Nothing was created: promote in a hand-written pull request"}`
	}
	tests := []struct {
		name   string
		setup  func(*fakeRepo)
		status int
		want   string
	}{
		{"no application", func(f *fakeRepo) { f.onMain, f.files = nil, nil }, 404,
			`{"error":"the application orbit-demo does not exist"}`},
		{"no prod", func(f *fakeRepo) { delete(f.files, prod) }, 409,
			`{"error":"the application orbit-demo has no gitops/apps/orbit-demo/env/prod.yaml` + noEnv + `"}`},
		{"no dev", func(f *fakeRepo) { delete(f.files, dev) }, 409,
			`{"error":"the application orbit-demo has no gitops/apps/orbit-demo/env/dev.yaml` + noEnv + `"}`},
		{"no environment", func(f *fakeRepo) { f.files = nil }, 409,
			`{"error":"the application orbit-demo has no gitops/apps/orbit-demo/env/dev.yaml and no gitops/apps/orbit-demo/env/prod.yaml` + noEnv + `"}`},
		{"dev moved on", func(f *fakeRepo) { f.files[dev] = "image:\n  tag: \"abcdef1\"\n" }, 409,
			`{"error":"dev now has the tag abcdef1, no longer 30aad4c","tag":"abcdef1"}`},
		{"prod has it", func(f *fakeRepo) { f.files[prod] = "image:\n  tag: 30aad4c\n" }, 409,
			`{"error":"prod already has the tag 30aad4c"}`},

		{"dev is not YAML", func(f *fakeRepo) { f.files[dev] = "image: [" }, 409, odd(dev)},
		{"dev is empty", func(f *fakeRepo) { f.files[dev] = "" }, 409, odd(dev)},
		{"dev without a tag", func(f *fakeRepo) { f.files[dev] = "replicas: 1\n" }, 409, odd(dev)},
		{"dev with two tags", func(f *fakeRepo) { f.files[dev] = "image:\n  tag: 30aad4c\n  tag: abcdef1\n" }, 409, odd(dev)},
		{"prod is a list", func(f *fakeRepo) { f.files[prod] = "- image\n" }, 409, odd(prod)},
		{"prod's tag is no SHA", func(f *fakeRepo) { f.files[prod] = "image:\n  tag: \"latest` @octo\"\n" }, 409, odd(prod)},
		{"prod's tag has an anchor", func(f *fakeRepo) { f.files[prod] = "image:\n  tag: &t \"4fac383\"\nenv:\n  TAG: *t\n" }, 409, odd(prod)},
		{"prod is a symbolic link", func(f *fakeRepo) { f.answers[readProd] = fakeAnswer{200, `{"type":"symlink","target":"dev.yaml"}`} }, 409, odd(prod)},
		{"prod is too large", func(f *fakeRepo) {
			f.answers[readProd] = fakeAnswer{200, `{"type":"file","encoding":"none","content":""}`}
		}, 409, odd(prod)},
		{"prod is not base64", func(f *fakeRepo) {
			f.answers[readProd] = fakeAnswer{200, `{"type":"file","encoding":"base64","content":"$ECHO"}`}
		}, 409, odd(prod)},

		{"open promotion", func(f *fakeRepo) { f.branches[promoteRef], f.pulls = otherSHA, 1 }, 409, open},
		{"branch without a pull request", func(f *fakeRepo) { f.branches[promoteRef] = otherSHA }, 409, noPull},
		{"pull requests cannot be read", func(f *fakeRepo) {
			f.branches[promoteRef] = otherSHA
			f.answers[listPromotions] = fakeAnswer{500, "$ECHO"}
		}, 409, noPull},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newPromoteRepo(t)
			tt.setup(f)
			rec, logs := promote(f.app(), nil, "orbit-demo", promoteBody)
			assertAnswer(t, rec, tt.status, tt.want)
			f.assertNothingCreated()
			if sha, ok := f.branches[promoteRef]; ok && sha != otherSHA {
				t.Errorf("the existing branch was moved to %s", sha)
			}
			if !strings.Contains(logs, "application not promoted") {
				t.Error("the refusal is not logged")
			}
			f.assertNoSecret("the response", rec.Body.String())
			f.assertNoSecret("the log", logs)
		})
	}
}

func TestReplaceImageTag(t *testing.T) {
	const rest = "replicas: 2 # two\n\n\nenv: {A: \"1\",   B: 'tag: 4fac383'}\n"
	tests := []struct {
		name, before string
		after        string // empty when the file must be refused
	}{
		{"quoted", "image:\n  tag: \"4fac383\"\n", "image:\n  tag: \"30aad4c\"\n"},
		{"single quotes", "image:\n  tag: '4fac383'\n", "image:\n  tag: \"30aad4c\"\n"},
		{"unquoted", "image:\n  tag: 4fac383\n", "image:\n  tag: \"30aad4c\"\n"},
		{"looks like an integer", "image:\n  tag: 1234567\n", "image:\n  tag: \"30aad4c\"\n"},
		{"looks like a float", "image:\n  tag: 1234e56\n", "image:\n  tag: \"30aad4c\"\n"},
		{"no final newline", "replicas: 2\nimage:\n  tag: 4fac383", "replicas: 2\nimage:\n  tag: \"30aad4c\""},
		{"comments and other keys", "# tag: 4fac383\nimage: # the image\n    # copied from dev\n    tag:   \"4fac383\"   # tag\n" + rest,
			"# tag: 4fac383\nimage: # the image\n    # copied from dev\n    tag:   \"30aad4c\"   # tag\n" + rest},
		{"another tag first", "sidecar:\n  tag: \"4fac383\"\nimage:\n  tag: \"4fac383\"\n", "sidecar:\n  tag: \"4fac383\"\nimage:\n  tag: \"30aad4c\"\n"},
		{"on one line, after an accent", "image: {\"é\": 1, tag: 4fac383, x: 2}\n", "image: {\"é\": 1, tag: \"30aad4c\", x: 2}\n"},
		{"Windows line ends", "image:\r\n  tag: \"4fac383\"\r\nreplicas: 2\r\n", "image:\r\n  tag: \"30aad4c\"\r\nreplicas: 2\r\n"},
		{"byte order mark", "\ufeffimage:\n  tag: \"4fac383\"\n", "\ufeffimage:\n  tag: \"30aad4c\"\n"},

		{"anchor", "image:\n  tag: &t 4fac383\nenv:\n  TAG: *t\n", ""},
		{"image used twice", "image: &i\n  tag: 4fac383\nother: *i\n", ""},
		{"YAML tag", "image:\n  tag: !!str 4fac383\n", ""},
		{"block text", "image:\n  tag: |-\n    4fac383\n", ""},
		{"not UTF-8", "# \xff\nimage:\n  tag: 4fac383\n", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tag, err := imageTag([]byte(tt.before))
			var got []byte
			if err == nil {
				got, err = replaceImageTag([]byte(tt.before), tag, "30aad4c")
			}
			if (err != nil) != (tt.after == "") || string(got) != tt.after {
				t.Errorf("got\n%q, error %v\nwant\n%q", got, err, tt.after)
			}
		})
	}

	// The new tag is quoted, so that YAML never reads a number.
	before := []byte("image:\n  tag: 4fac383\n")
	tag, err := imageTag(before)
	if err != nil {
		t.Fatal(err)
	}
	got, err := replaceImageTag(before, tag, "1234567")
	if want := "image:\n  tag: \"1234567\"\n"; err != nil || string(got) != want {
		t.Errorf("got %q, error %v, want %q", got, err, want)
	}
}

func TestPromoteRequestErrors(t *testing.T) {
	const (
		notObject = `{"error":"the body must be one JSON object with only tag"}`
		wrongName = `{"error":"some fields are not valid","fields":{"name":"must be lowercase letters, digits and '-', starting with a letter and not ending with '-', at most 40 characters"}}`
		wrongTag  = `{"error":"some fields are not valid","fields":{"tag":"must be a Git commit SHA: 7 to 40 lowercase hexadecimal characters"}}`
	)
	tests := []struct {
		name, app, body string
		status          int
		want            string
	}{
		{"name in capitals", "Orbit", promoteBody, 400, wrongName},
		{"name is a path", "..%2F..%2F.github", promoteBody, 400, wrongName},
		{"name with a query", "orbit-demo%3Fref=x", promoteBody, 400, wrongName},
		{"name with a line break", "orbit-demo%0A", promoteBody, 400, wrongName},
		{"name too long", strings.Repeat("a", 41), promoteBody, 400, wrongName},
		{"no tag", "orbit-demo", `{}`, 400, `{"error":"some fields are not valid","fields":{"tag":"is required"}}`},
		{"tag latest", "orbit-demo", `{"tag":"latest"}`, 400, wrongTag},
		{"tag is a number", "orbit-demo", `{"tag":1234567}`, 400, `{"error":"some fields are not valid","fields":{"tag":"must be text"}}`},
		{"another field", "orbit-demo", `{"tag":"30aad4c","env":"prod"}`, 400, notObject},
		{"empty", "orbit-demo", "", 400, notObject},
		{"two objects", "orbit-demo", promoteBody + promoteBody, 400, notObject},
		{"too large", "orbit-demo", promoteBody + strings.Repeat(" ", maxRequestLen), 413, `{"error":"the body is too large"}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newPromoteRepo(t)
			rec, _ := promote(f.app(), nil, tt.app, tt.body)
			assertAnswer(t, rec, tt.status, tt.want)
			if n := f.callCount(); n != 0 {
				t.Errorf("%d requests to GitHub", n)
			}
		})
	}
}

func TestPromoteIsGuarded(t *testing.T) {
	for name, tt := range map[string]struct {
		host, site, contentType string
		want                    int
	}{
		"rebound name":   {"attacker.example", "same-origin", "application/json", http.StatusMisdirectedRequest},
		"another origin": {"localhost", "cross-site", "application/json", http.StatusForbidden},
		"a form":         {"localhost", "same-origin", "text/plain", http.StatusUnsupportedMediaType},
	} {
		t.Run(name, func(t *testing.T) {
			f := newPromoteRepo(t)
			h := newHandler(handlerConfig{Apps: files(nil), Web: files(nil), GitHub: f.app(), Logger: slog.New(slog.DiscardHandler)})
			req := httptest.NewRequest(http.MethodPost, "http://"+tt.host+"/api/apps/orbit-demo/promote", strings.NewReader(promoteBody))
			req.Header.Set("Content-Type", tt.contentType)
			req.Header.Set("Sec-Fetch-Site", tt.site)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != tt.want || f.callCount() != 0 {
				t.Errorf("status %d and %d requests to GitHub, want %d and none", rec.Code, f.callCount(), tt.want)
			}
		})
	}
}

func TestPromoteNeedsSelfService(t *testing.T) {
	rec, _ := promote(nil, nil, "orbit-demo", promoteBody)
	assertAnswer(t, rec, http.StatusServiceUnavailable, `{"error":"self-service is not configured","status":"not configured"}`)

	f := newPromoteRepo(t)
	f.override = func(w http.ResponseWriter, r *http.Request) bool {
		w.WriteHeader(http.StatusForbidden)
		fmt.Fprintf(w, `{"message":%q}`, r.Header.Get("Authorization"))
		return true
	}
	rec, logs := promote(f.app(), nil, "orbit-demo", promoteBody)
	assertAnswer(t, rec, http.StatusServiceUnavailable,
		`{"error":"self-service is unavailable: GitHub gave the portal no access","status":"unavailable"}`)
	f.assertNoSecret("the response", rec.Body.String())
	f.assertNoSecret("the log", logs)
}

func TestPromoteFailures(t *testing.T) {
	const (
		noDev    = `{"error":"GitHub did not return gitops/apps/orbit-demo/env/dev.yaml. Nothing was created; try again later"}`
		noProd   = `{"error":"GitHub did not return gitops/apps/orbit-demo/env/prod.yaml. Nothing was created; try again later"}`
		noBranch = `{"branch":"portal/promote/orbit-demo","error":"GitHub did not confirm the branch portal/promote/orbit-demo, and no pull request was opened. Try again later"}`
		noPull   = `{"branch":"portal/promote/orbit-demo","error":"the branch portal/promote/orbit-demo was created, but GitHub did not confirm its pull request. Open it from that branch on GitHub, or delete the branch and try again"}`
		message  = `{"message":"$ECHO"}`
	)
	tests := []struct {
		request string
		answers []fakeAnswer
		want    string
	}{
		{readMain, []fakeAnswer{{404, message}, {200, message}, {200, "$ECHO"}}, nothingPromoted},
		{readDev, []fakeAnswer{{403, message}, {500, message}, {200, "$ECHO"}}, noDev},
		{readProd, []fakeAnswer{{403, message}, {500, message}, {200, "$ECHO"}}, noProd},
		{checkPromotion, []fakeAnswer{{403, message}, {502, message}}, nothingPromoted},
		{createTree, []fakeAnswer{{403, message}, {422, message}, {201, message}}, nothingPromoted},
		{createCommit, []fakeAnswer{{409, message}, {500, message}, {201, "$ECHO"}}, nothingPromoted},
		{createRef, []fakeAnswer{{403, message}, {422, message}, {500, message}}, noBranch},
		{createPull, []fakeAnswer{{403, message}, {422, message}, {500, message}, {201, message}, {201, "$ECHO"}}, noPull},
	}
	for _, tt := range tests {
		for _, answer := range tt.answers {
			t.Run(fmt.Sprintf("%s %d %s", tt.request, answer.status, answer.body), func(t *testing.T) {
				f := newPromoteRepo(t)
				f.answers[tt.request] = answer
				rec, logs := promote(f.app(), nil, "orbit-demo", promoteBody)
				assertAnswer(t, rec, http.StatusBadGateway, tt.want)
				f.assertNoSecret("the response", rec.Body.String())
				f.assertNoSecret("the log", logs)
				if !strings.Contains(logs, "application not promoted") {
					t.Error("the failure is not logged")
				}
				if _, created := f.branches[promoteRef]; created != (tt.request == createPull) {
					t.Errorf("branch created: %t", created)
				}
				if f.pulls != 0 {
					t.Error("a pull request was opened")
				}
			})
		}
	}

	t.Run("the application cannot be looked up", func(t *testing.T) {
		f := newPromoteRepo(t)
		delete(f.files, "orbit-demo/env/prod.yaml")
		f.answers[checkDemo] = fakeAnswer{500, message}
		rec, _ := promote(f.app(), nil, "orbit-demo", promoteBody)
		assertAnswer(t, rec, http.StatusBadGateway, nothingPromoted)
		f.assertNothingCreated()
	})
}

func TestTwoPromotionsAtOnce(t *testing.T) {
	f := newPromoteRepo(t)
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
			rec, _ := promote(app, nil, "orbit-demo", promoteBody)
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

func TestBrowserLeavingDoesNotStopThePromotion(t *testing.T) {
	f := newPromoteRepo(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	f.before = func(request string) {
		if request == createRef {
			cancel()
		}
	}
	h := newHandler(handlerConfig{Apps: files(nil), Web: files(nil), GitHub: f.app(), Logger: slog.New(slog.DiscardHandler)})
	req := httptest.NewRequestWithContext(ctx, http.MethodPost, "http://localhost/api/apps/orbit-demo/promote", strings.NewReader(promoteBody))
	req.Header.Set("Content-Type", "application/json")
	h.ServeHTTP(httptest.NewRecorder(), req)
	if f.pulls != 1 {
		t.Errorf("%d pull requests, want 1: the branch has none", f.pulls)
	}
}
