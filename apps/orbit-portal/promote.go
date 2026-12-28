package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"reflect"
	"strings"
	"unicode/utf8"

	"go.yaml.in/yaml/v4"
)

// promoteBranchPrefix, followed by the application's name, is the branch of its
// promotion: one per application, so one promotion is open at a time.
const promoteBranchPrefix = "portal/promote/"

// handlePromote serves POST /api/apps/{name}/promote: it opens the pull request
// that copies dev's image tag to prod (ADR-0004). A nil github means
// self-service is not configured, a nil live that dev's status is unknown.
func handlePromote(github *githubApp, live statusFunc, logger *slog.Logger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if github == nil {
			writeNotConfigured(w)
			return
		}
		// The dev tag the user saw, so that nobody promotes another one.
		var req struct {
			Tag string `json:"tag"`
		}
		wrongType, status, message := readRequest(w, r, &req, "tag")
		if status != 0 {
			writeJSON(w, status, map[string]string{"error": message})
			return
		}
		name := r.PathValue("name")
		fields := map[string]string{}
		if !namePattern.MatchString(name) || len(name) > maxNameLength {
			fields["name"] = fmt.Sprintf(nameRule, maxNameLength)
		}
		switch {
		case wrongType != "":
			fields[wrongType] = "must be text"
		case req.Tag == "":
			fields["tag"] = "is required"
		case !tagPattern.MatchString(req.Tag):
			fields["tag"] = tagRule
		}
		if len(fields) > 0 {
			writeInvalidFields(w, fields)
			return
		}

		token, ok := selfServiceToken(w, r, github, logger)
		if !ok {
			return
		}
		pr, err := github.openPromotePullRequest(r.Context(), token, name, req.Tag, func(ctx context.Context) envStatus {
			if live == nil {
				return envStatus{}
			}
			statuses, err := live(ctx)
			if err != nil {
				// The error never holds the token (status.go).
				logger.Warn("live status unavailable", "error", err.Error())
			}
			return statuses[name+"-dev"]
		})
		writePullRequest(w, logger, name, pr, err, "application not promoted")
	}
}

// openPromotePullRequest opens the pull request that copies the image tag of
// the application name from env/dev.yaml to env/prod.yaml, if dev still has
// the tag seen. Both files are read at one commit, which is also the base of
// the change. devStatus is asked once nothing speaks against the promotion.
func (a *githubApp) openPromotePullRequest(ctx context.Context, token, name, seen string, devStatus func(context.Context) envStatus) (pullRequest, error) {
	// As for creating: a browser that leaves must not stop it halfway.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), createTimeout)
	defer cancel()

	main, err := a.readMain(ctx, token)
	if err != nil {
		return pullRequest{}, err
	}
	devPath, prodPath := appDir(name)+"/env/dev.yaml", appDir(name)+"/env/prod.yaml"
	dev, err := a.readFile(ctx, token, devPath, main)
	if err != nil {
		return pullRequest{}, err
	}
	prod, err := a.readFile(ctx, token, prodPath, main)
	if err != nil {
		return pullRequest{}, err
	}
	var missing []string
	if dev == nil {
		missing = append(missing, devPath)
	}
	if prod == nil {
		missing = append(missing, prodPath)
	}
	if len(missing) > 0 {
		exists, err := a.exists(ctx, token, a.contentsPath(appDir(name), main))
		if err != nil {
			return pullRequest{}, nothingCreated("look for the application on main", err)
		}
		if !exists {
			return pullRequest{}, &createError{
				status:  http.StatusNotFound,
				message: fmt.Sprintf("the application %s does not exist", name),
			}
		}
		return pullRequest{}, &createError{
			status: http.StatusConflict,
			message: fmt.Sprintf("the application %s has no %s. The portal does not create an environment: add it in a pull request",
				name, strings.Join(missing, " and no ")),
		}
	}

	devTag, err := imageTag(dev)
	if err != nil {
		return pullRequest{}, unexpectedFile(devPath, err)
	}
	prodTag, err := imageTag(prod)
	if err != nil {
		return pullRequest{}, unexpectedFile(prodPath, err)
	}
	if devTag.Value != seen {
		return pullRequest{}, &createError{
			status:  http.StatusConflict,
			message: fmt.Sprintf("dev now has the tag %s, no longer %s", devTag.Value, seen),
			tag:     devTag.Value,
		}
	}
	if prodTag.Value == devTag.Value {
		return pullRequest{}, &createError{
			status:  http.StatusConflict,
			message: fmt.Sprintf("prod already has the tag %s", prodTag.Value),
		}
	}
	promoted, err := replaceImageTag(prod, prodTag, devTag.Value)
	if err != nil {
		return pullRequest{}, unexpectedFile(prodPath, err)
	}

	p := promotion{name: name, from: prodTag.Value, to: devTag.Value, dev: devStatus(ctx)}
	if a.isCommit(ctx, token, p.from) && a.isCommit(ctx, token, p.to) {
		p.compareURL = fmt.Sprintf("https://github.com/%s/%s/compare/%s...%s", a.cfg.Owner, a.cfg.Repo, p.from, p.to)
	}
	return a.openPullRequest(ctx, token, main, change{
		branch: promoteBranchPrefix + name,
		title:  fmt.Sprintf("chore(%s): promote %s to prod", name, p.to),
		body:   p.pullRequestBody(),
		files:  []changedFile{{prodPath, promoted}},
	})
}

