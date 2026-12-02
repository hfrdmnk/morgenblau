package cutover_test

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/db/sqlite"
	"go.laravel.com/laraveltest"

	"app/models"
	"app/newsletters"
	"app/services"
	"app/tests"
)

const (
	readerDID    = "did:plc:cutoverreader"
	neighbourDID = "did:plc:cutoverneighbour"
	signedInDID  = "did:plc:cutoversignedin"

	blogFeed      = "https://blog.example.com/feed.xml"
	webSourceID   = "k7q2m9x4p3w8r5t6y1z0a2b3c4"
	generatedFeed = "https://app.example.com/feed/" + webSourceID

	weeklySource   = "01JDA0000000000000000WEEK1"
	stoppedSource  = "01JDA0000000000000000STP01"
	weeklyMessage  = "01JDB0000000000000000MSG01"
	stoppedMessage = "01JDB0000000000000000MSG02"
	assetToken     = "01JDC0000000000000000ASSET"
	newsletterSave = "01JDD0000000000000000SAVE1"
	pendingReceipt = "01JDE0000000000000000RCPT1"

	readerLocalPart    = "quiet-otter-harbor"
	neighbourLocalPart = "brave-heron-meadow"
	newsletterDomain   = "news.example"
)

const oldMigrations = "../../../../app/internal/database/migrations"

