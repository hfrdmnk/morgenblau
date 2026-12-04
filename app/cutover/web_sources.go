package cutover

import (
	"context"

	"go.laravel.com/db"
)

func ImportWebSources(ctx context.Context, source *db.DB, readers Readers) ([]Imported, error) {
	var report []Imported
	for _, step := range []func(context.Context, *db.DB, Readers) (Imported, error){
		importWebSources, importWebSourceAliases, importWebSourceItems, importWebSourcePolls, importWebSourceRepairs, importWebModelSpend,
	} {
		imported, err := step(ctx, source, readers)
		if err != nil {
			return nil, err
		}
		report = append(report, imported)
	}
	return report, nil
}

type oldWebSource struct {
	ID                  string `db:"id"`
	ListingKey          string
	ListingURL          string `db:"listing_url"`
	SiteURL             string `db:"site_url"`
	Title               string
	Recipe              string
	Health              string
	HealthReason        string
	SetupCost           string
	CreatedByDID        string `db:"created_by_did"`
	CreatedAt           string
	UpdatedAt           string
	SetupAt             string
	SetupHealth         string
	SetupHealthReason   string
	SetupSeq            int64
	SetupTriedAt        string
	LastPolledAt        *string
	NextPollAt          *string
	Etag                *string
	LastModified        *string
	LinkSetHash         *string
	ConsecutiveFailures int64
	LastCheckedAt       *string
	AnchoredByDID       *string `db:"anchored_by_did"`
	AnchoredAt          *string
	OfferedAt           string
	ServedAt            *string
}

func importWebSources(ctx context.Context, source *db.DB, readers Readers) (Imported, error) {
	report := Imported{Table: "web_sources"}
	old, err := db.Select[oldWebSource](source.Context(ctx), "select * from web_sources order by created_at, id")
	if err != nil {
		return report, err
	}
	report.Read = len(old)
	rows := make([]db.Values, 0, len(old))
	for _, s := range old {
		var c converter
		createdBy, err := readers.id(s.CreatedByDID)
		if err != nil {
			return report, err
		}
		var anchoredBy *int64
		if s.AnchoredByDID != nil {
			id, err := readers.id(*s.AnchoredByDID)
			if err != nil {
				return report, err
			}
			anchoredBy = &id
		}
		recipe, cost := s.Recipe, s.SetupCost
		row := db.Values{
			"id": s.ID, "listing_key": s.ListingKey, "listing_url": s.ListingURL, "site_url": s.SiteURL, "title": s.Title,
			"recipe": c.document("recipe", &recipe, "{}"),
			"health": s.Health, "health_reason": s.HealthReason,
			"setup_cost":         c.document("setup_cost", &cost, "{}"),
			"created_by_user_id": createdBy,
			"setup_at":           c.at("setup_at", s.SetupAt),
			"setup_health":       s.SetupHealth, "setup_health_reason": s.SetupHealthReason, "setup_seq": s.SetupSeq,
			"setup_tried_at": c.at("setup_tried_at", s.SetupTriedAt),
			"last_polled_at": c.maybeAt("last_polled_at", s.LastPolledAt),
			"next_poll_at":   c.maybeAt("next_poll_at", s.NextPollAt),
			"etag":           s.Etag, "last_modified": s.LastModified, "link_set_hash": s.LinkSetHash,
			"consecutive_failures": s.ConsecutiveFailures,
			"last_checked_at":      c.maybeAt("last_checked_at", s.LastCheckedAt),
			"anchored_by_user_id":  anchoredBy,
			"anchored_at":          c.maybeAt("anchored_at", s.AnchoredAt),
			"offered_at":           c.maybeAt("offered_at", &s.OfferedAt),
			"served_at":            c.maybeAt("served_at", s.ServedAt),
			"created_at":           c.at("created_at", s.CreatedAt),
			"updated_at":           c.at("updated_at", s.UpdatedAt),
		}
		if err := c.row("web_sources", s.ID); err != nil {
			return report, err
		}
		rows = append(rows, row)
	}
	if err := insert(ctx, "web_sources", rows); err != nil {
		return report, err
	}
	report.Written = len(rows)
	return report, nil
}

func importWebSourceAliases(ctx context.Context, source *db.DB, _ Readers) (Imported, error) {
	type alias struct {
		ListingKey string
		SourceID   string
	}
	report := Imported{Table: "web_source_aliases"}
	old, err := db.Select[alias](source.Context(ctx), "select listing_key, source_id from web_source_aliases order by listing_key")
	if err != nil {
		return report, err
	}
	report.Read = len(old)
	rows := make([]db.Values, len(old))
	for i, a := range old {
		rows[i] = db.Values{"listing_key": a.ListingKey, "web_source_id": a.SourceID}
	}
	report.Written = len(rows)
	return report, insert(ctx, "web_source_aliases", rows)
}