// readFile returns the file at path in at, or nil when there is none.
func (a *githubApp) readFile(ctx context.Context, token, path string, at commit) ([]byte, error) {
	var file struct {
		Type     string `json:"type"`
		Encoding string `json:"encoding"`
		Content  string `json:"content"`
	}
	err := a.call(ctx, token, http.MethodGet, a.contentsPath(path, at), nil, http.StatusOK, &file)
	if isStatus(err, http.StatusNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, &createError{
			status:  http.StatusBadGateway,
			message: fmt.Sprintf("GitHub did not return %s. Nothing was created; try again later", path),
			cause:   err,
		}
	}
	// GitHub leaves out the content of a large file.
	if file.Type != "file" || file.Encoding != "base64" {
		return nil, unexpectedFile(path, errors.New("not a file, or too large"))
	}
	content, err := base64.StdEncoding.DecodeString(file.Content) // ignores line breaks
	if err != nil {
		return nil, unexpectedFile(path, errors.New("the content is not base64"))
	}
	return append([]byte{}, content...), nil // not nil when empty
}

// isCommit reports whether tag is the SHA of a commit of the repository. Not
// knowing is no: it only decides whether the pull request has a link.
func (a *githubApp) isCommit(ctx context.Context, token, tag string) bool {
	var found struct {
		SHA string `json:"sha"`
	}
	err := a.call(ctx, token, http.MethodGet, a.repoPath()+"/commits/"+tag, nil, http.StatusOK, &found)
	// GitHub also finds a branch or a Git tag of that name.
	return err == nil && strings.HasPrefix(found.SHA, tag)
}

// unexpectedFile is the answer for a file on main that the portal does not
// understand, and so does not change.
func unexpectedFile(path string, err error) error {
	return &createError{
		status:  http.StatusConflict,
		message: fmt.Sprintf("%s is not as the portal expects. Nothing was created: promote in a hand-written pull request", path),
		cause:   err,
	}
}

// imageTag returns the node of image.tag in an environment file. Its Value is
// the tag as written, even where YAML reads a number.
func imageTag(content []byte) (*yaml.Node, error) {
	var values map[string]any // finds what a node does not, such as a key twice
	if err := yaml.Load(content, &values); err != nil {
		return nil, err
	}
	var doc yaml.Node
	if err := yaml.Load(content, &doc); err != nil {
		return nil, err
	}
	if doc.Kind != yaml.DocumentNode || len(doc.Content) != 1 {
		return nil, errors.New("not one YAML document")
	}
	tag := mapValue(mapValue(doc.Content[0], "image"), "tag")
	if tag == nil || tag.Kind != yaml.ScalarNode {
		return nil, errors.New("image.tag is missing")
	}
	if !tagPattern.MatchString(tag.Value) {
		return nil, errors.New("image.tag is not a Git commit SHA")
	}
	return tag, nil
}

