package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// createTimeout bounds all the requests that open one pull request. With
// githubTokenTimeout before it, it stays below the server's WriteTimeout.
const createTimeout = 15 * time.Second

// createBranchPrefix, followed by the application's name, is the branch a
// create request uses: one per name, so GitHub itself refuses a second one.
const createBranchPrefix = "portal/create-app/"

// pullRequest is the part of GitHub's pull request the portal uses.
type pullRequest struct {
	Number int    `json:"number"`
	URL    string `json:"html_url"`
}

// createError is why no pull request was opened. message, branch and url are
// for the user; cause is for the log, and holds an HTTP status at most.
type createError struct {
	status  int
	message string
	branch  string
	url     string
	cause   error
}

func (e *createError) Error() string {
	if e.cause == nil {
		return e.message
	}
	return e.message + ": " + e.cause.Error()
}

func (e *createError) Unwrap() error { return e.cause }

// openCreateAppPullRequest opens the pull request that adds app in dev: one
// commit with its two files, on a new branch from the current main. It only
// ever creates: an existing branch is reported, never moved or deleted, and
// nothing is merged (ADR-0021).
func (a *githubApp) openCreateAppPullRequest(ctx context.Context, token string, app newApp) (pullRequest, error) {
	orbit, dev, err := app.manifests()
	if err != nil {
		return pullRequest{}, fmt.Errorf("write the manifests: %w", err)
	}
	// A browser that leaves must not stop between the branch and its pull
	// request.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), createTimeout)
	defer cancel()

	repo := "/repos/" + a.cfg.Owner + "/" + a.cfg.Repo
	branch := createBranchPrefix + app.name
	dir := "gitops/apps/" + app.name
	nothingCreated := func(step string, err error) error {
		return &createError{
			status:  http.StatusBadGateway,
			message: "GitHub did not accept the change. Nothing was created; try again later",
			cause:   fmt.Errorf("%s: %w", step, err),
		}
	}

	// From the API, not from the portal's own copy, which can be a minute
	// old.
	var main struct {
		Commit struct {
			SHA    string `json:"sha"`
			Commit struct {
				Tree struct {
					SHA string `json:"sha"`
				} `json:"tree"`
			} `json:"commit"`
		} `json:"commit"`
	}
	if err := a.call(ctx, token, http.MethodGet, repo+"/branches/main", nil, http.StatusOK, &main); err != nil {
		return pullRequest{}, nothingCreated("read main", err)
	}
	head, tree := main.Commit.SHA, main.Commit.Commit.Tree.SHA
	if head == "" || tree == "" {
		return pullRequest{}, nothingCreated("read main", errors.New("the response has no commit or no tree"))
	}

	exists, err := a.exists(ctx, token, repo+"/contents/"+dir+"?ref="+url.QueryEscape(head))
	if err != nil {
		return pullRequest{}, nothingCreated("look for the application on main", err)
	}
	if exists {
		return pullRequest{}, &createError{
			status:  http.StatusConflict,
			message: fmt.Sprintf("the application %s already exists", app.name),
		}
	}
	if taken, err := a.branchTaken(ctx, token, branch); err != nil {
		return pullRequest{}, nothingCreated("look for the branch", err)
	} else if taken != nil {
		return pullRequest{}, taken
	}

	// One commit with both files. Without an author, GitHub attributes it to
	// the app and signs it.
	type object struct {
		SHA string `json:"sha"`
	}
	create := func(path string, in any) (string, error) {
		var out object
		if err := a.call(ctx, token, http.MethodPost, repo+path, in, http.StatusCreated, &out); err != nil {
			return "", err
		}
		if out.SHA == "" {
			return "", errors.New("the response has no sha")
		}
		return out.SHA, nil
	}
	file := func(path string, content []byte) map[string]string {
		return map[string]string{"path": path, "mode": "100644", "type": "blob", "content": string(content)}
	}
	newTree, err := create("/git/trees", map[string]any{
		"base_tree": tree,
		"tree":      []any{file(dir+"/orbit.yaml", orbit), file(dir+"/env/dev.yaml", dev)},
	})
	if err != nil {
		return pullRequest{}, nothingCreated("create the tree", err)
	}
	title := fmt.Sprintf("feat(%s): add the application to dev", app.name)
	commit, err := create("/git/commits", map[string]any{
		"message": title, "tree": newTree, "parents": []string{head},
	})
	if err != nil {
		return pullRequest{}, nothingCreated("create the commit", err)
	}

	// Creating a reference that exists fails, so of two requests for one name
	// GitHub lets a single one through.
	ref := map[string]string{"ref": "refs/heads/" + branch, "sha": commit}
	if err := a.call(ctx, token, http.MethodPost, repo+"/git/refs", ref, http.StatusCreated, nil); err != nil {
		if isStatus(err, http.StatusUnprocessableEntity) {
			if taken, _ := a.branchTaken(ctx, token, branch); taken != nil {
				return pullRequest{}, taken
			}
		}
		return pullRequest{}, &createError{
			status:  http.StatusBadGateway,
			message: fmt.Sprintf("GitHub did not confirm the branch %s, and no pull request was opened. Try again later", branch),
			branch:  branch,
			cause:   fmt.Errorf("create the branch: %w", err),
		}
	}

	var pr pullRequest
	err = a.call(ctx, token, http.MethodPost, repo+"/pulls", map[string]any{
		"title": title, "head": branch, "base": "main", "body": app.pullRequestBody(),
	}, http.StatusCreated, &pr)
	if err == nil && (pr.Number == 0 || pr.URL == "") {
		err = errors.New("the response has no number or no URL")
	}
	if err != nil {
		return pullRequest{}, &createError{
			status: http.StatusBadGateway,
			message: fmt.Sprintf("the branch %s was created, but GitHub did not confirm its pull request. "+
				"Open it from that branch on GitHub, or delete the branch and try again", branch),
			branch: branch,
			cause:  fmt.Errorf("open the pull request: %w", err),
		}
	}
	return pr, nil
}

