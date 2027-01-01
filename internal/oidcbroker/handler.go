package oidcbroker

import (
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
)

// NewHandler returns the broker HTTP API. Health endpoints are public probes
// and return only a status. Token endpoints require a signed pod credential;
// usage requires an operator-scoped credential; metrics require a separate
// operator-scoped credential or the dedicated metrics token.
func NewHandler(broker *Broker, credentials *Credentials) http.Handler {
	rejections := newRejectionLimiter()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": broker.Health().Status})
	})
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, _ *http.Request) {
		ready := broker.Ready()
		if !ready {
			status := broker.Health().Status
			if status == "ok" {
				status = "degraded"
			}
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"status": status})
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("GET /metrics", func(w http.ResponseWriter, r *http.Request) {
		if !authenticateMetricsRequest(w, r, broker, credentials) {
			return
		}
		writeMetrics(w, broker.Metrics())
	})
	mux.HandleFunc("GET /usage", func(w http.ResponseWriter, r *http.Request) {
		grant, _, ok := authenticateBrokerRequest(w, r, credentials)
		if !ok {
			return
		}
		if !grant.Operator {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		usage, available, err := broker.Usage(r.Context())
		if err != nil {
			// Do not return provider or state error details: they can contain
			// credentials or claims.
			http.Error(w, "usage unavailable", http.StatusServiceUnavailable)
			return
		}
		if !available {
			w.Header().Set("Cache-Control", "no-store")
			w.WriteHeader(http.StatusNoContent)
			return
		}
		writeJSON(w, http.StatusOK, usage)
	})
	mux.HandleFunc("GET /token", func(w http.ResponseWriter, r *http.Request) {
		grant, _, ok := authenticateBrokerRequest(w, r, credentials)
		if !ok {
			return
		}
		if grant.Operator {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		project := r.URL.Query().Get("project")
		if project == "" || project != grant.Project {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		broker.recordTokenRequest()
		tok, err := broker.Token(r.Context())
		if err != nil {
			// Do not return provider or state error details: they can contain
			// credentials or claims.
			http.Error(w, "token unavailable", http.StatusServiceUnavailable)
			return
		}
		tok.Project = grant.Project
		writeJSON(w, http.StatusOK, tok)
	})
	mux.HandleFunc("POST /token/reject", func(w http.ResponseWriter, r *http.Request) {
		grant, podCredential, ok := authenticateBrokerRequest(w, r, credentials)
		if !ok {
			return
		}
		if grant.Operator {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		var request struct {
			Project     string `json:"project"`
			Token       string `json:"token"`
			TokenSHA256 string `json:"tokenSha256"`
		}
		r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil || request.Project == "" ||
			(request.Token == "") == (request.TokenSHA256 == "") {
			http.Error(w, "invalid request", http.StatusBadRequest)
			return
		}
		if request.TokenSHA256 != "" {
			decoded, err := hex.DecodeString(request.TokenSHA256)
			if err != nil || len(decoded) != 32 {
				http.Error(w, "invalid request", http.StatusBadRequest)
				return
			}
		}
		if request.Project != grant.Project {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		if !rejections.Allow(podCredential, grant.Project) {
			w.Header().Set("Retry-After", "5")
			http.Error(w, "rate limited", http.StatusTooManyRequests)
			return
		}
		broker.recordTokenRequest()
		var tok Token
		var err error
		if request.TokenSHA256 != "" {
			tok, err = broker.RejectTokenHash(r.Context(), request.TokenSHA256)
		} else {
			tok, err = broker.RejectToken(r.Context(), request.Token)
		}
		if err != nil {
			http.Error(w, "token unavailable", http.StatusServiceUnavailable)
			return
		}
		tok.Project = grant.Project
		writeJSON(w, http.StatusOK, tok)
	})
	return mux
}

func authenticateMetricsRequest(w http.ResponseWriter, r *http.Request, broker *Broker, credentials *Credentials) bool {
	token, ok := bearer(r.Header.Get("Authorization"))
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return false
	}
	if subtle.ConstantTimeCompare([]byte(token), []byte(broker.cfg.MetricsToken)) == 1 {
		return true
	}
	grant, err := credentials.Authenticate(token)
	if err != nil {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return false
	}
	if !grant.Operator {
		http.Error(w, "forbidden", http.StatusForbidden)
		return false
	}
	return true
}

func authenticateBrokerRequest(w http.ResponseWriter, r *http.Request, credentials *Credentials) (Grant, string, bool) {
	token, ok := bearer(r.Header.Get("Authorization"))
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return Grant{}, "", false
	}
	grant, err := credentials.Authenticate(token)
	if err != nil {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return Grant{}, "", false
	}
	return grant, token, true
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeMetrics(w http.ResponseWriter, metrics Metrics) {
	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	lines := []string{
		"# HELP oidc_broker_refresh_attempts_total Total OIDC refresh attempts.",
		"# TYPE oidc_broker_refresh_attempts_total counter",
		fmt.Sprintf("oidc_broker_refresh_attempts_total %d", metrics.RefreshAttempts),
		"# HELP oidc_broker_refresh_successes_total Successful OIDC refresh attempts.",
		"# TYPE oidc_broker_refresh_successes_total counter",
		fmt.Sprintf("oidc_broker_refresh_successes_total %d", metrics.RefreshSuccesses),
		"# HELP oidc_broker_refresh_failures_total Failed OIDC refresh attempts.",
		"# TYPE oidc_broker_refresh_failures_total counter",
		fmt.Sprintf("oidc_broker_refresh_failures_total %d", metrics.RefreshFailures),
		"# HELP oidc_broker_token_requests_total Total broker token requests.",
		"# TYPE oidc_broker_token_requests_total counter",
		fmt.Sprintf("oidc_broker_token_requests_total %d", metrics.TokenRequests),
		"# HELP oidc_broker_usage_attempts_total Total Mistral Billing usage reads.",
		"# TYPE oidc_broker_usage_attempts_total counter",
		fmt.Sprintf("oidc_broker_usage_attempts_total %d", metrics.UsageAttempts),
		"# HELP oidc_broker_usage_successes_total Successful Mistral Billing usage reads.",
		"# TYPE oidc_broker_usage_successes_total counter",
		fmt.Sprintf("oidc_broker_usage_successes_total %d", metrics.UsageSuccesses),
		"# HELP oidc_broker_usage_failures_total Failed Mistral Billing usage reads.",
		"# TYPE oidc_broker_usage_failures_total counter",
		fmt.Sprintf("oidc_broker_usage_failures_total %d", metrics.UsageFailures),
	}
	if !metrics.LastRefreshSuccess.IsZero() {
		lines = append(lines, fmt.Sprintf("oidc_broker_refresh_last_success_timestamp_seconds %s", strconv.FormatFloat(float64(metrics.LastRefreshSuccess.Unix()), 'f', -1, 64)))
	}
	if !metrics.LastRefreshFailure.IsZero() {
		lines = append(lines, fmt.Sprintf("oidc_broker_refresh_last_failure_timestamp_seconds %s", strconv.FormatFloat(float64(metrics.LastRefreshFailure.Unix()), 'f', -1, 64)))
	}
	_, _ = w.Write([]byte(strings.Join(lines, "\n") + "\n"))
}

func bearer(header string) (string, bool) {
	value, found := strings.CutPrefix(header, "Bearer ")
	if !found || strings.TrimSpace(value) == "" || strings.Contains(value, " ") {
		return "", false
	}
	return strings.TrimSpace(value), true
}
