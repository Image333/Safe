package routes

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/gofiber/fiber/v2"
)

// setupContactTestEnv builds a Fiber app wired to a mock DB with all contact
// routes registered, and a no-op auth middleware.
func setupContactTestEnv(t *testing.T) (*fiber.App, sqlmock.Sqlmock) {
	t.Helper()
	app := fiber.New()

	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("mock DB init: %s", err)
	}

	noopMiddleware := func(c *fiber.Ctx) error { return c.Next() }
	RegisterContactRoutes(app, db, noopMiddleware, nil)

	t.Cleanup(func() {
		db.Close()
	})

	return app, mock
}

// ============================================================================
// POST /contacts
// ============================================================================

// TestCreateContact_Success: a valid contact is inserted inside a transaction,
// linked to the authenticated user, and returned with its invite token.
func TestCreateContact_Success(t *testing.T) {
	app, mock := setupContactTestEnv(t)

	mock.ExpectQuery(`SELECT 1 FROM users WHERE user_id = \?`).
		WithArgs(1).
		WillReturnRows(sqlmock.NewRows([]string{"1"}).AddRow(1))

	mock.ExpectBegin()
	mock.ExpectExec(`INSERT INTO contacts`).
		WithArgs("Alice", "+33612345678", "612345678", nil, "trusted", 1, sqlmock.AnyArg()).
		WillReturnResult(sqlmock.NewResult(10, 1))
	mock.ExpectExec(`INSERT INTO user_contacts`).
		WithArgs(1, 10).
		WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectCommit()

	mock.ExpectQuery(`SELECT c.contact_id`).
		WithArgs(1, 10).
		WillReturnRows(sqlmock.NewRows([]string{
			"contact_id", "contact_name", "phone_number", "email", "contact_type", "priority_order",
			"telegram_chat_id", "invite_token", "telegram_linked_at",
		}).AddRow(10, "Alice", "+33612345678", nil, "trusted", 1, nil, "tokentokentokentokentokentoken12", nil))

	body := CreateContactRequest{
		ContactName: "Alice",
		PhoneNumber: "+33612345678",
	}
	jsonBody, _ := json.Marshal(body)
	req := httptest.NewRequest(http.MethodPost, "/contacts", bytes.NewReader(jsonBody))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+generateTestJWT(t, 1, "jean@etna.fr"))

	resp, err := app.Test(req, -1)
	if err != nil {
		t.Fatalf("request error: %s", err)
	}
	if resp.StatusCode != http.StatusCreated {
		t.Errorf("expected status %d, got %d", http.StatusCreated, resp.StatusCode)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unmet SQL expectations: %s", err)
	}
}

// TestCreateContact_MissingFields: a body without phone_number is rejected with
// 400 after the user existence check.
func TestCreateContact_MissingFields(t *testing.T) {
	app, mock := setupContactTestEnv(t)

	mock.ExpectQuery(`SELECT 1 FROM users WHERE user_id = \?`).
		WithArgs(1).
		WillReturnRows(sqlmock.NewRows([]string{"1"}).AddRow(1))

	body := CreateContactRequest{ContactName: "Alice"}
	jsonBody, _ := json.Marshal(body)
	req := httptest.NewRequest(http.MethodPost, "/contacts", bytes.NewReader(jsonBody))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+generateTestJWT(t, 1, "jean@etna.fr"))

	resp, err := app.Test(req, -1)
	if err != nil {
		t.Fatalf("request error: %s", err)
	}
	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("expected status %d, got %d", http.StatusBadRequest, resp.StatusCode)
	}
}

// ============================================================================
// GET /contacts/:id
// ============================================================================

// TestGetContact_NotFound: an unknown contact id returns 404 rather than
// exposing the SQL error.
func TestGetContact_NotFound(t *testing.T) {
	app, mock := setupContactTestEnv(t)

	mock.ExpectQuery(`SELECT 1 FROM contacts WHERE contact_id = \?`).
		WithArgs(99).
		WillReturnRows(sqlmock.NewRows([]string{"1"})) // empty → ErrNoRows

	req := httptest.NewRequest(http.MethodGet, "/contacts/99", nil)
	req.Header.Set("Authorization", "Bearer "+generateTestJWT(t, 1, "jean@etna.fr"))

	resp, err := app.Test(req, -1)
	if err != nil {
		t.Fatalf("request error: %s", err)
	}
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("expected status %d, got %d", http.StatusNotFound, resp.StatusCode)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unmet SQL expectations: %s", err)
	}
}

