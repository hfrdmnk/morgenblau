package actions

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/bluesky-social/indigo/atproto/syntax"
	laravel "go.laravel.com"
	"go.laravel.com/date"
	"go.laravel.com/mail"
	"go.laravel.com/rate"
	"go.laravel.com/web"

	"app/mails"
	"app/models"
	"app/services"
)

const (
	maxFeedbackMessageRunes = 5000
	maxFeedbackImages       = 5
	maxFeedbackImageBytes   = 12 << 20
	maxFeedbackContext      = 40
	maxFeedbackKeyRunes     = 40
	maxFeedbackValueRunes   = 500
	feedbackPerReaderHour   = 10
)

var feedbackImageTypes = []string{"image/png", "image/jpeg", "image/gif", "image/webp"}

type Feedback struct {
	Message   string
	Context   string
	Images    []*web.Upload
	UserAgent string
}

func SendFeedback(ctx context.Context, user *models.User, fb Feedback) error {
	svc := services.From(ctx)
	if svc.FeedbackTo == "" {
		return &Failure{Status: http.StatusServiceUnavailable, Code: "unavailable", Message: "Feedback isn’t set up on this server."}
	}
	if _, err := rate.Attempt(ctx, "feedback:"+user.DID, rate.PerHour(feedbackPerReaderHour)); err != nil {
		if tooMany := (*rate.TooManyAttemptsError)(nil); errors.As(err, &tooMany) {
			return &Failure{Status: http.StatusTooManyRequests, Code: "rate_limited", Message: "You’ve sent a lot of feedback this hour. Try again later."}
		}
		return err
	}

	browser, err := feedbackContext(fb.Context)
	if err != nil {
		return err
	}
	images, err := feedbackImages(fb.Images)
	if err != nil {
		return err
	}
	message, err := feedbackMessage(fb.Message)
	if err != nil {
		return err
	}

	from, account := feedbackAccount(ctx, syntax.DID(user.DID))
	err = mail.To(mail.Addr(svc.FeedbackTo)).Send(ctx, mails.Feedback{
		From:    from,
		Message: message,
		Sections: []mails.FeedbackSection{
			{Title: "Account", Rows: account},
			{Title: "Browser", Rows: append(browser, [2]string{"User agent", fb.UserAgent})},
			{Title: "Server", Rows: [][2]string{{"Received", date.Now(ctx).UTC().Format("2006-01-02 15:04:05 MST")}}},
		},
		Images: images,
	})
	if err != nil {
		laravel.Report(ctx, fmt.Errorf("feedback from %s: send failed: %w", user.DID, err))
		return upstream("Couldn’t send your feedback. Try again in a moment.")
	}
	return nil
}

func feedbackContext(raw string) ([][2]string, error) {
	if raw == "" {
		return nil, nil
	}
	var rows [][2]string
	if err := json.Unmarshal([]byte(raw), &rows); err != nil {
		return nil, invalid("context", "The browser details are malformed.")
	}
	rows = rows[:min(len(rows), maxFeedbackContext)]
	for i, row := range rows {
		rows[i] = [2]string{truncateRunes(oneLine(row[0]), maxFeedbackKeyRunes), truncateRunes(oneLine(row[1]), maxFeedbackValueRunes)}
	}
	return rows, nil
}

func feedbackImages(uploads []*web.Upload) ([]mail.Attachment, error) {
	var images []mail.Attachment
	var total int64
	for _, upload := range uploads {
		if len(images) == maxFeedbackImages {
			return nil, invalid("images", fmt.Sprintf("Attach up to %d images.", maxFeedbackImages))
		}
		total += upload.Size
		if total > maxFeedbackImageBytes {
			return nil, &Failure{Status: http.StatusRequestEntityTooLarge, Code: "payload_too_large", Field: "images", Message: fmt.Sprintf("Images can add up to %d MB.", maxFeedbackImageBytes>>20)}
		}
		if !slices.Contains(feedbackImageTypes, upload.ContentType()) {
			return nil, invalid("images", "Attach images as PNG, JPEG, GIF or WebP.")
		}
		images = append(images, mail.AttachUpload(upload, upload.Name))
	}
	return images, nil
}

func feedbackMessage(raw string) (string, error) {
	message := strings.TrimSpace(strings.ReplaceAll(raw, "\r\n", "\n"))
	if message == "" {
		return "", invalid("message", "Write a message.")
	}
	if utf8.RuneCountInString(message) > maxFeedbackMessageRunes {
		return "", invalid("message", fmt.Sprintf("Keep your message under %d characters.", maxFeedbackMessageRunes))
	}
	return message, nil
}

func feedbackAccount(ctx context.Context, did syntax.DID) (string, [][2]string) {
	var account [][2]string
	from := did.String()
	if profile, err := services.From(ctx).Profiles.Get(ctx, did); err != nil {
		slog.WarnContext(ctx, "feedback: profile unavailable", "did", did, "err", err)
	} else {
		from = "@" + profile.Handle
		account = append(account, [2]string{"Handle", from})
		if profile.DisplayName != nil && *profile.DisplayName != "" {
			account = append(account, [2]string{"Name", *profile.DisplayName})
		}
	}
	account = append(account,
		[2]string{"DID", did.String()},
		[2]string{"Profile", "https://bsky.app/profile/" + did.String()},
	)
	return from, account
}

func oneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

func truncateRunes(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n-1]) + "…"
}
