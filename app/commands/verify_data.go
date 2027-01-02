package commands

import (
	"context"
	"crypto/rand"
	"encoding/json/v2"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/console"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
	"app/newsletters"
	"app/services"
	"app/standardfeed"
)

type RunSnapshot struct {
	Counts        map[string]int    `json:"counts"`
	Subscriptions []subscriptionRow `json:"subscriptions"`
	Saves         []saveRow         `json:"saves"`
	newsletters.Report
	SyncRuns []syncRunRow `json:"sync_runs"`
}

type subscriptionRow struct {
	DID       string  `json:"did" db:"did"`
	Rkey      string  `json:"rkey" db:"rkey"`
	FeedURL   string  `json:"feed_url" db:"feed_url"`
	Kind      string  `json:"kind" db:"kind"`
	Title     *string `json:"title" db:"title"`
	IsPrimary bool    `json:"is_primary" db:"is_primary"`
}

type saveRow struct {
	DID     string  `json:"did" db:"did"`
	Rkey    string  `json:"rkey" db:"rkey"`
	ItemURL string  `json:"item_url" db:"item_url"`
	FeedURL *string `json:"feed_url" db:"feed_url"`
}

type syncRunRow struct {
	ID      string  `json:"id" db:"id"`
	DID     *string `json:"did" db:"did"`
	Kind    string  `json:"kind" db:"kind"`
	Trigger *string `json:"trigger" db:"trigger"`
	Status  string  `json:"status" db:"status"`
	FeedURL *string `json:"feed_url" db:"feed_url"`
}

var countedTables = []string{"users", "feeds", "feed_entries", "subscriptions", "saves", "oauth_sessions", "sync_runs", "jobs", "failed_jobs"}

func SnapshotRun(ctx context.Context) (RunSnapshot, error) {
	snapshot := RunSnapshot{Counts: map[string]int{}}
	for _, table := range countedTables {
		count, err := db.Table(table).Count(ctx)
		if err != nil {
			return snapshot, err
		}
		snapshot.Counts[table] = count
	}
	subs, err := model.Query[models.Subscription]().With("user", "feed").OrderBy("created_at").OrderBy("id").Get(ctx)
	if err != nil {
		return snapshot, err
	}
	snapshot.Subscriptions = make([]subscriptionRow, 0, len(subs))
	for _, s := range subs {
		snapshot.Subscriptions = append(snapshot.Subscriptions, subscriptionRow{
			DID: s.User.DID, Rkey: s.Rkey, FeedURL: s.Feed.FeedURL, Kind: s.Kind, Title: s.Title, IsPrimary: s.IsPrimary,
		})
	}
	if snapshot.Saves, err = db.Select[saveRow](ctx, `select u.did, s.rkey, s.item_url, s.feed_url
		from saves s join users u on u.id = s.user_id order by s.created_at, s.id`); err != nil {
		return snapshot, err
	}
	if err := inspectNewsletters(ctx, &snapshot); err != nil {
		return snapshot, err
	}
	runs, err := model.Query[models.SyncRun]().With("user", "feed").OrderBy("started_at").OrderBy("id").Get(ctx)
	if err != nil {
		return snapshot, err
	}
	snapshot.SyncRuns = make([]syncRunRow, 0, len(runs))
	for _, r := range runs {
		row := syncRunRow{ID: r.ID, Kind: r.Kind, Trigger: r.Trigger, Status: r.Status}
		if r.User != nil {
			row.DID = &r.User.DID
		}
		if r.Feed != nil {
			row.FeedURL = &r.Feed.FeedURL
		}
		snapshot.SyncRuns = append(snapshot.SyncRuns, row)
	}
	return snapshot, nil
}

type reader struct {
	ID  int64  `db:"id"`
	DID string `db:"did"`
}

func inspectNewsletters(ctx context.Context, snapshot *RunSnapshot) error {
	readers, err := db.Table("users").Select("id", "did").OrderBy("id").Get[reader](ctx)
	if err != nil {
		return err
	}
	snapshot.Report = newsletters.NewReport()
	for _, r := range readers {
		inventory, err := newsletters.Inspect(ctx, r.ID)
		if err != nil {
			return err
		}
		snapshot.Report.Add(r.DID, inventory)
	}
	maps.Copy(snapshot.Counts, snapshot.Report.Counts())
	return nil
}

type VerifyInspect struct {
	out string
}

func (*VerifyInspect) Name() string { return "verify:inspect" }
func (*VerifyInspect) Description() string {
	return "JSON snapshot of the run's database: counts, subscriptions, saves, newsletter rows and sync runs"
}

func (i *VerifyInspect) Flags(flags *flag.FlagSet) {
	flags.StringVar(&i.out, "out", "", "Keep the snapshot as NAME.json in the evidence dir")
}

