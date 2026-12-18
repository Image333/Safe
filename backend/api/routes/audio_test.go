package routes

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/gofiber/fiber/v2"
)

// fakeRemover records the blob URLs the delete handler asked to remove.
type fakeRemover struct {
	removed []string
	err     error
}

func (f *fakeRemover) Remove(blobURL string) error {
	f.removed = append(f.removed, blobURL)
	return f.err
}

func setupAudioTestEnv(t *testing.T) (*fiber.App, sqlmock.Sqlmock, *fakeRemover) {
	app := fiber.New()

	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("Erreur initialisation mock DB: %s", err)
	}

	noopMiddleware := func(c *fiber.Ctx) error { return c.Next() }
	remover := &fakeRemover{}
	RegisterAudioRoutes(app, db, noopMiddleware, nil, remover)

	t.Cleanup(func() {
		db.Close()
	})

	return app, mock, remover
}

// ============================================================================
// POST /alerts/:alertId/audio
// ============================================================================

func TestCreateAudio_Success(t *testing.T) {
	app, mock, _ := setupAudioTestEnv(t)

	// Vérification : l'alerte existe et appartient à l'utilisateur
	mock.ExpectQuery(`SELECT user_id FROM alerts WHERE alert_id = \?`).
		WithArgs(3).
		WillReturnRows(sqlmock.NewRows([]string{"user_id"}).AddRow(1))

	// Vérification : pas d'audio existant sur cette alerte
	mock.ExpectQuery(`SELECT COUNT\(\*\) FROM audio_records WHERE alert_id = \?`).
		WithArgs(3).
		WillReturnRows(sqlmock.NewRows([]string{"COUNT(*)"}).AddRow(0))

	// Insertion
	mock.ExpectExec(`INSERT INTO audio_records`).
		WithArgs(
			"http://minio-service:9000/audio-bucket/test.mp3",
			45,
			"mp3",
			3,
		).
		WillReturnResult(sqlmock.NewResult(1, 1))

	body := CreateAudioRequest{
		BlobURL:  "http://minio-service:9000/audio-bucket/test.mp3",
		Duration: 45,
		Format:   "mp3",
	}
	jsonBody, _ := json.Marshal(body)
	req := httptest.NewRequest(http.MethodPost, "/alerts/3/audio", bytes.NewReader(jsonBody))
	req.Header.Set("Content-Type", "application/json")

	tokenString := generateTestJWT(t, 1, "jean@etna.fr")
	req.Header.Set("Authorization", "Bearer "+tokenString)

	resp, err := app.Test(req, -1)
	if err != nil {
		t.Fatalf("Erreur requête: %s", err)
	}

	if resp.StatusCode != http.StatusCreated {
		t.Errorf("Statut attendu: %d, obtenu: %d", http.StatusCreated, resp.StatusCode)
	}

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("Attentes SQL non respectées: %s", err)
	}
}

func TestCreateAudio_InvalidJSON(t *testing.T) {
	app, _, _ := setupAudioTestEnv(t)

	req := httptest.NewRequest(http.MethodPost, "/alerts/3/audio",
		bytes.NewReader([]byte(`{invalid}`)))
	req.Header.Set("Content-Type", "application/json")

	tokenString := generateTestJWT(t, 1, "jean@etna.fr")
	req.Header.Set("Authorization", "Bearer "+tokenString)

	resp, _ := app.Test(req, -1)

	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("Statut attendu: %d, obtenu: %d", http.StatusBadRequest, resp.StatusCode)
	}
}

func TestCreateAudio_MissingBlobURL(t *testing.T) {
	app, mock, _ := setupAudioTestEnv(t)

	mock.ExpectQuery(`SELECT user_id FROM alerts WHERE alert_id = \?`).
		WithArgs(3).
		WillReturnRows(sqlmock.NewRows([]string{"user_id"}).AddRow(1))

	mock.ExpectQuery(`SELECT COUNT\(\*\) FROM audio_records WHERE alert_id = \?`).
		WithArgs(3).
		WillReturnRows(sqlmock.NewRows([]string{"COUNT(*)"}).AddRow(0))

	body := CreateAudioRequest{
		Duration: 45,
		Format:   "mp3",
	}
	jsonBody, _ := json.Marshal(body)
	req := httptest.NewRequest(http.MethodPost, "/alerts/3/audio", bytes.NewReader(jsonBody))
	req.Header.Set("Content-Type", "application/json")

	tokenString := generateTestJWT(t, 1, "jean@etna.fr")
	req.Header.Set("Authorization", "Bearer "+tokenString)

	resp, _ := app.Test(req, -1)

	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("Statut attendu: %d, obtenu: %d", http.StatusBadRequest, resp.StatusCode)
	}
}