const oldRows = `
CREATE TABLE goose_db_version (id INTEGER PRIMARY KEY AUTOINCREMENT, version_id INTEGER NOT NULL, is_applied INTEGER NOT NULL, tstamp TIMESTAMP DEFAULT (datetime('now')));
INSERT INTO goose_db_version (version_id, is_applied) VALUES (0, 1), (20261128000000, 1);
CREATE TABLE _litestream_seq (id INTEGER PRIMARY KEY, seq INTEGER);
CREATE TABLE _litestream_lock (id INTEGER);
INSERT INTO _litestream_seq (id, seq) VALUES (1, 42);

INSERT INTO oauth_sessions (did, session_id, data, updated_at) VALUES
	('did:plc:cutoverreader', 'session-reader', X'00010203', '2026-11-22T10:15:30.5Z'),
	('did:plc:cutoversignedin', 'session-signed-in', X'04050607', '2026-11-23T11:00:00.25Z');
INSERT INTO oauth_auth_requests (state, data, created_at, expires_at) VALUES
	('state-1', X'08090a', '2026-11-23T11:00:00.1Z', '2026-11-23T11:10:00.1Z');

INSERT INTO user_settings (did, public_following, updated_at) VALUES
	('did:plc:cutoverreader', 1, '2026-11-05T09:00:00Z'),
	('did:plc:cutoverneighbour', 0, '2026-11-06T09:00:00Z');

INSERT INTO feeds (feed_url, kind, site_url, title, etag, last_modified, last_fetched_at, icon_url, icon_fetched_at, created_at, updated_at, consecutive_failures, next_fetch_at, orphaned_at, lone_failures, channel_gone_at) VALUES
	('https://blog.example.com/feed.xml', 'rss', 'https://blog.example.com/', 'Example Blog', '"v1"', 'Fri, 20 Nov 2026 08:00:00 GMT', '2026-11-20T08:00:00Z', 'https://blog.example.com/icon.png', '2026-11-20T08:00:01Z', '2026-11-01T08:00:00Z', '2026-11-20T08:00:00Z', 0, '2026-11-20T08:30:00Z', NULL, 0, NULL),
	('https://app.example.com/feed/k7q2m9x4p3w8r5t6y1z0a2b3c4', 'rss', 'https://news.example.com/', 'Example News', NULL, NULL, '2026-11-20T08:05:00Z', NULL, NULL, '2026-11-02T08:00:00Z', '2026-11-20T08:05:00Z', 2, '2026-11-20T09:05:00Z', NULL, 1, NULL);

INSERT INTO feed_entries (id, feed_url, guid, entry_slug, url, title, content_html, content_type, published_at, fetched_at, metadata, extracted_body, record_cid) VALUES
	(41, 'https://blog.example.com/feed.xml', 'https://blog.example.com/posts/dated', 'DatedPost1', 'https://blog.example.com/posts/dated', 'A dated post', '<p>Dated</p>', 'blogpost', '2026-11-19T07:00:00Z', '2026-11-20T08:00:00Z', '{"author":"Example Author","categories":["essays"]}', 'Dated body', NULL),
	(42, 'https://app.example.com/feed/k7q2m9x4p3w8r5t6y1z0a2b3c4', 'https://news.example.com/posts/undated', 'UndatedPst', 'https://news.example.com/posts/undated', 'An undated post', NULL, 'blogpost', '', '2026-11-20T08:05:00Z', NULL, NULL, NULL);

INSERT INTO video_transcripts (entry_id, video_id, status, transcript, checked_at) VALUES
	(41, 'exampleVid1', 'none', NULL, '2026-11-20T09:00:00Z');

INSERT INTO user_subscriptions (did, rkey, at_uri, feed_url, kind, sidecar_rkey, title, is_primary, tags, created_at, updated_at) VALUES
	('did:plc:cutoverreader', '3blog', 'at://did:plc:cutoverreader/blue.morgen.feed.subscription/3blog', 'https://blog.example.com/feed.xml', 'rss', NULL, 'My Blog', 1, '["Personal","Reading"]', '2026-11-01T08:00:00Z', '2026-11-03T08:00:00Z'),
	('did:plc:cutoverreader', '3news', 'at://did:plc:cutoverreader/blue.morgen.feed.subscription/3news', 'https://app.example.com/feed/k7q2m9x4p3w8r5t6y1z0a2b3c4', 'rss', NULL, NULL, 0, NULL, '2026-11-02T08:00:00Z', '2026-11-02T08:00:00Z'),
	('did:plc:cutoverneighbour', '3nbr', 'at://did:plc:cutoverneighbour/blue.morgen.feed.subscription/3nbr', 'https://blog.example.com/feed.xml', 'rss', NULL, NULL, 0, NULL, '2026-11-04T08:00:00Z', '2026-11-04T08:00:00Z');

INSERT INTO user_saves (did, rkey, at_uri, item_url, feed_url, created_at, updated_at, tags) VALUES
	('did:plc:cutoverreader', '3save', 'at://did:plc:cutoverreader/blue.morgen.feed.save/3save', 'https://blog.example.com/posts/dated', 'https://blog.example.com/feed.xml', '2026-11-19T09:30:00+01:00', '2026-11-20T08:00:00Z', '["later"]'),
	('did:plc:cutoverneighbour', '3nsave', 'at://did:plc:cutoverneighbour/blue.morgen.feed.save/3nsave', 'https://elsewhere.example.com/article', NULL, '2026-11-19T18:45:12.345Z', '2026-11-20T08:00:00Z', NULL);

INSERT INTO newsletter_addresses (did, local_part, created_at) VALUES
	('did:plc:cutoverreader', 'quiet-otter-harbor', '2026-10-30T12:00:00.000000000Z'),
	('did:plc:cutoverneighbour', 'brave-heron-meadow', '2026-10-31T12:00:00.000000000Z');

INSERT INTO newsletter_sources (id, did, source_key, identity_kind, identity_value, title, sender_name, sender_address, status, accept_after, is_primary, tags, first_received_at, last_received_at, created_at, updated_at, unsubscribe_url, deleted_at) VALUES
	('01JDA0000000000000000WEEK1', 'did:plc:cutoverreader', 'list_id:weekly.example.com', 'list_id', 'weekly.example.com', 'Example Weekly', 'Example Weekly', 'hello@weekly.example.com', 'active', NULL, 1, '["News"]', '2026-11-21T07:30:00.123456789Z', '2026-11-21T07:30:00.123456789Z', '2026-11-21T07:30:00.123456789Z', '2026-11-21T07:30:00.123456789Z', 'https://weekly.example.com/unsubscribe/reader-token', NULL),
	('01JDA0000000000000000STP01', 'did:plc:cutoverreader', 'from:digest@letters.example.com', 'from', 'digest@letters.example.com', 'Example Digest', NULL, 'digest@letters.example.com', 'stopped', '2026-11-25T10:00:00.000000000Z', 0, '[]', '2026-11-10T06:00:00.000000000Z', '2026-11-10T06:00:00.000000000Z', '2026-11-10T06:00:00.000000000Z', '2026-11-25T10:00:00.000000000Z', NULL, NULL);

INSERT INTO newsletter_messages (id, did, source_id, entry_slug, dedupe_key, message_id, title, sender_name, sender_address, sent_at, received_at, body_html_blocked, body_html_remote, body_text, has_blocked_remote_images, remote_images_allowed, attachment_summary, storage_bytes, created_at, updated_at) VALUES
	('01JDB0000000000000000MSG01', 'did:plc:cutoverreader', '01JDA0000000000000000WEEK1', 'nlWeekly01', 'message-id:<issue-1@weekly.example.com>', '<issue-1@weekly.example.com>', 'Issue 1', 'Example Weekly', 'hello@weekly.example.com', '2026-11-21T07:00:00.000000000Z', '2026-11-21T07:30:00.123456789Z', '<p>Private issue body</p><img src="/api/newsletter-assets/01JDC0000000000000000ASSET">', '<p>Private issue body</p><img src="https://images.example.com/pixel.png">', 'Private issue body', 1, 0, '[{"filename":"report.pdf","mediaType":"application/pdf","size":1234}]', 2048, '2026-11-21T07:30:00.123456789Z', '2026-11-21T07:30:00.123456789Z'),
	('01JDB0000000000000000MSG02', 'did:plc:cutoverreader', '01JDA0000000000000000STP01', 'nlStopped1', 'message-id:<digest-1@letters.example.com>', '<digest-1@letters.example.com>', 'Digest 1', NULL, 'digest@letters.example.com', NULL, '2026-11-10T06:00:00.000000000Z', '<p><a href="https://letters.example.com/issues/7">View on the web</a></p>', '<p><a href="https://letters.example.com/issues/7">View on the web</a></p>', 'View on the web', 0, 1, NULL, 512, '2026-11-10T06:00:00.000000000Z', '2026-11-12T06:00:00.000000000Z');

INSERT INTO newsletter_inline_assets (token, did, message_id, content_id, media_type, data, content_hash, created_at) VALUES
	('01JDC0000000000000000ASSET', 'did:plc:cutoverreader', '01JDB0000000000000000MSG01', 'logo', 'image/png', X'89504e470d0a1a0a', 'e3b0c44298fc1c14', '2026-11-21T07:30:00.123456789Z');

INSERT INTO newsletter_saves (id, did, message_id, created_at, tags) VALUES
	('01JDD0000000000000000SAVE1', 'did:plc:cutoverreader', '01JDB0000000000000000MSG02', '2026-11-11T08:00:00.000000000Z', '["keep"]');

INSERT INTO newsletter_receipts (id, did, envelope_from, recipient, recipient_local_part, received_at, raw_mime, reserved_bytes, attempts, last_error, next_attempt_at, created_at) VALUES
	('01JDE0000000000000000RCPT1', 'did:plc:cutoverneighbour', 'bounce@sender.example.com', 'brave-heron-meadow@news.example', 'brave-heron-meadow', '2026-12-01T22:00:00.000000000Z', CAST('From: sender@sender.example.com' AS BLOB), 31, 1, 'parse failed once', '2026-12-01T22:05:00.000000000Z', '2026-12-01T22:00:00.000000000Z');

INSERT INTO entry_opens (did, kind, entry_slug, opened_at) VALUES
	('did:plc:cutoverreader', 'feed', 'DatedPost1', '2026-11-20T09:15:00Z'),
	('did:plc:cutoverreader', 'newsletter', 'nlWeekly01', '2026-11-21T08:00:00.000000000Z'),
	('did:plc:cutoverneighbour', 'feed', 'GoneSlug00', '2026-11-18T09:15:00Z');

INSERT INTO web_sources (id, listing_key, listing_url, site_url, title, recipe, health, health_reason, setup_cost, created_by_did, created_at, updated_at, setup_at, setup_health, setup_health_reason, setup_seq, setup_tried_at, last_polled_at, next_poll_at, etag, last_modified, link_set_hash, consecutive_failures, last_checked_at, anchored_by_did, anchored_at, offered_at, served_at) VALUES
	('k7q2m9x4p3w8r5t6y1z0a2b3c4', 'news.example.com/writing', 'https://news.example.com/writing', 'https://news.example.com/', 'Example News', '{"version":1,"item":"article h2 a"}', 'ok', '', '{"usd":0.002}', 'did:plc:cutoverreader', '2026-11-02T08:00:00Z', '2026-11-20T08:05:00Z', '2026-11-02T08:00:00Z', 'ok', '', 3, '2026-11-02T08:00:00Z', '2026-11-20T08:05:00Z', '2026-11-20T08:35:00Z', '"w1"', NULL, 'linkhash1', 0, '2026-11-16T08:00:00Z', 'did:plc:cutoverneighbour', '2026-11-03T08:00:00Z', '', '2026-11-20T07:00:00Z');

INSERT INTO web_source_items (source_id, url, title, published_at, excerpt, first_seen_at, history, position) VALUES
	('k7q2m9x4p3w8r5t6y1z0a2b3c4', 'https://news.example.com/posts/dated', 'A dated generated post', '2026-11-18T00:00:00Z', 'Dated excerpt', '2026-11-18T10:00:00Z', 0, 0),
	('k7q2m9x4p3w8r5t6y1z0a2b3c4', 'https://news.example.com/posts/undated', 'An undated generated post', NULL, '', '2026-11-02T08:00:00Z', 1, 1);

INSERT INTO web_source_polls (id, source_id, polled_at, item_count, urls, titles, url_template, date_frac, title_shape) VALUES
	(7, 'k7q2m9x4p3w8r5t6y1z0a2b3c4', '2026-11-20T08:05:00Z', 2, '["https://news.example.com/posts/dated","https://news.example.com/posts/undated"]', '["A dated generated post","An undated generated post"]', '/posts/*', 0.5, 0.75);

INSERT INTO web_source_repairs (id, source_id, attempted_at, cause, outcome, step, rule, reason, used_model, usd) VALUES
	(3, 'k7q2m9x4p3w8r5t6y1z0a2b3c4', '2026-11-15T08:00:00Z', 'weekly_check', 'false_alarm', 'model', '', 'list unchanged', 1, 0.001);

INSERT INTO web_model_spend (id, spent_at, kind, usd) VALUES
	(11, '2026-11-02T08:00:00Z', 'setup', 0.002);

INSERT INTO web_source_aliases (listing_key, source_id) VALUES
	('news.example.com', 'k7q2m9x4p3w8r5t6y1z0a2b3c4');
`

