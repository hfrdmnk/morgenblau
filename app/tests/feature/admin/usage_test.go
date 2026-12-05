package admin_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/bluesky-social/indigo/atproto/identity"
	"github.com/bluesky-social/indigo/atproto/syntax"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"

	"app/access"
	"app/atxrpc"
	"app/database/factories"
	"app/models"
	"app/profiles"
	"app/services"
	"app/tests"
)

type person struct {
	DID          string     `json:"did"`
	Handle       string     `json:"handle"`
	DisplayName  *string    `json:"displayName"`
	Avatar       *string    `json:"avatar"`
	LastActiveAt *time.Time `json:"lastActiveAt"`
	Regular      int64      `json:"regular"`
	Generated    int64      `json:"generated"`
	Newsletter   int64      `json:"newsletter"`
}

type totals struct {
	People     int64 `json:"people"`
	Regular    int64 `json:"regular"`
	Generated  int64 `json:"generated"`
	Newsletter int64 `json:"newsletter"`
}

type usage struct {
	Totals totals   `json:"totals"`
	People []person `json:"people"`
}

type adminEnv struct {
	client *laraveltest.Client
	admin  *laraveltest.Client
	user   models.User
	pds    *tests.PDS
}

func signInAdmin(t *testing.T) adminEnv {
	t.Helper()
	client := tests.New(t, laraveltest.Env(map[string]string{"APP_URL": "https://app.example.com"}))
	admin, user, pds := tests.SignIn(t, client)
	admins, err := access.ParseAdmins(user.DID)
	if err != nil {
		t.Fatal(err)
	}
	services.From(client.Context()).Admins = admins
	return adminEnv{client: client, admin: admin, user: user, pds: pds}
}

func (env adminEnv) usage(t *testing.T) usage {
	t.Helper()
	return env.admin.Get("/admin").AssertOK().AssertInertia("Admin/Index").AssertDeferred("usage").AssertPropMissing("usage").
		LoadDeferredProps().AssertOK().Prop[usage]("usage")
}

func reader(env adminEnv, handle string) models.User {
	return env.client.Create(factories.User, func(u *models.User) { u.Handle = &handle })
}

func subscribe(env adminEnv, user models.User, feedURL string) {
	feed := env.client.Create(factories.Feed, func(f *models.Feed) { f.FeedURL = feedURL })
	env.client.Create(factories.Subscription.For("user", user).For("feed", feed))
}

func activeAt(t *testing.T, env adminEnv, user models.User, at time.Time) {
	t.Helper()
	env.pds.OAuthSession(t, env.client, user)
	if _, err := db.Table("oauth_sessions").WhereEq("user_id", user.ID).Update(env.client.Context(), db.Values{"updated_at": at}); err != nil {
		t.Fatal(err)
	}
}

func receiveNewsletters(t *testing.T, env adminEnv, user models.User, statuses ...string) {
	t.Helper()
	env.client.Create(factories.NewsletterAddress, func(a *models.NewsletterAddress) {
		a.UserID, a.LocalPart = user.ID, "reader"+syntax.DID(user.DID).Identifier()
	})
	for i, status := range statuses {
		env.client.Create(factories.NewsletterSource, func(s *models.NewsletterSource) {
			s.UserID, s.SourceKey, s.IdentityKind, s.Title, s.Status = user.ID, "from:"+string(rune('a'+i))+"@example.com", models.NewsletterIdentityFrom, "Example Weekly", status
		})
	}
}

func TestAdminUsageIsHiddenFromEveryoneButAdmins(t *testing.T) {
	client := tests.New(t)
	client.WithoutRedirects().Get("/admin").AssertRedirect("/login")

	reader, _, _ := tests.SignIn(t, client)
	reader.Get("/admin").AssertNotFound()
}

