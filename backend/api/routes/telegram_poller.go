package routes

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"time"

	"gpe/telegram"
)

// pollTimeoutSec is how long Telegram holds a getUpdates call open when idle.
const pollTimeoutSec = 30

// pollRetryDelay is the pause after a failed getUpdates / deleteWebhook call.
var pollRetryDelay = 5 * time.Second

// updateSource is the subset of telegram.Service used by the polling loop.
type updateSource interface {
	DeleteWebhook(ctx context.Context) error
	GetUpdates(ctx context.Context, offset int, timeoutSec int) ([]json.RawMessage, error)
}

// StartTelegramPolling receives bot updates by long polling instead of a
// webhook: no public HTTPS endpoint is needed. It blocks until ctx is cancelled.
// Telegram allows a single getUpdates consumer per bot, so run one replica.
func StartTelegramPolling(ctx context.Context, db *sql.DB, tg *telegram.Service) {
	if tg == nil {
		return
	}
	pollTelegramUpdates(ctx, db, tg, tg)
}

func pollTelegramUpdates(ctx context.Context, db *sql.DB, tg *telegram.Service, src updateSource) {
	// getUpdates is refused while a webhook is set.
	for {
		err := src.DeleteWebhook(ctx)
		if err == nil {
			break
		}
		log.Printf("telegram polling: deleteWebhook: %v", err)
		if !sleepCtx(ctx, pollRetryDelay) {
			return
		}
	}
	log.Println("Telegram: réception des messages du bot en long polling")

	offset := 0
	for ctx.Err() == nil {
		updates, err := src.GetUpdates(ctx, offset, pollTimeoutSec)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			log.Printf("telegram polling: %v", err)
			if errors.Is(err, telegram.ErrPollingConflict) {
				if err := src.DeleteWebhook(ctx); err != nil {
					log.Printf("telegram polling: deleteWebhook: %v", err)
				}
			}
			if !sleepCtx(ctx, pollRetryDelay) {
				return
			}
			continue
		}

		for _, raw := range updates {
			var update TelegramUpdate
			if err := json.Unmarshal(raw, &update); err != nil {
				// Still advance past it, otherwise the same update is returned forever.
				var head struct {
					UpdateID int `json:"update_id"`
				}
				_ = json.Unmarshal(raw, &head)
				update = TelegramUpdate{UpdateID: head.UpdateID}
				log.Printf("telegram polling: update %d illisible: %v", head.UpdateID, err)
			} else {
				handleTelegramUpdate(db, tg, update)
			}
			if update.UpdateID >= offset {
				offset = update.UpdateID + 1
			}
		}
	}
}

// sleepCtx waits for d, returning false if ctx is cancelled first.
func sleepCtx(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}
