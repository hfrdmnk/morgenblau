# Laws

These are the app's invariants. [SPEC.md](../SPEC.md) owns the product rules; the files linked below own the implementation. `go test ./...` checks every law on every change, including code outside a changed-file diff. Paths are relative to `app/`.

## 1. The reader's PDS owns their reading records

Feed subscriptions and URL saves commit to the reader's PDS, as public records or, for a private reader, in their `blue.morgen.personal` space, before the `subscriptions` and `saves` tables change. A mutation request makes at most one PDS commit, either one record or several in one `applyWrites`, so a reported failure means nothing committed. A customized Standardfeed follow and the removal of one with a sidecar are the exception where the store holding the sidecar refuses one commit: they take two, the space sidecar first when following and the public existence records first when removing, so a failure leaves only an orphaned sidecar that reconciliation removes, and a failed second commit dispatches the repair sync at once. A failed mirror cannot turn a committed write into a reported failure; it dispatches `events.ReaderNeedsSync{Trigger: SyncRepair}` and reconciliation catches up. OPML import is the bulk exception: one commit per source, and every source's outcome is reported. A private reader never writes a public subscription or save: a write their space refuses fails, and nothing falls back to the public repository. The switch to private is the one job that writes outside a request: it copies public records into the space in batches of at most 200 and deletes a public record only once the space lists it or the reader removed the copy, and while it runs the reader's own writes take the same lock and remember a key before its record leaves the space; a delete of a record that is still only public, inside a commit to the space, is remembered once that commit lands and left to the job. One commit never spans the space and the public repository. A sync only mirrors the PDS, with one exception: it rewrites a reader's subscription and save records to move an http feed URL to the https URL that serves the same feed, in one `applyWrites` conditioned on the head of the store that holds the records: the repository head, for a private reader the space revision read just before the write, since space methods take no swap, and during a move both. It mirrors only after the PDS takes it.

[`pds/pds.go`](pds/pds.go) owns `Gate`, `OneCommitPerRequest`, `WithBudgetOf`, `ApplyWritesInTurn` and `CommitThenMirror`; [`pds/storage.go`](pds/storage.go) owns each reader's storage mode and `ReaderRepo`, which routes their writes; the write paths live in [`actions/`](actions/) and register in `routes/`.

**Enforced by:**

