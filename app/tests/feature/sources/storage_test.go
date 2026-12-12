package sources_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	"app/lexicon"
	"app/models"
	"app/tests"
)

func storageOf(t *testing.T, client *laraveltest.Client, user models.User) string {
	t.Helper()
	fresh, err := model.Find[models.User](client.Context(), user.ID)
	if err != nil {
		t.Fatal(err)
	}
	if fresh.Storage == nil {
		return ""
	}
	return *fresh.Storage
}

func saveURL(t *testing.T, reader *laraveltest.Client, itemURL string) *responseCheck {
	t.Helper()
	res := send(t, reader, http.MethodPost, "/saves", map[string]any{"itemUrl": itemURL})
	errs := tests.SessionErrors(res)
	return &responseCheck{status: res.Status, body: res.Body, invalid: func(string) bool { return len(errs) > 0 }}
}

func TestANewReaderOnAHostWithSpacesIsPrivateFromTheirFirstRecord(t *testing.T) {
	client := tests.New(t)
	reader, user, pds := tests.SignIn(t, client)
	pds.SupportSpaces()

	if res := saveURL(t, reader, "https://blog.example.com/first"); res.invalid("") {
		t.Fatalf("save failed: %s", res.body)
	}
	if res := send(t, reader, http.MethodPost, "/sources", map[string]any{"feedUrl": "https://feeds.example.com/a.xml"}); len(tests.SessionErrors(res)) > 0 {
		t.Fatalf("subscribe failed: %s", res.Body)
	}

	if got := storageOf(t, client, user); got != models.StoragePrivate {
		t.Errorf("storage = %q, want %q", got, models.StoragePrivate)
	}
	if got := pds.SpaceCreations(); got != 1 {
		t.Errorf("spaces created = %d, want one, on the first record", got)
	}
	if len(pds.SpaceRecords(lexicon.Save)) != 1 || len(pds.SpaceRecords(lexicon.Subscription)) != 1 {
		t.Errorf("space = %v %v, want the save and the subscription", pds.SpaceRecords(lexicon.Save), pds.SpaceRecords(lexicon.Subscription))
	}
	if len(pds.Records(lexicon.Save)) != 0 || len(pds.Records(lexicon.Subscription)) != 0 {
		t.Errorf("public repository = %v %v, want nothing", pds.Records(lexicon.Save), pds.Records(lexicon.Subscription))
	}
	save, err := model.Query[models.Save]().WhereEq("user_id", user.ID).First(client.Context())
	if err != nil || !strings.HasPrefix(save.AtURI, "at:space/"+user.DID+"/"+lexicon.Personal+"/self/") || save.Rkey == "" {
		t.Errorf("mirrored save = %+v, %v, want the space record's URI and key", save, err)
	}
}

func TestAReaderStaysPublicWhereTheirHostCannotKeepDataPrivate(t *testing.T) {
	for name, prepare := range map[string]func(*tests.PDS){
		"host without spaces":            func(*tests.PDS) {},
		"session without the permission": (*tests.PDS).DenySpaces,
	} {
		t.Run(name, func(t *testing.T) {
			client := tests.New(t)
			reader, user, pds := tests.SignIn(t, client)
			prepare(pds)

			if res := saveURL(t, reader, "https://blog.example.com/first"); res.invalid("") {
				t.Fatalf("save failed: %s", res.body)
			}
			if got := storageOf(t, client, user); got != models.StoragePublic {
				t.Errorf("storage = %q, want %q", got, models.StoragePublic)
			}
			if len(pds.Records(lexicon.Save)) != 1 || pds.HasSpace() {
				t.Errorf("public saves = %v, space created = %v; want the save public and no space", pds.Records(lexicon.Save), pds.HasSpace())
			}
		})
	}
}

func TestAReaderWithPublicRecordsKeepsThemPublicUntilTheySwitch(t *testing.T) {
	client := tests.New(t)
	reader, user, pds := tests.SignIn(t, client)
	pds.SupportSpaces()
	pds.Put(lexicon.Subscription, "3old", map[string]any{
		"source":    map[string]any{"$type": lexicon.SourceRSS, "feedUrl": "https://feeds.example.com/old.xml"},
		"createdAt": seededAt,
	})

	if res := saveURL(t, reader, "https://blog.example.com/next"); res.invalid("") {
		t.Fatalf("save failed: %s", res.body)
	}
	if got := storageOf(t, client, user); got != models.StorageSwitchable {
		t.Errorf("storage = %q, want %q", got, models.StorageSwitchable)
	}
	if len(pds.Records(lexicon.Save)) != 1 || pds.HasSpace() {
		t.Errorf("public saves = %v, space created = %v; want the save beside the reader's public records and no space yet", pds.Records(lexicon.Save), pds.HasSpace())
	}
}

