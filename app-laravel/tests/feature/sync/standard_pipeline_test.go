package sync_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"

	"app/standardfeed"
	"app/syncengine"
	"app/tests"
)

const (
	journalURI = "at://did:plc:publisher/site.standard.publication/3journal"
	documentA  = "at://did:plc:publisher/site.standard.document/3doca"
	documentB  = "at://did:plc:publisher/site.standard.document/3docb"
)

type standardSource struct {
	pub     *standardfeed.Publication
	pubErr  error
	docs    []standardfeed.Document
	listErr error
}

func (s *standardSource) GetPublication(context.Context, string) (*standardfeed.Publication, error) {
	return s.pub, s.pubErr
}

func (s *standardSource) ListDocuments(context.Context, string) ([]standardfeed.Document, error) {
	return s.docs, s.listErr
}

func journal(docs ...standardfeed.Document) *standardSource {
	return &standardSource{
		pub: &standardfeed.Publication{
			URI:     journalURI,
			DID:     "did:plc:publisher",
			Name:    "Example Journal",
			URL:     "https://journal.example.com",
			IconURL: "https://pds.example.com/xrpc/com.atproto.sync.getBlob?cid=x",
		},
		docs: docs,
	}
}

func document(uri, cid, title, path string) standardfeed.Document {
	return standardfeed.Document{URI: uri, CID: cid, Site: journalURI, Title: title, Path: path, PublishedAt: "2026-07-01T08:00:00Z"}
}

func fetchJournal(t *testing.T, client *laraveltest.Client, src *standardSource) error {
	t.Helper()
	return syncengine.Pipeline{Standard: src}.Fetch(client.Context(), journalURI)
}

func TestAStandardDocumentIsStoredAsAnEntry(t *testing.T) {
	client := tests.New(t).TravelTo(time.Date(2026, 7, 4, 12, 0, 0, 0, time.UTC))
	doc := document(documentA, "cid1", "Hello", "/hello")
	doc.Description, doc.TextContent, doc.PublishedAt = "an excerpt", "plain text", "2026-07-01T08:00:00.500Z"

	if err := fetchJournal(t, client, journal(doc)); err != nil {
		t.Fatal(err)
	}

	ctx := client.Context()
	feed := feedAt(t, ctx, journalURI)
	if feed.Kind != "standardfeed" || deref(feed.Title) != "Example Journal" || deref(feed.SiteURL) != "https://journal.example.com" || deref(feed.IconURL) == "" || feed.LastFetchedAt == nil {
		t.Fatalf("feed = %+v", feed)
	}
	entry := entryOf(t, ctx, journalURI, documentA)
	if entry.URL != "https://journal.example.com/hello" || deref(entry.Title) != "Hello" || entry.ContentType != "blogpost" || deref(entry.ContentHTML) != "an excerpt" {
		t.Errorf("entry = %+v", entry)
	}
	if entry.PublishedAt == nil || !entry.PublishedAt.Truncate(time.Second).Equal(time.Date(2026, 7, 1, 8, 0, 0, 0, time.UTC)) {
		t.Errorf("published_at = %v", entry.PublishedAt)
	}
	if entry.ExtractedBody != nil || deref(entry.RecordCID) != "cid1" {
		t.Errorf("extracted body = %v, cid = %q: a document with a page leaves extraction to the reader", entry.ExtractedBody, deref(entry.RecordCID))
	}
}

