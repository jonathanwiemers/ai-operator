package main

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/jonathanwiemers/ai-operator/internal/controller"
	"github.com/jonathanwiemers/ai-operator/internal/oidcbroker"
)

// podBrokerFromEnv configures the trusted operator's local credential issuer.
// The signing key is already present in the operator Deployment for MR 1; MR 2
// adds only the non-secret broker connection and tenant settings.
func podBrokerFromEnv() (controller.PodBroker, error) {
	encoded := os.Getenv("AI_OIDC_CREDENTIAL_SIGNING_KEY")
	if encoded == "" {
		return controller.PodBroker{}, nil
	}
	key, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return controller.PodBroker{}, errors.New("AI_OIDC_CREDENTIAL_SIGNING_KEY must be base64")
	}
	credentials, err := oidcbroker.NewCredentials(key)
	if err != nil {
		return controller.PodBroker{}, err
	}
	keyHash := sha256.Sum256(key)
	broker := controller.PodBroker{
		Credentials:    credentials,
		URL:            os.Getenv("AI_OIDC_BROKER_URL"),
		OrganizationID: os.Getenv("AI_OIDC_ORGANIZATION_ID"),
		WorkspaceID:    os.Getenv("AI_OIDC_WORKSPACE_ID"),
		KeyHash:        hex.EncodeToString(keyHash[:]),
		TTL:            24 * time.Hour,
	}
	if broker.URL == "" || broker.OrganizationID == "" || broker.WorkspaceID == "" {
		return controller.PodBroker{}, fmt.Errorf("AI_OIDC_BROKER_URL, AI_OIDC_ORGANIZATION_ID and AI_OIDC_WORKSPACE_ID are required with the signing key")
	}
	return broker, nil
}
