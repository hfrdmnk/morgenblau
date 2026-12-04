package library_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"go.laravel.com/db"

	"app/database/factories"
	"app/lexicon"
	"app/models"
	"app/tests"
)

const (
	examplePost = "https://blog.example.com/post"
	exampleFeed = "https://blog.example.com/feed.xml"
)

func TestSavingAURLCommitsTheRecordThenMirrorsIt(t *testing.T) {
	e := signIn(t)

	res := follow(t, e.reader, http.MethodPost, "/saves", map[string]any{"itemUrl": " " + examplePost + " ", "feedUrl": exampleFeed})

	res.AssertInertia("Library/Index")
	rkey := res.Flash[string]("saved.rkey")
	commits := e.pds.Commits()
	if len(commits) != 1 || commits[0].Method != "com.atproto.repo.createRecord" {
		t.Fatalf("commits = %+v, want one createRecord", commits)
	}
	record := e.pds.Records(lexicon.Save)[rkey]
	if record["itemUrl"] != examplePost || record["feedUrl"] != exampleFeed || record["createdAt"] == nil {
		t.Errorf("record = %v", record)
	}
	e.client.AssertDatabaseHas("saves", db.Values{
		"user_id": e.user.ID, "rkey": rkey, "at_uri": "at://" + e.user.DID + "/" + lexicon.Save + "/" + rkey,
		"item_url": examplePost, "feed_url": exampleFeed,
	})
	res.AssertFlash("saved.tags", []string{})
}

func TestSavingAURLWithoutAFeedLeavesTheFeedOut(t *testing.T) {
	e := signIn(t)

	res := follow(t, e.reader, http.MethodPost, "/saves", map[string]any{"itemUrl": examplePost, "feedUrl": ""})

	record := e.pds.Records(lexicon.Save)[res.Flash[string]("saved.rkey")]
	if _, ok := record["feedUrl"]; ok {
		t.Errorf("record = %v, want no feedUrl", record)
	}
	e.client.AssertDatabaseHas("saves", db.Values{"user_id": e.user.ID, "item_url": examplePost, "feed_url": nil})
}

func TestSavingAURLAlreadySavedReturnsTheExistingSave(t *testing.T) {
	e := signIn(t)
	existing := seedSave(t, e, "3laold", examplePost, func(s *models.Save) { s.Tags = db.NewJSON([]string{"design"}) })

	res := follow(t, e.reader, http.MethodPost, "/saves", map[string]any{"itemUrl": examplePost})

	res.AssertFlash("saved", map[string]any{"rkey": existing.Rkey, "tags": []string{"design"}})
	if commits := e.pds.Commits(); len(commits) != 0 {
		t.Errorf("commits = %+v, want none for a URL already saved", commits)
	}
	e.client.AssertDatabaseCount("saves", 1)
}

func TestAnotherReadersSaveOfTheSameURLDoesNotCount(t *testing.T) {
	e := signIn(t)
	e.client.Create(factories.Save, func(s *models.Save) { s.ItemURL = examplePost })

	res := follow(t, e.reader, http.MethodPost, "/saves", map[string]any{"itemUrl": examplePost})

	if rkey := res.Flash[string]("saved.rkey"); len(e.pds.Records(lexicon.Save)) != 1 || e.pds.Records(lexicon.Save)[rkey] == nil {
		t.Errorf("records = %v, want the reader's own new save", e.pds.Records(lexicon.Save))
	}
}

func TestSavingWithoutAnItemURLIsInvalid(t *testing.T) {
	e := signIn(t)

	res := send(t, e.reader, http.MethodPost, "/saves", map[string]any{"itemUrl": "  "})

	tests.AssertRedirectedBackWithError(t, res.AssertRedirectBack(), "itemUrl", "itemUrl is required")
	if commits := e.pds.Commits(); len(commits) != 0 {
		t.Errorf("commits = %+v, want none", commits)
	}
}