func importWebSourceItems(ctx context.Context, source *db.DB, _ Readers) (Imported, error) {
	type item struct {
		SourceID    string
		URL         string `db:"url"`
		Title       string
		PublishedAt *string
		Excerpt     string
		FirstSeenAt string
		History     int64
		Position    int64
	}
	report := Imported{Table: "web_source_items"}
	old, err := db.Select[item](source.Context(ctx), "select * from web_source_items order by source_id, position, url")
	if err != nil {
		return report, err
	}
	report.Read = len(old)
	rows := make([]db.Values, 0, len(old))
	for _, it := range old {
		var c converter
		row := db.Values{
			"web_source_id": it.SourceID, "url": it.URL, "title": it.Title,
			"published_at":  c.maybeAt("published_at", it.PublishedAt),
			"excerpt":       it.Excerpt,
			"first_seen_at": c.at("first_seen_at", it.FirstSeenAt),
			"history":       it.History == 1, "position": it.Position,
		}
		if err := c.row("web_source_items", it.URL); err != nil {
			return report, err
		}
		rows = append(rows, row)
	}
	report.Written = len(rows)
	return report, insert(ctx, "web_source_items", rows)
}

func importWebSourcePolls(ctx context.Context, source *db.DB, _ Readers) (Imported, error) {
	type poll struct {
		ID          int64
		SourceID    string
		PolledAt    string
		ItemCount   int64
		URLs        string `db:"urls"`
		Titles      string
		URLTemplate string `db:"url_template"`
		DateFrac    float64
		TitleShape  float64
	}
	report := Imported{Table: "web_source_polls"}
	old, err := db.Select[poll](source.Context(ctx), "select * from web_source_polls order by id")
	if err != nil {
		return report, err
	}
	report.Read = len(old)
	rows := make([]db.Values, 0, len(old))
	for _, p := range old {
		var c converter
		row := db.Values{
			"id": p.ID, "web_source_id": p.SourceID,
			"polled_at":    c.at("polled_at", p.PolledAt),
			"item_count":   p.ItemCount,
			"urls":         c.document("urls", &p.URLs, "[]"),
			"titles":       c.document("titles", &p.Titles, "[]"),
			"url_template": p.URLTemplate, "date_frac": p.DateFrac, "title_shape": p.TitleShape,
		}
		if err := c.row("web_source_polls", p.SourceID); err != nil {
			return report, err
		}
		rows = append(rows, row)
	}
	report.Written = len(rows)
	return report, insert(ctx, "web_source_polls", rows)
}

func importWebSourceRepairs(ctx context.Context, source *db.DB, _ Readers) (Imported, error) {
	type repair struct {
		ID          int64
		SourceID    string
		AttemptedAt string
		Cause       string
		Outcome     string
		Step        string
		Rule        string
		Reason      string
		UsedModel   int64
		USD         float64 `db:"usd"`
	}
	report := Imported{Table: "web_source_repairs"}
	old, err := db.Select[repair](source.Context(ctx), "select * from web_source_repairs order by id")
	if err != nil {
		return report, err
	}
	report.Read = len(old)
	rows := make([]db.Values, 0, len(old))
	for _, r := range old {
		var c converter
		row := db.Values{
			"id": r.ID, "web_source_id": r.SourceID,
			"attempted_at": c.at("attempted_at", r.AttemptedAt),
			"cause":        r.Cause, "outcome": r.Outcome, "step": r.Step, "rule": r.Rule, "reason": r.Reason,
			"used_model": r.UsedModel == 1, "usd": r.USD,
		}
		if err := c.row("web_source_repairs", r.SourceID); err != nil {
			return report, err
		}
		rows = append(rows, row)
	}
	report.Written = len(rows)
	return report, insert(ctx, "web_source_repairs", rows)
}

func importWebModelSpend(ctx context.Context, source *db.DB, _ Readers) (Imported, error) {
	type spend struct {
		ID      int64
		SpentAt string
		Kind    string
		USD     float64 `db:"usd"`
	}
	report := Imported{Table: "web_model_spend"}
	old, err := db.Select[spend](source.Context(ctx), "select * from web_model_spend order by id")
	if err != nil {
		return report, err
	}
	report.Read = len(old)
	rows := make([]db.Values, 0, len(old))
	for _, s := range old {
		var c converter
		row := db.Values{"id": s.ID, "spent_at": c.at("spent_at", s.SpentAt), "kind": s.Kind, "usd": s.USD}
		if err := c.row("web_model_spend", s.Kind); err != nil {
			return report, err
		}
		rows = append(rows, row)
	}
	report.Written = len(rows)
	return report, insert(ctx, "web_model_spend", rows)
}
