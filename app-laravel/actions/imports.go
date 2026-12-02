package actions

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/bluesky-social/indigo/atproto/syntax"

	"app/atprepo"
	"app/atsession"
	"app/lexicon"
	"app/opml"
)

type ImportSource struct {
	FeedURL string   `json:"feedUrl"`
	Title   string   `json:"title,omitempty"`
	SiteURL string   `json:"siteUrl,omitempty"`
	Tags    []string `json:"tags,omitempty"`
}

const unreadableSubscriptions = "Could not read subscriptions from your PDS"

func ExportOPML(ctx context.Context, sess *atsession.Session) (string, error) {
	records, err := atprepo.SessionWriter{}.ListRecords(ctx, sess, syntax.NSID(lexicon.Subscription))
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
