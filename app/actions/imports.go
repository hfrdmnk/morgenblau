package actions

import (
	"cmp"
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/url"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/bluesky-social/indigo/atproto/auth/oauth"
	"github.com/bluesky-social/indigo/atproto/syntax"
	laravel "go.laravel.com"
	"go.laravel.com/date"
	"go.laravel.com/db"

	"app/atprepo"
	"app/atsession"
	"app/lexicon"
	"app/models"
	"app/oauth/scopes"
	"app/opml"
	"app/pds"
)

type ImportSource struct {
	FeedURL string   `json:"feedUrl"`
	Title   string   `json:"title,omitempty"`
	SiteURL string   `json:"siteUrl,omitempty"`
	Tags    []string `json:"tags,omitempty"`
}

const unreadableSubscriptions = "Could not read the subscriptions in your account. Try again."

func ExportOPML(ctx context.Context, reader *models.User, sess *atsession.Session) (string, error) {
	records, err := pds.ReaderRepo{Reader: reader}.ListRecords(ctx, sess, syntax.NSID(lexicon.Subscription))
	if err != nil {
		slog.WarnContext(ctx, "export: list subscriptions failed", "err", err)
		return "", upstream(unreadableSubscriptions)
	}
	var outlines []opml.Tagged
	for _, record := range records {
		s, ok := rssImportSource(record.Value)
		if !ok {
			continue
		}
		title := s.Title
		if title == "" {
			title = s.FeedURL
		}
		outlines = append(outlines, opml.Tagged{Outline: opml.Outline{Text: title, Title: title, Type: "rss", XMLURL: s.FeedURL, HTMLURL: s.SiteURL}, Tags: s.Tags})
	}
	document, err := opml.Encode("Morgenblau sources", outlines, true)
	if err != nil {
		return "", &Failure{Status: http.StatusInternalServerError, Code: "internal_error", Message: "Could not create the OPML file"}
	}
	return document, nil
}

func rssImportSource(record map[string]any) (ImportSource, bool) {
	source, ok := record["source"].(map[string]any)
	if !ok || source["$type"] != lexicon.SourceRSS {
		return ImportSource{}, false
	}
	return ImportSource{FeedURL: recordString(source, "feedUrl"), SiteURL: recordString(source, "siteUrl"), Title: recordString(record, "title"), Tags: recordTags(record)}, true
}

func recordString(record map[string]any, key string) string {
	value, _ := record[key].(string)
	return value
}

func recordTags(record map[string]any) []string {
	switch values := record["tags"].(type) {
	case []string:
		return values
	case []any:
		out := make([]string, 0, len(values))
		for _, value := range values {
			if tag, ok := value.(string); ok {
				out = append(out, tag)
			}
		}
		return out
	default:
		return nil
	}
}

type ImportPlan struct {
	Sources     []ImportSource `json:"sources"`
	Warnings    []string       `json:"warnings"`
	Provider    string         `json:"provider,omitempty"`
	PrivateList string         `json:"privateList,omitempty"`
}

const (
	PrivateListAsk         = "ask"
	PrivateListRead        = "read"
	PrivateListDeclined    = "declined"
	PrivateListUnsupported = "unsupported"
	PrivateListUnreadable  = "unreadable"
)

type ImportFailure struct {
	FeedURL string `json:"feedUrl"`
	Message string `json:"message"`
}

type ImportResult struct {
	Added     int             `json:"added"`
	Updated   int             `json:"updated"`
	Unchanged int             `json:"unchanged"`
	Failures  []ImportFailure `json:"failures"`
}

const (
	MaxImportBatch        = 5
	importTimeout         = 20 * time.Second
	importAttempts        = 3
	importConflictMessage = "Your subscriptions changed during the import. Retry to merge with the latest changes."
)

var youtubeChannelID = regexp.MustCompile(`^UC[A-Za-z0-9_-]{22}$`)

