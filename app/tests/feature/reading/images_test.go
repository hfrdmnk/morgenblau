package reading_test

import (
	"bytes"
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

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"

	"app/database/factories"
	"app/models"
)

const bodyImageMaxBytes = 20 * 1024 * 1024

func bandedPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		c := color.RGBA{0, 200, 0, 255}
		if y >= h/3 && y < h*2/3 {
			c = color.RGBA{220, 0, 0, 255}
		}
		for x := range w {
			img.Set(x, y, c)
		}
	}
	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func images(t *testing.T, client *laraveltest.Client, routes map[string][]byte) (string, *atomic.Int64, *atomic.Value) {
	t.Helper()
	var hits atomic.Int64
	var last atomic.Value
	server := upstream(t, client, func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		last.Store(r.URL.RequestURI())
		switch r.URL.Path {
		case "/img/page":
			w.Header().Set("Content-Type", "text/html")
			w.Write([]byte("<!doctype html><p>not an image</p>"))
		case "/img/oversized.png":
			w.Header().Set("Content-Type", "image/png")
			w.Header().Set("Content-Length", strconv.Itoa(bodyImageMaxBytes+1))
		default:
			body, ok := routes[r.URL.Path]
			if !ok {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", "image/png")
			w.Write(body)
		}
	})
	return server.URL, &hits, &last
}

func pictured(client *laraveltest.Client, sub models.Subscription, slug, postURL, image string) {
	post(client, sub, slug, testNow, func(e *models.FeedEntry) {
		e.URL = postURL
		if image != "" {
			e.Metadata = new(db.NewJSON(map[string]any{"image": image}))
		}
	})
}

func TestThePreviewImageIsCroppedToTheLayoutRangeAndNeverUpscaled(t *testing.T) {
	client, reader, user := signedIn(t)
	origin, hits, _ := images(t, client, map[string][]byte{
		"/img/portrait.png": bandedPNG(t, 2000, 3000),
		"/img/panorama.png": bandedPNG(t, 3000, 500),
		"/img/small.png":    bandedPNG(t, 400, 300),
		"/img/tall.png":     bandedPNG(t, 300, 900),
	})
	sub := follow(client, user, "pictures", nil)
	cases := []struct {
		slug, image   string
		width, height int
	}{
		{"portrait", "/img/portrait.png", 720, 540},
		{"panorama", origin + "/img/panorama.png", 720, 360},
		{"small", "../img/small.png", 400, 300},
		{"tall", "/img/tall.png", 300, 225},
	}
	for _, tc := range cases {
		pictured(client, sub, tc.slug, origin+"/posts/"+tc.slug, tc.image)
	}

	for _, tc := range cases {
		res := reader.Get("/api/entries/"+tc.slug+"/image").AssertOK().AssertHeader("Content-Type", "image/jpeg").AssertHeader("Cache-Control", "private, max-age=86400")
		got, err := jpeg.Decode(strings.NewReader(res.Body))
		if err != nil {
			t.Fatalf("%s: %v", tc.slug, err)
		}
		if got.Bounds().Dx() != tc.width || got.Bounds().Dy() != tc.height {
			t.Errorf("%s: size = %v, want %dx%d", tc.slug, got.Bounds().Size(), tc.width, tc.height)
		}
		if tc.slug == "tall" {
			if r, g, _, _ := got.At(got.Bounds().Dx()/2, 2).RGBA(); r>>8 < 150 || g>>8 > 80 {
				t.Errorf("top of the tall preview is rgb(%d,%d,…), want its red centre band", r>>8, g>>8)
			}
		}
	}
	before := hits.Load()
	reader.Get("/api/entries/portrait/image").AssertOK()
	if hits.Load() != before {
		t.Error("fetched the preview again, want it cached by image URL")
	}
}

