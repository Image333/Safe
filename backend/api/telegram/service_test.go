package telegram

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func newTestService(sources string) *Service {
	return &Service{
		token:        "test",
		httpClient:   http.DefaultClient,
		audioClient:  newAudioClient(),
		audioSources: parseAudioSources(sources),
	}
}

func TestCheckAudioURL(t *testing.T) {
	s := newTestService("http://minio-service:9000/audio-bucket, http://82.65.130.61:30900/audio-bucket/")

	allowed := []string{
		"http://minio-service:9000/audio-bucket/clip.m4a",
		"http://82.65.130.61:30900/audio-bucket/user/1/clip.m4a",
	}
	for _, u := range allowed {
		if _, err := s.checkAudioURL(u); err != nil {
			t.Errorf("%s devrait être accepté: %v", u, err)
		}
	}

	refused := []string{
		"http://169.254.169.254/latest/meta-data/",
		"http://my-mariadb-service:3306/",
		"http://minio-service:9000/other-bucket/clip.m4a",
		"http://minio-service:9000/audio-bucket-evil/clip.m4a",
		"http://minio-service:9000/audio-bucket/../other-bucket/x",
		"http://minio-service:9000/audio-bucket/%2e%2e/other-bucket/x",
		"https://minio-service:9000/audio-bucket/clip.m4a",
		"http://user:pass@minio-service:9000/audio-bucket/clip.m4a",
		"file:///etc/passwd",
		"",
	}
	for _, u := range refused {
		if _, err := s.checkAudioURL(u); err == nil {
			t.Errorf("%s devrait être refusé", u)
		}
	}
}

// TestCheckAudioURL_RewritesPublicHostToInternal: the mobile client stores the
// public MinIO host (NodePort) as blob_url. checkAudioURL must accept it (its
// path is under the allow-listed bucket) but rewrite the host to the in-cluster
// one, so the notifieur downloads the clip from inside the cluster.
func TestCheckAudioURL_RewritesPublicHostToInternal(t *testing.T) {
	s := newTestService("http://minio-service:9000/audio-bucket/")
	got, err := s.checkAudioURL("http://82.65.130.61:30900/audio-bucket/20/alert_1797582338733.m4a")
	if err != nil {
		t.Fatalf("blob_url externe du bucket attendu accepté, erreur: %v", err)
	}
	if got.Scheme != "http" || got.Host != "minio-service:9000" {
		t.Errorf("réécriture vers http://minio-service:9000 attendue, obtenu %q", got.Scheme+"://"+got.Host)
	}
	if got.Path != "/audio-bucket/20/alert_1797582338733.m4a" {
		t.Errorf("chemin du clip inchangé attendu, obtenu %q", got.Path)
	}
}

func TestCheckAudioURL_NoSourceConfigured(t *testing.T) {
	s := newTestService("")
	if _, err := s.checkAudioURL("http://minio-service:9000/audio-bucket/clip.m4a"); err == nil {
		t.Error("Sans TELEGRAM_AUDIO_ALLOWED_URLS, tout doit être refusé")
	}
}

// TestFetchAudio_LoopbackRefused: even if allow-listed, loopback targets are
// refused by the dedicated dialer.
func TestFetchAudio_LoopbackRefused(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("audio"))
	}))
	defer srv.Close()

	s := newTestService(srv.URL + "/audio-bucket/")
	_, err := s.FetchAudio(srv.URL + "/audio-bucket/clip.m4a")
	if err == nil || !strings.Contains(err.Error(), "refusée") {
		t.Errorf("Erreur 'adresse refusée' attendue, obtenue: %v", err)
	}
}

// TestSendMessage_ErrorHidesToken: a transport failure must not leak the bot
// token, which Go embeds in the request URL of a *url.Error.
func TestSendMessage_ErrorHidesToken(t *testing.T) {
	s := &Service{
		token:      "123456:SECRET_TOKEN",
		apiBase:    "http://127.0.0.1:1",
		httpClient: &http.Client{Timeout: 2 * time.Second},
	}

	err := s.SendMessage(42, "hello")
	if err == nil {
		t.Fatal("une erreur est attendue sur un port fermé")
	}
	if strings.Contains(err.Error(), "SECRET_TOKEN") {
		t.Errorf("le token du bot ne doit pas apparaître dans l'erreur: %v", err)
	}
}

// TestSendMessage_Payload: the Bot API receives the chat id, the text and
// parse_mode=HTML.
func TestSendMessage_Payload(t *testing.T) {
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/bottest-token/sendMessage" {
			t.Errorf("chemin inattendu: %s", r.URL.Path)
		}
		_ = json.NewDecoder(r.Body).Decode(&got)
	}))
	defer srv.Close()

	s := &Service{token: "test-token", apiBase: srv.URL, httpClient: srv.Client()}
	if err := s.SendMessage(42, "<b>urgence</b>"); err != nil {
		t.Fatalf("erreur inattendue: %s", err)
	}
	if got["chat_id"] != float64(42) {
		t.Errorf("chat_id inattendu: %v", got["chat_id"])
	}
	if got["text"] != "<b>urgence</b>" || got["parse_mode"] != "HTML" {
		t.Errorf("payload inattendu: %v", got)
	}
}