func PrepareImport(ctx context.Context, sess *atsession.Session, provider, opmlDocument, csvDocument string) (ImportPlan, error) {
	switch provider {
	case "opml":
		feeds, err := opml.Parse(opmlDocument)
		if err != nil {
			return ImportPlan{}, invalid("opml", err.Error())
		}
		sources := make([]ImportSource, 0, len(feeds))
		for _, f := range feeds {
			sources = append(sources, ImportSource{FeedURL: f.FeedURL, Title: f.Title, SiteURL: f.SiteURL, Tags: f.Tags})
		}
		return prepareImportSources(withHTTPS(ctx, sources)), nil
	case "youtube":
		return parseYouTubeCSV(csvDocument)
	}
	list, ok := scopes.ImportLists[provider]
	if !ok {
		return ImportPlan{}, fmt.Errorf("import: unknown provider %q", provider)
	}
	private, state := readPrivateList(ctx, sess, list)
	if state == PrivateListAsk {
		return ImportPlan{Sources: []ImportSource{}, Warnings: []string{}, Provider: provider, PrivateList: state}, nil
	}
	return planListImport(ctx, sess, provider, private, state)
}

func PrepareGrantedImport(ctx context.Context, sess, grant *atsession.Session, provider string, grantErr error) (ImportPlan, error) {
	list, ok := scopes.ImportLists[provider]
	if !ok {
		return ImportPlan{}, fmt.Errorf("import: unknown provider %q", provider)
	}
	if grantErr != nil {
		slog.InfoContext(ctx, "import: no grant to read the private list", "provider", provider, "err", grantErr)
		return planListImport(ctx, sess, provider, nil, grantRefusal(grantErr))
	}
	private, state := readPrivateList(ctx, grant, list)
	if state == PrivateListAsk {
		state = PrivateListUnreadable
	}
	return planListImport(ctx, sess, provider, private, state)
}

func grantRefusal(err error) string {
	callbackErr, ok := errors.AsType[*oauth.AuthRequestCallbackError](err)
	switch {
	case ok && callbackErr.ErrorCode == "access_denied":
		return PrivateListDeclined
	case ok && callbackErr.ErrorCode == "invalid_scope":
		return PrivateListUnsupported
	}
	return PrivateListUnreadable
}

func readPrivateList(ctx context.Context, sess *atsession.Session, list scopes.ImportList) ([]atprepo.ListedRecord, string) {
	space := atprepo.SpaceWriter{Type: syntax.NSID(list.SpaceType), Skey: "self"}
	collection := syntax.NSID(list.Collection)
	records, err := space.ListRecords(ctx, sess, collection)
	switch {
	case err == nil:
	case atprepo.IsAPIError(err, "SpaceNotFound"), atprepo.IsAPIError(err, "SpaceDeleted"):
		return nil, PrivateListRead
	case atprepo.HostLacksSpaces(err):
		return nil, PrivateListUnsupported
	case atprepo.SpaceAccessMissing(err):
		return nil, PrivateListAsk
	default:
		slog.WarnContext(ctx, "import: list the private list failed", "list", list.SpaceType, "err", err)
		return nil, PrivateListUnreadable
	}
	for i, record := range records {
		if record.Value != nil {
			continue
		}
		full, err := space.GetRecord(ctx, sess, collection, syntax.RecordKey(atprepo.RkeyFromATURI(record.URI)))
		if err != nil {
			slog.WarnContext(ctx, "import: get a private record without a value failed", "list", list.SpaceType, "err", err)
			return nil, PrivateListUnreadable
		}
		records[i].Value = full.Value
	}
	return records, PrivateListRead
}

func planListImport(ctx context.Context, sess *atsession.Session, provider string, private []atprepo.ListedRecord, state string) (ImportPlan, error) {
	list := scopes.ImportLists[provider]
	public, err := atprepo.SessionWriter{}.ListRecords(ctx, sess, syntax.NSID(list.Collection))
	if err != nil {
		slog.WarnContext(ctx, "import: list foreign subscriptions failed", "provider", provider, "err", err)
		return ImportPlan{}, upstream(unreadableSubscriptions)
	}
	var sources []ImportSource
	var warnings []string
	for _, record := range slices.Concat(public, private) {
		v := record.Value
		if kind := recordString(v, "sourceType"); provider == "skyreader" && kind != "" && kind != "rss" {
			warnings = append(warnings, "Skipped a Skyreader source that is not an RSS or Atom feed")
			continue
		}
		s := ImportSource{FeedURL: recordString(v, "feedUrl"), Title: recordString(v, "title"), Tags: []string{recordString(v, "category")}}
		if provider == "skyreader" {
			s.SiteURL = recordString(v, "siteUrl")
			if title := recordString(v, "customTitle"); title != "" {
				s.Title = title
			}
			s.Tags = append(s.Tags, recordTags(v)...)
		}
		sources = append(sources, s)
	}
	plan := prepareImportSources(withHTTPS(ctx, sources))
	plan.Warnings = append(plan.Warnings, warnings...)
	plan.Provider, plan.PrivateList = provider, state
	return plan, nil
}

