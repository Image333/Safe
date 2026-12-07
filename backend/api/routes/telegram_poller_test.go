package routes

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
)

// fakeUpdateSource serves one batch of updates, then records the next offset
// requested and stops the loop.
type fakeUpdateSource struct {
	batch      []json.RawMessage
	calls      int
	nextOffset int
	cancel     context.CancelFunc
}

func (f *fakeUpdateSource) DeleteWebhook(context.Context) error { return nil }

func (f *fakeUpdateSource) GetUpdates(ctx context.Context, offset int, _ int) ([]json.RawMessage, error) {
	f.calls++
	if f.calls == 1 {
		return f.batch, nil
	}
	f.nextOffset = offset
	f.cancel()
	return nil, ctx.Err()
}

// TestPollTelegramUpdates_LinksAndAdvancesOffset: a polled /start links the
// contact like the webhook does, and a malformed update is skipped without
// blocking the queue.
func TestPollTelegramUpdates_LinksAndAdvancesOffset(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("mock DB init: %s", err)
	}
	t.Cleanup(func() { db.Close() })

	mock.ExpectExec(`UPDATE contacts SET telegram_chat_id`).
		WithArgs(int64(42), sqlmock.AnyArg(), "invite-abc").
		WillReturnResult(sqlmock.NewResult(0, 1))

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	src := &fakeUpdateSource{
		cancel: cancel,
		batch: []json.RawMessage{
			json.RawMessage(`{"update_id":10,"message":{"message_id":1,"text":"/start invite-abc","chat":{"id":42,"type":"private"},"from":{"id":99}}}`),
			json.RawMessage(`{"update_id":11,"message":"not-an-object"}`),
		},
	}

	pollTelegramUpdates(ctx, db, nil, src)

	if src.nextOffset != 12 {
		t.Errorf("expected next offset 12, got %d", src.nextOffset)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unmet SQL expectations: %s", err)
	}
}