// TestGetContact_Forbidden: a contact owned by another user returns 403, so
// ownership is reported explicitly instead of a misleading 404.
func TestGetContact_Forbidden(t *testing.T) {
	app, mock := setupContactTestEnv(t)

	mock.ExpectQuery(`SELECT 1 FROM contacts WHERE contact_id = \?`).
		WithArgs(5).
		WillReturnRows(sqlmock.NewRows([]string{"1"}).AddRow(1))
	mock.ExpectQuery(`SELECT 1 FROM user_contacts WHERE user_id = \? AND contact_id = \?`).
		WithArgs(1, 5).
		WillReturnRows(sqlmock.NewRows([]string{"1"})) // empty → ErrNoRows → 403

	req := httptest.NewRequest(http.MethodGet, "/contacts/5", nil)
	req.Header.Set("Authorization", "Bearer "+generateTestJWT(t, 1, "jean@etna.fr"))

	resp, err := app.Test(req, -1)
	if err != nil {
		t.Fatalf("request error: %s", err)
	}
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("expected status %d, got %d", http.StatusForbidden, resp.StatusCode)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unmet SQL expectations: %s", err)
	}
}

// ============================================================================
// DELETE /contacts/:id
// ============================================================================

// TestDeleteContact_Forbidden: deleting a contact that belongs to another user
// returns 403 and never reaches the DELETE statement.
func TestDeleteContact_Forbidden(t *testing.T) {
	app, mock := setupContactTestEnv(t)

	mock.ExpectQuery(`SELECT 1 FROM contacts WHERE contact_id = \?`).
		WithArgs(5).
		WillReturnRows(sqlmock.NewRows([]string{"1"}).AddRow(1))
	mock.ExpectQuery(`SELECT 1 FROM user_contacts WHERE user_id = \? AND contact_id = \?`).
		WithArgs(1, 5).
		WillReturnRows(sqlmock.NewRows([]string{"1"}))

	req := httptest.NewRequest(http.MethodDelete, "/contacts/5", nil)
	req.Header.Set("Authorization", "Bearer "+generateTestJWT(t, 1, "jean@etna.fr"))

	resp, err := app.Test(req, -1)
	if err != nil {
		t.Fatalf("request error: %s", err)
	}
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("expected status %d, got %d", http.StatusForbidden, resp.StatusCode)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unmet SQL expectations: %s", err)
	}
}

// ============================================================================
// PUT /contacts/:id
// ============================================================================

// TestUpdateContact_Forbidden: the ownership check runs before the update, so a
// contact owned by another user is never rewritten.
func TestUpdateContact_Forbidden(t *testing.T) {
	app, mock := setupContactTestEnv(t)

	mock.ExpectQuery(`SELECT 1 FROM contacts WHERE contact_id = \?`).
		WithArgs(5).
		WillReturnRows(sqlmock.NewRows([]string{"1"}).AddRow(1))
	mock.ExpectQuery(`SELECT 1 FROM user_contacts WHERE user_id = \? AND contact_id = \?`).
		WithArgs(1, 5).
		WillReturnRows(sqlmock.NewRows([]string{"1"})) // empty -> ErrNoRows -> 403

	req := httptest.NewRequest(http.MethodPut, "/contacts/5", bytes.NewReader([]byte(`{"contact_name":"Marie"}`)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+generateTestJWT(t, 1, "jean@etna.fr"))

	resp, err := app.Test(req, -1)
	if err != nil {
		t.Fatalf("request error: %s", err)
	}
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected status %d, got %d", http.StatusForbidden, resp.StatusCode)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unmet SQL expectations: %s", err)
	}
}

