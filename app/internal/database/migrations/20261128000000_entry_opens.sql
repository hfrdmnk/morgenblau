-- +goose Up
-- +goose StatementBegin
CREATE TABLE entry_opens (
    did        TEXT NOT NULL,
    kind       TEXT NOT NULL CHECK (kind IN ('feed', 'newsletter')),
    entry_slug TEXT NOT NULL,
    opened_at  TEXT NOT NULL,
    PRIMARY KEY (did, kind, entry_slug)
);

CREATE TRIGGER feed_entries_delete_opens AFTER DELETE ON feed_entries
BEGIN
    DELETE FROM entry_opens WHERE kind = 'feed' AND entry_slug = old.entry_slug;
END;

CREATE TRIGGER newsletter_messages_delete_opens AFTER DELETE ON newsletter_messages
BEGIN
    DELETE FROM entry_opens WHERE did = old.did AND kind = 'newsletter' AND entry_slug = old.entry_slug;
END;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TRIGGER IF EXISTS newsletter_messages_delete_opens;
DROP TRIGGER IF EXISTS feed_entries_delete_opens;
DROP TABLE IF EXISTS entry_opens;
-- +goose StatementEnd