func withHTTPS(ctx context.Context, sources []ImportSource) []ImportSource {
	feedURLs := make([]string, len(sources))
	for i, s := range sources {
		feedURLs[i] = s.FeedURL
	}
	for i, feedURL := range preferHTTPS(ctx, feedURLs...) {
		sources[i].FeedURL = feedURL
	}
	return sources
}

func ImportSources(ctx context.Context, reader *models.User, sess *atsession.Session, repo pds.ConditionalRepo, sources []ImportSource) (ImportResult, error) {
	plan := prepareImportSources(sources)
	if len(plan.Warnings) != 0 {
		return ImportResult{}, invalid("sources", strings.Join(plan.Warnings, "; "))
	}
	ctx, cancel := context.WithTimeout(pds.WithBudgetOf(ctx, int64(len(plan.Sources))), importTimeout)
	defer cancel()
	result := ImportResult{Failures: []ImportFailure{}}
	for _, source := range plan.Sources {
		status, err := importSubscription(ctx, reader, sess, repo, source)
		if err != nil {
			result.Failures = append(result.Failures, ImportFailure{FeedURL: source.FeedURL, Message: err.Error()})
			continue
		}
		switch status {
		case "added":
			result.Added++
		case "updated":
			result.Updated++
		case "unchanged":
			result.Unchanged++
		}
	}
	return result, nil
}

func importSubscription(ctx context.Context, reader *models.User, sess *atsession.Session, repo pds.ConditionalRepo, incoming ImportSource) (string, error) {
	rekeyed := false
	for attempt := 0; attempt < importAttempts; attempt++ {
		baseline, err := subscriptionByFeedURL(ctx, reader.ID, incoming.FeedURL)
		if err != nil {
			laravel.Report(ctx, fmt.Errorf("import: read the local subscription index: %w", err))
			return "", errors.New("Could not read the local subscription index. Please retry.")
		}
		head, err := repo.GetLatestCommit(ctx, sess, syntax.NSID(lexicon.Subscription))
		if err != nil {
			laravel.Report(ctx, fmt.Errorf("import: read the PDS repository head: %w", err))
			return "", errors.New("Could not read your account. Please retry.")
		}
		records, err := repo.ListRecords(ctx, sess, syntax.NSID(lexicon.Subscription))
		if err != nil {
			laravel.Report(ctx, fmt.Errorf("import: list existing PDS subscriptions: %w", err))
			return "", errors.New("Could not read the subscriptions already in your account. Please retry.")
		}
		old, found, err := existingImportSubscription(records, append([]string{incoming.FeedURL}, feedAliases(ctx, incoming.FeedURL)...))
		if err != nil {
			return "", err
		}
		if followed, _ := rssImportSource(old.Value); found && followed.FeedURL != incoming.FeedURL && !rekeyed {
			incoming.FeedURL, rekeyed = followed.FeedURL, true
			attempt--
			continue
		}
		status, err := writeImportSubscription(ctx, reader, sess, repo, incoming, importSnapshot{head: head, record: old, found: found, local: baseline})
		if !isSwapConflict(err) {
			return status, err
		}
	}
	return "", errors.New(importConflictMessage)
}

type importSnapshot struct {
	head   string
	record atprepo.ListedRecord
	found  bool
	local  *subscriptionRow
}

