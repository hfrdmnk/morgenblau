package profiles

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"sync"
	"time"

	"github.com/bluesky-social/indigo/atproto/identity"
	"github.com/bluesky-social/indigo/atproto/syntax"
	"go.laravel.com/cache"
)

const (
	profileTTL   = 6 * time.Hour
	degradedTTL  = 2 * time.Minute
	fetchTimeout = 15 * time.Second
)

type Profile struct {
	DID         string  `json:"did"`
	Handle      string  `json:"handle"`
	DisplayName *string `json:"displayName"`
	Avatar      *string `json:"avatar"`
	Description *string `json:"description"`
}

type ProfileRecord struct {
	DisplayName *string
	Avatar      *string
	Description *string
}

type Resolver interface {
	LookupDID(ctx context.Context, did syntax.DID) (*identity.Identity, error)
}

type RecordFetcher interface {
	FetchProfile(ctx context.Context, did syntax.DID, pdsEndpoint string) (ProfileRecord, error)
}

type Cache struct {
	resolver Resolver
	fetcher  RecordFetcher

	mu       sync.Mutex
	inflight map[string]*inflight
}

type entry struct {
	profile  Profile
	degraded bool
}

type inflight struct {
	done    chan struct{}
	profile Profile
	err     error
}

func New(resolver Resolver, fetcher RecordFetcher) *Cache {
	return &Cache{resolver: resolver, fetcher: fetcher, inflight: make(map[string]*inflight)}
}

func cacheKey(did syntax.DID) string {
	return "profiles:" + did.String()
}

func cached(ctx context.Context, did syntax.DID) (Profile, bool, error) {
	return cache.Get[Profile](context.WithoutCancel(ctx), cacheKey(did))
}

func store(ctx context.Context, did syntax.DID, e entry) error {
	ttl := profileTTL
	if e.degraded {
		ttl = degradedTTL
	}
	return cache.Put(context.WithoutCancel(ctx), cacheKey(did), e.profile, ttl)
}

func (c *Cache) Get(ctx context.Context, did syntax.DID) (Profile, error) {
	if p, ok, err := cached(ctx, did); err != nil || ok {
		return p, err
	}
	return c.load(ctx, did, true)
}

func (c *Cache) Refresh(ctx context.Context, did syntax.DID) (Profile, error) {
	return c.load(ctx, did, false)
}

func (c *Cache) Lookup(ctx context.Context, did syntax.DID) (Profile, error) {
	if p, ok, err := cached(ctx, did); err != nil || ok {
		return p, err
	}
	if err := gaveUp(ctx); err != nil {
		return Profile{}, err
	}
	fetchCtx, cancel := context.WithTimeout(ctx, fetchTimeout)
	defer cancel()
	e, err := c.resolve(fetchCtx, did)
	if err == nil && e.degraded {
		err = gaveUp(ctx)
	}
	if err != nil {
		return Profile{}, err
	}
	return e.profile, store(ctx, did, e)
}

func gaveUp(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if d, ok := ctx.Deadline(); ok && !time.Now().Before(d) {
		return context.DeadlineExceeded
	}
	return nil
}

func (c *Cache) load(ctx context.Context, did syntax.DID, useInflight bool) (Profile, error) {
	key := did.String()

	if useInflight {
		c.mu.Lock()
		if wait, ok := c.inflight[key]; ok {
			c.mu.Unlock()
			select {
			case <-wait.done:
				return wait.profile, wait.err
			case <-ctx.Done():
				return Profile{}, ctx.Err()
			}
		}
		f := &inflight{done: make(chan struct{})}
		c.inflight[key] = f
		c.mu.Unlock()

		defer func() {
			c.mu.Lock()
			delete(c.inflight, key)
			c.mu.Unlock()
			close(f.done)
		}()

		f.profile, f.err = c.fetchAndStore(ctx, did)
		return f.profile, f.err
	}

	return c.fetchAndStore(ctx, did)
}

func (c *Cache) fetchAndStore(ctx context.Context, did syntax.DID) (Profile, error) {
	e, err := c.fetch(ctx, did)
	if err != nil {
		return e.profile, err
	}
	return e.profile, store(ctx, did, e)
}

var ErrHandleInvalid = errors.New("bidirectional handle verification failed")

var ErrNoPDS = errors.New("identity has no PDS endpoint")

func (c *Cache) fetch(ctx context.Context, did syntax.DID) (entry, error) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), fetchTimeout)
	defer cancel()
	return c.resolve(ctx, did)
}

func (c *Cache) resolve(ctx context.Context, did syntax.DID) (entry, error) {
	ident, err := c.resolver.LookupDID(ctx, did)
	if err != nil {
		return entry{}, fmt.Errorf("resolve did: %w", err)
	}
	if ident.Handle.IsInvalidHandle() {
		return entry{}, ErrHandleInvalid
	}
	endpoint := ident.PDSEndpoint()
	p := Profile{
		DID:    did.String(),
		Handle: ident.Handle.String(),
	}
	if endpoint == "" {
		return entry{profile: p}, nil
	}
	record, err := c.fetcher.FetchProfile(ctx, did, endpoint)
	if err != nil {
		return entry{profile: p, degraded: true}, nil
	}
	p.DisplayName = record.DisplayName
	p.Avatar = record.Avatar
	p.Description = record.Description
	return entry{profile: p}, nil
}

func AvatarPath(p Profile) *string {
	cid := AvatarCID(p)
	if cid == "" {
		return nil
	}
	path := "/api/avatars/" + p.DID + "/" + cid
	return &path
}

func AvatarCID(p Profile) string {
	if p.Avatar == nil {
		return ""
	}
	u, err := url.Parse(*p.Avatar)
	if err != nil {
		return ""
	}
	return u.Query().Get("cid")
}
