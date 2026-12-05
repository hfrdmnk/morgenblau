# Laws

These are the app's invariants. [SPEC.md](../SPEC.md) owns the product rules; the files linked below own the implementation. `go test ./...` checks every law on every change, including code outside a changed-file diff. Paths are relative to `app/`.

## 1. The reader's PDS owns public reading records

Feed subscriptions and URL saves commit to the reader's PDS before the `subscriptions` and `saves` tables change. A mutation request makes at most one PDS commit, either one record or several in one `applyWrites`, so a reported failure means nothing committed. A failed mirror cannot turn a committed write into a reported failure; it dispatches `events.ReaderNeedsSync{Trigger: SyncRepair}` and reconciliation catches up. OPML import is the bulk exception: one commit per source, and every source's outcome is reported. A sync only mirrors the PDS, with one exception: it rewrites a reader's subscription and save records to move an http feed URL to the https URL that serves the same feed, in one `applyWrites` conditioned on the repository head, and mirrors only after the PDS takes it.

[`pds/pds.go`](pds/pds.go) owns `Gate`, `OneCommitPerRequest`, `WithBudgetOf` and `CommitThenMirror`; the write paths live in [`actions/`](actions/) and register in `routes/`.

**Enforced by:**

- One commit per budget: the `TestGate*`, `TestBulkBudget*`, `TestEachBudgetIsIndependent` and `TestReadsNeverSpendTheBudget` tests in [`pds/pds_test.go`](pds/pds_test.go).
- Every PDS route is budgeted and driven: `TestEveryPDSRouteCarriesTheBudgetAndIsDrivenByTheRouteChecks` in [`tests/feature/sources/law1_test.go`](tests/feature/sources/law1_test.go) fails when a route whose handler reaches the PDS lacks `pds.OneCommitPerRequest` or `readers.HoldSession`, or is missing from the `pdsRoutes` table. `TestPDSRoutesCommitAtMostOnceThenMirror` drives every row through the real routes against a counting PDS; bulk rows (import) check the per-source budget and that each failure is reported.
- PDS first: `TestReadingIndexWritesRunOnlyAsCommitThenMirrorMirrors` in [`pds/law_test.go`](pds/law_test.go) parses the app and fails on any SQL or query-builder write to `subscriptions` or `saves` outside a `pds.CommitThenMirror` mirror closure, following unexported helpers to their call sites. `syncengine/` and `database/` are exempt. `TestPDSRoutesLeaveTheIndexUntouchedWhenTheCommitFails` proves it per route.
- Several records, one transaction: `TestAnExistenceAndSidecarPairIsOneAtomicWrite` and `TestDeletingAStandardSubscriptionRemovesDuplicatesAndTheSidecarInOneCommit` in [`actions/sidecar_test.go`](actions/sidecar_test.go), and `TestRemovingAPublicationDeletesDuplicatesAndTheSidecarInOneCommit` in `tests/feature/sources/destroy_test.go`.
- Mirror failures stay committed: `TestCommitThenMirror` in `pds/pds_test.go` and `TestPDSRoutesReportACommittedWriteWhenTheMirrorFails`, which expects a clean redirect and one repair dispatch.
- The sync's only record write: `TestTheSyncRewritesAReadersRecordsOnlyToMoveThemToHTTPS` in [`syncengine/laws_test.go`](syncengine/laws_test.go) fails on any record write in `syncengine/` outside `Engine.upgradeToHTTPS`. `TestARecordChangedDuringTheUpgradeIsLeftForTheNextSync` in [`tests/feature/sync/https_test.go`](tests/feature/sync/https_test.go) proves a moved head leaves the records and the index alone.
- Reconciliation on entry: `TestAnAuthenticatedFullPageLoadReconcilesTheReadersRecords` and `TestSigningInStartsAReaderSync` in [`tests/feature/sync/reconcile_test.go`](tests/feature/sync/reconcile_test.go).

## 2. A completed sync means the local reading index caught up

A reader sync reaches `done` in `sync_runs` only after subscriptions and saves have both reconciled and committed. A PDS listing taken before a mirror write cannot erase that newer write. Sidecar cleanup retries; a failed feed fetch does not fail a reconciled sync.

[`syncengine/`](syncengine/) owns reconciliation; [`actions/sync.go`](actions/sync.go) and `jobs/` own the runs.

**Enforced by:**