func TestCreateAudio_InvalidDuration(t *testing.T) {
	app, mock, _ := setupAudioTestEnv(t)

	mock.ExpectQuery(`SELECT user_id FROM alerts WHERE alert_id = \?`).
		WithArgs(3).
		WillReturnRows(sqlmock.NewRows([]string{"user_id"}).AddRow(1))

	mock.ExpectQuery(`SELECT COUNT\(\*\) FROM audio_records WHERE alert_id = \?`).
		WithArgs(3).
		WillReturnRows(sqlmock.NewRows([]string{"COUNT(*)"}).AddRow(0))

	body := CreateAudioRequest{
		BlobURL:  "http://minio-service:9000/audio-bucket/test.mp3",
		Duration: 0,
		Format:   "mp3",
	}
	jsonBody, _ := json.Marshal(body)
	req := httptest.NewRequest(http.MethodPost, "/alerts/3/audio", bytes.NewReader(jsonBody))
	req.Header.Set("Content-Type", "application/json")

	tokenString := generateTestJWT(t, 1, "jean@etna.fr")
	req.Header.Set("Authorization", "Bearer "+tokenString)

	resp, _ := app.Test(req, -1)

	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("Statut attendu: %d, obtenu: %d", http.StatusBadRequest, resp.StatusCode)
	}
}

func TestCreateAudio_MissingFormat(t *testing.T) {
	app, mock, _ := setupAudioTestEnv(t)

	mock.ExpectQuery(`SELECT user_id FROM alerts WHERE alert_id = \?`).
		WithArgs(3).
		WillReturnRows(sqlmock.NewRows([]string{"user_id"}).AddRow(1))

	mock.ExpectQuery(`SELECT COUNT\(\*\) FROM audio_records WHERE alert_id = \?`).
		WithArgs(3).
		WillReturnRows(sqlmock.NewRows([]string{"COUNT(*)"}).AddRow(0))

	body := CreateAudioRequest{
		BlobURL:  "http://minio-service:9000/audio-bucket/test.mp3",
		Duration: 45,
	}
	jsonBody, _ := json.Marshal(body)
	req := httptest.NewRequest(http.MethodPost, "/alerts/3/audio", bytes.NewReader(jsonBody))
	req.Header.Set("Content-Type", "application/json")

	tokenString := generateTestJWT(t, 1, "jean@etna.fr")
	req.Header.Set("Authorization", "Bearer "+tokenString)

	resp, _ := app.Test(req, -1)

	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("Statut attendu: %d, obtenu: %d", http.StatusBadRequest, resp.StatusCode)
	}
}

func TestCreateAudio_AlertNotFound(t *testing.T) {
	app, mock, _ := setupAudioTestEnv(t)

	mock.ExpectQuery(`SELECT user_id FROM alerts WHERE alert_id = \?`).
		WithArgs(999).
		WillReturnRows(sqlmock.NewRows([]string{"user_id"}))

	body := CreateAudioRequest{
		BlobURL:  "http://minio-service:9000/audio-bucket/test.mp3",
		Duration: 45,
		Format:   "mp3",
	}
	jsonBody, _ := json.Marshal(body)
	req := httptest.NewRequest(http.MethodPost, "/alerts/999/audio", bytes.NewReader(jsonBody))
	req.Header.Set("Content-Type", "application/json")

	tokenString := generateTestJWT(t, 1, "jean@etna.fr")
	req.Header.Set("Authorization", "Bearer "+tokenString)

	resp, _ := app.Test(req, -1)

	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("Statut attendu: %d, obtenu: %d", http.StatusNotFound, resp.StatusCode)
	}
}