func TestSavingARecordTheLexiconRejectsFailsBeforeTheWrite(t *testing.T) {
	e := signIn(t)

	res := send(t, e.reader, http.MethodPost, "/saves", map[string]any{"itemUrl": "not-a-url"})

	tests.AssertRedirectedBackWithError(t, res.AssertRedirectBack(), "invalid_record", "internal error")
	if commits := e.pds.Commits(); len(commits) != 0 {
		t.Errorf("commits = %+v, want validation before the write", commits)
	}
	e.client.AssertDatabaseCount("saves", 0)
}

func TestSavingWhenThePDSFailsReportsItAndStoresNothing(t *testing.T) {
	e := signIn(t)
	e.pds.FailCommits(true)

	res := send(t, e.reader, http.MethodPost, "/saves", map[string]any{"itemUrl": examplePost})

	tests.AssertRedirectedBackWithError(t, res.AssertRedirectBack(), "upstream_error", "upstream PDS error")
	e.client.AssertDatabaseCount("saves", 0)
}

func TestTaggingASaveRewritesTheRecordAndKeepsItsOtherFields(t *testing.T) {
	e := signIn(t)
	seedSave(t, e, "3la", examplePost, func(s *models.Save) { s.FeedURL = new(exampleFeed) })
	e.pds.Put(lexicon.Save, "3la", map[string]any{
		"$type": lexicon.Save, "itemUrl": examplePost, "feedUrl": exampleFeed,
		"createdAt": "2026-10-01T00:00:00Z", "comment": "Written by another client", "tags": []any{"old"},
	})

	res := follow(t, e.reader, http.MethodPatch, "/saves/3la", map[string]any{"tags": []string{" read-later ", "Read-Later", "design"}})

	res.AssertFlash("saved", map[string]any{"rkey": "3la", "tags": []string{"read-later", "design"}})
	commits := e.pds.Commits()
	if len(commits) != 1 || commits[0].Method != "com.atproto.repo.putRecord" || commits[0].Writes[0].Rkey != "3la" {
		t.Fatalf("commits = %+v, want one put of 3la", commits)
	}
	record := e.pds.Records(lexicon.Save)["3la"]
	if record["comment"] != "Written by another client" || record["itemUrl"] != examplePost || record["feedUrl"] != exampleFeed {
		t.Errorf("record = %v, want its other fields kept", record)
	}
	if got, _ := json.Marshal(record["tags"]); string(got) != `["read-later","design"]` {
		t.Errorf("record tags = %s", got)
	}
	if got, _ := json.Marshal(saveRow(t, e, "3la")["tags"]); string(got) != `["read-later","design"]` {
		t.Errorf("mirrored tags = %s", got)
	}
}

func TestClearingASavesTagsDropsTheField(t *testing.T) {
	e := signIn(t)
	seedSave(t, e, "3la", examplePost, func(s *models.Save) { s.Tags = db.NewJSON([]string{"design"}) })
	e.pds.Put(lexicon.Save, "3la", map[string]any{"itemUrl": examplePost, "createdAt": "2026-10-01T00:00:00Z", "tags": []any{"design"}})

	res := send(t, e.reader, http.MethodPatch, "/saves/3la", map[string]any{"tags": []string{}})

	tests.AssertRedirectedBackWithoutErrors(t, res.AssertRedirectBack())
	if _, ok := e.pds.Records(lexicon.Save)["3la"]["tags"]; ok {
		t.Errorf("record = %v, want no tags", e.pds.Records(lexicon.Save)["3la"])
	}
	if got, _ := json.Marshal(saveRow(t, e, "3la")["tags"]); string(got) != `[]` {
		t.Errorf("mirrored tags = %s, want none", got)
	}
}

func TestTaggingWithoutTagsIsInvalid(t *testing.T) {
	e := signIn(t)
	seedSave(t, e, "3la", examplePost)

	res := send(t, e.reader, http.MethodPatch, "/saves/3la", map[string]any{})

	tests.AssertRedirectedBackWithError(t, res.AssertRedirectBack(), "tags", "tags is required")
	if commits := e.pds.Commits(); len(commits) != 0 {
		t.Errorf("commits = %+v, want none", commits)
	}
}