// TestSendLocation_Payload: coordinates are sent as JSON numbers.
func TestSendLocation_Payload(t *testing.T) {
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&got)
	}))
	defer srv.Close()

	s := &Service{token: "t", apiBase: srv.URL, httpClient: srv.Client()}
	if err := s.SendLocation(7, 48.85, 2.35); err != nil {
		t.Fatalf("erreur inattendue: %s", err)
	}
	if got["latitude"] != 48.85 || got["longitude"] != 2.35 {
		t.Errorf("coordonnées inattendues: %v", got)
	}
}

// TestSendAudioFile_Payload: the multipart upload carries the clip, its caption
// and HTML mode.
func TestSendAudioFile_Payload(t *testing.T) {
	var (
		chatID, caption, mode string
		content               []byte
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Errorf("multipart invalide: %v", err)
			return
		}
		chatID = r.FormValue("chat_id")
		caption = r.FormValue("caption")
		mode = r.FormValue("parse_mode")
		f, _, err := r.FormFile("audio")
		if err == nil {
			defer f.Close()
			content, _ = io.ReadAll(f)
		}
	}))
	defer srv.Close()

	s := &Service{token: "t", apiBase: srv.URL, httpClient: srv.Client()}
	err := s.SendAudioFile(9, &AudioFile{Filename: "clip.m4a", Data: []byte("AUDIO")}, "caption")
	if err != nil {
		t.Fatalf("erreur inattendue: %s", err)
	}
	if chatID != "9" || caption != "caption" || mode != "HTML" {
		t.Errorf("champs inattendus: chat_id=%q caption=%q mode=%q", chatID, caption, mode)
	}
	if string(content) != "AUDIO" {
		t.Errorf("contenu inattendu: %q", content)
	}
}

func TestGetUpdates_SendsOffsetAndReturnsUpdates(t *testing.T) {
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/getUpdates") {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		_ = json.NewDecoder(r.Body).Decode(&got)
		_, _ = io.WriteString(w, `{"ok":true,"result":[{"update_id":7},{"update_id":8}]}`)
	}))
	defer srv.Close()
	s := &Service{token: "t", apiBase: srv.URL, httpClient: srv.Client()}

	updates, err := s.GetUpdates(context.Background(), 7, 30)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(updates) != 2 {
		t.Fatalf("expected 2 updates, got %d", len(updates))
	}
	if got["offset"] != float64(7) || got["timeout"] != float64(30) {
		t.Errorf("unexpected payload: %v", got)
	}
}

func TestGetUpdates_Conflict(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusConflict)
		_, _ = io.WriteString(w, `{"ok":false,"error_code":409,"description":"Conflict: can't use getUpdates method while webhook is active"}`)
	}))
	defer srv.Close()
	s := &Service{token: "t", apiBase: srv.URL, httpClient: srv.Client()}

	if _, err := s.GetUpdates(context.Background(), 0, 30); !errors.Is(err, ErrPollingConflict) {
		t.Errorf("expected ErrPollingConflict, got %v", err)
	}
}

// TestNewService_MissingToken: without a bot token the service stays nil, which is
// how main.go disables Telegram; every send then reports "telegram non configuré".
func TestNewService_MissingToken(t *testing.T) {
	t.Setenv("TELEGRAM_BOT_TOKEN", "")
	if s := NewService(); s != nil {
		t.Errorf("service attendu nil sans token, obtenu %+v", s)
	}
}

// TestNewService_Defaults: username and API base fall back to the documented
// defaults, and an empty allow-list leaves audio sending disabled.
func TestNewService_Defaults(t *testing.T) {
	t.Setenv("TELEGRAM_BOT_TOKEN", "123:abc")
	t.Setenv("TELEGRAM_BOT_USERNAME", "")
	t.Setenv("TELEGRAM_AUDIO_ALLOWED_URLS", "")

	s := NewService()
	if s == nil {
		t.Fatal("service attendu dès qu'un token est présent")
	}
	if s.BotUsername() != "SafeAlertBot" {
		t.Errorf("username attendu SafeAlertBot, obtenu %q", s.BotUsername())
	}
	if s.apiBase != defaultAPIBase {
		t.Errorf("apiBase attendue %q, obtenue %q", defaultAPIBase, s.apiBase)
	}
	if len(s.audioSources) != 0 {
		t.Errorf("aucune source audio attendue, obtenu %v", s.audioSources)
	}

	t.Setenv("TELEGRAM_AUDIO_ALLOWED_URLS", "http://minio-service:9000/audio-bucket")
	if len(NewService().audioSources) != 1 {
		t.Errorf("une source attendue, obtenu %v", NewService().audioSources)
	}
}

