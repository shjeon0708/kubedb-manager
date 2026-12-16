{{- define "kdm.fullname" -}}
{{- if contains .Chart.Name .Release.Name -}}{{ .Release.Name | trunc 50 | trimSuffix "-" }}{{- else -}}{{ printf "%s-%s" .Release.Name .Chart.Name | trunc 50 | trimSuffix "-" }}{{- end -}}
{{- end -}}

{{- define "kdm.labels" -}}
app.kubernetes.io/name: {{ .Chart.Name }}
app.kubernetes.io/instance: {{ .Release.Name }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
app.kubernetes.io/part-of: kubedb-manager
helm.sh/chart: {{ printf "%s-%s" .Chart.Name .Chart.Version }}
{{- end -}}

{{- define "kdm.selector" -}}
app.kubernetes.io/name: {{ .root.Chart.Name }}
app.kubernetes.io/instance: {{ .root.Release.Name }}
app.kubernetes.io/component: {{ .component }}
{{- end -}}

{{- define "kdm.authSecret" -}}
{{- default (printf "%s-auth" (include "kdm.fullname" .)) .Values.auth.existingSecret -}}
{{- end -}}

{{- define "kdm.bundledPrometheus" -}}
{{- and .Values.monitoring.prometheus.enabled (not .Values.monitoring.prometheusURL) (not .Values.demo) -}}
{{- end -}}

{{- define "kdm.prometheusURL" -}}
{{- if eq (include "kdm.bundledPrometheus" .) "true" -}}
http://{{ include "kdm.fullname" . }}-prometheus:9090
{{- else -}}
{{ .Values.monitoring.prometheusURL }}
{{- end -}}
{{- end -}}

{{- define "kdm.podSecurity" -}}
runAsNonRoot: true
seccompProfile:
  type: RuntimeDefault
{{- end -}}

{{- define "kdm.containerSecurity" -}}
allowPrivilegeEscalation: false
readOnlyRootFilesystem: true
capabilities:
  drop: ["ALL"]
{{- end -}}
