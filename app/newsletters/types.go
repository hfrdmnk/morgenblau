package newsletters

import "time"

const (
	SourceActive  = "active"
	SourceStopped = "stopped"
)

type Source struct {
	ID              string     `json:"id"`
	Kind            string     `json:"kind"`
	Title           string     `json:"title"`
	SenderName      *string    `json:"senderName"`
	SenderAddress   string     `json:"senderAddress"`
	Primary         bool       `json:"primary"`
	CanUnsubscribe  bool       `json:"canUnsubscribe"`
	LatestEntrySlug string     `json:"latestEntrySlug,omitempty"`
	Tags            []string   `json:"tags"`
	Status          string     `json:"status"`
	LastReceivedAt  *time.Time `json:"lastReceivedAt"`
	Frequency       string     `json:"frequency"`
	IssueCount      int64      `json:"issueCount"`
	SavedByYou      int64      `json:"savedByYou"`
}

type SourceGroups struct {
	Active  []Source `json:"active"`
	Stopped []Source `json:"stopped"`
}

type SourcePatch struct {
	Title   *string
	Primary *bool
	Tags    *[]string
}

type Entry struct {
	ID          string      `json:"id"`
	EntrySlug   string      `json:"entrySlug"`
	Title       *string     `json:"title"`
	ContentType string      `json:"contentType"`
	PublishedAt time.Time   `json:"publishedAt"`
	Source      EntrySource `json:"source"`
	Body        *string     `json:"body"`
	Newsletter  MessageMeta `json:"newsletter"`
	SavedState  *SavedState `json:"savedState"`
	Text        string      `json:"-"`
}

type EntrySource struct {
	Kind    string  `json:"kind"`
	ID      string  `json:"id"`
	Title   *string `json:"title"`
	SiteURL *string `json:"siteUrl"`
	Primary bool    `json:"primary,omitempty"`
}

type MessageMeta struct {
	MessageID              string     `json:"messageId"`
	SenderName             *string    `json:"senderName"`
	SenderAddress          string     `json:"senderAddress"`
	SentAt                 *time.Time `json:"sentAt"`
	HasBlockedRemoteImages bool       `json:"hasBlockedRemoteImages"`
	RemoteImagesAllowed    bool       `json:"remoteImagesAllowed"`
}

type SavedState struct {
	Kind    string     `json:"kind"`
	ID      string     `json:"id"`
	Tags    []string   `json:"tags,omitempty"`
	SavedAt *time.Time `json:"savedAt,omitempty"`
}

type CatchupEntry struct {
	Entry
	SourceID           string
	Primary            bool
	PreviousReceivedAt *time.Time
	RecentCount        int64
	Opened             bool
}

type SaveItem struct {
	Kind      string      `json:"kind"`
	ID        string      `json:"id"`
	MessageID string      `json:"messageId"`
	CreatedAt time.Time   `json:"createdAt"`
	Title     string      `json:"title,omitempty"`
	EntrySlug string      `json:"entrySlug"`
	Tags      []string    `json:"tags,omitempty"`
	Source    EntrySource `json:"source"`
	Text      string      `json:"-"`
}

type MoveTarget struct {
	SourceID       string
	NewSourceTitle string
}

type InlineAsset struct {
	MediaType string
	Data      []byte
	ETag      string
}
