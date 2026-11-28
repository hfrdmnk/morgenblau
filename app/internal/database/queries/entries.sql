-- name: UpsertFeedEntry :exec
-- keep_undated = 1 stores an undated entry with an empty published_at, which no digest day matches, instead of its first-seen time.
-- A stored date only moves earlier: feeds that bump the date on every edit must not resurface a post on a later digest day.
INSERT INTO feed_entries (feed_url, guid, entry_slug, url, title, content_html, content_type, published_at, fetched_at, metadata)
VALUES (
    sqlc.arg(feed_url), sqlc.arg(guid), sqlc.arg(entry_slug), sqlc.arg(url),
    sqlc.arg(title), sqlc.arg(content_html), sqlc.arg(content_type),
    COALESCE(
        (SELECT published_at FROM feed_entries WHERE feed_url = sqlc.arg(feed_url) AND guid = sqlc.arg(guid)
            AND published_at >= CAST(sqlc.narg(date_from) AS TEXT) AND published_at < CAST(sqlc.narg(date_until) AS TEXT)),
        MIN(NULLIF(CAST(sqlc.arg(published_at) AS TEXT), ''),
            NULLIF((SELECT published_at FROM feed_entries WHERE feed_url = sqlc.arg(feed_url) AND guid = sqlc.arg(guid)), '')),
        NULLIF(CAST(sqlc.arg(published_at) AS TEXT), ''),
        (SELECT published_at FROM feed_entries WHERE feed_url = sqlc.arg(feed_url) AND guid = sqlc.arg(guid)),
        CASE WHEN CAST(sqlc.arg(keep_undated) AS INTEGER) = 1 THEN '' ELSE sqlc.arg(fetched_at) END),
    sqlc.arg(fetched_at), sqlc.arg(metadata)
)
ON CONFLICT (feed_url, guid) DO UPDATE SET
    url          = excluded.url,
    title        = excluded.title,
    content_html = excluded.content_html,
    content_type = excluded.content_type,
    published_at = excluded.published_at,
    fetched_at   = excluded.fetched_at,
    metadata     = excluded.metadata;

-- name: UpsertStandardfeedEntry :exec
-- Standardfeed counterpart to UpsertFeedEntry. Unlike the rss upsert it owns
-- extracted_body and record_cid on conflict: a CID change must reset the
-- cached readability body (path-ful docs pass NULL) or refresh the plaintext
-- fallback (path-less docs pass the new textContent).
INSERT INTO feed_entries (feed_url, guid, entry_slug, url, title, content_html, content_type, published_at, fetched_at, metadata, extracted_body, record_cid)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (feed_url, guid) DO UPDATE SET
    url            = excluded.url,
    title          = excluded.title,
    content_html   = excluded.content_html,
    content_type   = excluded.content_type,
    published_at   = excluded.published_at,
    fetched_at     = excluded.fetched_at,
    metadata       = excluded.metadata,
    extracted_body = excluded.extracted_body,
    record_cid     = excluded.record_cid;

-- name: ListFeedEntriesForDiff :many
SELECT guid, record_cid FROM feed_entries WHERE feed_url = ?;

-- name: DeleteFeedEntry :exec
DELETE FROM feed_entries WHERE feed_url = ? AND guid = ?;

-- name: GetFeedEntryBySlug :one
SELECT id, feed_url, guid, entry_slug, url, title, content_html, content_type, published_at, fetched_at, metadata, extracted_body, record_cid
FROM feed_entries WHERE entry_slug = ?;

-- name: UpdateFeedEntryExtractedBody :exec
UPDATE feed_entries SET extracted_body = ? WHERE id = ?;

-- name: ListDigestForUser :many
SELECT
    e.id, e.feed_url, e.guid, e.entry_slug, e.url, e.title, e.content_html, e.content_type,
    e.published_at, e.fetched_at, e.metadata, e.extracted_body,
    us.rkey AS subscription_rkey,
    us.is_primary,
    us.title AS feed_title,
    f.title AS catalog_title,
    f.site_url AS feed_site_url,
    f.icon_url AS feed_icon_url
FROM feed_entries e
JOIN feeds f ON f.feed_url = e.feed_url
JOIN user_subscriptions us ON us.feed_url = e.feed_url
WHERE us.did = ?
  AND e.published_at >= ?
  AND e.published_at < ?
ORDER BY e.published_at DESC, e.id DESC;

-- name: ListCatchupCandidatesForUser :many
SELECT
    e.id, e.feed_url, e.entry_slug, e.url, e.title, e.content_html, e.content_type,
    e.published_at, e.metadata,
    us.rkey AS subscription_rkey,
    us.is_primary,
    us.title AS feed_title,
    f.title AS catalog_title,
    f.site_url AS feed_site_url,
    f.icon_url AS feed_icon_url,
    CAST(COALESCE((
        SELECT MAX(p.published_at) FROM feed_entries p
        WHERE p.feed_url = e.feed_url AND p.published_at < e.published_at
    ), '') AS TEXT) AS previous_published_at,
    (
        SELECT COUNT(*) FROM feed_entries c
        WHERE c.feed_url = e.feed_url AND c.published_at >= sqlc.arg(frequency_since) AND c.published_at < sqlc.arg(until)
    ) AS recent_post_count,
    EXISTS (
        SELECT 1 FROM entry_opens o
        WHERE o.did = us.did AND o.kind = 'feed' AND o.entry_slug = e.entry_slug AND o.opened_at < sqlc.arg(until)
    ) AS opened
FROM feed_entries e
JOIN feeds f ON f.feed_url = e.feed_url
JOIN user_subscriptions us ON us.feed_url = e.feed_url
WHERE us.did = sqlc.arg(did)
  AND e.published_at >= sqlc.arg(since)
  AND e.published_at < sqlc.arg(until)
ORDER BY e.published_at DESC, e.id DESC;

-- name: MarkFeedEntryOpened :execrows
INSERT INTO entry_opens (did, kind, entry_slug, opened_at)
SELECT us.did, 'feed', e.entry_slug, sqlc.arg(opened_at)
FROM feed_entries e
JOIN user_subscriptions us ON us.feed_url = e.feed_url AND us.did = sqlc.arg(did)
WHERE e.entry_slug = sqlc.arg(entry_slug)
ON CONFLICT (did, kind, entry_slug) DO UPDATE SET opened_at = entry_opens.opened_at;

-- name: ListEntriesForSource :many
-- Entries from a single feed, newest first, bounded by limit. The join to
-- user_subscriptions doubles as an ownership filter; the handler still
-- distinguishes "not subscribed" from "no posts" via a separate lookup.
SELECT
    e.id, e.feed_url, e.guid, e.entry_slug, e.url, e.title, e.content_html, e.content_type,
    e.published_at, e.fetched_at, e.metadata, e.extracted_body,
    us.title AS feed_title,
    f.title AS catalog_title,
    f.site_url AS feed_site_url,
    f.icon_url AS feed_icon_url
FROM feed_entries e
JOIN feeds f ON f.feed_url = e.feed_url
JOIN user_subscriptions us ON us.feed_url = e.feed_url AND us.did = sqlc.arg(did)
WHERE e.feed_url = sqlc.arg(feed_url)
ORDER BY e.published_at DESC, e.id DESC
LIMIT sqlc.arg(limit);