func writeImportSubscription(ctx context.Context, reader *models.User, sess *atsession.Session, repo pds.ConditionalRepo, incoming ImportSource, snapshot importSnapshot) (string, error) {
	old, found := snapshot.record, snapshot.found
	now := date.Now(ctx).UTC()
	record := importRecord(incoming, now.Format(time.RFC3339))
	status := "added"
	if found {
		merged, err := mergeImportTags(recordTags(old.Value), incoming.Tags)
		if err != nil {
			return "", err
		}
		record = maps.Clone(old.Value)
		status = "unchanged"
		if !slices.Equal(merged, recordTags(old.Value)) {
			record["tags"] = merged
			status = "updated"
		}
	}
	if status != "unchanged" {
		if err := lexicon.ValidateRecord(lexicon.Subscription, record); err != nil {
			return "", errors.New("Source metadata exceeds the subscription limits")
		}
	}
	source, _ := rssImportSource(record)
	primary, _ := record["primary"].(bool)
	createdAt, err := time.Parse(time.RFC3339, recordString(record, "createdAt"))
	if err != nil {
		createdAt = now
	}
	var feedID int64
	_, err = pds.CommitThenMirror(ctx, reader, "subscription import", func() (*atprepo.RecordRef, error) {
		switch {
		case status == "unchanged":
			return &atprepo.RecordRef{URI: old.URI, CID: old.CID}, nil
		case found:
			return repo.PutRecordIfCID(ctx, sess, syntax.NSID(lexicon.Subscription), atprepo.RkeyFromATURI(old.URI), record, old.CID)
		default:
			return repo.CreateRecordIfCommit(ctx, sess, syntax.NSID(lexicon.Subscription), record, snapshot.head)
		}
	}, func(ref *atprepo.RecordRef) error {
		id, err := db.TransactionValue(ctx, func(ctx context.Context) (int64, error) {
			current, err := subscriptionByFeedURL(ctx, reader.ID, source.FeedURL)
			if err != nil {
				return 0, err
			}
			if !reflect.DeepEqual(current, snapshot.local) {
				return 0, errors.New("subscription changed during PDS import")
			}
			id, err := upsertFeed(ctx, source.FeedURL, KindRSS, source.SiteURL, now)
			if err != nil {
				return 0, err
			}
			tagList := source.Tags
			if tagList == nil {
				tagList = []string{}
			}
			return id, upsertSubscription(ctx, models.Subscription{
				UserID:    reader.ID,
				FeedID:    id,
				Rkey:      atprepo.RkeyFromATURI(ref.URI),
				AtURI:     ref.URI,
				Kind:      KindRSS,
				Title:     nilIfEmpty(source.Title),
				IsPrimary: primary,
				Tags:      db.NewJSON(tagList),
				CreatedAt: createdAt,
				UpdatedAt: now,
			})
		})
		if err == nil {
			feedID = id
		}
		return err
	})
	switch {
	case isSwapConflict(err):
		return "", err
	case errors.Is(err, pds.ErrCommitAlreadySpent):
		return "", errors.New(importConflictMessage)
	case err != nil:
		slog.WarnContext(ctx, "subscription import: PDS write failed", "err", err)
		return "", errors.New("Could not confirm that this source was saved. Retry safely to check or finish it.")
	}
	if feedID != 0 {
		startFetch(ctx, reader.ID, feedID)
	}
	return status, nil
}

func existingImportSubscription(records []atprepo.ListedRecord, feedURLs []string) (atprepo.ListedRecord, bool, error) {
	var chosen atprepo.ListedRecord
	found, invalidRecord := false, false
	for _, record := range records {
		s, ok := rssImportSource(record.Value)
		if !ok || !slices.Contains(feedURLs, s.FeedURL) {
			continue
		}
		if err := lexicon.ValidateRecordLenient(lexicon.Subscription, record.Value); err != nil {
			invalidRecord = true
			continue
		}
		if !found || record.URI < chosen.URI {
			chosen, found = record, true
		}
	}
	if !found && invalidRecord {
		return chosen, false, errors.New("Your existing subscription to this source has details Morgenblau can’t read, so it left the source as it is.")
	}
	return chosen, found, nil
}