func (*VerifyInspect) Arguments() []laravel.Argument {
	return []laravel.Argument{slugArgument()}
}

func (i *VerifyInspect) Run(ctx context.Context, c *console.Console) error {
	if err := checkOutName(i.out); err != nil {
		return err
	}
	_, state, err := findRun(ctx, c.Args[0])
	if err != nil {
		return err
	}
	if state.Status == "down" {
		return errors.New("run database is gone (the run is down)")
	}
	conn, err := openDatabase(ctx, state.Database)
	if err != nil {
		return err
	}
	defer conn.Close()
	snapshot, err := SnapshotRun(conn.Context(ctx))
	if err != nil {
		return err
	}
	if i.out != "" {
		if err := writePrivateJSON(filepath.Join(state.Dir, i.out+".json"), snapshot); err != nil {
			return err
		}
	}
	return printJSON(c.Stdout(), snapshot)
}

type VerifyMail struct {
	to, from, subject, eml string
}

func (*VerifyMail) Name() string { return "verify:mail" }
func (*VerifyMail) Description() string {
	return "Deliver a newsletter to the instance through newsletter:send and the signed webhook, then wait for its processing"
}

func (m *VerifyMail) Flags(flags *flag.FlagSet) {
	flags.StringVar(&m.to, "to", "", "Private newsletter `address`")
	flags.StringVar(&m.from, "from", "", "Envelope and From `address` (newsletter:send's default when empty)")
	flags.StringVar(&m.subject, "subject", "", "Sample issue `subject` (newsletter:send's default when empty)")
	flags.StringVar(&m.eml, "eml", "", "Send this .eml `file` instead of the sample")
}

func (*VerifyMail) Arguments() []laravel.Argument {
	return []laravel.Argument{slugArgument()}
}

