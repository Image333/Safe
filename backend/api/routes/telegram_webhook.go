package routes

import (
	"crypto/subtle"
	"database/sql"
	"errors"
	"log"
	"os"
	"strings"
	"time"

	"gpe/telegram"

	"github.com/gofiber/fiber/v2"
)

// TelegramUpdate is a minimal Bot API Update payload.
type TelegramUpdate struct {
	UpdateID int `json:"update_id"`
	Message  *struct {
		MessageID int    `json:"message_id"`
		Text      string `json:"text"`
		Chat      struct {
			ID   int64  `json:"id"`
			Type string `json:"type"`
		} `json:"chat"`
		From *struct {
			ID int64 `json:"id"`
		} `json:"from"`
		Contact *struct {
			PhoneNumber string `json:"phone_number"`
			UserID      int64  `json:"user_id"`
		} `json:"contact"`
	} `json:"message"`
}

// RegisterTelegramRoutes registers the Telegram webhook (no JWT / X-API-Key —
// verified via mandatory secret header).
func RegisterTelegramRoutes(router fiber.Router, db *sql.DB, tg *telegram.Service) {
	router.Post("/telegram/webhook", telegramWebhook(db, tg))
}

func telegramWebhook(db *sql.DB, tg *telegram.Service) fiber.Handler {
	return func(c *fiber.Ctx) error {
		secret := os.Getenv("TELEGRAM_WEBHOOK_SECRET")
		if secret == "" {
			log.Printf("telegram webhook: TELEGRAM_WEBHOOK_SECRET is not set")
			return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "webhook secret non configuré"})
		}
		got := c.Get("X-Telegram-Bot-Api-Secret-Token")
		if subtle.ConstantTimeCompare([]byte(got), []byte(secret)) != 1 {
			return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "secret invalide"})
		}

		var update TelegramUpdate
		if err := c.BodyParser(&update); err != nil {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "payload invalide"})
		}

		handleTelegramUpdate(db, tg, update)
		return c.SendStatus(fiber.StatusOK)
	}
}

// handleTelegramUpdate applies one update (account linking). It is shared by the
// webhook and the long-polling loop; failures are logged, never returned, so a
// bad update cannot block the following ones.
func handleTelegramUpdate(db *sql.DB, tg *telegram.Service, update TelegramUpdate) {
	if update.Message == nil {
		return
	}

	chatID := update.Message.Chat.ID

	// Only private chats: linking a group would broadcast every alert to all
	// its members, which the contact never consented to.
	if update.Message.Chat.Type != "private" {
		log.Printf("telegram: non-private chat ignored (chat_id=%d type=%q)", chatID, update.Message.Chat.Type)
		return
	}

	text := strings.TrimSpace(update.Message.Text)

	// /start <token>
	if strings.HasPrefix(text, "/start") {
		parts := strings.Fields(text)
		token := ""
		if len(parts) >= 2 {
			token = parts[1]
		}
		if token != "" {
			ok, err := linkContactByInviteToken(db, token, chatID)
			if err != nil {
				log.Printf("telegram link token: %v", err)
				if tg != nil {
					_ = tg.SendMessage(chatID, "❌ Impossible de lier votre compte pour le moment. Réessayez avec le lien d'invitation.")
				}
				return
			}
			if ok {
				log.Printf("telegram: contact linked via invite_token (chat_id=%d)", chatID)
				if tg != nil {
					_ = tg.SendMessage(chatID, "✅ Compte lié à SAFE. Vous recevrez les alertes d'urgence ici.")
				}
				return
			}
			log.Printf("telegram: invite token rejected (chat_id=%d)", chatID)
		}
		// No/invalid token → ask to share phone
		if tg != nil {
			_ = tg.SendContactRequestKeyboard(
				chatID,
				"Bienvenue sur SAFE. Pour lier votre compte, partagez votre numéro de téléphone (celui enregistré comme contact de confiance).",
			)
		}
		return
	}

	// Contact shared via request_contact — require proof of possession.
	if update.Message.Contact != nil {
		if update.Message.From == nil ||
			update.Message.Contact.UserID == 0 ||
			update.Message.Contact.UserID != update.Message.From.ID {
			log.Printf("telegram: rejected phone share without possession proof (chat_id=%d)", chatID)
			if tg != nil {
				_ = tg.RemoveKeyboard(chatID, "❌ Partagez votre propre numéro via le bouton Telegram (pas un contact de l'annuaire).")
			}
			return
		}

		phone := update.Message.Contact.PhoneNumber
		ok, err := linkContactByPhone(db, phone, chatID)
		if err != nil {
			log.Printf("telegram link phone: %v", err)
			return
		}
		if tg != nil {
			if ok {
				_ = tg.RemoveKeyboard(chatID, "✅ Numéro reconnu. Vous êtes lié à SAFE et recevrez les alertes ici.")
			} else {
				_ = tg.RemoveKeyboard(chatID, "❌ Aucun contact SAFE ne correspond à ce numéro. Demandez un nouveau lien d'invitation.")
			}
		}
		return
	}
}

func linkContactByInviteToken(db *sql.DB, token string, chatID int64) (bool, error) {
	res, err := db.Exec(
		`UPDATE contacts SET telegram_chat_id = ?, telegram_linked_at = ?
		 WHERE invite_token = ? AND telegram_chat_id IS NULL`,
		chatID, time.Now().UTC(), token,
	)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

func linkContactByPhone(db *sql.DB, phone string, chatID int64) (bool, error) {
	suffix := phoneSuffix(phone)
	if suffix == "" {
		return false, nil
	}

	// Indexed lookup on the normalized suffix. Only unlinked contacts are
	// considered, so an existing telegram_chat_id cannot be hijacked.
	var contactID int
	err := db.QueryRow(
		`SELECT contact_id FROM contacts
		 WHERE telegram_chat_id IS NULL AND phone_suffix = ?
		 LIMIT 1`, suffix,
	).Scan(&contactID)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}

	res, err := db.Exec(
		`UPDATE contacts SET telegram_chat_id = ?, telegram_linked_at = ?
		 WHERE contact_id = ? AND telegram_chat_id IS NULL`,
		chatID, time.Now().UTC(), contactID,
	)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}
