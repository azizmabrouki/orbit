package main

import "net/http"

// The limits from which a number needs attention. Nothing else in the portal
// decides this: the page shows what GET /api/status says.
const (
	errorShareLimit  = 0.01 // of the answers in the last two minutes
	memoryShareLimit = 0.90 // of the container's limit
)

// The status of an application in one environment.
const (
	statusUnknown   = "unknown"
	statusProblem   = "problem"
	statusWarning   = "warning"
	statusDeploying = "deploying"
	statusHealthy   = "healthy"
)

// Why an environment has its status. The page makes the sentences.
const (
	reasonArgoCDUnreadable = "argo cd unreadable" // unavailable, or not configured
	reasonNoApplication    = "no application"     // Argo CD does not have it (yet)
	reasonArgoCDUnknown    = "argo cd unknown"    // Argo CD cannot tell the sync or health status

	reasonDegraded = "degraded"
	reasonMissing  = "missing"
	reasonReplicas = "replicas" // with ready and wanted
	reasonErrors   = "errors"   // with errorShare

	reasonOutOfSync = "out of sync"
	reasonSuspended = "suspended"
	reasonMemory    = "memory" // with memory

	reasonProgressing = "progressing"
)

// reason is a code, with the numbers that belong to it.
type reason struct {
	Code       string        `json:"code"`
	Ready      *float64      `json:"ready,omitempty"`
	Wanted     *float64      `json:"wanted,omitempty"`
	ErrorShare *float64      `json:"errorShare,omitempty"`
	Memory     *memorySignal `json:"memory,omitempty"`
}

// envHealth is the status of one application in one environment.
type envHealth struct {
	Status string `json:"status"`
	// Reasons holds every rule of Status that applies. A healthy environment
	// has none.
	Reasons []reason `json:"reasons,omitempty"`
	// Unchecked names the rules whose numbers are not known: "replicas",
	// "errors" or "memory". The status says nothing about them.
	Unchecked []string `json:"unchecked,omitempty"`
}

// judge applies the rules to one environment. The first status with a reason
// wins, in the order of the function. live is nil when Argo CD has no such
// Application, and signals when there are no measurements.
//
// Healthy is only what Argo CD calls Synced and Healthy, so that a word the
// portal does not know never looks like good news.
func judge(live *envStatus, signals *envSignals) envHealth {
	if signals == nil {
		signals = &envSignals{Traffic: trafficUnknown}
	}
	replicasKnown := signals.Ready != nil && signals.Wanted != nil
	var h envHealth
	if !replicasKnown {
		h.Unchecked = append(h.Unchecked, reasonReplicas)
	}
	// Without traffic, or without a route, there are no errors to know about.
	if signals.Traffic == trafficUnknown {
		h.Unchecked = append(h.Unchecked, reasonErrors)
	}
	if signals.Memory == nil {
		h.Unchecked = append(h.Unchecked, reasonMemory)
	}

	if live == nil {
		h.Status, h.Reasons = statusUnknown, []reason{{Code: reasonNoApplication}}
		return h
	}

	var problems, warnings []reason
	switch live.Health {
	case "Degraded":
		problems = append(problems, reason{Code: reasonDegraded})
	case "Missing":
		problems = append(problems, reason{Code: reasonMissing})
	case "Suspended":
		warnings = append(warnings, reason{Code: reasonSuspended})
	}
	if live.Health != "Progressing" && replicasKnown && *signals.Ready < *signals.Wanted {
		problems = append(problems, reason{Code: reasonReplicas, Ready: signals.Ready, Wanted: signals.Wanted})
	}
	if signals.ErrorShare != nil && *signals.ErrorShare >= errorShareLimit {
		problems = append(problems, reason{Code: reasonErrors, ErrorShare: signals.ErrorShare})
	}
	if live.Sync == "OutOfSync" {
		warnings = append(warnings, reason{Code: reasonOutOfSync})
	}
	if m := signals.Memory; m != nil && m.UsedBytes/m.LimitBytes >= memoryShareLimit {
		warnings = append(warnings, reason{Code: reasonMemory, Memory: m})
	}

	switch {
	case len(problems) > 0:
		h.Status, h.Reasons = statusProblem, problems
	case len(warnings) > 0:
		h.Status, h.Reasons = statusWarning, warnings
	case live.Health == "Progressing":
		h.Status, h.Reasons = statusDeploying, []reason{{Code: reasonProgressing}}
	case live.Health == "Healthy" && live.Sync == "Synced":
		h.Status = statusHealthy
	default:
		h.Status, h.Reasons = statusUnknown, []reason{{Code: reasonArgoCDUnknown}}
	}
	return h
}

// appHealth is the status of one application.
type appHealth struct {
	// Error says why the application's files could not be read, as in
	// GET /api/apps. Envs then lacks one environment or more, so the
	// application as a whole must not count as healthy.
	Error string `json:"error,omitempty"`
	// Envs maps an environment to its status. It is never absent.
	Envs map[string]envHealth `json:"envs"`
}

// statusSources says of each source whether it answers: one of the states of
// self-service.
type statusSources struct {
	Git        string `json:"git"`
	ArgoCD     string `json:"argocd"`
	Prometheus string `json:"prometheus"`
}

// statusAnswer is what GET /api/status returns.
type statusAnswer struct {
	Sources statusSources `json:"sources"`
	// Apps maps an application to its status. It is absent when Git cannot be
	// read.
	Apps map[string]appHealth `json:"apps,omitzero"`
}

// handleStatus serves GET /api/status: always 200, because a source that does
// not answer is part of the answer. It takes nothing from the request.
func handleStatus(cfg handlerConfig) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var answer statusAnswer
		live, argoCD := readLive(r.Context(), cfg)
		m, prometheus := readSignals(r.Context(), cfg)
		answer.Sources = statusSources{Git: stateReady, ArgoCD: argoCD, Prometheus: prometheus}

		catalog, err := readCatalog(cfg.Apps)
		if err != nil {
			cfg.Logger.Error("cannot read the applications", "error", err.Error())
			answer.Sources.Git = stateUnavailable
			writeJSON(w, http.StatusOK, answer)
			return
		}

		answer.Apps = map[string]appHealth{}
		for _, a := range catalog {
			envs := map[string]envHealth{}
			for env := range a.Tags {
				var status *envStatus
				if s, ok := live[a.Name+"-"+env]; ok {
					status = &s
				}
				var signals *envSignals
				if m != nil {
					s := m.of(a.Name, env, a.routed[env])
					signals = &s
				}
				h := judge(status, signals)
				if argoCD != stateReady {
					h.Reasons = []reason{{Code: reasonArgoCDUnreadable}}
				}
				envs[env] = h
			}
			answer.Apps[a.Name] = appHealth{Error: a.Error, Envs: envs}
		}
		writeJSON(w, http.StatusOK, answer)
	}
}