// TestBotUsername_NilServiceUsesEnv: handlers call BotUsername on a nil service when
// Telegram is disabled, so the env fallback must still answer.
func TestBotUsername_NilServiceUsesEnv(t *testing.T) {
	t.Setenv("TELEGRAM_BOT_USERNAME", "EnvBot")

	var s *Service
	if s.BotUsername() != "EnvBot" {
		t.Errorf("fallback env attendu EnvBot, obtenu %q", s.BotUsername())
	}

	s = &Service{botUser: "FieldBot"}
	if s.BotUsername() != "FieldBot" {
		t.Errorf("username attendu FieldBot, obtenu %q", s.BotUsername())
	}
}

// TestInviteLink: the deep link carries the invite token as the /start parameter, on
// a configured service and on a nil one.
func TestInviteLink(t *testing.T) {
	t.Setenv("TELEGRAM_BOT_USERNAME", "EnvBot")

	var s *Service
	if got := s.InviteLink("tok"); got != "https://t.me/EnvBot?start=tok" {
		t.Errorf("lien attendu https://t.me/EnvBot?start=tok, obtenu %q", got)
	}

	s = &Service{botUser: "FieldBot"}
	if got := s.InviteLink("tok"); got != "https://t.me/FieldBot?start=tok" {
		t.Errorf("lien attendu https://t.me/FieldBot?start=tok, obtenu %q", got)
	}
}

// TestSendContactRequestKeyboard_Payload: the keyboard must reach the API as
// reply_markup with a single contact-request button, otherwise the bot never asks for
// the number.
func TestSendContactRequestKeyboard_Payload(t *testing.T) {
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/bottest-token/sendMessage" {
			t.Errorf("chemin inattendu: %s", r.URL.Path)
		}
		_ = json.NewDecoder(r.Body).Decode(&got)
	}))
	defer srv.Close()

	s := &Service{token: "test-token", apiBase: srv.URL, httpClient: srv.Client()}
	if err := s.SendContactRequestKeyboard(42, "Partage ton numéro"); err != nil {
		t.Fatalf("erreur inattendue: %s", err)
	}

	markup, ok := got["reply_markup"].(map[string]any)
	if !ok {
		t.Fatalf("reply_markup attendu, obtenu %v", got["reply_markup"])
	}
	if resize, _ := markup["resize_keyboard"].(bool); !resize {
		t.Errorf("resize_keyboard attendu true, obtenu %v", markup["resize_keyboard"])
	}
	if oneTime, _ := markup["one_time_keyboard"].(bool); !oneTime {
		t.Errorf("one_time_keyboard attendu true, obtenu %v", markup["one_time_keyboard"])
	}
	row, ok := markup["keyboard"].([]any)
	if !ok || len(row) != 1 {
		t.Fatalf("keyboard attendu en une ligne, obtenu %v", markup["keyboard"])
	}
	button, ok := row[0].([]any)[0].(map[string]any)
	if !ok || button["request_contact"] != true || button["text"] != "Partager mon numéro" {
		t.Errorf("bouton attendu request_contact=true, obtenu %v", row)
	}
	if got["chat_id"] != float64(42) || got["text"] != "Partage ton numéro" {
		t.Errorf("payload inattendu: %v", got)
	}
}

// TestRemoveKeyboard_Payload: the confirmation must clear the keyboard, otherwise it
// stays pinned above the chat after the number was shared.
func TestRemoveKeyboard_Payload(t *testing.T) {
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&got)
	}))
	defer srv.Close()

	s := &Service{token: "test-token", apiBase: srv.URL, httpClient: srv.Client()}
	if err := s.RemoveKeyboard(42, "Numéro reçu"); err != nil {
		t.Fatalf("erreur inattendue: %s", err)
	}
	markup, ok := got["reply_markup"].(map[string]any)
	if !ok || markup["remove_keyboard"] != true {
		t.Errorf("remove_keyboard attendu true, obtenu %v", got["reply_markup"])
	}
	if got["text"] != "Numéro reçu" {
		t.Errorf("text attendu, obtenu %v", got["text"])
	}
}

// TestSendContactRequestKeyboard_StatusError: a rejected API call must surface as an
// error so the caller knows the keyboard was not delivered.
func TestSendContactRequestKeyboard_StatusError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte("bad gateway"))
	}))
	defer srv.Close()

	s := &Service{token: "test-token", apiBase: srv.URL, httpClient: srv.Client()}
	err := s.SendContactRequestKeyboard(1, "x")
	if err == nil || !strings.Contains(err.Error(), "502") {
		t.Errorf("erreur 502 attendue, obtenue: %v", err)
	}
}
