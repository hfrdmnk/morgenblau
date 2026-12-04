package syncengine

import (
	"context"

	"github.com/bluesky-social/indigo/atproto/syntax"

	"app/atsession"
)

// TID record keys sort by creation time, so the smallest rkey is the earliest record and the largest the latest.
// https://atproto.com/specs/tid
func canonicalByKey[K comparable, R any](records []R, keyOf func(R) K, rkeyOf func(R) string) map[K]R {
	byKey := make(map[K]R, len(records))
	for _, r := range records {
		k := keyOf(r)
		if cur, ok := byKey[k]; !ok || rkeyOf(r) < rkeyOf(cur) {
			byKey[k] = r
		}
	}
	return byKey
}

func newestSidecarByKey[K comparable, S any](sidecars []S, keyOf func(S) K, rkeyOf func(S) string, onDuplicate func(kept, dropped S)) map[K]S {
	byKey := make(map[K]S, len(sidecars))
	for _, s := range sidecars {
		k := keyOf(s)
		if cur, ok := byKey[k]; !ok || rkeyOf(s) > rkeyOf(cur) {
			if ok {
				onDuplicate(s, cur)
			}
			byKey[k] = s
		}
	}
	return byKey
}

func sidecarCleanup[K comparable, S any, R any](
	ctx context.Context,
	repo Repo,
	sess *atsession.Session,
	collection syntax.NSID,
	sidecars []S,
	keyOf func(S) K,
	rkeyOf func(S) string,
	canonicalByKey map[K]R,
	newestSidecarByKey map[K]S,
	onErr func(rkey string, err error),
) {
	for _, sc := range sidecars {
		k := keyOf(sc)
		if _, alive := canonicalByKey[k]; alive && rkeyOf(newestSidecarByKey[k]) == rkeyOf(sc) {
			continue
		}
		if err := repo.DeleteRecord(ctx, sess, collection, rkeyOf(sc)); err != nil {
			onErr(rkeyOf(sc), err)
		}
	}
}