func TestThePreviewImageRefusesWhatItShouldNotServe(t *testing.T) {
	client, reader, user := signedIn(t)
	origin, hits, _ := images(t, client, map[string][]byte{
		"/img/a.png":    bandedPNG(t, 800, 600),
		"/img/huge.png": bandedPNG(t, 5000, 4000),
	})
	sub := follow(client, user, "pictures", nil)
	pictured(client, follow(client, client.Create(factories.User), "stranger", nil), "unfollowed", origin+"/posts/a", "/img/a.png")
	pictured(client, sub, "plain", origin+"/posts/a", "")
	pictured(client, sub, "script", origin+"/posts/a", "javascript:alert(1)")
	pictured(client, sub, "page", origin+"/posts/a", "/img/page")
	pictured(client, sub, "huge", origin+"/posts/a", "/img/huge.png")
	pictured(client, sub, "missing", origin+"/posts/a", "/img/missing.png")
	cases := []struct {
		slug    string
		status  int
		fetches bool
	}{
		{"unfollowed", http.StatusNotFound, false},
		{"plain", http.StatusNotFound, false},
		{"script", http.StatusNotFound, false},
		{"page", http.StatusBadGateway, true},
		{"huge", http.StatusBadGateway, true},
		{"missing", http.StatusBadGateway, true},
	}
	for _, tc := range cases {
		before := hits.Load()
		reader.Get("/api/entries/" + tc.slug + "/image").AssertStatus(tc.status)
		if fetched := hits.Load() > before; fetched != tc.fetches {
			t.Errorf("%s: fetched upstream = %v, want %v", tc.slug, fetched, tc.fetches)
		}
	}
}

func bodyImages(client *laraveltest.Client, user models.User, origin string) {
	post(client, follow(client, user, "charts", nil), "charted", testNow, func(e *models.FeedEntry) {
		e.URL = origin + "/posts/a"
		e.ContentHTML = new(`<p>Intro</p><img src="../img/chart.png?a=1&amp;b=2" alt="Chart"><img src="/img/page"><img src="/img/oversized.png">`)
		e.ExtractedBody = new(`<img src="/img/extracted.png">`)
		e.Metadata = new(db.NewJSON(map[string]any{"images": []string{"/img/media.png"}}))
	})
}

func bodyImage(src string) string {
	return "/api/entries/charted/images?src=" + url.QueryEscape(src)
}

func TestABodyImageTheStoredArticleShowsIsStreamed(t *testing.T) {
	client, reader, user := signedIn(t)
	origin, _, last := images(t, client, map[string][]byte{"/img/chart.png": []byte("png bytes"), "/img/extracted.png": []byte("png bytes"), "/img/media.png": []byte("png bytes")})
	bodyImages(client, user, origin)

	for _, src := range []string{"../img/chart.png?a=1&b=2", "/img/extracted.png", "/img/media.png"} {
		res := reader.Get(bodyImage(src)).AssertOK().
			AssertHeader("Content-Type", "image/png").
			AssertHeader("X-Content-Type-Options", "nosniff").
			AssertHeader("Cache-Control", "private, max-age=86400")
		if res.Body != "png bytes" {
			t.Errorf("%s: body = %q", src, res.Body)
		}
		if res.Header.Get("Content-Security-Policy") == "" {
			t.Errorf("%s: missing Content-Security-Policy: an SVG opened on its own would run its scripts on the app's origin", src)
		}
	}
	reader.Get(bodyImage("../img/chart.png?a=1&b=2"))
	if last.Load() != "/img/chart.png?a=1&b=2" {
		t.Errorf("fetched %v, want the src resolved against the post URL", last.Load())
	}
}

func TestABodyImageRefusesWhatItShouldNotServe(t *testing.T) {
	client, reader, user := signedIn(t)
	origin, hits, _ := images(t, client, map[string][]byte{"/img/chart.png": []byte("png bytes")})
	bodyImages(client, user, origin)
	post(client, follow(client, client.Create(factories.User), "stranger", nil), "unfollowed", testNow, func(e *models.FeedEntry) {
		e.URL, e.ContentHTML = origin+"/posts/a", new(`<img src="/img/chart.png">`)
	})
	cases := []struct {
		name, path string
		status     int
		fetches    bool
	}{
		{"feed not followed", "/api/entries/unfollowed/images?src=" + url.QueryEscape("/img/chart.png"), http.StatusNotFound, false},
		{"src the article writes differently", bodyImage(origin + "/img/chart.png?a=1&b=2"), http.StatusNotFound, false},
		{"missing src", bodyImage(""), http.StatusNotFound, false},
		{"not an image", bodyImage("/img/page"), http.StatusBadGateway, true},
		{"over the size cap", bodyImage("/img/oversized.png"), http.StatusBadGateway, true},
	}
	for _, tc := range cases {
		before := hits.Load()
		reader.Get(tc.path).AssertStatus(tc.status)
		if fetched := hits.Load() > before; fetched != tc.fetches {
			t.Errorf("%s: fetched upstream = %v, want %v", tc.name, fetched, tc.fetches)
		}
	}
}