func TestCreateAudio_AlertBelongsToOtherUser(t *testing.T) {
	app, mock, _ := setupAudioTestEnv(t)

	// L'alerte 3 appartient à l'utilisateur 42, mais le JWT est pour l'utilisateur 1
	mock.ExpectQuery(`SELECT user_id FROM alerts WHERE alert_id = \?`).
		WithArgs(3).
		WillReturnRows(sqlmock.NewRows([]string{"user_id"}).AddRow(42))

	body := CreateAudioRequest{
		BlobURL:  "http://minio-service:9000/audio-bucket/test.mp3",
		Duration: 45,
		Format:   "mp3",
	}
	jsonBody, _ := json.Marshal(body)
	req := httptest.NewRequest(http.MethodPost, "/alerts/3/audio", bytes.NewReader(jsonBody))
	req.Header.Set("Content-Type", "application/json")

	tokenString := generateTestJWT(t, 1, "jean@etna.fr")
	req.Header.Set("Authorization", "Bearer "+tokenString)

	resp, _ := app.Test(req, -1)

	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("Statut attendu: %d, obtenu: %d", http.StatusForbidden, resp.StatusCode)
	}
}

func TestCreateAudio_AlreadyExists(t *testing.T) {
	app, mock, _ := setupAudioTestEnv(t)

	mock.ExpectQuery(`SELECT user_id FROM alerts WHERE alert_id = \?`).
		WithArgs(3).
		WillReturnRows(sqlmock.NewRows([]string{"user_id"}).AddRow(1))

	mock.ExpectQuery(`SELECT COUNT\(\*\) FROM audio_records WHERE alert_id = \?`).
		WithArgs(3).
		WillReturnRows(sqlmock.NewRows([]string{"COUNT(*)"}).AddRow(1))

	body := CreateAudioRequest{
		BlobURL:  "http://minio-service:9000/audio-bucket/test.mp3",
		Duration: 45,
		Format:   "mp3",
	}
	jsonBody, _ := json.Marshal(body)
	req := httptest.NewRequest(http.MethodPost, "/alerts/3/audio", bytes.NewReader(jsonBody))
	req.Header.Set("Content-Type", "application/json")

	tokenString := generateTestJWT(t, 1, "jean@etna.fr")
	req.Header.Set("Authorization", "Bearer "+tokenString)

	resp, _ := app.Test(req, -1)

	if resp.StatusCode != http.StatusConflict {
		t.Errorf("Statut attendu: %d, obtenu: %d", http.StatusConflict, resp.StatusCode)
	}
}

func TestCreateAudio_WithoutJWT(t *testing.T) {
	app, _, _ := setupAudioTestEnv(t)

	body := CreateAudioRequest{
		BlobURL:  "http://minio-service:9000/audio-bucket/test.mp3",
		Duration: 45,
		Format:   "mp3",
	}
	jsonBody, _ := json.Marshal(body)
	req := httptest.NewRequest(http.MethodPost, "/alerts/3/audio", bytes.NewReader(jsonBody))
	req.Header.Set("Content-Type", "application/json")

	resp, _ := app.Test(req, -1)

	if resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("Statut attendu: %d, obtenu: %d", http.StatusUnauthorized, resp.StatusCode)
	}
}

// ============================================================================
// GET /audio/:id
// ============================================================================

func TestGetAudioByID_Success(t *testing.T) {
	app, mock, _ := setupAudioTestEnv(t)

	ts := time.Date(2026, 7, 17, 11, 41, 49, 0, time.UTC)

	colonnes := []string{"audio_id", "blob_url", "duration", "format", "alert_id", "timestamp", "status"}
	lignes := sqlmock.NewRows(colonnes).
		AddRow(1, "http://minio-service:9000/bucket/test.mp3", 45, "mp3", 3, ts, "PENDING")

	mock.ExpectQuery(`SELECT a.audio_id, a.blob_url, a.duration, a.format, a.alert_id, al.timestamp, al.status FROM audio_records a JOIN alerts al ON a.alert_id = al.alert_id WHERE a.audio_id = \? AND al.user_id = \?`).
		WithArgs(1, 1).
		WillReturnRows(lignes)

	req := httptest.NewRequest(http.MethodGet, "/audio/1", nil)

	tokenString := generateTestJWT(t, 1, "jean@etna.fr")
	req.Header.Set("Authorization", "Bearer "+tokenString)

	resp, err := app.Test(req, -1)
	if err != nil {
		t.Fatalf("Erreur requête: %s", err)
	}

	if resp.StatusCode != http.StatusOK {
		t.Errorf("Statut attendu: %d, obtenu: %d", http.StatusOK, resp.StatusCode)
	}

	var audio AudioResponse
	json.NewDecoder(resp.Body).Decode(&audio)

	if audio.AudioID != 1 || audio.AlertID != 3 {
		t.Errorf("Données audio incorrectes dans la réponse JSON")
	}

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("Attentes SQL non respectées: %s", err)
	}
}