- Both storage modes: the route checks below run every `pdsRoutes` row once for a public reader and once for a private one, and fail when a private row writes a subscription or save to the public repository or commits nothing to the space. Rows marked `split` may take one more commit for a private reader, and no more.
- Private stays private: `TestAPrivateReaderNeverFallsBackToPublicRecords` in [`tests/feature/sources/storage_test.go`](tests/feature/sources/storage_test.go) drives every write against a space that answers `MethodNotImplemented` or a missing permission and expects a reported failure, no commit and no change to the index; `TestASyncNeverMakesAPrivateReaderPublic` in `tests/feature/sync/private_test.go` does the same for a sync. `TestAPrivateBatchNeverMixesSpaceAndPublicRecords` in `atprepo/private_test.go` refuses a split commit before any request.
- The switch to private: `TestTheSwitchMovesEveryReadableRecordIntoTheSpaceAndLeavesNothingPublic`, `TestASaveAnEditAndADeleteDuringTheMoveAllStayPrivate`, `TestAMoveThatFailsPartwayRerunsAndRemovesWhatTheReaderDeletedMeanwhile`, `TestAnEditedThenDeletedRecordDoesNotComeBack`, `TestAReaderFollowsAndRemovesACustomizedPublicationDuringTheMove`, `TestOneCommitDuringTheMoveCanDropAPublicDuplicateBesideARecordInTheSpace`, `TestARefusedCommitDuringTheMoveKeepsThePublicDuplicateListed`, `TestAMoveThatTheHostRefusesPausesAndResumes` and `TestAMoveFailsWhenAPauseDidNotHelp` in [`tests/feature/sync/move_test.go`](tests/feature/sync/move_test.go) drive [`pds/move.go`](pds/move.go): no valid record is deleted before the space lists it unless the reader removed its copy, nothing unreadable enters the space, and no public subscription or save is left.
- One commit per budget: the `TestGate*`, `TestBulkBudget*`, `TestEachBudgetIsIndependent` and `TestReadsNeverSpendTheBudget` tests in [`pds/pds_test.go`](pds/pds_test.go).
- Every PDS route is budgeted and driven: `TestEveryPDSRouteCarriesTheBudgetAndIsDrivenByTheRouteChecks` in [`tests/feature/sources/law1_test.go`](tests/feature/sources/law1_test.go) fails when a route whose handler reaches the PDS lacks `pds.OneCommitPerRequest` or `readers.HoldSession`, or is missing from the `pdsRoutes` table. `TestPDSRoutesCommitAtMostOnceThenMirror` drives every row through the real routes against a counting PDS; bulk rows (import) check the per-source budget and that each failure is reported.
- PDS first: `TestReadingIndexWritesRunOnlyAsCommitThenMirrorMirrors` in [`pds/law_test.go`](pds/law_test.go) parses the app and fails on any SQL or query-builder write to `subscriptions` or `saves` outside a `pds.CommitThenMirror` mirror closure, following unexported helpers to their call sites. `syncengine/` and `database/` are exempt. `TestPDSRoutesLeaveTheIndexUntouchedWhenTheCommitFails` proves it per route.
- Two commits only where the store refuses one: `TestAFailedCustomizedFollowLeavesOnlyAPrivateOrphanThatTheSyncRemoves` in [`tests/feature/sync/private_test.go`](tests/feature/sync/private_test.go) refuses the second commit and expects the sidecar in the space first, no public follow, nothing mirrored, a repair sync asked for, and the orphan gone after it; `TestAHalfLandedRemovalOfACustomizedFollowAsksForTheRepairSync` does the same for a removal. `TestAPrivateConditionalWriteToAPublicCollectionIsCheckedAgainstThePublicHead` in `atprepo/private_test.go` keeps a conditional write on the head of its own store.
- Several records, one transaction: `TestAnExistenceAndSidecarPairIsOneAtomicWrite` and `TestDeletingAStandardSubscriptionRemovesDuplicatesAndTheSidecarInOneCommit` in [`actions/sidecar_test.go`](actions/sidecar_test.go), and `TestRemovingAPublicationDeletesDuplicatesAndTheSidecarInOneCommit` in `tests/feature/sources/destroy_test.go`.
- Mirror failures stay committed: `TestCommitThenMirror` in `pds/pds_test.go` and `TestPDSRoutesReportACommittedWriteWhenTheMirrorFails`, which expects a clean redirect and one repair dispatch.
- The sync's only record write: `TestTheSyncRewritesAReadersRecordsOnlyToMoveThemToHTTPS` in [`syncengine/laws_test.go`](syncengine/laws_test.go) fails on any record write in `syncengine/` outside `Engine.upgradeToHTTPS`. `TestARecordChangedDuringTheUpgradeIsLeftForTheNextSync` in [`tests/feature/sync/https_test.go`](tests/feature/sync/https_test.go) proves a moved head or space revision leaves the records and the index alone, and `TestTheSyncMovesAPrivateReadersRecordsToTheHTTPSFeedInTheirSpace` that a private reader's rewrite is one commit in their space.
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

## 4. Another app's private list is read once, with a grant sign-in never asks for

Importing from Skyreader or Glean reads that app's private list only after the reader agrees in Morgenblau and then on their host's consent screen, with a read-only `space:` scope for that one space. Sign-in never requests it and `blue.morgen.access` never grants it. The token reads the list in the request that receives it, is revoked there, and never reaches `oauth_sessions`, so no queued job or later request can use it. Morgenblau never writes to another app's space.

[`oauth/scopes/scopes.go`](oauth/scopes/scopes.go) owns `ImportLists` and the declared scopes; [`oauth/grants/grants.go`](oauth/grants/grants.go) owns the trip and keeps its token in memory; [`handlers/importgrants/`](handlers/importgrants/) owns the routes, and `PrepareGrantedImport` in [`actions/imports.go`](actions/imports.go) only lists records.

**Enforced by:**

- Sign-in asks for nothing else: `TestOrdinarySignInNeverAsksForAnotherAppsList` in [`tests/feature/oauth_client_test.go`](tests/feature/oauth_client_test.go) captures the scopes the real sign-in and the real import trip send to the host, and expects a stray import callback to store no session.
- One read, then revoked: `TestAPrivateSkyreaderListIsImportedAfterTheReaderAllowsIt` in [`tests/feature/settings/import_private_test.go`](tests/feature/settings/import_private_test.go) expects nothing requested before the reader agrees, the grant revoked once read, no new stored session and no commit.

An intentional change to a law updates [SPEC.md](../SPEC.md), this file, and the checks that enforce it together.