// mapValue returns the value of key in the mapping n, or nil.
func mapValue(n *yaml.Node, key string) *yaml.Node {
	if n == nil || n.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		if n.Content[i].Value == key {
			return n.Content[i+1]
		}
	}
	return nil
}

// replaceImageTag returns content with newTag, quoted, in place of the scalar
// tag, which imageTag found in it. Every other byte stays: writing the parsed
// file back would lose its layout.
func replaceImageTag(content []byte, tag *yaml.Node, newTag string) ([]byte, error) {
	start, err := offset(content, tag.Line, tag.Column)
	if err != nil {
		return nil, err
	}
	// The scalar must be there as it was read. With an anchor or a YAML tag
	// before it, it is not.
	written := ""
	for _, form := range []string{`"` + tag.Value + `"`, "'" + tag.Value + "'", tag.Value} {
		if bytes.HasPrefix(content[start:], []byte(form)) {
			written = form
			break
		}
	}
	if written == "" {
		return nil, errors.New("image.tag is not written as a plain or quoted value")
	}
	changed := bytes.Join([][]byte{content[:start], content[start+len(written):]}, []byte(`"`+newTag+`"`))

	// The new file must be the old one with only that value changed.
	var before, after map[string]any
	if err := yaml.Load(content, &before); err != nil {
		return nil, err
	}
	if err := yaml.Load(changed, &after); err != nil {
		return nil, fmt.Errorf("with the new tag: %w", err)
	}
	image, ok := before["image"].(map[string]any)
	if !ok {
		return nil, errors.New("image is not a mapping")
	}
	image["tag"] = newTag
	if !reflect.DeepEqual(before, after) {
		return nil, errors.New("the new tag would change more than image.tag")
	}
	return changed, nil
}

// offset returns the index in content of a position as the YAML parser counts
// it: from 1, columns in characters.
func offset(content []byte, line, column int) (int, error) {
	at := 0
	for range line - 1 {
		n := bytes.IndexByte(content[at:], '\n')
		if n < 0 {
			return 0, errors.New("image.tag has no known position")
		}
		at += n + 1
	}
	for range column - 1 {
		_, size := utf8.DecodeRune(content[at:])
		at += size // 0 at the end
	}
	return at, nil
}

// promotion is what the pull request's body says.
type promotion struct {
	name, from, to string
	dev            envStatus // empty when unknown
	compareURL     string    // empty when the tags are not both commits
}

// pullRequestBody gives the reviewer what the decision needs. The name and the
// tags match patterns that have no Markdown in them; the status is Argo CD's.
func (p promotion) pullRequestBody() string {
	var b strings.Builder
	fmt.Fprintf(&b, "Promotes `%s` to prod (ADR-0004): `image.tag` in `%s/env/prod.yaml`, copied from `env/dev.yaml`. Nothing else changes, and nothing is rebuilt.\n\n",
		p.name, appDir(p.name))
	fmt.Fprintf(&b, "| Prod | Tag |\n|---|---|\n| Now | `%s` |\n| After merging | `%s` |\n\n", p.from, p.to)
	if p.compareURL != "" {
		fmt.Fprintf(&b, "Changes between the two: %s\n\n", p.compareURL)
	} else {
		b.WriteString("No link to the changes: the portal did not find both tags as commits of this repository.\n\n")
	}
	if p.dev.Sync != "" && p.dev.Health != "" {
		fmt.Fprintf(&b, "Dev's live status when this was opened: `%s`, `%s`.", p.dev.Sync, p.dev.Health)
	} else {
		b.WriteString("Dev's live status when this was opened: unknown.")
	}
	b.WriteString(` The portal does not block on it: check that dev works on the new tag before merging.

Merging this pull request approves the release, and Argo CD then deploys it to prod. **To roll back**, revert this pull request.

Opened by the Orbit portal (ADR-0021). The portal never merges: a person does.
`)
	return b.String()
}
