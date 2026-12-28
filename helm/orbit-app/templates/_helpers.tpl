{{/*
Platform constants. They are not values, so orbit.yaml cannot override them;
changing one is a chart change.
*/}}

{{/* Prefix of Orbit's own labels. */}}
{{- define "orbit-app.labelPrefix" -}}orbit/{{- end -}}

{{/* Shared Gateway that every HTTPRoute attaches to. */}}
{{- define "orbit-app.gatewayName" -}}orbit{{- end -}}
{{- define "orbit-app.gatewayNamespace" -}}orbit-system{{- end -}}

{{/* Namespaces the NetworkPolicy admits: Traefik, the Gateway
implementation, reaches the application port; Prometheus, installed in
monitoring by the observability milestone, reaches the metrics port. */}}
{{- define "orbit-app.traefikNamespace" -}}traefik{{- end -}}
{{- define "orbit-app.monitoringNamespace" -}}monitoring{{- end -}}

{{/*
Resources for each size. No CPU limit, to avoid CPU throttling.
*/}}
{{- define "orbit-app.sizes" -}}
small:
  requests:
    cpu: 50m
    memory: 64Mi
  limits:
    memory: 128Mi
medium:
  requests:
    cpu: 100m
    memory: 128Mi
  limits:
    memory: 256Mi
large:
  requests:
    cpu: 250m
    memory: 256Mi
  limits:
    memory: 512Mi
{{- end -}}

{{/* Resources for .Values.resources.size. */}}
{{- define "orbit-app.resources" -}}
{{- $sizes := include "orbit-app.sizes" . | fromYaml -}}
{{- $size := .Values.resources.size -}}
{{- if not (hasKey $sizes $size) -}}
{{- fail (printf "resources.size %q is not one of small, medium, large" $size) -}}
{{- end -}}
{{- get $sizes $size | toYaml -}}
{{- end -}}

{{/*
metrics.port, checked against service.port: the schema cannot compare two
values. /metrics is never served on the application port (ADR-0017).
*/}}
{{- define "orbit-app.metricsPort" -}}
{{- $port := int .Values.metrics.port -}}
{{- if eq $port (int .Values.service.port) -}}
{{- fail (printf "metrics.port %d must differ from service.port: /metrics is served on its own port, never on the application port" $port) -}}
{{- end -}}
{{- $port -}}
{{- end -}}

{{/*
Application secrets (ADR-0019). orbit.yaml declares only the key names,
secrets.keys; the values are in gitops/apps/<name>/secrets/<env>.enc.yaml,
which sops-secrets-operator decrypts into the Secret <name>-secrets.
*/}}
{{- define "orbit-app.secretName" -}}
{{- printf "%s-secrets" .Values.name -}}
{{- end -}}

{{/*
secrets.keys as a JSON list, checked against env: the schema cannot compare
two values. A key that is also an env key would set the variable twice.
*/}}
{{- define "orbit-app.secretKeys" -}}
{{- $keys := dig "keys" list (.Values.secrets | default dict) -}}
{{- range $keys -}}
{{- if hasKey ($.Values.env | default dict) . -}}
{{- fail (printf "secrets.keys %s is also an env key: a variable is either plain configuration (env) or a secret, not both" .) -}}
{{- end -}}
{{- end -}}
{{- $keys | toJson -}}
{{- end -}}

{{/*
secrets.revision, as a string, when the application declares secrets;
empty otherwise, so an application without secrets gets no annotation.
*/}}
{{- define "orbit-app.secretsRevision" -}}
{{- $secrets := .Values.secrets | default dict -}}
{{- if dig "keys" list $secrets -}}
{{- printf "%d" (int (dig "revision" 1 $secrets)) -}}
{{- end -}}
{{- end -}}

{{/*
git-sync sidecar (gitSync.enabled, ADR-0020). The upstream image, pinned by
version (ADR-0015). It clones into the emptyDir "git", mounted at
gitMountPath in both containers (read-only in the application's). Its
--root is a subdirectory that git-sync creates itself: git refuses a
repository in a directory owned by another user ("dubious ownership"),
and the emptyDir's own directory is owned by root. The application reads
the link, ORBIT_REPO_DIR, which git-sync swaps atomically on each update.
*/}}
{{- define "orbit-app.gitSyncImage" -}}registry.k8s.io/git-sync/git-sync:v4.8.1{{- end -}}
{{- define "orbit-app.gitMountPath" -}}/git{{- end -}}
{{- define "orbit-app.gitSyncRoot" -}}{{ include "orbit-app.gitMountPath" . }}/root{{- end -}}
{{- define "orbit-app.gitSyncLink" -}}repo{{- end -}}
{{- define "orbit-app.repoDir" -}}{{ include "orbit-app.gitSyncRoot" . }}/{{ include "orbit-app.gitSyncLink" . }}{{- end -}}

{{/* Resources of the git-sync container, measured (chart README). */}}
{{- define "orbit-app.gitSyncResources" -}}
requests:
  cpu: 10m
  memory: 32Mi
limits:
  memory: 64Mi
{{- end -}}

{{/*
gitSync.enabled, checked against the platform's repoURL and revision: the
ApplicationSet sets both, never orbit.yaml.
*/}}
{{- define "orbit-app.gitSyncEnabled" -}}
{{- if (.Values.gitSync | default dict).enabled -}}
{{- if not .Values.repoURL -}}
{{- fail "gitSync.enabled needs repoURL, which the platform sets (the apps ApplicationSet)" -}}
{{- end -}}
{{- if not .Values.revision -}}
{{- fail "gitSync.enabled needs revision, which the platform sets (the apps ApplicationSet)" -}}
{{- end -}}
true
{{- end -}}
{{- end -}}

{{/* Release instance: <name>-<environment>. */}}
{{- define "orbit-app.instance" -}}
{{- printf "%s-%s" .Values.name .Values.environment -}}
{{- end -}}

{{/* Selector labels: name and instance only, so they never change. */}}
{{- define "orbit-app.selectorLabels" -}}
app.kubernetes.io/name: {{ .Values.name | quote }}
app.kubernetes.io/instance: {{ include "orbit-app.instance" . }}
{{- end -}}

{{/*
Labels on the pod template: every Orbit label except helm.sh/chart. That one
changes with each chart version, so on pods it would restart every
application on a chart bump even when the pod spec is unchanged.
*/}}
{{- define "orbit-app.podLabels" -}}
{{ include "orbit-app.selectorLabels" . }}
app.kubernetes.io/version: {{ .Values.image.tag | quote }}
app.kubernetes.io/part-of: orbit
app.kubernetes.io/managed-by: {{ .Release.Service }}
{{ include "orbit-app.labelPrefix" . }}team: {{ .Values.team | quote }}
{{ include "orbit-app.labelPrefix" . }}environment: {{ .Values.environment }}
{{- end -}}

{{/* Labels on every resource's metadata: the pod labels plus helm.sh/chart. */}}
{{- define "orbit-app.labels" -}}
{{ include "orbit-app.podLabels" . }}
helm.sh/chart: {{ printf "%s-%s" .Chart.Name .Chart.Version | replace "+" "_" }}
{{- end -}}

{{/* Metadata shared by every resource. */}}
{{- define "orbit-app.metadata" -}}
name: {{ .Values.name | quote }}
namespace: {{ .Release.Namespace }}
labels:
  {{- include "orbit-app.labels" . | nindent 2 }}
{{- end -}}
