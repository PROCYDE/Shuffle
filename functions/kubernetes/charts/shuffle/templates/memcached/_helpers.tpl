{{/*
Return the common name for memcached components
*/}}
{{- define "shuffle.memcached.name" -}}
  {{- printf "%s-memcached" (include "common.names.fullname" .) | trunc 63 -}}
{{- end -}}

{{- define "shuffle.memcached.labels" -}}
{{- include "common.labels.standard" . }}
app.kubernetes.io/component: memcached
{{- end -}}

{{- define "shuffle.memcached.matchLabels" -}}
{{- include "common.labels.matchLabels" . }}
app.kubernetes.io/component: memcached
{{- end -}}

{{- define "shuffle.memcached.image" -}}
{{- include "common.images.image" ( dict "imageRoot" .Values.memcached.image "global" .Values.global "chart" .Chart ) -}}
{{- end -}}

{{- define "shuffle.memcached.imagePullSecrets" -}}
{{- include "common.images.renderPullSecrets" (dict "images" (list .Values.memcached.image) "context" $) -}}
{{- end -}}

{{/*
Create the name of the service account to use for memcached
*/}}
{{- define "shuffle.memcached.serviceAccount.name" -}}
{{- if .Values.memcached.serviceAccount.create -}}
    {{ default (include "shuffle.memcached.name" .) .Values.memcached.serviceAccount.name | trunc 63 | trimSuffix "-" }}
{{- else -}}
    {{ default "default" .Values.memcached.serviceAccount.name }}
{{- end -}}
{{- end -}}

{{/*
Return the memcached servers for SHUFFLE_MEMCACHED (comma separated host:port),
or nothing if memcached is not used.

Every instance is addressed by its own stable name: Shuffle writes to all of
them and reads with a majority, so it must reach each instance directly
instead of through a load-balanced service.
*/}}
{{- define "shuffle.memcached.addresses" -}}
{{- if .Values.memcached.external.addresses -}}
{{- join "," .Values.memcached.external.addresses -}}
{{- else if .Values.memcached.enabled -}}
{{- $name := include "shuffle.memcached.name" . -}}
{{- $namespace := include "common.names.namespace" . -}}
{{- $addresses := list -}}
{{- range $i := until (int .Values.memcached.replicaCount) -}}
{{- $addresses = append $addresses (printf "%s-%d.%s-headless.%s.svc.%s:%d" $name $i $name $namespace $.Values.clusterDomain (int $.Values.memcached.containerPorts.memcached)) -}}
{{- end -}}
{{- join "," $addresses -}}
{{- end -}}
{{- end -}}

{{/*
Validate the memcached configuration.
*/}}
{{- define "shuffle.memcached.validate" -}}
{{- if and .Values.memcached.enabled (not .Values.memcached.external.addresses) -}}
{{- $replicas := int .Values.memcached.replicaCount -}}
{{- if eq $replicas 2 -}}
{{- fail "memcached.replicaCount=2 tolerates no failure (Shuffle needs a majority of the instances). Use 1, or 3 or more." -}}
{{- end -}}
{{- if lt $replicas 1 -}}
{{- fail "memcached.replicaCount must be at least 1" -}}
{{- end -}}
{{- end -}}
{{- end -}}
