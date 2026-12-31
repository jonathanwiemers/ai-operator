// Command oidc-broker runs the central Mistral OIDC token broker.
package main

import (
	"context"
	"encoding/base64"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jonathanwiemers/ai-operator/internal/oidcbroker"
)

func main() {
	cfg, err := configFromEnv()
	if err != nil {
		fmt.Fprintf(os.Stderr, "oidc-broker: invalid configuration: %v\n", err)
		os.Exit(1)
	}
	broker, err := oidcbroker.New(cfg)
	if err != nil {
		fmt.Fprintf(os.Stderr, "oidc-broker: cannot initialize: %v\n", err)
		os.Exit(1)
	}
	credentials, err := oidcbroker.NewCredentials(cfg.CredentialKey)
	if err != nil {
		fmt.Fprintf(os.Stderr, "oidc-broker: cannot initialize credentials: %v\n", err)
		os.Exit(1)
	}
	listen := os.Getenv("AI_OIDC_LISTEN")
	if listen == "" {
		listen = ":8080"
	}
	server := &http.Server{
		Addr:              listen,
		Handler:           oidcbroker.NewHandler(broker, credentials),
		ReadHeaderTimeout: 5 * time.Second,
	}

	serveErrors := make(chan error, 1)
	go func() {
		serveErrors <- server.ListenAndServe()
	}()
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(signals)

	select {
	case sig := <-signals:
		log.Printf("oidc broker received %s; shutting down", sig)
		// Shutdown waits for in-flight token handlers. Refresh uses a bounded
		// detached context so a rollout cannot cancel a rotation halfway
		// through its persistence sequence.
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if err := server.Shutdown(ctx); err != nil {
			log.Printf("oidc broker shutdown failed: %v", err)
			os.Exit(1)
		}
		if err := <-serveErrors; err != nil && err != http.ErrServerClosed {
			log.Printf("oidc broker stopped: %v", err)
			os.Exit(1)
		}
	case err := <-serveErrors:
		if err != nil && err != http.ErrServerClosed {
			log.Printf("oidc broker stopped: %v", err)
			os.Exit(1)
		}
	}
}

func configFromEnv() (oidcbroker.Config, error) {
	encodedKey, err := base64.StdEncoding.DecodeString(os.Getenv("AI_OIDC_ENCRYPTION_KEY"))
	if err != nil {
		return oidcbroker.Config{}, fmt.Errorf("AI_OIDC_ENCRYPTION_KEY must be base64")
	}
	encodedCredentialKey, err := base64.StdEncoding.DecodeString(os.Getenv("AI_OIDC_CREDENTIAL_SIGNING_KEY"))
	if err != nil {
		return oidcbroker.Config{}, fmt.Errorf("AI_OIDC_CREDENTIAL_SIGNING_KEY must be base64")
	}
	statePath := os.Getenv("AI_OIDC_STATE_FILE")
	if statePath == "" {
		statePath = "/var/lib/oidc-broker/state.json"
	}
	return oidcbroker.Config{
		Issuer:         os.Getenv("AI_OIDC_ISSUER"),
		ClientID:       os.Getenv("AI_OIDC_CLIENT_ID"),
		ClientSecret:   os.Getenv("AI_OIDC_CLIENT_SECRET"),
		OrganizationID: os.Getenv("AI_OIDC_ORGANIZATION_ID"),
		WorkspaceID:    os.Getenv("AI_OIDC_WORKSPACE_ID"),
		RefreshToken:   os.Getenv("AI_OIDC_REFRESH_TOKEN"),
		EncryptionKey:  encodedKey,
		CredentialKey:  encodedCredentialKey,
		MetricsToken:   os.Getenv("AI_OIDC_METRICS_TOKEN"),
		StatePath:      statePath,
	}, nil
}
