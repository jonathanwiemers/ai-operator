package main

import (
	"bytes"
	"encoding/base64"
	"testing"
	"time"
)

func TestPodBrokerFromEnv(t *testing.T) {
	t.Setenv("AI_OIDC_CREDENTIAL_SIGNING_KEY", "")
	if broker, err := podBrokerFromEnv(); err != nil || broker.Credentials != nil {
		t.Fatalf("empty configuration = %+v, %v", broker, err)
	}
	key := bytes.Repeat([]byte{3}, 32)
	t.Setenv("AI_OIDC_CREDENTIAL_SIGNING_KEY", base64.StdEncoding.EncodeToString(key))
	t.Setenv("AI_OIDC_BROKER_URL", "http://broker:8080")
	t.Setenv("AI_OIDC_ORGANIZATION_ID", "org")
	t.Setenv("AI_OIDC_WORKSPACE_ID", "workspace")
	broker, err := podBrokerFromEnv()
	if err != nil {
		t.Fatal(err)
	}
	if broker.Credentials == nil || broker.URL != "http://broker:8080" || broker.OrganizationID != "org" || broker.WorkspaceID != "workspace" || broker.KeyHash == "" || broker.TTL != 24*time.Hour {
		t.Fatalf("broker = %+v", broker)
	}
}

func TestPodBrokerFromEnvRejectsIncompleteConfiguration(t *testing.T) {
	t.Setenv("AI_OIDC_CREDENTIAL_SIGNING_KEY", "not-base64")
	if _, err := podBrokerFromEnv(); err == nil {
		t.Fatal("invalid base64 was accepted")
	}
	t.Setenv("AI_OIDC_CREDENTIAL_SIGNING_KEY", base64.StdEncoding.EncodeToString([]byte{1}))
	if _, err := podBrokerFromEnv(); err == nil {
		t.Fatal("short signing key was accepted")
	}
	t.Setenv("AI_OIDC_CREDENTIAL_SIGNING_KEY", base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{1}, 32)))
	t.Setenv("AI_OIDC_BROKER_URL", "")
	t.Setenv("AI_OIDC_ORGANIZATION_ID", "org")
	t.Setenv("AI_OIDC_WORKSPACE_ID", "workspace")
	if _, err := podBrokerFromEnv(); err == nil {
		t.Fatal("missing broker URL was accepted")
	}
}
