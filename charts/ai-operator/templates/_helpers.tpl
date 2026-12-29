{{- define "ai-operator.name" -}}
{{- default .Chart.Name .Values.nameOverride | trunc 63 | trimSuffix "-" }}
{{- end }}

{{- define "ai-operator.fullname" -}}
{{- if .Values.fullnameOverride }}
{{- .Values.fullnameOverride | trunc 63 | trimSuffix "-" }}
{{- else }}
{{- $name := default .Chart.Name .Values.nameOverride }}
{{- if contains $name .Release.Name }}
{{- .Release.Name | trunc 63 | trimSuffix "-" }}
{{- else }}
{{- printf "%s-%s" .Release.Name $name | trunc 63 | trimSuffix "-" }}
{{- end }}
{{- end }}
{{- end }}

{{- define "ai-operator.labels" -}}
helm.sh/chart: {{ printf "%s-%s" .Chart.Name .Chart.Version | replace "+" "_" | trunc 63 | trimSuffix "-" }}
{{ include "ai-operator.selectorLabels" . }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
{{- end }}

{{- define "ai-operator.selectorLabels" -}}
app.kubernetes.io/name: {{ include "ai-operator.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
{{- end }}

{{- define "ai-operator.serviceAccountName" -}}
{{- if .Values.serviceAccount.create }}
{{- default (include "ai-operator.fullname" .) .Values.serviceAccount.name }}
{{- else }}
{{- default "default" .Values.serviceAccount.name }}
{{- end }}
{{- end }}

{{- define "ai-operator.image" -}}
{{- printf "%s:%s" .Values.image.repository (default .Chart.AppVersion .Values.image.tag) }}
{{- end }}

{{- define "ai-operator.agentImage" -}}
{{- if .Values.agent.image.repository }}
{{- printf "%s:%s" .Values.agent.image.repository (default .Chart.AppVersion .Values.agent.image.tag) }}
{{- end }}
{{- end }}

{{/* Name of the ClusterRole the agent pods are bound to. */}}
{{- define "ai-operator.agentClusterRole" -}}
{{- printf "%s-agent" (include "ai-operator.fullname" .) | trunc 63 | trimSuffix "-" }}
{{- end }}

{{/* Service account of the pilot's pods; the operator adds the same suffix. */}}
{{- define "ai-operator.pilotServiceAccountName" -}}
{{- printf "%s-pilot" .Values.agent.serviceAccountName }}
{{- end }}

{{/* Namespaces the pilot may read, comma separated: agent.namespaces and the release's. Empty: off. */}}
{{- define "ai-operator.pilotReadNamespaces" -}}
{{- if and .Values.agent.pilotClusterRead.enabled .Values.agent.namespaces }}
{{- append .Values.agent.namespaces .Release.Namespace | uniq | join "," }}
{{- end }}
{{- end }}

{{/* Web UI: own name, so the operator's selectors never match its pods. */}}
{{- define "ai-operator.ui.fullname" -}}
{{- printf "%s-ui" (include "ai-operator.fullname" .) | trunc 63 | trimSuffix "-" }}
{{- end }}

{{- define "ai-operator.ui.selectorLabels" -}}
app.kubernetes.io/name: {{ printf "%s-ui" (include "ai-operator.name" .) | trunc 63 | trimSuffix "-" }}
app.kubernetes.io/instance: {{ .Release.Name }}
{{- end }}

{{- define "ai-operator.ui.labels" -}}
helm.sh/chart: {{ printf "%s-%s" .Chart.Name .Chart.Version | replace "+" "_" | trunc 63 | trimSuffix "-" }}
{{ include "ai-operator.ui.selectorLabels" . }}
app.kubernetes.io/component: ui
app.kubernetes.io/part-of: {{ include "ai-operator.name" . }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
{{- end }}

{{/* The UI's config file; secrets come from ui.oidc.existingSecret. */}}
{{- define "ai-operator.ui.config" -}}
{{- $ui := .Values.ui -}}
{{- $cfg := dict "auth" (dict "mode" $ui.auth.mode "sessionTTL" $ui.auth.sessionTTL "renewAfter" $ui.auth.renewAfter "idleTimeout" $ui.auth.idleTimeout "maxLifetime" $ui.auth.maxLifetime) "authorization" (dict "rules" ($ui.authorization.rules | default list)) -}}
{{- if eq $ui.auth.mode "oidc" -}}
{{- $_ := set $cfg "externalURL" $ui.externalURL -}}
{{- $_ := set $cfg "oidc" (dict "issuerURL" $ui.oidc.issuerURL "clientID" $ui.oidc.clientID "scopes" $ui.oidc.scopes "claims" $ui.oidc.claims) -}}
{{- if $ui.gitlab.url -}}
{{- $_ := set $cfg "gitlab" (dict "url" $ui.gitlab.url "clientID" $ui.gitlab.clientID "tokenUser" $ui.gitlab.tokenUser) -}}
{{- end -}}
{{- end -}}
{{- $db := .Values.research.database -}}
{{- if $db.host -}}
{{- $_ := set $cfg "research" (dict "database" (dict "host" $db.host "port" (int $db.port) "name" $db.name "sslMode" $db.sslMode) "namespace" $ui.research.namespace "allowCreate" $ui.research.allowCreate) -}}
{{- end -}}
{{- $plan := .Values.plan -}}
{{- $_ := set $cfg "plan" (dict "maxBudgetUSD" ($plan.maxBudgetUSD | toString) "maxBudgetUSDLimit" ($plan.maxBudgetUSDLimit | toString)) -}}
{{- $_ := set $cfg "webPush" (dict "enabled" $ui.webPush.enabled "allowedHosts" $ui.webPush.allowedHosts) -}}
{{- if .Values.jobs.enabled -}}
{{- $clients := list -}}
{{- range .Values.jobs.clients -}}
{{- $clients = append $clients (dict "name" .name "project" (pick .project "namespace" "name") "maxConcurrent" (int .maxConcurrent)) -}}
{{- end -}}
{{- $_ := set $cfg "jobs" (dict "clients" $clients) -}}
{{- end -}}
{{- toYaml $cfg }}
{{- end }}

{{/* Refuses UI settings that would not start or would expose it. */}}
{{- define "ai-operator.ui.validate" -}}
{{- $ui := .Values.ui -}}
{{- if not (has $ui.auth.mode (list "oidc" "none")) }}
{{- fail "ui.auth.mode must be oidc or none" }}
{{- end }}
{{- if eq $ui.auth.mode "oidc" }}
{{- range $key := list "externalURL" }}
{{- if not (index $ui $key) }}{{ fail (printf "ui.%s is required with ui.auth.mode oidc" $key) }}{{ end }}
{{- end }}
{{- range $key := list "issuerURL" "clientID" "existingSecret" }}
{{- if not (index $ui.oidc $key) }}{{ fail (printf "ui.oidc.%s is required with ui.auth.mode oidc" $key) }}{{ end }}
{{- end }}
{{- if and $ui.gitlab.url (not $ui.gitlab.clientID) (not $ui.gitlab.tokenUser) }}
{{- fail "ui.gitlab.clientID (an OAuth application) or ui.gitlab.tokenUser (a fixed token) is required with ui.gitlab.url" }}
{{- end }}
{{- else if $ui.httpRoute.enabled }}
{{- fail "ui.auth.mode none serves without login and cannot be exposed with ui.httpRoute" }}
{{- end }}
{{- if and .Values.research.database.host (not .Values.research.database.readerSecret.name) }}
{{- fail "research.database.readerSecret.name (the UI's reader login) is required with research.database.host and ui.enabled" }}
{{- end }}
{{- if and $ui.chat.writerSecret.name (not .Values.research.database.host) }}
{{- fail "ui.chat.writerSecret needs research.database.host (Desk chat uses the research database)" }}
{{- end }}
{{- if and $ui.research.allowCreate (not $ui.research.namespace) }}
{{- fail "ui.research.namespace (where the UI creates one-off researches) is required with ui.research.allowCreate" }}
{{- end }}
{{- include "ai-operator.plan.validate" . }}
{{- end }}

{{/* Refuses plan.maxBudgetUSDLimit below plan.maxBudgetUSD. */}}
{{- define "ai-operator.plan.validate" -}}
{{- $plan := .Values.plan -}}
{{- if lt ($plan.maxBudgetUSDLimit | float64) ($plan.maxBudgetUSD | float64) }}
{{- fail "plan.maxBudgetUSDLimit must be at least plan.maxBudgetUSD" }}
{{- end }}
{{- end }}

{{/* A research candidate list as the operator's flag: engine/model[@effort],… */}}
{{- define "ai-operator.research.candidates" -}}
{{- $out := list }}
{{- range . }}
{{- if or (not .engine) (not .model) }}{{ fail "research.candidates entries need an engine and a model" }}{{ end }}
{{- $out = append $out (printf "%s/%s%s" .engine .model (ternary (printf "@%s" (.effort | default "")) "" (not (empty .effort)))) }}
{{- end }}
{{- join "," $out }}
{{- end }}

{{/*
The operator's --jobs-config file. Secrets are only named: in the release's
namespace, with the default keys. A login or callbackSecret that is not set is
left out, the operator refuses an empty one. Unknown keys stay, so that the
operator reports them.
*/}}
{{- define "ai-operator.jobs.config" -}}
{{- include "ai-operator.jobs.validate" . -}}
{{- $clients := list -}}
{{- range .Values.jobs.clients -}}
{{- $client := deepCopy . -}}
{{- range $field, $key := dict "tokenSecret" "token" "callbackSecret" "callback" -}}
{{- with index $client $field -}}
{{- $_ := set $client $field (merge (dict "namespace" $.Release.Namespace "key" (.key | default $key)) .) -}}
{{- else -}}
{{- $_ := unset $client $field -}}
{{- end -}}
{{- end -}}
{{- if not $client.oidc -}}
{{- $_ := unset $client "oidc" -}}
{{- end -}}
{{- $_ := set $client "maxCostUSD" ($client.maxCostUSD | toString) -}}
{{- $clients = append $clients $client -}}
{{- end -}}
{{- toYaml (dict "clients" $clients) }}
{{- end }}

{{/*
Refuses incomplete job clients. The finer rules (exact hosts, durations, the
issuer's URL, shared logins) are the operator's, which refuses to start.
*/}}
{{- define "ai-operator.jobs.validate" -}}
{{- if not .Values.jobs.clients }}
{{- fail "jobs.clients needs at least one client with jobs.enabled" }}
{{- end }}
{{- $names := list }}
{{- range $i, $client := .Values.jobs.clients }}
{{- if not $client.name }}{{ fail (printf "jobs.clients[%d].name is required" $i) }}{{ end }}
{{- $label := printf "jobs.clients[%v]" $client.name }}
{{- if has $client.name $names }}{{ fail (printf "%s: the name is used by more than one client" $label) }}{{ end }}
{{- $names = append $names $client.name }}
{{- if eq (empty $client.tokenSecret) (empty $client.oidc) }}
{{- fail (printf "%s needs exactly one login, tokenSecret or oidc" $label) }}
{{- end }}
{{- range $field := list "tokenSecret" "callbackSecret" }}
{{- with index $client $field }}
{{- if not .name }}{{ fail (printf "%s.%s.name is required" $label $field) }}{{ end }}
{{- end }}
{{- end }}
{{- with $client.oidc }}
{{- range $key := list "issuer" "audience" "subject" }}
{{- $value := index $client.oidc $key }}
{{- if not $value }}{{ fail (printf "%s.oidc.%s is required" $label $key) }}{{ end }}
{{- if not (kindIs "string" $value) }}
{{- fail (printf "%s.oidc.%s must be a string: put it in quotes, YAML reads a long ID as a number and may round it" $label $key) }}
{{- end }}
{{- end }}
{{- end }}
{{- range $key := list "namespace" "name" }}
{{- if not (index ($client.project | default dict) $key) }}{{ fail (printf "%s.project.%s is required" $label $key) }}{{ end }}
{{- end }}
{{- if not (has $client.project.namespace $.Values.agent.namespaces) }}
{{- fail (printf "%s.project.namespace %v is not in agent.namespaces: the agent service account would be missing there" $label $client.project.namespace) }}
{{- end }}
{{- range $key := list "models" "mcpHosts" "maxCostUSD" "maxTimeout" "maxConcurrent" }}
{{- if not (index $client $key) }}{{ fail (printf "%s.%s is required" $label $key) }}{{ end }}
{{- end }}
{{- if and $client.callbackHosts (not $client.callbackSecret) }}
{{- fail (printf "%s.callbackSecret is required with callbackHosts" $label) }}
{{- end }}
{{- end }}
{{- end }}