func TestAnUnchangedDocumentKeepsItsCachedExtraction(t *testing.T) {
	client := tests.New(t)
	src := journal(document(documentA, "cid1", "Hello", "/hello"))
	if err := fetchJournal(t, client, src); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Table("feed_entries").WhereEq("guid", documentA).Update(client.Context(), db.Values{"extracted_body": "<p>cached</p>"}); err != nil {
		t.Fatal(err)
	}

	if err := fetchJournal(t, client, src); err != nil {
		t.Fatal(err)
	}
	if got := deref(entryOf(t, client.Context(), journalURI, documentA).ExtractedBody); got != "<p>cached</p>" {
		t.Errorf("extracted body = %q: an unchanged CID writes nothing, so a cached extraction survives", got)
	}

	src.docs = []standardfeed.Document{document(documentA, "cid2", "Hello v2", "/hello")}
	if err := fetchJournal(t, client, src); err != nil {
		t.Fatal(err)
	}
	entry := entryOf(t, client.Context(), journalURI, documentA)
	if deref(entry.Title) != "Hello v2" || deref(entry.RecordCID) != "cid2" || entry.ExtractedBody != nil {
		t.Errorf("entry = %+v: a changed CID updates the entry and drops the extraction so the reader extracts it again", entry)
	}
}

func TestAPathlessDocumentCarriesItsTextAsTheBody(t *testing.T) {
	client := tests.New(t)
	doc := document(documentA, "cid1", "Loose", "")
	doc.TextContent = "first para\n\nsecond <para>"

	if err := fetchJournal(t, client, journal(doc)); err != nil {
		t.Fatal(err)
	}

	entry := entryOf(t, client.Context(), journalURI, documentA)
	if entry.URL != "" {
		t.Errorf("url = %q, want empty for a document without a page", entry.URL)
	}
	if got := deref(entry.ExtractedBody); got != "<p>first para</p><p>second &lt;para&gt;</p>" {
		t.Errorf("extracted body = %q: a document without a page has nothing to fetch, so its plaintext is the body", got)
	}
	if deref(entry.ContentHTML) == "" {
		t.Error("summary did not fall back to the text content")
	}
}

func TestADocumentGoneUpstreamIsDeleted(t *testing.T) {
	client := tests.New(t)
	src := journal(document(documentA, "cid1", "Kept", "/a"), document(documentB, "cid2", "Gone", "/b"))
	if err := fetchJournal(t, client, src); err != nil {
		t.Fatal(err)
	}

	src.docs = src.docs[:1]
	if err := fetchJournal(t, client, src); err != nil {
		t.Fatal(err)
	}
	client.AssertDatabaseHas("feed_entries", db.Values{"guid": documentA})
	client.AssertDatabaseMissing("feed_entries", db.Values{"guid": documentB})
}

func TestAFailedPublicationReadNeverDeletes(t *testing.T) {
	client := tests.New(t)
	src := journal(document(documentA, "cid1", "Kept", "/a"))
	if err := fetchJournal(t, client, src); err != nil {
		t.Fatal(err)
	}

	for name, broken := range map[string]*standardSource{
		"publication": {pubErr: errors.New("pds down")},
		"documents":   {pub: src.pub, listErr: errors.New("timeout")},
	} {
		if err := fetchJournal(t, client, broken); err == nil {
			t.Errorf("%s read failure: want an error", name)
		}
	}
	client.AssertDatabaseHas("feed_entries", db.Values{"guid": documentA})
}

func TestAMalformedDocumentIsSkippedButKeepsItsCachedEntry(t *testing.T) {
	client := tests.New(t)
	src := journal(document(documentA, "cid1", "Kept", "/a"))
	if err := fetchJournal(t, client, src); err != nil {
		t.Fatal(err)
	}

	untitled := document(documentA, "cid2", "", "/a")
	undated := document(documentB, "cid3", "Undated", "/b")
	undated.PublishedAt = ""
	src.docs = []standardfeed.Document{untitled, undated}
	if err := fetchJournal(t, client, src); err != nil {
		t.Fatal(err)
	}

	if got := deref(entryOf(t, client.Context(), journalURI, documentA).RecordCID); got != "cid1" {
		t.Errorf("cid = %q: a malformed document that still exists upstream keeps its cached entry untouched", got)
	}
	client.AssertDatabaseMissing("feed_entries", db.Values{"guid": documentB})
}
