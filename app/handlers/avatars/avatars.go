package avatars

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/bluesky-social/indigo/atproto/syntax"
	"go.laravel.com/cache"
	"go.laravel.com/httpclient"
	"go.laravel.com/web"
	_ "golang.org/x/image/webp"

	"app/actions"
	"app/profiles"
	"app/services"
)

const (
	displaySize   = 32
	thumbnailSize = 3 * displaySize
	fetchTimeout  = 10 * time.Second
	maxBytes      = 4 * 1024 * 1024
	maxSide       = 4096
	thumbTTL      = 30 * 24 * time.Hour
)

func Show(r *web.Request) *web.Response {
	did, err := syntax.ParseDID(r.PathValue("did"))
	cid := r.PathValue("cid")
	if err != nil || cid == "" {
		return web.Abort(http.StatusNotFound)
	}
	svc := services.From(r)
	key := "avatar-thumbs:" + cid
	thumb, ok, err := cache.Get[[]byte](r, key)
	if err != nil {
		return web.Fail(err)
	}
	if !ok {
		profile, err := svc.Profiles.Get(r, did)
		if err != nil || profiles.AvatarCID(profile) != cid {
			return web.Abort(http.StatusNotFound)
		}
		thumb, err = fetchThumbnail(r, svc.SafeHTTP(), *profile.Avatar)
		if err != nil {
			slog.WarnContext(r, "avatar: thumbnail failed", "did", did, "err", err)
			return web.Abort(http.StatusBadGateway)
		}
		if err := cache.Put(r, key, thumb, thumbTTL); err != nil {
			return web.Fail(err)
		}
	}
	return web.Text(string(thumb)).
		WithHeader("Content-Type", "image/jpeg").
		WithHeader("Cache-Control", "private, max-age=31536000, immutable")
}

func fetchThumbnail(ctx context.Context, client *httpclient.Client, blobURL string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, fetchTimeout)
	defer cancel()
	resp, err := actions.GetImage(ctx, client, blobURL)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes))
	if err != nil {
		return nil, err
	}
	config, _, err := image.DecodeConfig(bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	if config.Width > maxSide || config.Height > maxSide {
		return nil, fmt.Errorf("avatar is %dx%d, over the %d px limit", config.Width, config.Height, maxSide)
	}
	src, _, err := image.Decode(bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	if err := jpeg.Encode(&out, squareOnWhite(src, thumbnailSize), &jpeg.Options{Quality: 85}); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

func squareOnWhite(src image.Image, size int) *image.RGBA {
	b := src.Bounds()
	side := min(b.Dx(), b.Dy())
	x0, y0 := b.Min.X+(b.Dx()-side)/2, b.Min.Y+(b.Dy()-side)/2
	dst := image.NewRGBA(image.Rect(0, 0, size, size))
	for y := range size {
		sy0 := y0 + y*side/size
		sy1 := max(y0+(y+1)*side/size, sy0+1)
		for x := range size {
			sx0 := x0 + x*side/size
			sx1 := max(x0+(x+1)*side/size, sx0+1)
			var r, g, bl, a, n uint64
			for sy := sy0; sy < sy1; sy++ {
				for sx := sx0; sx < sx1; sx++ {
					cr, cg, cb, ca := src.At(sx, sy).RGBA()
					r, g, bl, a, n = r+uint64(cr), g+uint64(cg), bl+uint64(cb), a+uint64(ca), n+1
				}
			}
			white := 0xffff - a/n
			dst.Set(x, y, color.RGBA64{uint16(r/n + white), uint16(g/n + white), uint16(bl/n + white), 0xffff})
		}
	}
	return dst
}