func TestAPrivateReaderNeverFallsBackToPublicRecords(t *testing.T) {
	hosts := map[string]func(*tests.PDS){
		"space methods not implemented": func(*tests.PDS) {},
		"space permission missing":      (*tests.PDS).DenySpaces,
	}
	writes := []struct {
		name, method, path string
		body               map[string]any
	}{
		{"save url", http.MethodPost, "/saves", map[string]any{"itemUrl": "https://blog.example.com/new"}},
		{"tag save", http.MethodPatch, "/saves/3save", map[string]any{"tags": []string{"later"}}},
		{"remove save", http.MethodDelete, "/saves/3save", nil},
		{"add feed", http.MethodPost, "/sources", map[string]any{"feedUrl": "https://feeds.example.com/b.xml"}},
		{"edit feed", http.MethodPatch, "/sources/3feed", map[string]any{"title": "Renamed"}},
		{"remove feed", http.MethodDelete, "/sources/3feed", nil},
		{"import", http.MethodPost, "/sources/import", map[string]any{"sources": []map[string]any{{"feedUrl": "https://feeds.example.com/c.xml"}}}},
	}
	for host, prepare := range hosts {
		for _, write := range writes {
			t.Run(host+"/"+write.name, func(t *testing.T) {
				client := tests.New(t)
				reader, user, pds := tests.SignIn(t, client, func(u *models.User) { u.Storage = new(models.StoragePrivate) })
				prepare(pds)
				seedFeed(t, client, user, pds, "3feed", "https://feeds.example.com/a.xml")
				seedSaveRoute(t, client, user, pds)
				publicBefore := fmt.Sprint(pds.Records(lexicon.Subscription), pds.Records(lexicon.Save))
				indexBefore := snapshot(t, client)

				res := send(t, reader, write.method, write.path, write.body)

				if len(tests.SessionErrors(res)) == 0 && !importFailed(t, reader, write.path) {
					t.Errorf("status = %d with no error; a private reader's write to an unreachable space must fail", res.Status)
				}
				for _, commit := range pds.Commits() {
					t.Errorf("%s reached the PDS; nothing may be written when the space refuses", commit.Method)
				}
				if after := fmt.Sprint(pds.Records(lexicon.Subscription), pds.Records(lexicon.Save)); after != publicBefore {
					t.Errorf("public records changed:\nbefore %s\nafter  %s", publicBefore, after)
				}
				if after := snapshot(t, client); after != indexBefore {
					t.Errorf("index changed after a refused write")
				}
				if got := storageOf(t, client, user); got != models.StoragePrivate {
					t.Errorf("storage = %q, want it to stay private", got)
				}
			})
		}
	}
}

func importFailed(t *testing.T, reader *laraveltest.Client, path string) bool {
	t.Helper()
	if path != "/sources/import" {
		return false
	}
	result := reader.Get("/settings/import").AssertOK().Flash[struct {
		Failures []map[string]string `json:"failures"`
	}]("imported")
	return len(result.Failures) == 1
}

func TestAWriteAsksTheReaderToTryAgainWhenTheirHostCannotSettleWhereItGoes(t *testing.T) {
	hosts := map[string]struct {
		method  string
		reaches func(pdsRoute) bool
	}{
		"space check fails":    {"com.atproto.space.getSpace", func(pdsRoute) bool { return true }},
		"space creation fails": {"com.atproto.space.createSpace", func(route pdsRoute) bool { return route.seed == nil }},
	}
	for host, broken := range hosts {
		for _, route := range pdsRoutes {
			if route.maxCommits == 0 || route.bulk || !broken.reaches(route) {
				continue
			}
			t.Run(host+"/"+route.name, func(t *testing.T) {
				client := tests.New(t)
				reader, user, pds := tests.SignIn(t, client)
				pds.BreakSpaceMethod(broken.method, true)
				if route.seed != nil {
					route.seed(t, client, user, pds)
				}
				publicBefore := fmt.Sprint(pds.Records(lexicon.Subscription), pds.Records(lexicon.Save))
				indexBefore := snapshot(t, client)

				res := send(t, reader, route.method, route.path, route.body)

				tests.AssertRedirectedBack(t, res)
				if got := tests.SessionErrors(res); len(got) != 1 || len(got["storage_check_failed"]) != 1 || got["storage_check_failed"][0] != "Morgenblau couldn’t reach the service that hosts your account." {
					t.Errorf("errors = %v, want only the storage check failure", got)
				}
				for _, commit := range pds.Commits() {
					t.Errorf("%s reached the PDS before Morgenblau knew where the reader's records go", commit.Method)
				}
				if after := fmt.Sprint(pds.Records(lexicon.Subscription), pds.Records(lexicon.Save)); after != publicBefore {
					t.Errorf("public records changed:\nbefore %s\nafter  %s", publicBefore, after)
				}
				if after := snapshot(t, client); after != indexBefore {
					t.Errorf("index changed after a write that could not start")
				}
				if got := storageOf(t, client, user); got != "" {
					t.Errorf("storage = %q, want it still undecided", got)
				}

				pds.BreakSpaceMethod(broken.method, false)
				retry := send(t, reader, route.method, route.path, route.body)

				if errs := tests.SessionErrors(retry); len(errs) > 0 {
					t.Errorf("retry errors = %v, want the write to go through when the host answers", errs)
				}
				if got := storageOf(t, client, user); got == "" || got == models.StoragePublic {
					t.Errorf("storage after retry = %q, want it decided without falling back to public", got)
				}
			})
		}
	}
}

func TestMakingSourcesPrivateAsksTheReaderToTryAgainWhenTheirHostCannotSettleWhereTheyGo(t *testing.T) {
	client := tests.New(t)
	reader, user, pds := tests.SignIn(t, client)
	pds.BreakSpaceMethod("com.atproto.space.getSpace", true)

	res := tests.InertiaJSON(t, reader.WithoutRedirects().From("http://localhost/settings/general"), http.MethodPost, "/settings/private-storage", map[string]any{})

	tests.AssertRedirectedBack(t, res)
	if got := tests.SessionErrors(res)["storage_check_failed"]; len(got) != 1 {
		t.Errorf("errors = %v, want the storage check failure", tests.SessionErrors(res))
	}
	if got := storageOf(t, client, user); got != "" {
		t.Errorf("storage = %q, want it still undecided", got)
	}
}
