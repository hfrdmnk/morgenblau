package newsletters

import (
	"context"

	"go.laravel.com/db"
)

type Inventory struct {
	LocalPart string
	Sources   []InventorySource
	Receipts  []InventoryReceipt
	Messages  []InventoryMessage
	Saves     int
}

type InventorySource struct {
	ID        string `json:"id" db:"id"`
	Title     string `json:"title" db:"title"`
	Status    string `json:"status" db:"status"`
	IsPrimary bool   `json:"is_primary" db:"is_primary"`
	Deleted   bool   `json:"deleted" db:"deleted"`
}

type InventoryReceipt struct {
	ID        string  `json:"id" db:"id"`
	Recipient string  `json:"recipient" db:"recipient"`
	Attempts  int     `json:"attempts" db:"attempts"`
	LastError *string `json:"last_error" db:"last_error"`
}

type InventoryMessage struct {
	ID                     string  `json:"id" db:"id"`
	SourceID               string  `json:"source_id" db:"source_id"`
	EntrySlug              string  `json:"entry_slug" db:"entry_slug"`
	Title                  *string `json:"title" db:"title"`
	HasBlockedRemoteImages bool    `json:"has_blocked_remote_images" db:"has_blocked_remote_images"`
	RemoteImagesAllowed    bool    `json:"remote_images_allowed" db:"remote_images_allowed"`
}

func Inspect(ctx context.Context, userID int64) (Inventory, error) {
	var inventory Inventory
	localPart, err := owned("newsletter_addresses", userID).Value[string](ctx, "local_part")
	if err != nil && !db.IsNotFound(err) {
		return inventory, err
	}
	inventory.LocalPart = localPart
	if inventory.Sources, err = owned("newsletter_sources", userID).
		Select("id", "title", "status", "is_primary").SelectRaw("deleted_at is not null as deleted").
		OrderBy("created_at").OrderBy("id").Get[InventorySource](ctx); err != nil {
		return inventory, err
	}
	if inventory.Receipts, err = owned("newsletter_receipts", userID).
		Select("id", "recipient", "attempts", "last_error").
		OrderBy("created_at").OrderBy("id").Get[InventoryReceipt](ctx); err != nil {
		return inventory, err
	}
	if inventory.Messages, err = owned("newsletter_messages", userID).
		Select("id", "source_id", "title", "has_blocked_remote_images", "remote_images_allowed").SelectRaw("slug as entry_slug").
		OrderBy("received_at").OrderBy("id").Get[InventoryMessage](ctx); err != nil {
		return inventory, err
	}
	inventory.Saves, err = owned("newsletter_saves", userID).Count(ctx)
	return inventory, err
}

type Report struct {
	Addresses []ReportAddress `json:"newsletter_addresses"`
	Sources   []ReportSource  `json:"newsletter_sources"`
	Receipts  []ReportReceipt `json:"newsletter_receipts"`
	Messages  []ReportMessage `json:"newsletter_messages"`
	saves     int
}

type ReportAddress struct {
	DID       string `json:"did"`
	LocalPart string `json:"local_part"`
}

type ReportSource struct {
	DID string `json:"did"`
	InventorySource
}

type ReportReceipt struct {
	DID string `json:"did"`
	InventoryReceipt
}

type ReportMessage struct {
	DID string `json:"did"`
	InventoryMessage
}

func NewReport() Report {
	return Report{Addresses: []ReportAddress{}, Sources: []ReportSource{}, Receipts: []ReportReceipt{}, Messages: []ReportMessage{}}
}

func (r *Report) Add(did string, inventory Inventory) {
	if inventory.LocalPart != "" {
		r.Addresses = append(r.Addresses, ReportAddress{did, inventory.LocalPart})
	}
	for _, source := range inventory.Sources {
		r.Sources = append(r.Sources, ReportSource{did, source})
	}
	for _, receipt := range inventory.Receipts {
		r.Receipts = append(r.Receipts, ReportReceipt{did, receipt})
	}
	for _, message := range inventory.Messages {
		r.Messages = append(r.Messages, ReportMessage{did, message})
	}
	r.saves += inventory.Saves
}

func (r Report) Counts() map[string]int {
	return map[string]int{
		"newsletter_addresses": len(r.Addresses),
		"newsletter_sources":   len(r.Sources),
		"newsletter_receipts":  len(r.Receipts),
		"newsletter_messages":  len(r.Messages),
		"newsletter_saves":     r.saves,
	}
}
