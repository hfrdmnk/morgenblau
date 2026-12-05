package actions

import (
	"cmp"
	"context"
	"slices"
	"time"

	"github.com/bluesky-social/indigo/atproto/syntax"
	"go.laravel.com/db"
	"go.laravel.com/task"

	"app/profiles"
	"app/services"
)

const (
	maxConcurrentProfileLookups = 8
	usageProfileBudget          = 3 * time.Second
)

type Usage struct {
	Totals UsageTotals   `json:"totals"`
	People []UsagePerson `json:"people"`
}

type UsageTotals struct {
	People     int64 `json:"people"`
	Regular    int64 `json:"regular"`
	Generated  int64 `json:"generated"`
	Newsletter int64 `json:"newsletter"`
}

type UsagePerson struct {
	DID          string     `json:"did"`
	Handle       string     `json:"handle"`
	DisplayName  *string    `json:"displayName"`
	Avatar       *string    `json:"avatar"`
	LastActiveAt *time.Time `json:"lastActiveAt"`
	Regular      int64      `json:"regular"`
	Generated    int64      `json:"generated"`
	Newsletter   int64      `json:"newsletter"`
}

type usageRow struct {
	UserID       int64
	DID          string `db:"did"`
	Total        int64
	Generated    int64
	LastActiveAt *time.Time
}

func AdminUsage(ctx context.Context, newsletterCounts map[int64]int64) (Usage, error) {
	current, legacy := generatedFeedPrefixes(ctx)
	rows, err := db.Select[usageRow](ctx, `
SELECT u.id AS user_id, u.did, coalesce(s.total, 0) AS total, coalesce(s.generated, 0) AS generated, a.last_active_at
FROM users u
LEFT JOIN (
    SELECT s.user_id, count(*) AS total,
        count(*) FILTER (WHERE starts_with(f.feed_url, ?::text) OR starts_with(f.feed_url, ?::text)) AS generated
    FROM subscriptions s JOIN feeds f ON f.id = s.feed_id
    GROUP BY s.user_id
) s ON s.user_id = u.id
LEFT JOIN (
    SELECT user_id, max(updated_at) AS last_active_at FROM oauth_sessions GROUP BY user_id
) a ON a.user_id = u.id`, current, legacy)
	if err != nil {
		return Usage{}, err
	}

	usage := Usage{People: []UsagePerson{}}
	for _, row := range rows {
		newsletter := newsletterCounts[row.UserID]
		if row.Total == 0 && row.LastActiveAt == nil && newsletter == 0 {
			continue
		}
		usage.People = append(usage.People, UsagePerson{
			DID:          row.DID,
			LastActiveAt: row.LastActiveAt,
			Regular:      row.Total - row.Generated,
			Generated:    row.Generated,
			Newsletter:   newsletter,
		})
	}
	resolveProfiles(ctx, usage.People)
	slices.SortFunc(usage.People, func(a, b UsagePerson) int {
		return cmp.Or(compareLastActive(b.LastActiveAt, a.LastActiveAt), cmp.Compare(a.DID, b.DID))
	})
	for _, p := range usage.People {
		usage.Totals.People++
		usage.Totals.Regular += p.Regular
		usage.Totals.Generated += p.Generated
		usage.Totals.Newsletter += p.Newsletter
	}
	return usage, nil
}

func compareLastActive(a, b *time.Time) int {
	switch {
	case a == nil && b == nil:
		return 0
	case a == nil:
		return -1
	case b == nil:
		return 1
	}
	return a.Compare(*b)
}

func resolveProfiles(ctx context.Context, people []UsagePerson) {
	deadline := time.Now().Add(usageProfileBudget)
	cache := services.From(ctx).Profiles
	lookups := make([]*UsagePerson, len(people))
	for i := range people {
		lookups[i] = &people[i]
	}
	_ = task.Each(ctx, lookups, maxConcurrentProfileLookups, func(ctx context.Context, person *UsagePerson) error {
		did, err := syntax.ParseDID(person.DID)
		if err != nil {
			return nil
		}
		ctx, cancel := context.WithDeadline(ctx, deadline)
		defer cancel()
		profile, err := cache.Lookup(ctx, did)
		if err != nil {
			return nil
		}
		person.Handle, person.DisplayName, person.Avatar = profile.Handle, profile.DisplayName, profiles.AvatarPath(profile)
		return nil
	})
}
