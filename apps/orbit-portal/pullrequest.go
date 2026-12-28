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

// change is what one pull request proposes: a single commit with files, on a
// new branch.
type change struct {
	branch string
	title  string // also the commit's message
	body   string
	files  []changedFile
}

type changedFile struct {
	path    string
	content []byte
}

// commit is a commit and its tree.
type commit struct {
	sha, tree string
}

// pullRequest is the part of GitHub's pull request the portal uses.
type pullRequest struct {
	Number int    `json:"number"`
	URL    string `json:"html_url"`
}

// createError is why no pull request was opened. message, branch, url and tag
// are for the user; cause is for the log, and of GitHub's answer holds the HTTP
// status at most.
type createError struct {
	status  int
	message string
	branch  string
	url     string
	tag     string // dev's tag now, when it is not the one the user saw
	cause   error
}

func (e *createError) Error() string {
	if e.cause == nil {
		return e.message
	}
	return e.message + ": " + e.cause.Error()
}

func (e *createError) Unwrap() error { return e.cause }

// nothingCreated is the answer when GitHub fails before the branch exists.
func nothingCreated(step string, err error) error {
	return &createError{
		status:  http.StatusBadGateway,
		message: "GitHub did not accept the change. Nothing was created; try again later",
		cause:   fmt.Errorf("%s: %w", step, err),
	}
}

// openCreateAppPullRequest opens the pull request that adds app in dev: its
// two files.
func (a *githubApp) openCreateAppPullRequest(ctx context.Context, token string, app newApp) (pullRequest, error) {
	orbit, dev, err := app.manifests()
	if err != nil {
		return pullRequest{}, fmt.Errorf("write the manifests: %w", err)
	}
	// A browser that leaves must not stop between the branch and its pull
	// request.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), createTimeout)
	defer cancel()

	main, err := a.readMain(ctx, token)
	if err != nil {
		return pullRequest{}, err
	}
	dir := appDir(app.name)
	exists, err := a.exists(ctx, token, a.contentsPath(dir, main))
	if err != nil {
		return pullRequest{}, nothingCreated("look for the application on main", err)
	}
	if exists {
		return pullRequest{}, &createError{
			status:  http.StatusConflict,
			message: fmt.Sprintf("the application %s already exists", app.name),
		}
	}
	return a.openPullRequest(ctx, token, main, change{
		branch: createBranchPrefix + app.name,
		title:  fmt.Sprintf("feat(%s): add the application to dev", app.name),
		body:   app.pullRequestBody(),
		files:  []changedFile{{dir + "/orbit.yaml", orbit}, {dir + "/env/dev.yaml", dev}},
	})
}

// repoPath is the API path of the Orbit repository.
func (a *githubApp) repoPath() string {
	return "/repos/" + a.cfg.Owner + "/" + a.cfg.Repo
}

// appDir is the directory of an application whose name has been validated.
func appDir(name string) string { return "gitops/apps/" + name }

// contentsPath is the API path of a file or directory as it is in at.
func (a *githubApp) contentsPath(path string, at commit) string {
	return a.repoPath() + "/contents/" + path + "?ref=" + url.QueryEscape(at.sha)
}

// readMain returns the head of main: from the API, not from the portal's own
// copy, which can be a minute old.
func (a *githubApp) readMain(ctx context.Context, token string) (commit, error) {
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
	err := a.call(ctx, token, http.MethodGet, a.repoPath()+"/branches/main", nil, http.StatusOK, &main)
	head := commit{sha: main.Commit.SHA, tree: main.Commit.Commit.Tree.SHA}
	if err == nil && (head.sha == "" || head.tree == "") {
		err = errors.New("the response has no commit or no tree")
	}
	if err != nil {
		return commit{}, nothingCreated("read main", err)
	}
	return head, nil
}

// openPullRequest opens the pull request for c: one commit on a new branch
// from base. It only ever creates: an existing branch is reported, never moved
// or deleted, and nothing is merged (ADR-0021).
func (a *githubApp) openPullRequest(ctx context.Context, token string, base commit, c change) (pullRequest, error) {
	repo := a.repoPath()
	if taken, err := a.branchTaken(ctx, token, c.branch); err != nil {
		return pullRequest{}, nothingCreated("look for the branch", err)
	} else if taken != nil {
		return pullRequest{}, taken
	}

	// One commit with every file. Without an author, GitHub attributes it to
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
	var files []map[string]string
	for _, f := range c.files {
		files = append(files, map[string]string{"path": f.path, "mode": "100644", "type": "blob", "content": string(f.content)})
	}
	newTree, err := create("/git/trees", map[string]any{"base_tree": base.tree, "tree": files})
	if err != nil {
		return pullRequest{}, nothingCreated("create the tree", err)
	}
	newCommit, err := create("/git/commits", map[string]any{
		"message": c.title, "tree": newTree, "parents": []string{base.sha},
	})
	if err != nil {
		return pullRequest{}, nothingCreated("create the commit", err)
	}

	// Creating a reference that exists fails, so of two requests for one
	// branch GitHub lets a single one through.
	ref := map[string]string{"ref": "refs/heads/" + c.branch, "sha": newCommit}
	if err := a.call(ctx, token, http.MethodPost, repo+"/git/refs", ref, http.StatusCreated, nil); err != nil {
		if isStatus(err, http.StatusUnprocessableEntity) {
			if taken, _ := a.branchTaken(ctx, token, c.branch); taken != nil {
				return pullRequest{}, taken
			}
		}
		return pullRequest{}, &createError{
			status:  http.StatusBadGateway,
			message: fmt.Sprintf("GitHub did not confirm the branch %s, and no pull request was opened. Try again later", c.branch),
			branch:  c.branch,
			cause:   fmt.Errorf("create the branch: %w", err),
		}
	}

	var pr pullRequest
	err = a.call(ctx, token, http.MethodPost, repo+"/pulls", map[string]any{
		"title": c.title, "head": c.branch, "base": "main", "body": c.body,
	}, http.StatusCreated, &pr)
	if err == nil && (pr.Number == 0 || pr.URL == "") {
		err = errors.New("the response has no number or no URL")
	}
	if err != nil {
		return pullRequest{}, &createError{
			status: http.StatusBadGateway,
			message: fmt.Sprintf("the branch %s was created, but GitHub did not confirm its pull request. "+
				"Open it from that branch on GitHub, or delete the branch and try again", c.branch),
			branch: c.branch,
			cause:  fmt.Errorf("open the pull request: %w", err),
		}
	}
	return pr, nil
}

// branchTaken returns the answer for a branch that exists, with the link of
// its open pull request if there is one, and nil when it does not exist. The
// error means that GitHub did not say.
func (a *githubApp) branchTaken(ctx context.Context, token, branch string) (*createError, error) {
	repo := a.repoPath()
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
