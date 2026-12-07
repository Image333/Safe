-- Restore the unique index. Fails if several contacts share a chat id: unlink
-- the duplicates first.
DROP INDEX IF EXISTS idx_contacts_telegram_chat_id ON contacts;
CREATE UNIQUE INDEX IF NOT EXISTS idx_contacts_telegram_chat_id ON contacts (telegram_chat_id);