func TestGetAudioByID_NotFound(t *testing.T) {
	app, mock, _ := setupAudioTestEnv(t)

	mock.ExpectQuery(`SELECT a.audio_id, a.blob_url, a.duration, a.format, a.alert_id, al.timestamp, al.status FROM audio_records a JOIN alerts al ON a.alert_id = al.alert_id WHERE a.audio_id = \? AND al.user_id = \?`).
		WithArgs(999, 1).
		WillReturnRows(sqlmock.NewRows([]string{"audio_id", "blob_url", "duration", "format", "alert_id", "timestamp", "status"}))

	req := httptest.NewRequest(http.MethodGet, "/audio/999", nil)

	tokenString := generateTestJWT(t, 1, "jean@etna.fr")
	req.Header.Set("Authorization", "Bearer "+tokenString)

	resp, _ := app.Test(req, -1)

	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("Statut attendu: %d, obtenu: %d", http.StatusNotFound, resp.StatusCode)
	}
}

func TestGetAudioByID_InvalidID(t *testing.T) {
	app, _, _ := setupAudioTestEnv(t)

	req := httptest.NewRequest(http.MethodGet, "/audio/abc", nil)

	tokenString := generateTestJWT(t, 1, "jean@etna.fr")
	req.Header.Set("Authorization", "Bearer "+tokenString)

	resp, _ := app.Test(req, -1)

	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("Statut attendu: %d, obtenu: %d", http.StatusBadRequest, resp.StatusCode)
	}
}

func TestGetAudioByID_WithoutJWT(t *testing.T) {
	app, _, _ := setupAudioTestEnv(t)

	req := httptest.NewRequest(http.MethodGet, "/audio/1", nil)

	resp, _ := app.Test(req, -1)

	if resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("Statut attendu: %d, obtenu: %d", http.StatusUnauthorized, resp.StatusCode)
	}
}

// ============================================================================
// GET /alerts/:alertId/audio
// ============================================================================

func TestGetAudioByAlert_Success(t *testing.T) {
	app, mock, _ := setupAudioTestEnv(t)

	ts := time.Date(2026, 7, 17, 11, 41, 49, 0, time.UTC)

	colonnes := []string{"audio_id", "blob_url", "duration", "format", "alert_id", "timestamp", "status"}
	lignes := sqlmock.NewRows(colonnes).
		AddRow(1, "http://minio-service:9000/bucket/test.mp3", 45, "mp3", 3, ts, "PENDING")

	mock.ExpectQuery(`SELECT a.audio_id, a.blob_url, a.duration, a.format, a.alert_id, al.timestamp, al.status FROM audio_records a JOIN alerts al ON a.alert_id = al.alert_id WHERE a.alert_id = \? AND al.user_id = \?`).
		WithArgs(3, 1).
		WillReturnRows(lignes)

	req := httptest.NewRequest(http.MethodGet, "/alerts/3/audio", nil)

	tokenString := generateTestJWT(t, 1, "jean@etna.fr")
	req.Header.Set("Authorization", "Bearer "+tokenString)

	resp, err := app.Test(req, -1)
	if err != nil {
		t.Fatalf("Erreur requête: %s", err)
	}

	if resp.StatusCode != http.StatusOK {
		t.Errorf("Statut attendu: %d, obtenu: %d", http.StatusOK, resp.StatusCode)
	}

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("Attentes SQL non respectées: %s", err)
	}
}

func TestGetAudioByAlert_NotFound(t *testing.T) {
	app, mock, _ := setupAudioTestEnv(t)

	mock.ExpectQuery(`SELECT a.audio_id, a.blob_url, a.duration, a.format, a.alert_id, al.timestamp, al.status FROM audio_records a JOIN alerts al ON a.alert_id = al.alert_id WHERE a.alert_id = \? AND al.user_id = \?`).
		WithArgs(999, 1).
		WillReturnRows(sqlmock.NewRows([]string{"audio_id", "blob_url", "duration", "format", "alert_id", "timestamp", "status"}))

	req := httptest.NewRequest(http.MethodGet, "/alerts/999/audio", nil)

	tokenString := generateTestJWT(t, 1, "jean@etna.fr")
	req.Header.Set("Authorization", "Bearer "+tokenString)

	resp, _ := app.Test(req, -1)

	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("Statut attendu: %d, obtenu: %d", http.StatusNotFound, resp.StatusCode)
	}
}

