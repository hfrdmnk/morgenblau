package commands

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"flag"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/mail"
	"net/textproto"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"go.laravel.com/config"
	"go.laravel.com/console"
	"go.laravel.com/date"
	"go.laravel.com/httpclient"

	"app/newsletters"
	"app/safehttp"
	"app/services"
)

const webhookTimeout = 30 * time.Second

type SendNewsletter struct {
	url     string
	to      string
	from    string
	subject string
	eml     string
}

func (*SendNewsletter) Name() string { return "newsletter:send" }
func (*SendNewsletter) Description() string {
	return "Deliver a newsletter to a private address through a signed PostShiba webhook"
}

func (s *SendNewsletter) Flags(flags *flag.FlagSet) {
	flags.StringVar(&s.url, "url", "", "Webhook `URL` (default APP_URL/webhooks/postshiba)")
	flags.StringVar(&s.to, "to", "", "Private newsletter `address`")
	flags.StringVar(&s.from, "from", "sample@sender.example", "Envelope and From `address`")
	flags.StringVar(&s.subject, "subject", "Morgenblau local newsletter sample", "Sample issue `subject`")
	flags.StringVar(&s.eml, "eml", "", "Send this .eml `file` instead of the sample")
}

func (s *SendNewsletter) Run(ctx context.Context, c *console.Console) error {
	if err := s.validate(); err != nil {
		return err
	}
	secret := services.From(ctx).Newsletters.WebhookSecret
	if secret == "" {
		return errors.New("POSTSHIBA_WEBHOOK_SECRET is not set, so the webhook would refuse the delivery")
	}
	target := s.url
	if target == "" {
		target = config.From(ctx).App.URL + "/webhooks/postshiba"
	}
	message, err := s.message(date.Now(ctx))
	if err != nil {
		return err
	}
	envelope, err := json.Marshal(struct {
		To   []string `json:"rcpt_to"`
		From string   `json:"mail_from"`
	}{[]string{s.to}, s.from})
	if err != nil {
		return err
	}
	body := url.Values{"email": {string(message)}, "envelope": {string(envelope)}}.Encode()
	if err := postWebhook(ctx, target, secret, []byte(body)); err != nil {
		return err
	}
	c.Successf("Delivered to %s through %s.", s.to, target)
	return nil
}

func (s *SendNewsletter) validate() error {
	if strings.TrimSpace(s.to) == "" {
		return errors.New("--to is required")
	}
	if strings.ContainsAny(s.to+s.from+s.subject, "\r\n") {
		return errors.New("invalid --to address: mail fields cannot contain newlines")
	}
	if to, err := mail.ParseAddress(s.to); err != nil || to.Address != s.to {
		return errors.New("invalid --to address")
	}
	if from, err := mail.ParseAddress(s.from); err != nil || from.Address != s.from {
		return errors.New("invalid --from address")
	}
	return nil
}

func postWebhook(ctx context.Context, target, secret string, body []byte) error {
	parsed, err := url.Parse(target)
	if err != nil || parsed.Host == "" {
		return fmt.Errorf("invalid --url %q", target)
	}
	port, _ := strconv.Atoi(parsed.Port())
	ctx, cancel := context.WithTimeout(ctx, webhookTimeout)
	defer cancel()
	guarded := safehttp.NewClient(webhookTimeout, 0, safehttp.WithAllowLoopbackPorts(port))
	timestamp := strconv.FormatInt(date.Now(ctx).Unix(), 10)
	resp, err := httpclient.Transport(guarded.Transport).
		CheckRedirect(guarded.CheckRedirect).
		Header("X-Capsule-Timestamp", timestamp).
		Header("X-Capsule-Signature", "sha256="+hex.EncodeToString(newsletters.Sign(secret, timestamp, body))).
		Body(body, "application/x-www-form-urlencoded").
		Stream(ctx, http.MethodPost, target)
	if err != nil {
		return fmt.Errorf("send newsletter: %w", err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode != http.StatusNoContent {
		return fmt.Errorf("send newsletter: the webhook answered %s", resp.Status)
	}
	return nil
}

func (s *SendNewsletter) message(now time.Time) ([]byte, error) {
	if s.eml != "" {
		message, err := os.ReadFile(s.eml)
		if err != nil {
			return nil, fmt.Errorf("read eml: %w", err)
		}
		return message, nil
	}
	return s.sample(now)
}

func (s *SendNewsletter) sample(now time.Time) ([]byte, error) {
	var body bytes.Buffer
	related := multipart.NewWriter(&body)
	fmt.Fprintf(&body, "From: %s\r\n", s.from)
	fmt.Fprintf(&body, "To: %s\r\n", s.to)
	fmt.Fprintf(&body, "Subject: %s\r\n", mime.QEncoding.Encode("utf-8", s.subject))
	fmt.Fprintf(&body, "Date: %s\r\n", now.Format(time.RFC1123Z))
	fmt.Fprintf(&body, "Message-ID: <%d.local-sample@morgenblau>\r\n", now.UnixNano())
	fmt.Fprint(&body, "MIME-Version: 1.0\r\n")
	fmt.Fprintf(&body, "Content-Type: multipart/related; boundary=%q\r\n\r\n", related.Boundary())

	htmlHeader := textproto.MIMEHeader{}
	htmlHeader.Set("Content-Type", "text/html; charset=utf-8")
	htmlHeader.Set("Content-Transfer-Encoding", "8bit")
	htmlPart, err := related.CreatePart(htmlHeader)
	if err != nil {
		return nil, err
	}
	if _, err := io.WriteString(htmlPart, `<!doctype html>
<html><body>
<h1>A local Morgenblau issue</h1>
<p>This fixture contains one embedded image and one blocked remote image.</p>
<img src="cid:morgenblau-sample-image" alt="Embedded green pixel" width="24" height="24">
<img src="https://remote.example.invalid/newsletter.png" alt="Remote image placeholder" width="240" height="120">
</body></html>`); err != nil {
		return nil, err
	}

	imageHeader := textproto.MIMEHeader{}
	imageHeader.Set("Content-Type", "image/png")
	imageHeader.Set("Content-Transfer-Encoding", "base64")
	imageHeader.Set("Content-ID", "<morgenblau-sample-image>")
	imageHeader.Set("Content-Disposition", `inline; filename="sample.png"`)
	imagePart, err := related.CreatePart(imageHeader)
	if err != nil {
		return nil, err
	}
	pixel, err := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=")
	if err != nil {
		return nil, err
	}
	encoded := base64.NewEncoder(base64.StdEncoding, imagePart)
	if _, err := encoded.Write(pixel); err != nil {
		return nil, err
	}
	if err := encoded.Close(); err != nil {
		return nil, err
	}
	if err := related.Close(); err != nil {
		return nil, err
	}
	return body.Bytes(), nil
}