func TestAdminUsageCountsEveryReaderBySourceType(t *testing.T) {
	env := signInAdmin(t)
	alpha := reader(env, "alpha.example")
	beta := reader(env, "beta.example")
	gamma := reader(env, "gamma.example")
	delta := reader(env, "delta.example")
	reader(env, "idle.example")
	env.pds.AddAccount(syntax.DID(alpha.DID), "alpha.example")
	env.pds.Put("app.bsky.actor.profile", "self", map[string]any{"$type": "app.bsky.actor.profile", "displayName": "Example Reader"})

	subscribe(env, alpha, "https://example.com/feed")
	subscribe(env, alpha, "https://other.example.com/feed")
	subscribe(env, alpha, "https://app.example.com/feed/3abc")
	subscribe(env, beta, "https://app.example.com/web/3def")
	subscribe(env, beta, "https://elsewhere.example.com/feed/3ghi")
	alphaSeen := time.Date(2026, 10, 13, 8, 0, 0, 0, time.UTC)
	activeAt(t, env, alpha, alphaSeen)
	activeAt(t, env, gamma, time.Date(2026, 10, 1, 8, 0, 0, 0, time.UTC))
	receiveNewsletters(t, env, alpha, "active", "active", "stopped")
	receiveNewsletters(t, env, delta, "active")

	got := env.usage(t)

	if got.Totals != (totals{People: 5, Regular: 3, Generated: 2, Newsletter: 3}) {
		t.Errorf("totals = %+v", got.Totals)
	}
	order := []string{}
	for _, p := range got.People {
		order = append(order, p.DID)
	}
	want := append([]string{env.user.DID, alpha.DID, gamma.DID}, sortedDIDs(beta.DID, delta.DID)...)
	if len(order) != len(want) {
		t.Fatalf("people = %v, want %v", order, want)
	}
	for i := range want {
		if order[i] != want[i] {
			t.Fatalf("people = %v, want %v; most recently active first, never-seen accounts last by DID", order, want)
		}
	}
	first := got.People[1]
	if first.Handle != "alpha.example" || first.DisplayName == nil || *first.DisplayName != "Example Reader" ||
		first.LastActiveAt == nil || !first.LastActiveAt.Equal(alphaSeen) ||
		first.Regular != 2 || first.Generated != 1 || first.Newsletter != 2 {
		t.Errorf("alpha = %+v", first)
	}
	for _, p := range got.People {
		if p.DID == delta.DID && (p.LastActiveAt != nil || p.Newsletter != 1 || p.Regular != 0) {
			t.Errorf("delta = %+v, want a newsletter-only reader without a session", p)
		}
		if p.DID == beta.DID && (p.Regular != 1 || p.Generated != 1) {
			t.Errorf("beta = %+v, want the legacy /web/ feed counted as generated and another host's /feed/ as regular", p)
		}
	}
}

type hangingDirectory map[syntax.DID]syntax.Handle

func (h hangingDirectory) LookupDID(ctx context.Context, did syntax.DID) (*identity.Identity, error) {
	if handle, ok := h[did]; ok {
		return &identity.Identity{DID: did, Handle: handle}, nil
	}
	<-ctx.Done()
	return nil, ctx.Err()
}

func TestAdminUsageListsUnresolvedProfilesByDIDWithinTheBudget(t *testing.T) {
	env := signInAdmin(t)
	fast := reader(env, "fast.example")
	subscribe(env, fast, "https://example.com/fast")
	for i := range 20 {
		slow := reader(env, fmt.Sprintf("slow%d.example", i))
		subscribe(env, slow, fmt.Sprintf("https://example.com/slow/%d", i))
	}
	directory := hangingDirectory{syntax.DID(fast.DID): "fast.example", syntax.DID(env.user.DID): "admin.example"}
	profileCache := profiles.New(directory, profiles.PDSFetcher{Cooldown: &atxrpc.HostCooldown{}})
	if _, err := profileCache.Lookup(env.client.Context(), syntax.DID(fast.DID)); err != nil {
		t.Fatal(err)
	}
	services.From(env.client.Context()).Profiles = profileCache
	page := env.admin.Get("/admin").AssertOK()

	start := time.Now()
	got := page.LoadDeferredProps().AssertOK().Prop[usage]("usage")
	if waited := time.Since(start); waited > 4*time.Second {
		t.Fatalf("usage loaded after %v, want within the 3s profile budget", waited)
	}

	if got.Totals.People != 22 {
		t.Fatalf("people = %d, want every account listed even when its profile is unresolved", got.Totals.People)
	}
	for _, p := range got.People {
		if want := string(directory[syntax.DID(p.DID)]); p.Handle != want {
			t.Errorf("%s handle = %q, want %q", p.DID, p.Handle, want)
		}
	}
}

func sortedDIDs(dids ...string) []string {
	if dids[0] > dids[1] {
		dids[0], dids[1] = dids[1], dids[0]
	}
	return dids
}
