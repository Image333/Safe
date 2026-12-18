-- A single Telegram account can be the trusted contact of several SAFE users
-- (or be re-added by the same user), so each of those contact rows must be able
-- to hold the same chat id. The unique index made the /start link fail
-- silently for every row after the first one.
DROP INDEX IF EXISTS idx_contacts_telegram_chat_id ON contacts;
CREATE INDEX IF NOT EXISTS idx_contacts_telegram_chat_id ON contacts (telegram_chat_id);