func TestTaggingAnotherReadersSaveIsNotFoundWithoutTouchingThePDS(t *testing.T) {
	e := signIn(t)
	e.client.Create(factories.Save, func(s *models.Save) { s.Rkey = "3la" })

	res := send(t, e.reader, http.MethodPatch, "/saves/3la", map[string]any{"tags": []string{"design"}})

	tests.AssertRedirectedBackWithError(t, res.AssertRedirectBack(), "not_found", "not found")
	if commits := e.pds.Commits(); len(commits) != 0 {
		t.Errorf("commits = %+v, want none", commits)
	}
}

func TestTaggingASaveChangedElsewhereConflictsWithoutOverwritingIt(t *testing.T) {
	e := signIn(t)
	seedSave(t, e, "3la", examplePost)
	e.pds.ChangeAfterRead(lexicon.Save, "3la")

	res := send(t, e.reader, http.MethodPatch, "/saves/3la", map[string]any{"tags": []string{"design"}})

	tests.AssertRedirectedBackWithError(t, res.AssertRedirectBack(), "conflict", "This save changed elsewhere. Try again.")
	if _, ok := e.pds.Records(lexicon.Save)["3la"]["tags"]; ok {
		t.Errorf("record = %v, want the other client's record left alone", e.pds.Records(lexicon.Save)["3la"])
	}
	if got, _ := json.Marshal(saveRow(t, e, "3la")["tags"]); string(got) != `[]` {
		t.Errorf("mirrored tags = %s, want unchanged", got)
	}
}

func TestRemovingASaveDeletesTheRecordThenTheRow(t *testing.T) {
	e := signIn(t)
	seedSave(t, e, "3la", examplePost)

	res := send(t, e.reader, http.MethodDelete, "/saves/3la", nil)

	tests.AssertRedirectedBackWithoutErrors(t, res.AssertRedirectBack())
	commits := e.pds.Commits()
	if len(commits) != 1 || commits[0].Method != "com.atproto.repo.deleteRecord" || commits[0].Writes[0].Rkey != "3la" {
		t.Fatalf("commits = %+v, want one delete of 3la", commits)
	}
	e.client.AssertDatabaseMissing("saves", db.Values{"user_id": e.user.ID, "rkey": "3la"})
}

func TestRemovingAnotherReadersSaveIsNotFound(t *testing.T) {
	e := signIn(t)
	other := e.client.Create(factories.Save, func(s *models.Save) { s.Rkey = "3la" })

	res := send(t, e.reader, http.MethodDelete, "/saves/3la", nil)

	tests.AssertRedirectedBackWithError(t, res.AssertRedirectBack(), "not_found", "not found")
	if commits := e.pds.Commits(); len(commits) != 0 {
		t.Errorf("commits = %+v, want none", commits)
	}
	e.client.AssertModelExists(&other)
}

func TestRemovingASaveWhenThePDSFailsKeepsTheRow(t *testing.T) {
	e := signIn(t)
	seedSave(t, e, "3la", examplePost)
	e.pds.FailCommits(true)

	res := send(t, e.reader, http.MethodDelete, "/saves/3la", nil)

	tests.AssertRedirectedBackWithError(t, res.AssertRedirectBack(), "upstream_error", "upstream PDS error")
	e.client.AssertDatabaseHas("saves", db.Values{"user_id": e.user.ID, "rkey": "3la"})
}

func TestGuestsCannotChangeSaves(t *testing.T) {
	client := tests.New(t)

	client.WithoutRedirects().PostJSON("/saves", map[string]any{"itemUrl": examplePost}).AssertRedirect("/login")
	client.WithoutRedirects().PatchJSON("/saves/3la", map[string]any{"tags": []string{}}).AssertRedirect("/login")
	client.WithoutRedirects().Delete("/saves/3la").AssertRedirect("/login")
	client.AssertDatabaseCount("saves", 0)
}
