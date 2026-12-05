package websource

import (
	"context"
	"encoding/json/v2"
	"log/slog"
	"net/url"

	"go.laravel.com/db"

	"app/models"
	"app/postkey"
	"app/webfeed"
)

const sectionChecksPerSweep = 3

func needsSectionCheck(src models.WebSource) bool {
	var r webfeed.Recipe
	if src.AnchoredByUserID != nil || json.Unmarshal(src.Recipe.V, &r) != nil {
		return false
	}
	return (r.Mode == webfeed.ModeStreams || r.Mode == webfeed.ModeCSS) && r.Setup.Anchor == "" && !r.Setup.SectionChecked
}

func (s *Service) checkSection(ctx context.Context, src models.WebSource) error {
	listing, err := parseHTTPURL(src.ListingURL)
	if err != nil {
		return err
	}
	select {
	case s.slots <- struct{}{}:
	default:
		return ErrBusy
	}
	gen, err := func() (Generated, error) {
		defer func() { <-s.slots }()
		setupCtx, cancel := context.WithTimeout(ctx, s.setupTimeout)
		defer cancel()
		return s.setupInSlot(setupCtx, listing.String(), "", false)
	}()
	switch {
	case ctx.Err() != nil:
		return ctx.Err()
	case err != nil:
		slog.InfoContext(ctx, "web source section check failed; not retried", "id", src.ID, "err", err)
	default:
		if moved, err := s.moveToSection(ctx, src, listing, gen); moved || err != nil {
			return err
		}
	}
	_, err = db.Table("web_sources").WhereEq("id", src.ID).WhereEq("setup_seq", src.SetupSeq).Update(ctx, db.Values{
		"recipe":     db.Raw(`jsonb_set(recipe, '{setup}', COALESCE(recipe->'setup', '{}'::jsonb) || '{"section_checked":true}'::jsonb)`),
		"updated_at": now(ctx),
	})
	return err
}

func (s *Service) moveToSection(ctx context.Context, src models.WebSource, listing *url.URL, gen Generated) (bool, error) {
	setup, err := newSetupRow(listingKey(listing), listing, gen)
	if err != nil || setup.key == setup.pastedKey || gen.Health != HealthOK {
		return false, err
	}
	current, err := currentPosts(ctx, &src)
	if err != nil {
		return false, err
	}
	have := map[string]bool{}
	for _, it := range gen.Items {
		have[postkey.URL(it.URL)] = true
	}
	for _, u := range current {
		if !have[postkey.URL(u)] {
			return false, nil
		}
	}
	slog.InfoContext(ctx, "web source moves to its section page", "id", src.ID, "from", src.ListingURL, "to", setup.listingURL)
	setup.replaces, setup.atSeq = src.ID, &src.SetupSeq
	_, _, err = s.storeSetup(ctx, src.CreatedByUserID, setup)
	return true, err
}

func currentPosts(ctx context.Context, src *models.WebSource) ([]string, error) {
	rows, err := recentPolls(ctx, src)
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		if len(r.URLs.V) > 0 {
			return r.URLs.V, nil
		}
	}
	return nil, nil
}
