package mails

import (
	"strings"
	"unicode/utf8"

	"go.laravel.com/mail"
)

type Feedback struct {
	From     string
	Message  string
	Sections []FeedbackSection
	Images   []mail.Attachment
}

type FeedbackSection struct {
	Title string
	Rows  [][2]string
}

func (m Feedback) Build() mail.Message {
	var text strings.Builder
	text.WriteString(m.Message + "\n")
	for _, section := range m.Sections {
		text.WriteString("\n" + section.Title + "\n")
		for _, row := range section.Rows {
			text.WriteString(row[0] + ": " + row[1] + "\n")
		}
	}
	firstLine, _, _ := strings.Cut(m.Message, "\n")
	return mail.Message{
		Subject:     "Feedback from " + m.From + ": " + truncateRunes(firstLine, 60),
		Text:        text.String(),
		Attachments: m.Images,
	}
}

func truncateRunes(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n-1]) + "…"
}