func (m *VerifyMail) Run(ctx context.Context, c *console.Console) error {
	if m.to == "" {
		return console.Usagef("`--to` is required")
	}
	_, state, err := findRun(ctx, c.Args[0])
	if err != nil {
		return err
	}
	if state.Status != "up" {
		return errRunDown
	}
	args := []string{"newsletter:send", "--to", m.to}
	if m.from != "" {
		args = append(args, "--from", m.from)
	}
	if m.subject != "" {
		args = append(args, "--subject", m.subject)
	}
	if m.eml != "" {
		eml, err := filepath.Abs(m.eml)
		if err != nil {
			return err
		}
		args = append(args, "--eml", eml)
	}
	secret, err := webhookSecret(state)
	if err != nil {
		return err
	}
	log, err := os.OpenFile(filepath.Join(state.Dir, "mail.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer log.Close()
	env := []envVar{
		{"APP_ENV", "local"}, {"APP_URL", state.BaseURL}, {"LOG_CHANNEL", "stderr"}, {"OTEL_SDK_DISABLED", "true"},
		{"NEWSLETTER_DOMAIN", state.NewsletterDomain}, {"POSTSHIBA_WEBHOOK_SECRET", secret},
	}
	res, err := runBinary(state, env).Timeout(time.Minute).Stdout(io.MultiWriter(c.Stdout(), log)).Stderr(io.MultiWriter(c.Stderr(), log)).
		Run(ctx, state.runFile("morgenblau"), args...)
	if err != nil {
		return err
	}
	if res.ExitCode != 0 {
		return console.Exit(1)
	}
	work, err := waitForWork(ctx, state, 60*time.Second)
	if err != nil {
		return err
	}
	say(c, "processed: %d jobs still due, %d failed jobs", work.DueJobs, work.FailedJobs)
	return nil
}

func webhookSecret(state *runState) (string, error) {
	var secrets map[string]string
	raw, err := os.ReadFile(state.runFile("secrets.json"))
	if err != nil {
		return "", fmt.Errorf("the run's webhook secret is gone: %w", err)
	}
	if err := json.Unmarshal(raw, &secrets); err != nil {
		return "", err
	}
	return secrets["webhook_secret"], nil
}

type VerifyForeign struct{}

func (*VerifyForeign) Name() string { return "verify:foreign" }
func (*VerifyForeign) Description() string {
	return "Arrange a second reader (placeholder DID) with a newsletter address; prints {did,address}"
}

func (*VerifyForeign) Arguments() []laravel.Argument {
	return []laravel.Argument{slugArgument()}
}

func (*VerifyForeign) Run(ctx context.Context, c *console.Console) error {
	_, state, err := findRun(ctx, c.Args[0])
	if err != nil {
		return err
	}
	if state.Status != "up" {
		return errRunDown
	}
	conn, err := openDatabase(ctx, state.Database)
	if err != nil {
		return err
	}
	defer conn.Close()
	foreign := foreignReader{DID: "did:plc:" + randomBase32(24)}
	services.From(ctx).Newsletters.Domain = state.NewsletterDomain
	if foreign.Address, err = arrangeForeign(conn.Context(ctx), foreign.DID); err != nil {
		return err
	}
	state.Foreign = &foreign
	if err := state.save(); err != nil {
		return err
	}
	return printJSON(c.Stdout(), foreign)
}

func arrangeForeign(ctx context.Context, did string) (string, error) {
	now := time.Now().UTC()
	id, err := db.Table("users").InsertGetID(ctx, db.Values{"did": did, "created_at": now, "updated_at": now})
	if err != nil {
		return "", err
	}
	return newsletters.ProvisionAddress(ctx, id)
}

func randomBase32(n int) string {
	const alphabet = "abcdefghijklmnopqrstuvwxyz234567"
	buf := make([]byte, n)
	_, _ = rand.Read(buf)
	var out strings.Builder
	for _, b := range buf {
		out.WriteByte(alphabet[int(b)%len(alphabet)])
	}
	return out.String()
}

type VerifyPublication struct{}

func (*VerifyPublication) Name() string { return "verify:publication" }
func (*VerifyPublication) Description() string {
	return "Publish a Standardfeed publication for the fixture site from a second account on the run's PDS; prints {handle,did,uri,url}"
}

func (*VerifyPublication) Arguments() []laravel.Argument {
	return []laravel.Argument{slugArgument()}
}

func (*VerifyPublication) Run(ctx context.Context, c *console.Console) error {
	_, state, err := findRun(ctx, c.Args[0])
	if err != nil {
		return err
	}
	if state.Status != "up" {
		return errRunDown
	}
	if err := requireAccount(state); err != nil {
		return err
	}
	if err := requireIntactPDS(state); err != nil {
		return err
	}
	if state.Publication == nil {
		pub, err := publishFixtureSite(ctx, state.PDS.URL, state.Fixtures.URL)
		if err != nil {
			return err
		}
		state.Publication = &pub
		if err := state.save(); err != nil {
			return err
		}
	}
	if err := postText(ctx, state.Fixtures.URL+"/control/publication", state.Publication.URI); err != nil {
		return fmt.Errorf("the fixture server did not take the publication: %w; see %s/fixtures.log", err, state.Dir)
	}
	return printJSON(c.Stdout(), state.Publication)
}

func publishFixtureSite(ctx context.Context, pds, site string) (runPublication, error) {
	handle := "publisher-" + randomBase32(6) + ".test"
	acct, err := createAccount(ctx, pds, handle)
	if err != nil {
		return runPublication{}, fmt.Errorf("could not create %s on %s: %w", handle, pds, err)
	}
	pub := runPublication{Handle: acct.Handle, DID: acct.DID, URL: site}
	var created struct {
		URI string `json:"uri"`
	}
	if err := createRecord(ctx, pds, acct, standardfeed.CollectionPublication, map[string]any{
		"name":        "Example Fixture Publication",
		"url":         site,
		"description": "The fixture site's Standardfeed publication, published on the verify run's own PDS.",
	}, &created); err != nil {
		return runPublication{}, err
	}
	pub.URI = created.URI
	now := time.Now().UTC()
	for _, doc := range []struct {
		title, path string
		at          time.Time
	}{
		{"Standard fixture document published just now", "/posts/standard-fresh", now.Add(-time.Minute)},
		{"Standard fixture document from 2024", "/posts/standard-2024", time.Date(2024, 3, 1, 9, 0, 0, 0, time.UTC)},
	} {
		if err := createRecord(ctx, pds, acct, standardfeed.CollectionDocument, map[string]any{
			"site":        pub.URI,
			"title":       doc.title,
			"path":        doc.path,
			"publishedAt": doc.at.Format(time.RFC3339),
			"textContent": "A fixture document served from the verify run's own PDS.",
		}, &struct{}{}); err != nil {
			return runPublication{}, err
		}
	}
	return pub, nil
}

func createRecord(ctx context.Context, pds string, acct runAccount, collection string, record map[string]any, into any) error {
	record["$type"] = collection
	return postJSON(ctx, pds+"/xrpc/com.atproto.repo.createRecord", acct.AccessJwt, map[string]any{
		"repo": acct.DID, "collection": collection, "record": record, "validate": false,
	}, into)
}

func postText(ctx context.Context, target, body string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, strings.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "text/plain; charset=utf-8")
	res, err := (&http.Client{Timeout: 10 * time.Second}).Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("%s answered %s", target, res.Status)
	}
	return nil
}