func newClient(t *testing.T) *laraveltest.Client {
	t.Helper()
	client := tests.New(t, laraveltest.Env(map[string]string{"APP_URL": "https://app.example.com"}))
	services.From(client.Context()).Newsletters = newsletters.Config{Domain: newsletterDomain, WebhookSecret: "example-cutover-webhook-secret"}
	return client
}

func oldDatabase(t *testing.T, extra ...string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "morgenblau.db")
	conn, err := db.Open(db.Config{URL: "sqlite:" + path}, sqlite.Driver)
	if err != nil {
		t.Fatal(err)
	}
	ctx := conn.Context(context.Background())
	migrations, err := filepath.Glob(filepath.Join(oldMigrations, "*.sql"))
	if err != nil || len(migrations) == 0 {
		t.Fatalf("no goose migrations in %s: %v", oldMigrations, err)
	}
	sort.Strings(migrations)
	for _, migration := range migrations {
		source, err := os.ReadFile(migration)
		if err != nil {
			t.Fatal(err)
		}
		up, _, _ := strings.Cut(string(source), "-- +goose Down")
		if _, err := db.Unprepared(ctx, up); err != nil {
			t.Fatalf("%s: %v", filepath.Base(migration), err)
		}
	}
	for _, script := range append([]string{oldRows}, extra...) {
		if _, err := db.Unprepared(ctx, script); err != nil {
			t.Fatal(err)
		}
	}
	if err := conn.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

func importOld(t *testing.T, client *laraveltest.Client, path string, flags ...string) {
	t.Helper()
	client.CommandArgs(append([]string{"cutover:import", "--from", path}, flags...)).AssertSuccessful()
}

func imported(t *testing.T) *laraveltest.Client {
	t.Helper()
	client := newClient(t)
	importOld(t, client, oldDatabase(t))
	return client
}

func reader(t *testing.T, client *laraveltest.Client, did string) models.User {
	t.Helper()
	user, err := db.Table("users").WhereEq("did", did).First[models.User](client.Context())
	if err != nil {
		t.Fatalf("user %s: %v", did, err)
	}
	return user
}

func first[T any](t *testing.T, client *laraveltest.Client, table string, where map[string]any) T {
	t.Helper()
	query := db.Table(table)
	for column, value := range where {
		query = query.WhereEq(column, value)
	}
	row, err := query.Sole[T](client.Context())
	if err != nil {
		t.Fatalf("%s %v: %v", table, where, err)
	}
	return row
}

func count(t *testing.T, client *laraveltest.Client, table string) int {
	t.Helper()
	n, err := db.Table(table).Count(client.Context())
	if err != nil {
		t.Fatal(err)
	}
	return n
}