// TestUpdateContact_Success: a partial payload keeps the untouched fields and the
// response is read back from the row that was just written.
func TestUpdateContact_Success(t *testing.T) {
	app, mock := setupContactTestEnv(t)

	columns := []string{"contact_id", "contact_name", "phone_number", "email", "contact_type", "priority_order", "telegram_chat_id", "invite_token", "telegram_linked_at"}

	mock.ExpectQuery(`SELECT 1 FROM contacts WHERE contact_id = \?`).
		WithArgs(5).
		WillReturnRows(sqlmock.NewRows([]string{"1"}).AddRow(1))
	mock.ExpectQuery(`SELECT 1 FROM user_contacts WHERE user_id = \? AND contact_id = \?`).
		WithArgs(1, 5).
		WillReturnRows(sqlmock.NewRows([]string{"1"}).AddRow(1))

	mock.ExpectQuery(`SELECT c.contact_id, c.contact_name, c.phone_number, c.email, c.contact_type, c.priority_order`).
		WithArgs(1, 5).
		WillReturnRows(sqlmock.NewRows(columns).AddRow(5, "Marie", "0612345678", nil, nil, 1, nil, "tok", nil))

	// Only phone_number is supplied: name, email, type and priority are reused from
	// the stored row, and the suffix is derived from the new number.
	mock.ExpectExec(`UPDATE contacts SET contact_name = \?, phone_number = \?, phone_suffix = \?, email = \?, contact_type = \?, priority_order = \?`).
		WithArgs("Marie", "0698765432", "698765432", nil, "", 1, 5).
		WillReturnResult(sqlmock.NewResult(0, 1))

	mock.ExpectQuery(`SELECT c.contact_id, c.contact_name, c.phone_number, c.email, c.contact_type, c.priority_order`).
		WithArgs(1, 5).
		WillReturnRows(sqlmock.NewRows(columns).AddRow(5, "Marie", "0698765432", nil, nil, 1, nil, "tok", nil))

	req := httptest.NewRequest(http.MethodPut, "/contacts/5", bytes.NewReader([]byte(`{"phone_number":"0698765432"}`)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+generateTestJWT(t, 1, "jean@etna.fr"))

	resp, err := app.Test(req, -1)
	if err != nil {
		t.Fatalf("request error: %s", err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, resp.StatusCode)
	}

	var body struct {
		Message string          `json:"message"`
		Data    ContactResponse `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("invalid JSON body: %s", err)
	}
	if body.Data.PhoneNumber != "0698765432" {
		t.Errorf("phone_number attendu 0698765432, obtenu %q", body.Data.PhoneNumber)
	}
	if body.Data.ContactName != "Marie" || body.Data.PriorityOrder != 1 {
		t.Errorf("les champs non fournis doivent rester identiques: %+v", body.Data)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unmet SQL expectations: %s", err)
	}
}

// ============================================================================
// Helpers
// ============================================================================

// TestPhoneSuffix: only the last nine digits are kept, so national and
// international formats of the same number produce the same key.
func TestPhoneSuffix(t *testing.T) {
	if got := phoneSuffix("+33612345678"); got != "612345678" {
		t.Errorf("suffixe attendu 612345678, obtenu %q", got)
	}
	if got := phoneSuffix("0612345678"); got != "612345678" {
		t.Errorf("suffixe attendu 612345678, obtenu %q", got)
	}
	if got := phoneSuffix("+33799999999"); got == "612345678" {
		t.Errorf("deux numéros différents ne doivent pas partager le suffixe")
	}
	if got := phoneSuffix("  "); got != "" {
		t.Errorf("suffixe vide attendu, obtenu %q", got)
	}
}

// ============================================================================
// POST /contacts/:id/invite/email
// ============================================================================

// TestInviteEmailStub_NotImplemented: the frozen email invitation endpoint
// answers 501 until the SMTP phase ships.
func TestInviteEmailStub_NotImplemented(t *testing.T) {
	app, _ := setupContactTestEnv(t)

	req := httptest.NewRequest(http.MethodPost, "/contacts/1/invite/email", bytes.NewReader([]byte(`{}`)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+generateTestJWT(t, 1, "jean@etna.fr"))

	resp, err := app.Test(req, -1)
	if err != nil {
		t.Fatalf("request error: %s", err)
	}
	if resp.StatusCode != http.StatusNotImplemented {
		t.Errorf("expected status %d, got %d", http.StatusNotImplemented, resp.StatusCode)
	}
}
