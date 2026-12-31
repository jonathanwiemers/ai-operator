package main

import (
	"encoding/base64"
	"testing"
)

func TestConfigFromEnv(t *testing.T) {
	encryptionKey := base64.StdEncoding.EncodeToString([]byte{1, 2, 3})
	credentialKey := base64.StdEncoding.EncodeToString([]byte{4, 5, 6})
	t.Setenv("AI_OIDC_ISSUER", "https://auth.mistral.ai")
	t.Setenv("AI_OIDC_CLIENT_ID", "client")
	t.Setenv("AI_OIDC_ORGANIZATION_ID", "org")
	t.Setenv("AI_OIDC_WORKSPACE_ID", "workspace")
	t.Setenv("AI_OIDC_REFRESH_TOKEN", "refresh")
	t.Setenv("AI_OIDC_ENCRYPTION_KEY", encryptionKey)
	t.Setenv("AI_OIDC_CREDENTIAL_SIGNING_KEY", credentialKey)
	t.Setenv("AI_OIDC_METRICS_TOKEN", "metrics-secret")
	t.Setenv("AI_OIDC_STATE_FILE", "/tmp/state.json")

	cfg, err := configFromEnv()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Issuer != "https://auth.mistral.ai" || cfg.ClientID != "client" ||
		cfg.OrganizationID != "org" || cfg.WorkspaceID != "workspace" ||
		cfg.RefreshToken != "refresh" || cfg.MetricsToken != "metrics-secret" || cfg.StatePath != "/tmp/state.json" {
		t.Fatalf("unexpected config: %+v", cfg)
	}
	if len(cfg.EncryptionKey) != 3 || len(cfg.CredentialKey) != 3 {
		t.Fatalf("keys were not decoded: %d, %d", len(cfg.EncryptionKey), len(cfg.CredentialKey))
	}
}

func TestConfigFromEnvRejectsInvalidCredentialKey(t *testing.T) {
	t.Setenv("AI_OIDC_ENCRYPTION_KEY", base64.StdEncoding.EncodeToString([]byte{1}))
	t.Setenv("AI_OIDC_CREDENTIAL_SIGNING_KEY", "not-base64!")
	if _, err := configFromEnv(); err == nil {
		t.Fatal("expected invalid credential key error")
	}
}
