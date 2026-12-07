package routes

import (
	"crypto/rand"
	"crypto/rsa"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gofiber/fiber/v2"
	"github.com/golang-jwt/jwt/v5"
)

// TestProtectedRoute_WrongSigningMethod: an RS256 token must be refused before the
// signature is checked. Accepting it would let anyone forge a token for any user id,
// since the HMAC secret is not a valid RSA key.
func TestProtectedRoute_WrongSigningMethod(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generateKey: %s", err)
	}

	token := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.MapClaims{
		"user_id": float64(1),
		"email":   "jean@etna.fr",
	})
	signed, err := token.SignedString(key)
	if err != nil {
		t.Fatalf("SignedString: %s", err)
	}

	app := fiber.New()
	app.Use(ProtectedRoute())
	app.Get("/probe", func(c *fiber.Ctx) error {
		if uid := c.Locals("user_id"); uid != nil {
			t.Errorf("aucun utilisateur ne doit être injecté sur un token rejeté, obtenu %v", uid)
		}
		return c.SendStatus(fiber.StatusOK)
	})

	req := httptest.NewRequest(http.MethodGet, "/probe", nil)
	req.Header.Set("Authorization", "Bearer "+signed)

	resp, err := app.Test(req, -1)
	if err != nil {
		t.Fatalf("request error: %s", err)
	}
	if resp.StatusCode != fiber.StatusUnauthorized {
		t.Fatalf("expected status %d, got %d", fiber.StatusUnauthorized, resp.StatusCode)
	}
}

// TestProtectedRoute_SetsLocals: a valid HMAC token must expose user_id and email to
// the handlers, which is what every ownership check reads.
func TestProtectedRoute_SetsLocals(t *testing.T) {
	app := fiber.New()
	app.Use(ProtectedRoute())
	app.Get("/probe", func(c *fiber.Ctx) error {
		if c.Locals("user_id") != float64(1) || c.Locals("email") != "jean@etna.fr" {
			t.Errorf("locals attendus 1/jean@etna.fr, obtenu %v / %v", c.Locals("user_id"), c.Locals("email"))
		}
		return c.SendStatus(fiber.StatusOK)
	})

	req := httptest.NewRequest(http.MethodGet, "/probe", nil)
	req.Header.Set("Authorization", "Bearer "+generateTestJWT(t, 1, "jean@etna.fr"))

	resp, err := app.Test(req, -1)
	if err != nil {
		t.Fatalf("request error: %s", err)
	}
	if resp.StatusCode != fiber.StatusOK {
		t.Fatalf("expected status %d, got %d", fiber.StatusOK, resp.StatusCode)
	}
}