// branchTaken returns the answer for a branch that exists, with the link of
// its open pull request if there is one, and nil when it does not exist. The
// error means that GitHub did not say.
func (a *githubApp) branchTaken(ctx context.Context, token, branch string) (*createError, error) {
	repo := "/repos/" + a.cfg.Owner + "/" + a.cfg.Repo
	exists, err := a.exists(ctx, token, repo+"/git/ref/heads/"+branch)
	if err != nil || !exists {
		return nil, err
	}
	taken := &createError{
		status:  http.StatusConflict,
		message: fmt.Sprintf("the branch %s already exists, without an open pull request the portal can see", branch),
		branch:  branch,
	}
	var open []pullRequest
	query := url.Values{"state": {"open"}, "head": {a.cfg.Owner + ":" + branch}}
	if err := a.call(ctx, token, http.MethodGet, repo+"/pulls?"+query.Encode(), nil, http.StatusOK, &open); err != nil {
		// The branch is reason enough to refuse; only its link is missing.
		taken.cause = fmt.Errorf("look for the pull request: %w", err)
	} else if len(open) > 0 {
		taken.message = "a pull request for this application is already open"
		taken.url = open[0].URL
	}
	return taken, nil
}

// exists reports whether GitHub has something at path: 404 is the only answer
// that means no.
func (a *githubApp) exists(ctx context.Context, token, path string) (bool, error) {
	err := a.call(ctx, token, http.MethodGet, path, nil, http.StatusOK, nil)
	if isStatus(err, http.StatusNotFound) {
		return false, nil
	}
	return err == nil, err
}

// pullRequestBody lists the values for the reviewer and what the portal did
// not check. Every value matches a pattern that has no Markdown in it.
func (a newApp) pullRequestBody() string {
	route := "no"
	if a.route {
		route = "yes"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Adds the application `%s` to dev.\n\n", a.name)
	b.WriteString("| Value | Requested |\n|---|---|\n")
	for _, row := range [][2]string{
		{"Name", a.name},
		{"Team", a.team},
		{"Image", a.image},
		{"Tag", a.tag},
		{"Port", fmt.Sprint(a.port)},
		{"Size", a.size},
		{"Route through the Gateway", route},
	} {
		fmt.Fprintf(&b, "| %s | `%s` |\n", row[0], row[1])
	}
	b.WriteString(`
Values equal to the Golden Path chart's defaults are left out of the files.

Opened by the Orbit portal from its create form (ADR-0021). The portal never merges: a person reviews and merges this pull request, and Argo CD then deploys the application to dev.

**Not checked by the portal:**

- that the image and its tag exist, and that the image is public: the cluster pulls it without credentials;
- that the image meets the Golden Path contract, for example ` + "`/healthz`, `/readyz` and the `PORT` variable" + `.
`)
	return b.String()
}