func TestGetAudioByAlert_InvalidAlertID(t *testing.T) {
	app, _, _ := setupAudioTestEnv(t)

	req := httptest.NewRequest(http.MethodGet, "/alerts/abc/audio", nil)

	tokenString := generateTestJWT(t, 1, "jean@etna.fr")
	req.Header.Set("Authorization", "Bearer "+tokenString)

	resp, _ := app.Test(req, -1)

	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("Statut attendu: %d, obtenu: %d", http.StatusBadRequest, resp.StatusCode)
	}
}

func TestGetAudioByAlert_WithoutJWT(t *testing.T) {
	app, _, _ := setupAudioTestEnv(t)

	req := httptest.NewRequest(http.MethodGet, "/alerts/3/audio", nil)

	resp, _ := app.Test(req, -1)

	if resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("Statut attendu: %d, obtenu: %d", http.StatusUnauthorized, resp.StatusCode)
	}
}

// ============================================================================
// GET /me/audio
// ============================================================================

func TestGetMyAudio_Success(t *testing.T) {
	app, mock, _ := setupAudioTestEnv(t)

	ts1 := time.Date(2026, 7, 17, 11, 41, 49, 0, time.UTC)
	ts2 := time.Date(2026, 7, 17, 12, 0, 0, 0, time.UTC)

	colonnes := []string{"audio_id", "blob_url", "duration", "format", "alert_id", "timestamp", "status"}
	lignes := sqlmock.NewRows(colonnes).
		AddRow(1, "http://minio-service:9000/bucket/rec1.mp3", 45, "mp3", 3, ts1, "PENDING").
		AddRow(2, "http://minio-service:9000/bucket/rec2.mp3", 30, "mp3", 5, ts2, "PENDING")

	mock.ExpectQuery(`SELECT a.audio_id, a.blob_url, a.duration, a.format, a.alert_id, al.timestamp, al.status FROM audio_records a JOIN alerts al ON a.alert_id = al.alert_id WHERE al.user_id = \? ORDER BY al.timestamp DESC`).
		WithArgs(1).
		WillReturnRows(lignes)

	req := httptest.NewRequest(http.MethodGet, "/me/audio", nil)

	tokenString := generateTestJWT(t, 1, "jean@etna.fr")
	req.Header.Set("Authorization", "Bearer "+tokenString)

	resp, err := app.Test(req, -1)
	if err != nil {
		t.Fatalf("Erreur requête: %s", err)
	}

	if resp.StatusCode != http.StatusOK {
		t.Errorf("Statut attendu: %d, obtenu: %d", http.StatusOK, resp.StatusCode)
	}

	var audios []AudioResponse
	json.NewDecoder(resp.Body).Decode(&audios)

	if len(audios) != 2 {
		t.Errorf("Nombre d'audios attendu: 2, obtenu: %d", len(audios))
	}

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("Attentes SQL non respectées: %s", err)
	}
}

func TestGetMyAudio_Empty(t *testing.T) {
	app, mock, _ := setupAudioTestEnv(t)

	colonnes := []string{"audio_id", "blob_url", "duration", "format", "alert_id", "timestamp", "status"}
	lignes := sqlmock.NewRows(colonnes)

	mock.ExpectQuery(`SELECT a.audio_id, a.blob_url, a.duration, a.format, a.alert_id, al.timestamp, al.status FROM audio_records a JOIN alerts al ON a.alert_id = al.alert_id WHERE al.user_id = \? ORDER BY al.timestamp DESC`).
		WithArgs(1).
		WillReturnRows(lignes)

	req := httptest.NewRequest(http.MethodGet, "/me/audio", nil)

	tokenString := generateTestJWT(t, 1, "jean@etna.fr")
	req.Header.Set("Authorization", "Bearer "+tokenString)

	resp, err := app.Test(req, -1)
	if err != nil {
		t.Fatalf("Erreur requête: %s", err)
	}

	if resp.StatusCode != http.StatusOK {
		t.Errorf("Statut attendu: %d, obtenu: %d", http.StatusOK, resp.StatusCode)
	}

	var audios []AudioResponse
	json.NewDecoder(resp.Body).Decode(&audios)

	if len(audios) != 0 {
		t.Errorf("Nombre d'audios attendu: 0, obtenu: %d", len(audios))
	}
}

