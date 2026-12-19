package migrations

import "go.laravel.com/db"

var All = []db.Migration{
	{Name: "0001_01_01_000000_create_users_table", Run: createUsersTable},
	{Name: "0001_01_01_000001_create_cache_table", Run: createCacheTable},
	{Name: "0001_01_01_000002_create_jobs_table", Run: createJobsTable},
	{Name: "2026_12_02_000000_create_oauth_tables", Run: createOAuthTables},
	{Name: "2026_12_02_000001_create_feed_tables", Run: createFeedTables},
	{Name: "2026_12_02_000002_create_reading_tables", Run: createReadingTables},
	{Name: "2026_12_02_000003_create_newsletter_tables", Run: createNewsletterTables},
	{Name: "2026_12_02_000004_create_entry_opens_table", Run: createEntryOpensTable},
	{Name: "2026_12_02_000005_create_web_source_tables", Run: createWebSourceTables},
	{Name: "2026_12_02_000006_create_sync_runs_table", Run: createSyncRunsTable},
	{Name: "2026_12_02_100000_coalesce_reader_syncs", Run: coalesceReaderSyncs},
	{Name: "2026_12_05_112217_add_https_check_to_feeds", Run: addHttpsCheckToFeeds},
	{Name: "2026_12_05_140554_drop_video_transcripts_table", Run: dropVideoTranscriptsTable},
	{Name: "2026_12_11_120000_add_storage_to_users", Run: addStorageToUsers},
	{Name: "2026_12_11_180000_add_private_moves", Run: addPrivateMoves},
	{Name: "2026_12_19_120000_create_collections_table", Run: createCollectionsTable},
}
