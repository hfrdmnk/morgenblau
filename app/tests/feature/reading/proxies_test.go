package reading_test

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/bluesky-social/indigo/atproto/identity"
	"github.com/bluesky-social/indigo/atproto/syntax"
	"go.laravel.com/laraveltest"

	"app/database/factories"
	"app/models"
	"app/profiles"
	"app/safehttp"
	"app/services"
)

const faviconMaxBytes = 4 * 1024 * 1024

func iconFor(client *laraveltest.Client, feedURL, icon string) {
	client.Create(factories.Feed, func(f *models.Feed) { f.FeedURL, f.IconURL = feedURL, &icon })
}

func favicon(feedURL string) string {
	return "/api/favicon?feed=" + url.QueryEscape(feedURL)
}

func TestTheFaviconProxyStreamsAFeedsIcon(t *testing.T) {
	client, reader, _ := signedIn(t)
	var agent string
	server := upstream(t, client, func(w http.ResponseWriter, r *http.Request) {
		agent = r.Header.Get("User-Agent")
		w.Header().Set("Content-Type", "image/png")
		w.Write([]byte("\x89PNG\r\n\x1a\nfake-png-bytes"))
	})
	iconFor(client, "https://icons.example.com/feed.xml", server.URL+"/favicon.png")

	res := reader.Get(favicon("https://icons.example.com/feed.xml")).AssertOK().AssertHeader("Content-Type", "image/png")

	if res.Body != "\x89PNG\r\n\x1a\nfake-png-bytes" || !strings.Contains(res.Header.Get("Cache-Control"), "max-age=86400") {
		t.Errorf("body = %q, Cache-Control = %q", res.Body, res.Header.Get("Cache-Control"))
	}
	if agent != safehttp.UserAgent {
		t.Errorf("User-Agent = %q", agent)
	}
}

func TestTheFaviconProxyRefusesWhatItShouldNotServe(t *testing.T) {
	client, reader, _ := signedIn(t)
	server := upstream(t, client, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/page":
			w.Header().Set("Content-Type", "text/html")
			w.Write([]byte("<p>page</p>"))
		case "/broken.png":
			w.Header().Set("Content-Type", "image/png")
			w.WriteHeader(http.StatusInternalServerError)
		case "/declared.png":
			w.Header().Set("Content-Type", "image/png")
			w.Header().Set("Content-Length", strconv.Itoa(faviconMaxBytes+1))
			w.Write(make([]byte, faviconMaxBytes+1))
		case "/streamed.png":
			w.Header().Set("Content-Type", "image/png")
			w.Write(make([]byte, faviconMaxBytes+1))
		}
	})
	for _, path := range []string{"/page", "/broken.png", "/declared.png", "/streamed.png"} {
		iconFor(client, "https://icons.example.com"+path, server.URL+path)
	}
	client.Create(factories.Feed, func(f *models.Feed) { f.FeedURL, f.IconURL = "https://icons.example.com/none", nil })

	reader.Get("/api/favicon").AssertBadRequest().AssertJSONPath("errors.feed", []any{"The feed field is required."})
	reader.Get(favicon("https://icons.example.com/unknown")).AssertNotFound()
	reader.Get(favicon("https://icons.example.com/none")).AssertNotFound()
	for _, path := range []string{"/page", "/broken.png", "/declared.png", "/streamed.png"} {
		reader.Get(favicon("https://icons.example.com" + path)).AssertStatus(http.StatusBadGateway)
	}
}

func TestTheFaviconProxyStreamsALargeIconIntact(t *testing.T) {
	client, reader, _ := signedIn(t)
	body := strings.Repeat("A", faviconMaxBytes-1)
	server := upstream(t, client, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		w.Write([]byte(body))
	})
	iconFor(client, "https://icons.example.com/feed.xml", server.URL+"/large.png")

	if res := reader.Get(favicon("https://icons.example.com/feed.xml")).AssertOK(); len(res.Body) != len(body) {
		t.Errorf("body length = %d, want %d", len(res.Body), len(body))
	}
}

type avatarDirectory struct{}

func (avatarDirectory) LookupDID(_ context.Context, did syntax.DID) (*identity.Identity, error) {
	return &identity.Identity{DID: did, Handle: "someone.example", Services: map[string]identity.ServiceEndpoint{
		"atproto_pds": {Type: "AtprotoPersonalDataServer", URL: "https://pds.example.com"},
	}}, nil
}

type avatarRecords struct{ blob string }

func (a avatarRecords) FetchProfile(context.Context, syntax.DID, string) (profiles.ProfileRecord, error) {
	return profiles.ProfileRecord{Avatar: &a.blob}, nil
}

func avatars(t *testing.T, client *laraveltest.Client, cid string, body []byte) *atomic.Int64 {
	t.Helper()
	var hits atomic.Int64
	server := upstream(t, client, func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "image/png")
		w.Write(body)
	})
	blob := server.URL + "/xrpc/com.atproto.sync.getBlob?" + url.Values{"did": {"did:plc:someone"}, "cid": {cid}}.Encode()
	services.From(client.Context()).Profiles = profiles.New(avatarDirectory{}, avatarRecords{blob})
	return &hits
}

func striped(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			c := color.RGBA{0, 200, 0, 255}
			if x >= w/4 && x < w/2 {
				c = color.RGBA{220, 0, 0, 255}
			} else if x >= w/2 && x < w*3/4 {
				c = color.RGBA{0, 0, 220, 255}
			}
			img.Set(x, y, c)
		}
	}
	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func TestAnAvatarIsServedAsACentreCroppedThumbnailOnceThenFromCache(t *testing.T) {
	client, reader, _ := signedIn(t)
	hits := avatars(t, client, "bafkreiexamplestriped", striped(t, 400, 200))

	for range 2 {
		res := reader.Get("/api/avatars/did:plc:someone/bafkreiexamplestriped").AssertOK().
			AssertHeader("Content-Type", "image/jpeg").
			AssertHeader("Cache-Control", "private, max-age=31536000, immutable")
		thumb, err := jpeg.Decode(strings.NewReader(res.Body))
		if err != nil {
			t.Fatal(err)
		}
		if thumb.Bounds().Dx() != 96 || thumb.Bounds().Dy() != 96 {
			t.Fatalf("size = %v, want 96x96", thumb.Bounds().Size())
		}
		if r, _, b, _ := thumb.At(10, 48).RGBA(); r>>8 < 150 || b>>8 > 80 {
			t.Errorf("left edge is rgb(%d,…,%d), want the red band the centre crop keeps", r>>8, b>>8)
		}
	}
	if hits.Load() != 1 {
		t.Errorf("blob fetches = %d, want 1", hits.Load())
	}
}

func TestAnAvatarRefusesWhatItShouldNotServe(t *testing.T) {
	client, reader, _ := signedIn(t)
	hits := avatars(t, client, "bafkreiexampletoowide", striped(t, 5000, 10))

	reader.Get("/api/avatars/did:plc:someone/bafkreiother").AssertNotFound()
	reader.Get("/api/avatars/not-a-did/bafkreiexampletoowide").AssertNotFound()
	if hits.Load() != 0 {
		t.Errorf("fetched %d blobs for a CID that is not the profile's avatar", hits.Load())
	}
	reader.Get("/api/avatars/did:plc:someone/bafkreiexampletoowide").AssertStatus(http.StatusBadGateway)
}
