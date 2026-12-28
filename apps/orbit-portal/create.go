package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"regexp"
	"slices"
	"unicode/utf8"

	"go.yaml.in/yaml/v4"
)

// The rules of the fields the form offers. The contract is the chart's
// helm/orbit-app/values.schema.json: TestRulesMatchTheChart fails when a rule
// or a default here differs from it.
const (
	maxNameLength = 40
	maxTeamLength = 63
	minPort       = 1024
	maxPort       = 65535
	defaultPort   = 8080
	defaultSize   = "small"
	// The chart refuses an application port equal to the metrics port, which
	// the form does not offer, so it always has its default.
	defaultMetricsPort = 9090

	nameRule = "must be lowercase letters, digits and '-', starting with a letter and not ending with '-', at most %d characters"
	tagRule  = "must be a Git commit SHA: 7 to 40 lowercase hexadecimal characters"
)

var (
	namePattern  = regexp.MustCompile(`^[a-z]([-a-z0-9]*[a-z0-9])?$`) // also the team's
	imagePattern = regexp.MustCompile(`^[a-z0-9]+([.-][a-z0-9]+)*(:[0-9]{1,5})?(/[a-z0-9]+((\.|_|__|-+)[a-z0-9]+)*)+$`)
	tagPattern   = regexp.MustCompile(`^[0-9a-f]{7,40}$`)
	sizes        = []string{"small", "medium", "large"}
)

const maxRequestLen = 4 << 10 // bytes, of a request that opens a pull request

// createRequest is the body of POST /api/apps. An absent optional field takes
// the chart's default.
type createRequest struct {
	Name  string  `json:"name"`
	Team  string  `json:"team"`
	Image string  `json:"image"` // repository, without tag
	Tag   string  `json:"tag"`
	Port  *int    `json:"port"`
	Size  *string `json:"size"`
	Route bool    `json:"route"`
}

// newApp is a validated application. Only validate makes one, so its name is
// safe in a path and in a branch name.
type newApp struct {
	name, team, image, tag string
	port                   int
	size                   string
	route                  bool
}

// validate checks every field and returns the application, or an error for
// each wrong field.
func (r createRequest) validate() (newApp, map[string]string) {
	fields := map[string]string{}
	text := func(field, value string, pattern *regexp.Regexp, maxLength int, rule string) {
		switch {
		case value == "":
			fields[field] = "is required"
		case !pattern.MatchString(value), maxLength > 0 && utf8.RuneCountInString(value) > maxLength:
			fields[field] = rule
		}
	}
	text("name", r.Name, namePattern, maxNameLength, fmt.Sprintf(nameRule, maxNameLength))
	text("team", r.Team, namePattern, maxTeamLength, fmt.Sprintf(nameRule, maxTeamLength))
	text("image", r.Image, imagePattern, 0,
		"must be a lowercase repository with its registry and without a tag, such as ghcr.io/owner/app")
	text("tag", r.Tag, tagPattern, 0, tagRule)

	app := newApp{
		name: r.Name, team: r.Team, image: r.Image, tag: r.Tag,
		port: defaultPort, size: defaultSize, route: r.Route,
	}
	if r.Port != nil {
		app.port = *r.Port
	}
	if app.port < minPort || app.port > maxPort {
		fields["port"] = fmt.Sprintf("must be between %d and %d", minPort, maxPort)
	} else if app.port == defaultMetricsPort {
		fields["port"] = fmt.Sprintf("must not be %d, the port of /metrics", defaultMetricsPort)
	}
	if r.Size != nil {
		app.size = *r.Size
	}
	if !slices.Contains(sizes, app.size) {
		fields["size"] = "must be small, medium or large"
	}
	return app, fields
}

// manifests returns the application's orbit.yaml and env/dev.yaml. They hold
// the required values, and the others only where they differ from the chart's
// defaults.
func (a newApp) manifests() (orbit, dev []byte, err error) {
	var manifest struct {
		Name  string `yaml:"name"`
		Team  string `yaml:"team"`
		Image struct {
			Repository string `yaml:"repository"`
		} `yaml:"image"`
		Service struct {
			Port int `yaml:"port,omitempty"`
		} `yaml:"service,omitempty"`
		Route struct {
			Enabled bool `yaml:"enabled,omitempty"`
		} `yaml:"route,omitempty"`
		Resources struct {
			Size string `yaml:"size,omitempty"`
		} `yaml:"resources,omitempty"`
	}
	manifest.Name, manifest.Team, manifest.Image.Repository = a.name, a.team, a.image
	if a.port != defaultPort {
		manifest.Service.Port = a.port
	}
	manifest.Route.Enabled = a.route
	if a.size != defaultSize {
		manifest.Resources.Size = a.size
	}

	var values struct {
		Image struct {
			Tag yaml.Node `yaml:"tag"`
		} `yaml:"image"`
	}
	// Always quoted: 1234567 or 1234e56 would otherwise be a number.
	values.Image.Tag = yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Style: yaml.DoubleQuotedStyle, Value: a.tag}

	if orbit, err = yaml.Dump(manifest); err != nil {
		return nil, nil, err
	}
	if dev, err = yaml.Dump(values); err != nil {
		return nil, nil, err
	}
	return orbit, dev, nil
}

