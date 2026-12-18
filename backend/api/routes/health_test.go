package routes

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gofiber/fiber/v2"
)

// TestGetHealth: the probe answers 200 with the health payload. HealthRoutes is
// registered outside the API-key group, so an unauthenticated probe must still
// succeed — a missing registration would break the liveness check.
func TestGetHealth(t *testing.T) {
	app := fiber.New()
	HealthRoutes(app)

	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	resp, err := app.Test(req, -1)
	if err != nil {
		t.Fatalf("request error: %s", err)
	}

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, resp.StatusCode)
	}

	var body map[string]string
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("invalid JSON body: %s", err)
	}
	if body["status"] != "healthy" {
		t.Errorf("expected status field %q, got %q", "healthy", body["status"])
	}
}
