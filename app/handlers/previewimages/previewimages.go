package previewimages

import (
	"bytes"
	"context"
	"fmt"
	"image"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"io"
	"log/slog"
	"net/http"
	"time"

	lru "github.com/hashicorp/golang-lru/v2"
	"go.laravel.com/web"
	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"

	"app/actions"
	"app/models"
	"app/services"
)

const (
	widestDigestSlotCSSPx = 360
	previewWidth          = 2 * widestDigestSlotCSSPx
	fetchTimeout          = 10 * time.Second
	maxBytes              = 8 * 1024 * 1024
	maxPixels             = 16_000_000
	cacheCapacity         = 256
	maxDecodes            = 2
)

var (
	previews, _ = lru.New[string, []byte](cacheCapacity)
	decodes     = make(chan struct{}, maxDecodes)
)

func Show(r *web.Request) *web.Response {
	post, err := actions.FindFollowedPost(r, models.CurrentUser(r).ID, r.PathValue("slug"))
	if err != nil {
		return web.Fail(err)
	}
	if post == nil || post.ImageURL == "" {
		return web.Abort(http.StatusNotFound)
	}
	preview, ok := previews.Get(post.ImageURL)
	if !ok {
		preview, err = fetchPreview(r, services.From(r).SafeClient, post.ImageURL)
		if err != nil {
			slog.WarnContext(r, "entry image: preview failed", "url", post.ImageURL, "err", err)
			return web.Abort(http.StatusBadGateway)
		}
		previews.Add(post.ImageURL, preview)
	}
	return web.Text(string(preview)).
		WithHeader("Content-Type", "image/jpeg").
		WithHeader("Cache-Control", "private, max-age=86400")
}

func fetchPreview(ctx context.Context, client *http.Client, src string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, fetchTimeout)
	defer cancel()
	resp, err := actions.GetImage(ctx, client, src)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.ContentLength > maxBytes {
		return nil, fmt.Errorf("image is %d bytes, over the %d byte limit", resp.ContentLength, maxBytes)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if len(body) > maxBytes {
		return nil, fmt.Errorf("image is over the %d byte limit", maxBytes)
	}
	config, _, err := image.DecodeConfig(bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	if config.Width*config.Height > maxPixels {
		return nil, fmt.Errorf("image is %dx%d, over the %d pixel limit", config.Width, config.Height, maxPixels)
	}
	select {
	case decodes <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	defer func() { <-decodes }()
	img, _, err := image.Decode(bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	if err := jpeg.Encode(&out, cropped(img), &jpeg.Options{Quality: 80}); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

func cropped(src image.Image) *image.RGBA {
	crop := src.Bounds()
	w, h := crop.Dx(), crop.Dy()
	if h*4 > w*3 {
		keep := max(w*3/4, 1)
		crop.Min.Y += (h - keep) / 2
		crop.Max.Y = crop.Min.Y + keep
	} else if w > h*2 {
		keep := h * 2
		crop.Min.X += (w - keep) / 2
		crop.Max.X = crop.Min.X + keep
	}
	width := min(crop.Dx(), previewWidth)
	height := max(crop.Dy()*width/crop.Dx(), 1)
	dst := image.NewRGBA(image.Rect(0, 0, width, height))
	draw.Draw(dst, dst.Bounds(), image.White, image.Point{}, draw.Src)
	draw.BiLinear.Scale(dst, dst.Bounds(), src, crop, draw.Over, nil)
	return dst
}
