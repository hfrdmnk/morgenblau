package sources_test

import (
	"net/http"
	"testing"

	"go.laravel.com/db"

	"app/database/factories"
	"app/lexicon"
	"app/standardfeed"
	"app/tests"
)

func TestRemovingAFeedDeletesTheRecordAndTheRow(t *testing.T) {
	env, user := subscribe(t)
	seedFeed(t, env.client, user, env.pds, "3la", exampleFeed)

	tests.AssertRedirectedBackWithoutErrors(t, send(t, env.reader, http.MethodDelete, "/sources/3la", nil))

	commits := env.pds.Commits()
	if len(commits) != 1 || commits[0].Method != "com.atproto.repo.deleteRecord" {
		t.Fatalf("commits = %+v, want one deleteRecord", commits)
	}
	if _, ok := env.pds.Records(lexicon.Subscription)["3la"]; ok {
		t.Error("record still on the PDS")
	}
	env.client.AssertDatabaseMissing("subscriptions", db.Values{"rkey": "3la"})
}

func TestRemovingAnotherReadersSourceIsNotFound(t *testing.T) {
	env, _ := subscribe(t)
	other := env.client.Create(factories.User)
	seedFeed(t, env.client, other, env.pds, "3la", exampleFeed)

	tests.AssertRedirectedBackWithError(t, send(t, env.reader, http.MethodDelete, "/sources/3la", nil), "not_found", "")

	if len(env.pds.Commits()) != 0 {
		t.Errorf("commits = %v, want none", env.pds.Commits())
	}
	env.client.AssertDatabaseHas("subscriptions", db.Values{"rkey": "3la"})
}

func TestRemovingAPublicationDeletesDuplicatesAndTheSidecarInOneCommit(t *testing.T) {
	env, user := subscribe(t)
	seedPublication(t, env.client, user, env.pds, nil)
	env.pds.Put(standardfeed.CollectionSubscription, "3other", map[string]any{"publication": "at://did:plc:other/site.standard.publication/3x", "createdAt": seededAt})

	tests.AssertRedirectedBackWithoutErrors(t, send(t, env.reader, http.MethodDelete, "/sources/3std", nil))

	commits := env.pds.Commits()
	if len(commits) != 1 || commits[0].Method != "com.atproto.repo.applyWrites" || len(commits[0].Writes) != 3 {
		t.Fatalf("commits = %+v, want one applyWrites deleting both existence records and the sidecar; one left behind resurrects the subscription on reconcile", commits)
	}
	if remaining := env.pds.Records(standardfeed.CollectionSubscription); len(remaining) != 1 || remaining["3other"] == nil {
		t.Errorf("existence records = %v, want only the other publication's", remaining)
	}
	env.client.AssertDatabaseMissing("subscriptions", db.Values{"rkey": "3std"})
}

func TestRemovingAPublicationWithoutTheStandardScopeAsksToSignInAgain(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	pds := tests.NewPDS(t)
	pds.Install(client)
	reader := signInWithScopes(t, client, pds, user, []string{"atproto"})
	seedPublication(t, client, user, pds, nil)

	tests.AssertRedirectedBackWithError(t, send(t, reader, http.MethodDelete, "/sources/3std", nil), "reauth_required", "")

	if len(pds.Commits()) != 0 {
		t.Errorf("commits = %v, want none", pds.Commits())
	}
	client.AssertDatabaseHas("subscriptions", db.Values{"rkey": "3std"})
}
