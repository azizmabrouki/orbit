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
)

var (
	namePattern  = regexp.MustCompile(`^[a-z]([-a-z0-9]*[a-z0-9])?$`) // also the team's
	imagePattern = regexp.MustCompile(`^[a-z0-9]+([.-][a-z0-9]+)*(:[0-9]{1,5})?(/[a-z0-9]+((\.|_|__|-+)[a-z0-9]+)*)+$`)
	tagPattern   = regexp.MustCompile(`^[0-9a-f]{7,40}$`)
	sizes        = []string{"small", "medium", "large"}
)

const maxCreateRequestLen = 4 << 10 // bytes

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
	const nameRule = "must be lowercase letters, digits and '-', starting with a letter and not ending with '-', at most %d characters"
	text("name", r.Name, namePattern, maxNameLength, fmt.Sprintf(nameRule, maxNameLength))
	text("team", r.Team, namePattern, maxTeamLength, fmt.Sprintf(nameRule, maxTeamLength))
	text("image", r.Image, imagePattern, 0,
		"must be a lowercase repository with its registry and without a tag, such as ghcr.io/owner/app")
	text("tag", r.Tag, tagPattern, 0, "must be a Git commit SHA: 7 to 40 lowercase hexadecimal characters")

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

// readCreateRequest reads the body of POST /api/apps. A field of the wrong
// type is reported in fields, like a wrong value. status is 0 when the body
// could be read.
func readCreateRequest(w http.ResponseWriter, r *http.Request) (req createRequest, fields map[string]string, status int, message string) {
	if mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mediaType != "application/json" {
		return req, nil, http.StatusUnsupportedMediaType, "the body must be application/json"
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxCreateRequestLen))
	dec.DisallowUnknownFields()
	err := dec.Decode(&req)

	fields = map[string]string{}
	var wrongType *json.UnmarshalTypeError
	if errors.As(err, &wrongType) && wrongType.Field != "" {
		switch wrongType.Field {
		case "port":
			fields["port"] = "must be a whole number"
		case "route":
			fields["route"] = "must be true or false"
		default:
			fields[wrongType.Field] = "must be text"
		}
		err = nil
	}
	if err == nil {
		// Nothing may follow the object.
		if _, err = dec.Token(); err == io.EOF {
			return req, fields, 0, ""
		}
	}
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		return req, nil, http.StatusRequestEntityTooLarge, "the body is too large"
	}
	// Not the decoder's error: it quotes the body.
	return req, nil, http.StatusBadRequest,
		"the body must be one JSON object with only name, team, image, tag, port, size and route"
}

// handleCreateApp serves POST /api/apps: it opens the pull request that adds
// an application in dev. A nil github means self-service is not configured.
func handleCreateApp(github *githubApp, logger *slog.Logger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if github == nil {
			writeJSON(w, http.StatusServiceUnavailable,
				map[string]string{"error": "self-service is not configured", "status": stateNotConfigured})
			return
		}
		req, fields, status, message := readCreateRequest(w, r)
		if status != 0 {
			writeJSON(w, status, map[string]string{"error": message})
			return
		}
		app, invalid := req.validate()
		for field, message := range invalid {
			if _, ok := fields[field]; !ok {
				fields[field] = message
			}
		}
		if len(fields) > 0 {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "some fields are not valid", "fields": fields})
			return
		}

		token, err := github.token(r.Context())
		if err != nil {
			// The error never holds a secret (github.go).
			logger.Warn("self-service unavailable", "error", err.Error())
			writeJSON(w, http.StatusServiceUnavailable,
				map[string]string{"error": "self-service is unavailable: GitHub gave the portal no access", "status": stateUnavailable})
			return
		}
		pr, err := github.openCreateAppPullRequest(r.Context(), token, app)
		if err != nil {
			answer := &createError{status: http.StatusInternalServerError, message: "the pull request could not be prepared"}
			errors.As(err, &answer)
			logger.Warn("application not created", "app", app.name, "error", err.Error())
			body := map[string]string{"error": answer.message}
			if answer.branch != "" {
				body["branch"] = answer.branch
			}
			if answer.url != "" {
				body["url"] = answer.url
			}
			writeJSON(w, answer.status, body)
			return
		}
		logger.Info("pull request opened", "app", app.name, "number", pr.Number, "url", pr.URL)
		writeJSON(w, http.StatusCreated, map[string]any{"number": pr.Number, "url": pr.URL})
	}
}
