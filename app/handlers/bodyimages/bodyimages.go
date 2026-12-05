package bodyimages

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"go.laravel.com/web"
	"golang.org/x/net/html"

	"app/actions"
	"app/models"
	"app/services"
)

const (
	maxBytes     = 20 * 1024 * 1024
	fetchTimeout = 30 * time.Second
	sandboxCSP   = "default-src 'none'; style-src 'unsafe-inline'; sandbox"
)

type lookup struct {
	Src string `json:"src"`
}

func Show(r *web.Request) *web.Response {
	query, err := r.Query[lookup]()
	if err != nil {
		return web.Fail(err)
	}
	post, err := actions.FindFollowedPost(r, models.CurrentUser(r).ID, r.PathValue("slug"))
	if err != nil {
		return web.Fail(err)
	}
	if post == nil {
		return web.Abort(http.StatusNotFound)
	}
	src := actions.ResolveImageURL(query.Src, post.URL)
	if src == "" || !shows(post.ContentHTML, query.Src) && !shows(post.ExtractedBody, query.Src) && !slices.Contains(post.MediaImages, query.Src) {
		return web.Abort(http.StatusNotFound)
	}

	ctx, cancel := context.WithTimeout(context.WithoutCancel(r), fetchTimeout)
	resp, err := actions.GetImage(ctx, services.From(r).SafeHTTP(), src)
	if err != nil {
		cancel()
		slog.WarnContext(r, "entry body image: fetch failed", "url", src, "err", err)
		return web.Abort(http.StatusBadGateway)
	}
	contentType := resp.Header.Get("Content-Type")
	if !strings.HasPrefix(strings.ToLower(contentType), "image/") || resp.ContentLength > maxBytes {
		resp.Body.Close()
		cancel()
		slog.WarnContext(r, "entry body image: refused", "url", src, "type", contentType, "length", resp.ContentLength)
		return web.Abort(http.StatusBadGateway)
	}
	return web.Stream(func(w io.Writer) error {
		defer cancel()
		defer resp.Body.Close()
		_, err := io.Copy(w, io.LimitReader(resp.Body, maxBytes))
		return err
	}).
		WithHeader("Content-Type", contentType).
		WithHeader("X-Content-Type-Options", "nosniff").
		WithHeader("Content-Security-Policy", sandboxCSP).
		WithHeader("Cache-Control", "private, max-age=86400")
}

func shows(body *string, raw string) bool {
	if body == nil {
		return false
	}
	z := html.NewTokenizer(strings.NewReader(*body))
	for {
		switch z.Next() {
		case html.ErrorToken:
			return false
		case html.StartTagToken, html.SelfClosingTagToken:
			name, more := z.TagName()
			if string(name) != "img" {
				continue
			}
			for more {
				var key, val []byte
				key, val, more = z.TagAttr()
				if string(key) == "src" && string(val) == raw {
					return true
				}
			}
		}
	}
}