func prepareImportSources(sources []ImportSource) ImportPlan {
	plan := ImportPlan{Sources: []ImportSource{}, Warnings: []string{}}
	positions := map[string]int{}
	var merged []ImportSource
	for _, source := range sources {
		source.FeedURL = strings.TrimSpace(source.FeedURL)
		source.SiteURL = strings.TrimSpace(source.SiteURL)
		source.Title = strings.TrimSpace(source.Title)
		if i, ok := positions[source.FeedURL]; ok {
			merged[i].Tags = append(merged[i].Tags, source.Tags...)
			if merged[i].Title == "" {
				merged[i].Title = source.Title
			}
			if merged[i].SiteURL == "" {
				merged[i].SiteURL = source.SiteURL
			}
			continue
		}
		positions[source.FeedURL] = len(merged)
		merged = append(merged, source)
	}
	for _, source := range merged {
		tagList, err := mergeImportTags(nil, source.Tags)
		if err == nil {
			source.Tags = tagList
			err = validateImportSource(source)
		}
		if err != nil {
			label := cmp.Or(source.Title, source.FeedURL, "Unnamed source")
			plan.Warnings = append(plan.Warnings, label+": "+err.Error())
			continue
		}
		plan.Sources = append(plan.Sources, source)
	}
	return plan
}

func mergeImportTags(existing, incoming []string) ([]string, error) {
	var out []string
	seen := map[string]bool{}
	for _, group := range [][]string{existing, incoming} {
		for _, tag := range group {
			tag = strings.TrimSpace(tag)
			if tag == "" || seen[strings.ToLower(tag)] {
				continue
			}
			seen[strings.ToLower(tag)] = true
			out = append(out, tag)
		}
	}
	if len(out) == 0 {
		return nil, nil
	}
	if err := lexicon.ValidateRecord(lexicon.Subscription, map[string]any{
		"source": sourceUnion(KindRSS, "https://example.com/feed", ""), "createdAt": "2026-01-01T00:00:00Z", "tags": out,
	}); err != nil {
		return nil, errors.New("Tags must fit within 10 tags of 64 characters each")
	}
	return out, nil
}

func validateImportSource(s ImportSource) error {
	u, err := url.Parse(s.FeedURL)
	if err != nil || !isWellFormedFeedURL(s.FeedURL) || u.User != nil || u.Fragment != "" {
		return errors.New("A valid HTTP or HTTPS feed URL is required")
	}
	if s.SiteURL != "" && !isWellFormedFeedURL(s.SiteURL) {
		return errors.New("Invalid website URL")
	}
	if err := lexicon.ValidateRecord(lexicon.Subscription, importRecord(s, "2026-01-01T00:00:00Z")); err != nil {
		return errors.New("Source metadata exceeds the subscription limits")
	}
	return nil
}

func importRecord(s ImportSource, createdAt string) map[string]any {
	record := map[string]any{"$type": lexicon.Subscription, "source": sourceUnion(KindRSS, s.FeedURL, s.SiteURL), "createdAt": createdAt}
	if s.Title != "" {
		record["title"] = s.Title
	}
	if len(s.Tags) != 0 {
		record["tags"] = s.Tags
	}
	return record
}

func parseYouTubeCSV(input string) (ImportPlan, error) {
	r := csv.NewReader(strings.NewReader(strings.TrimPrefix(input, "\ufeff")))
	r.FieldsPerRecord = 3
	if _, err := r.Read(); err != nil {
		return ImportPlan{}, invalid("csv", "Choose the YouTube subscriptions CSV file from Google Takeout")
	}
	var sources []ImportSource
	var warnings []string
	for {
		row, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return ImportPlan{}, invalid("csv", "Could not read the YouTube subscriptions CSV file")
		}
		channelID := strings.TrimSpace(row[0])
		if !youtubeChannelID.MatchString(channelID) {
			line, _ := r.FieldPos(0)
			warnings = append(warnings, fmt.Sprintf("Row %d: invalid YouTube channel ID", line))
			continue
		}
		sources = append(sources, ImportSource{
			FeedURL: "https://www.youtube.com/feeds/videos.xml?channel_id=" + channelID,
			SiteURL: "https://www.youtube.com/channel/" + channelID,
			Title:   row[2],
		})
	}
	plan := prepareImportSources(sources)
	plan.Warnings = append(plan.Warnings, warnings...)
	return plan, nil
}