func TestGetMyAudio_WithoutJWT(t *testing.T) {
	app, _, _ := setupAudioTestEnv(t)

	req := httptest.NewRequest(http.MethodGet, "/me/audio", nil)

	resp, _ := app.Test(req, -1)

	if resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("Statut attendu: %d, obtenu: %d", http.StatusUnauthorized, resp.StatusCode)
	}
}

// ============================================================================
// DELETE /audio/:id
// ============================================================================

// TestDeleteAudio_Success: the row and the object its blob_url points at both go.
func TestDeleteAudio_Success(t *testing.T) {
	app, mock, remover := setupAudioTestEnv(t)

	blobURL := "http://minio-service:9000/audio-bucket/clip.m4a"

	mock.ExpectQuery(`SELECT blob_url, alert_id FROM audio_records WHERE audio_id = \?`).
		WithArgs(5).
		WillReturnRows(sqlmock.NewRows([]string{"blob_url", "alert_id"}).AddRow(blobURL, 3))

	mock.ExpectQuery(`SELECT user_id FROM alerts WHERE alert_id = \?`).
		WithArgs(3).
		WillReturnRows(sqlmock.NewRows([]string{"user_id"}).AddRow(1))

	mock.ExpectExec(`DELETE FROM audio_records WHERE audio_id = \?`).
		WithArgs(5).
		WillReturnResult(sqlmock.NewResult(0, 1))

	req := httptest.NewRequest(http.MethodDelete, "/audio/5", nil)
	req.Header.Set("Authorization", "Bearer "+generateTestJWT(t, 1, "jean@etna.fr"))

	resp, err := app.Test(req, -1)
	if err != nil {
		t.Fatalf("Erreur requête: %s", err)
	}

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("Statut attendu: %d, obtenu: %d", http.StatusOK, resp.StatusCode)
	}

	var body map[string]string
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("Corps illisible: %s", err)
	}
	if body["message"] != "Audio supprimé" {
		t.Errorf("message=%q attendu, obtenu %q", "Audio supprimé", body["message"])
	}

	if len(remover.removed) != 1 || remover.removed[0] != blobURL {
		t.Errorf("objet %q attendu pour suppression, obtenu %v", blobURL, remover.removed)
	}

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("Attentes SQL: %s", err)
	}
}

// TestDeleteAudio_ForbiddenOtherUser: a clip belongs to whoever owns its alert, so a
// caller who does not own it gets 403 and nothing is deleted — the unconsumed DELETE
// expectation proves the row must not be touched.
func TestDeleteAudio_ForbiddenOtherUser(t *testing.T) {
	app, mock, remover := setupAudioTestEnv(t)

	mock.ExpectQuery(`SELECT blob_url, alert_id FROM audio_records WHERE audio_id = \?`).
		WithArgs(5).
		WillReturnRows(sqlmock.NewRows([]string{"blob_url", "alert_id"}).AddRow("http://minio-service:9000/audio-bucket/clip.m4a", 3))

	mock.ExpectQuery(`SELECT user_id FROM alerts WHERE alert_id = \?`).
		WithArgs(3).
		WillReturnRows(sqlmock.NewRows([]string{"user_id"}).AddRow(42))

	// Left unconsumed: the handler must stop before deleting anything.
	mock.ExpectExec(`DELETE FROM audio_records WHERE audio_id = \?`).
		WithArgs(5).
		WillReturnResult(sqlmock.NewResult(0, 1))

	req := httptest.NewRequest(http.MethodDelete, "/audio/5", nil)
	req.Header.Set("Authorization", "Bearer "+generateTestJWT(t, 1, "jean@etna.fr"))

	resp, err := app.Test(req, -1)
	if err != nil {
		t.Fatalf("Erreur requête: %s", err)
	}

	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("Statut attendu: %d, obtenu: %d", http.StatusForbidden, resp.StatusCode)
	}

	if len(remover.removed) > 0 {
		t.Errorf("aucun objet ne devait être supprimé, obtenu %v", remover.removed)
	}

	if err := mock.ExpectationsWereMet(); err == nil {
		t.Error("la ligne ne doit pas être supprimée pour un autre utilisateur")
	}
}

