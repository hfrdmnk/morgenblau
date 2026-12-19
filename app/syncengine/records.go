package syncengine

import (
	"context"
	"log/slog"

	"github.com/bluesky-social/indigo/atproto/syntax"

	"app/atprepo"
	"app/atsession"
	"app/lexicon"
	"app/standardfeed"
)

type Repo interface {
	ListRecords(ctx context.Context, sess *atsession.Session, collection syntax.NSID) ([]atprepo.ListedRecord, error)
	DeleteRecord(ctx context.Context, sess *atsession.Session, collection syntax.NSID, rkey string) error
	GetLatestCommit(ctx context.Context, sess *atsession.Session, collection syntax.NSID) (string, error)
	ApplyWritesIfCommit(ctx context.Context, sess *atsession.Session, writes []atprepo.RecordWrite, commit string) ([]*atprepo.RecordRef, error)
	GetRecord(ctx context.Context, sess *atsession.Session, collection syntax.NSID, rkey syntax.RecordKey) (*atprepo.ListedRecord, error)
	PutRecordIfCID(ctx context.Context, sess *atsession.Session, collection syntax.NSID, rkey string, record map[string]any, cid string) (*atprepo.RecordRef, error)
}

type pdsSubscription struct {
	URI         string
	Rkey        string
	Kind        string
	FeedURL     string
	SiteURL     string
	Publication string
	Title       string
	Primary     bool
	Tags        []string
	ViaURI      string
	ViaCID      string
}

type pdsStandardSubscription struct {
	URI         string
	Rkey        string
	Publication string
}

type pdsSave struct {
	URI       string
	Rkey      string
	ItemURL   string
	FeedURL   string
	CreatedAt string
	Tags      []string
}

func listSubscriptions(ctx context.Context, repo Repo, sess *atsession.Session) ([]pdsSubscription, error) {
	records, err := repo.ListRecords(ctx, sess, lexicon.Subscription)
	if err != nil {
		return nil, err
	}
	out := make([]pdsSubscription, 0, len(records))
	for _, r := range records {
		sub, ok := toSubscription(ctx, r)
		if !ok {
			slog.WarnContext(ctx, "sync: skipping subscription with unknown source variant", "uri", r.URI)
			continue
		}
		out = append(out, sub)
	}
	return out, nil
}

func listStandardSubscriptions(ctx context.Context, repo Repo, sess *atsession.Session) ([]pdsStandardSubscription, error) {
	records, err := repo.ListRecords(ctx, sess, standardfeed.CollectionSubscription)
	if err != nil {
		return nil, err
	}
	out := make([]pdsStandardSubscription, 0, len(records))
	for _, r := range records {
		publication, _ := r.Value["publication"].(string)
		if publication == "" {
			slog.WarnContext(ctx, "sync: skipping standard subscription without publication", "uri", r.URI)
			continue
		}
		out = append(out, pdsStandardSubscription{URI: r.URI, Rkey: atprepo.RkeyFromATURI(r.URI), Publication: publication})
	}
	return out, nil
}

func listSaves(ctx context.Context, repo Repo, sess *atsession.Session) ([]pdsSave, error) {
	records, err := repo.ListRecords(ctx, sess, lexicon.Save)
	if err != nil {
		return nil, err
	}
	out := make([]pdsSave, 0, len(records))
	for _, r := range records {
		if err := lexicon.Readable(lexicon.Save, r.Value); err != nil {
			slog.WarnContext(ctx, "sync: skipping save that failed lexicon validation", "uri", r.URI, "err", err)
			continue
		}
		itemURL, _ := r.Value["itemUrl"].(string)
		feedURL, _ := r.Value["feedUrl"].(string)
		createdAt, _ := r.Value["createdAt"].(string)
		out = append(out, pdsSave{
			URI:       r.URI,
			Rkey:      atprepo.RkeyFromATURI(r.URI),
			ItemURL:   itemURL,
			FeedURL:   feedURL,
			CreatedAt: createdAt,
			Tags:      stringSlice(r.Value["tags"]),
		})
	}
	return out, nil
}

func toSubscription(ctx context.Context, r atprepo.ListedRecord) (pdsSubscription, bool) {
	if err := lexicon.Readable(lexicon.Subscription, r.Value); err != nil {
		slog.WarnContext(ctx, "sync: skipping subscription that failed lexicon validation", "uri", r.URI, "err", err)
		return pdsSubscription{}, false
	}
	source, ok := r.Value["source"].(map[string]any)
	if !ok {
		return pdsSubscription{}, false
	}
	title, _ := r.Value["title"].(string)
	primary, _ := r.Value["primary"].(bool)
	via, _ := r.Value["via"].(map[string]any)
	viaURI, _ := via["uri"].(string)
	viaCID, _ := via["cid"].(string)
	sub := pdsSubscription{
		URI:     r.URI,
		Rkey:    atprepo.RkeyFromATURI(r.URI),
		Title:   title,
		Primary: primary,
		Tags:    stringSlice(r.Value["tags"]),
		ViaURI:  viaURI,
		ViaCID:  viaCID,
	}
	switch source["$type"] {
	case lexicon.SourceRSS:
		sub.Kind = kindRSS
		sub.FeedURL, _ = source["feedUrl"].(string)
		sub.SiteURL, _ = source["siteUrl"].(string)
		return sub, sub.FeedURL != ""
	case lexicon.SourceStandard:
		sub.Kind = kindStandardfeed
		sub.Publication, _ = source["publication"].(string)
		return sub, sub.Publication != ""
	}
	return pdsSubscription{}, false
}

func stringSlice(v any) []string {
	raw, ok := v.([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		if s, ok := item.(string); ok {
			out = append(out, s)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}
