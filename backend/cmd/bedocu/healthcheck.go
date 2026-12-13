package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strconv"
	"time"

	"github.com/vukilis/bedocu/internal/config"
)

const healthcheckTimeout = 3 * time.Second

// runHealthcheck probes the local server. It needs no shell or curl, so it
// works as the distroless container's HEALTHCHECK. The port comes from the
// same config loader as serve (defaults < config.yaml < BEDOCU_* env).
func runHealthcheck(ctx context.Context, _ []string, stdout io.Writer) error {
	url, err := healthcheckURL(config.EnvLookup(os.Environ()))
	if err != nil {
		return err
	}
	if err := probe(ctx, url); err != nil {
		return err
	}
	fmt.Fprintln(stdout, "ok")
	return nil
}

// healthcheckURL returns the loopback /healthz URL for the configured port.
func healthcheckURL(lookup config.LookupFunc) (string, error) {
	cfg, err := config.Load(lookup)
	if err != nil {
		return "", fmt.Errorf("healthcheck: %w", err)
	}
	return "http://" + net.JoinHostPort("127.0.0.1", strconv.Itoa(cfg.Server.Port)) + "/healthz", nil
}

func probe(ctx context.Context, url string) error {
	ctx, cancel := context.WithTimeout(ctx, healthcheckTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return fmt.Errorf("healthcheck: %w", err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("healthcheck: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<10))
	if resp.StatusCode != http.StatusOK {
		var health struct {
			Database string `json:"database"`
		}
		if json.Unmarshal(body, &health) == nil && health.Database != "" {
			return fmt.Errorf("healthcheck: database %s (%s returned %s)", health.Database, url, resp.Status)
		}
		return fmt.Errorf("healthcheck: %s returned %s", url, resp.Status)
	}
	return nil
}