// TestDeleteAudio_NotFound: an unknown audio returns 404 and no object is removed, since
// there is no blob_url to act on.
func TestDeleteAudio_NotFound(t *testing.T) {
	app, mock, remover := setupAudioTestEnv(t)

	mock.ExpectQuery(`SELECT blob_url, alert_id FROM audio_records WHERE audio_id = \?`).
		WithArgs(999).
		WillReturnRows(sqlmock.NewRows([]string{"blob_url", "alert_id"}))

	req := httptest.NewRequest(http.MethodDelete, "/audio/999", nil)
	req.Header.Set("Authorization", "Bearer "+generateTestJWT(t, 1, "jean@etna.fr"))

	resp, err := app.Test(req, -1)
	if err != nil {
		t.Fatalf("Erreur requête: %s", err)
	}

	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("Statut attendu: %d, obtenu: %d", http.StatusNotFound, resp.StatusCode)
	}

	if len(remover.removed) > 0 {
		t.Errorf("aucun objet ne devait être supprimé, obtenu %v", remover.removed)
	}

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("Attentes SQL: %s", err)
	}
}

// TestDeleteAudio_StoreFailure: when the object cannot be deleted the record must stay so
// the client can retry without orphaning nothing — the unconsumed DELETE expectation proves
// the handler does not delete the row before the object.
func TestDeleteAudio_StoreFailure(t *testing.T) {
	app, mock, remover := setupAudioTestEnv(t)

	remover.err = errors.New("MinIO indisponible")

	mock.ExpectQuery(`SELECT blob_url, alert_id FROM audio_records WHERE audio_id = \?`).
		WithArgs(5).
		WillReturnRows(sqlmock.NewRows([]string{"blob_url", "alert_id"}).AddRow("http://minio-service:9000/audio-bucket/clip.m4a", 3))

	mock.ExpectQuery(`SELECT user_id FROM alerts WHERE alert_id = \?`).
		WithArgs(3).
		WillReturnRows(sqlmock.NewRows([]string{"user_id"}).AddRow(1))

	// Left unconsumed: the object failed first, so the row must survive.
	mock.ExpectExec(`DELETE FROM audio_records WHERE audio_id = \?`).
		WithArgs(5).
		WillReturnResult(sqlmock.NewResult(0, 1))

	req := httptest.NewRequest(http.MethodDelete, "/audio/5", nil)
	req.Header.Set("Authorization", "Bearer "+generateTestJWT(t, 1, "jean@etna.fr"))

	resp, err := app.Test(req, -1)
	if err != nil {
		t.Fatalf("Erreur requête: %s", err)
	}

	if resp.StatusCode != http.StatusInternalServerError {
		t.Fatalf("Statut attendu: %d, obtenu: %d", http.StatusInternalServerError, resp.StatusCode)
	}

	var body map[string]string
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("Corps illisible: %s", err)
	}
	if body["error"] != "Impossible de supprimer le fichier audio" {
		t.Errorf("error=%q attendu, obtenu %q", "Impossible de supprimer le fichier audio", body["error"])
	}

	if err := mock.ExpectationsWereMet(); err == nil {
		t.Error("la ligne ne doit pas être supprimée quand le stockage a échoué")
	}
}

// TestDeleteAudio_InvalidID: a non-numeric id is refused before any query runs — the
// unconsumed expectation proves the handler must not reach the database.
func TestDeleteAudio_InvalidID(t *testing.T) {
	app, mock, remover := setupAudioTestEnv(t)

	mock.ExpectQuery(`SELECT blob_url, alert_id FROM audio_records WHERE audio_id = \?`).
		WithArgs(5).
		WillReturnRows(sqlmock.NewRows([]string{"blob_url", "alert_id"}).AddRow("http://minio-service:9000/audio-bucket/clip.m4a", 3))

	req := httptest.NewRequest(http.MethodDelete, "/audio/abc", nil)
	req.Header.Set("Authorization", "Bearer "+generateTestJWT(t, 1, "jean@etna.fr"))

	resp, err := app.Test(req, -1)
	if err != nil {
		t.Fatalf("Erreur requête: %s", err)
	}

	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("Statut attendu: %d, obtenu: %d", http.StatusBadRequest, resp.StatusCode)
	}

	if len(remover.removed) > 0 {
		t.Errorf("aucun objet ne devait être supprimé, obtenu %v", remover.removed)
	}

	if err := mock.ExpectationsWereMet(); err == nil {
		t.Error("aucune requête SQL ne devait être exécutée pour un ID invalide")
	}
}