- Done needs every commit: `TestAReaderSyncReachesDoneOnlyThroughFinishSync` and `TestCommitProofIsMintedOnlyByReconcileCollection` in [`syncengine/laws_test.go`](syncengine/laws_test.go).
- A failed commit is a failed sync: `TestReconcileCollectionCommitProofOnlyAfterTheTransactionCommits` in `syncengine/reconcile_test.go`, and `TestAReconcileTransactionThatDoesNotCommitFailsTheSync`, `TestASyncFailsWhenTheSaveMirrorDoesNotReconcile` and `TestASyncFailsWhenTheSubscriptionMirrorDoesNotReconcile` in [`tests/feature/sync/laws_test.go`](tests/feature/sync/laws_test.go).
- Stale listings: `TestEveryReconcilePassCarriesTheListingGuard`, the `TestReconcileCollectionSpares*` and `TestReconcileCollectionDoesNotResurrectARowDeletedDuringTheListing` tests, `TestAStaleSubscriptionListingKeepsMirrorWritesInBothPasses` and `TestAStaleSaveListingKeepsASaveMirroredInTheSnapshotSecond`.
- Retryable side work: `TestFeedFetchFailuresDoNotFailTheSync`, `TestASidecarCleanupFailureDoesNotFailTheSync` and `TestAFailedSidecarCleanupIsRetriedOnTheNextSync`.

## 3. Newsletter data stays private to its reader

Newsletter addresses, sources, messages, assets and saves are server-owned and scoped by `user_id` in both queries and foreign keys. They never enter the PDS or the shared feed tables. A newsletter save stays private even when the message has a public web URL. Remote images stay blocked until the reader allows them for that message. Newsletter opens share `entry_opens` with feed opens; it holds no content.

[`newsletters/`](newsletters/) owns the queries and behaviour; the schema lives in `database/migrations/`.

**Enforced by:**

- Relational owner scoping: `TestEveryNewsletterTableIsOwnerScopedBySchema` in [`tests/feature/newsletters/schema_test.go`](tests/feature/newsletters/schema_test.go), including cross-owner inserts the schema refuses.
- Owner filters in every query and one owning package: `TestNewsletterQueriesAreScopedByOwner`, `TestNewsletterTablesAreReachedOnlyThroughTheNewslettersPackage`, `TestNewsletterPackageCannotReachPDSOrSharedFeedTables` and `TestOnlyHandlersAndWiringImportNewsletters` in [`newsletters/law_test.go`](newsletters/law_test.go).
- Not found for anyone else: `TestAnotherReadersNewsletterIsNotFoundOnEveryVerb` and `TestInlineAssetsAreServedOnlyToTheirReaderAndNeverCached` in `tests/feature/newsletters/reader_test.go`, and `TestTheReaderShowsANewsletterIssueOnlyToItsOwner` in `tests/feature/reading/entries_test.go`.
- Private saves: `TestNewsletterSaveStaysPrivateWhenTheMessageHasAPublicWebURL`.
- Remote images: `TestBlockedNewsletterBodyFetchesNothingRemote` in `newsletters/mime_test.go`, `TestRemoteImagePermissionIsRememberedPerMessage` and `TestRemoteImagesLoadOnlyForTheMessageTheReaderAllows`.

## 4. YouTube transcripts stay in the reader

Caption text fetched from YouTube is shown only in the in-app reader. It never enters the PDS, a digest or list response, a generated feed, OPML, a public page or an export, and only a reader who follows the feed triggers a fetch.

[`youtube/`](youtube/) fetches; `video_transcripts` stores; [`handlers/transcripts/`](handlers/transcripts/) is the one reader.

**Enforced by:**

- One reader, own queries: `TestVideoTranscriptsReachOnlyTheReaderEndpoint` and `TestVideoTranscriptsStayInTheirOwnQueries` in [`handlers/transcripts/law_test.go`](handlers/transcripts/law_test.go).
- One holder: `TestOnlyTheTranscriptHandlerAndServicesImportYouTube` in [`youtube/boundary_test.go`](youtube/boundary_test.go).
- Only followers fetch: `TestNothingIsFetchedForAReaderWhoDoesNotFollowTheFeed` in [`tests/feature/reading/transcripts_test.go`](tests/feature/reading/transcripts_test.go).

An intentional change to a law updates [SPEC.md](../SPEC.md), this file, and the checks that enforce it together.
