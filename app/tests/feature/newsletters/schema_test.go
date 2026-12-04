package newsletters_test

import (
	"context"
	"strings"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/str"

	"app/newsletters"
)

func TestEveryNewsletterTableIsOwnerScopedBySchema(t *testing.T) {
	client := newClient(t)
	ctx := client.Context()
	alice, aliceAddress := newReader(t, client)
	bob, _ := newReader(t, client)
	aliceSource := seedSource(t, ctx, alice.ID, "Example Weekly", newsletters.SourceActive)
	aliceMessage := seedMessage(t, ctx, alice.ID, aliceSource, "Issue 1", testNow)
	bobSource := seedSource(t, ctx, bob.ID, "Example Daily", newsletters.SourceActive)
	now := testNow
	aliceLocalPart, _, _ := strings.Cut(aliceAddress, "@")

	for table, row := range map[string]db.Values{
		"newsletter_messages": {
			"id": str.ULID(), "user_id": bob.ID, "source_id": aliceSource, "slug": "bob-into-alice", "dedupe_key": "bob-into-alice",
			"received_at": now, "created_at": now, "updated_at": now,
		},
		"newsletter_saves": {"id": str.ULID(), "user_id": bob.ID, "message_id": aliceMessage, "created_at": now},
		"newsletter_inline_assets": {
			"token": str.ULID(), "user_id": bob.ID, "message_id": aliceMessage, "content_id": "logo",
			"media_type": "image/png", "data": []byte("png"), "content_hash": "hash", "created_at": now,
		},
		"entry_opens": {"user_id": bob.ID, "newsletter_message_id": aliceMessage, "opened_at": now},
		"newsletter_receipts": {
			"id": str.ULID(), "user_id": bob.ID, "envelope_from": "bounce@example.com", "recipient": aliceAddress,
			"recipient_local_part": aliceLocalPart, "received_at": now, "raw_mime": []byte("raw"), "reserved_bytes": 3, "created_at": now,
		},
	} {
		err := db.Transaction(ctx, func(ctx context.Context) error { return db.Table(table).Insert(ctx, row) })
		if err == nil || !strings.Contains(err.Error(), "foreign key") {
			t.Errorf("%s: inserting a row for another owner's parent = %v, want a foreign key violation", table, err)
		}
	}

	if id := seedMessage(t, ctx, bob.ID, bobSource, "Issue 1", testNow); id == "" {
		t.Fatal("bob could not store a message under his own source")
	}
}