// readRequest reads the JSON body of a request that opens a pull request into
// req. A field of the wrong type is returned as wrongType, to be reported like
// a wrong value. status is 0 when the body could be read; only names the
// fields it may have.
func readRequest(w http.ResponseWriter, r *http.Request, req any, only string) (wrongType string, status int, message string) {
	if mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mediaType != "application/json" {
		return "", http.StatusUnsupportedMediaType, "the body must be application/json"
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxRequestLen))
	dec.DisallowUnknownFields()
	err := dec.Decode(req)

	var typeError *json.UnmarshalTypeError
	if errors.As(err, &typeError) && typeError.Field != "" {
		wrongType = typeError.Field
		err = nil
	}
	if err == nil {
		// Nothing may follow the object.
		if _, err = dec.Token(); err == io.EOF {
			return wrongType, 0, ""
		}
	}
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		return "", http.StatusRequestEntityTooLarge, "the body is too large"
	}
	// Not the decoder's error: it quotes the body.
	return "", http.StatusBadRequest, "the body must be one JSON object with only " + only
}

// handleCreateApp serves POST /api/apps: it opens the pull request that adds
// an application in dev. A nil github means self-service is not configured.
func handleCreateApp(github *githubApp, logger *slog.Logger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if github == nil {
			writeNotConfigured(w)
			return
		}
		var req createRequest
		wrongType, status, message := readRequest(w, r, &req, "name, team, image, tag, port, size and route")
		if status != 0 {
			writeJSON(w, status, map[string]string{"error": message})
			return
		}
		app, fields := req.validate()
		switch wrongType {
		case "":
		case "port":
			fields["port"] = "must be a whole number"
		case "route":
			fields["route"] = "must be true or false"
		default:
			fields[wrongType] = "must be text"
		}
		if len(fields) > 0 {
			writeInvalidFields(w, fields)
			return
		}

		token, ok := selfServiceToken(w, r, github, logger)
		if !ok {
			return
		}
		pr, err := github.openCreateAppPullRequest(r.Context(), token, app)
		writePullRequest(w, logger, app.name, pr, err, "application not created")
	}
}

func writeNotConfigured(w http.ResponseWriter) {
	writeJSON(w, http.StatusServiceUnavailable,
		map[string]string{"error": "self-service is not configured", "status": stateNotConfigured})
}

func writeInvalidFields(w http.ResponseWriter, fields map[string]string) {
	writeJSON(w, http.StatusBadRequest, map[string]any{"error": "some fields are not valid", "fields": fields})
}

// selfServiceToken returns an installation token. When there is none, it
// answers the request and returns false.
func selfServiceToken(w http.ResponseWriter, r *http.Request, github *githubApp, logger *slog.Logger) (string, bool) {
	token, err := github.token(r.Context())
	if err != nil {
		// The error never holds a secret (github.go).
		logger.Warn("self-service unavailable", "error", err.Error())
		writeJSON(w, http.StatusServiceUnavailable,
			map[string]string{"error": "self-service is unavailable: GitHub gave the portal no access", "status": stateUnavailable})
		return "", false
	}
	return token, true
}

// writePullRequest answers with the pull request opened for app, or with err,
// which is logged as failure.
func writePullRequest(w http.ResponseWriter, logger *slog.Logger, app string, pr pullRequest, err error, failure string) {
	if err != nil {
		answer := &createError{status: http.StatusInternalServerError, message: "the pull request could not be prepared"}
		errors.As(err, &answer)
		logger.Warn(failure, "app", app, "error", err.Error())
		body := map[string]string{"error": answer.message}
		for field, value := range map[string]string{"branch": answer.branch, "url": answer.url, "tag": answer.tag} {
			if value != "" {
				body[field] = value
			}
		}
		writeJSON(w, answer.status, body)
		return
	}
	logger.Info("pull request opened", "app", app, "number", pr.Number, "url", pr.URL)
	writeJSON(w, http.StatusCreated, map[string]any{"number": pr.Number, "url": pr.URL})
}
