package cutover

import (
	"encoding/json"
	"fmt"
	"time"

	"go.laravel.com/db"
)

type converter struct {
	err error
}

func (c *converter) fail(column, raw, why string) {
	if c.err == nil {
		c.err = fmt.Errorf("%s %q %s", column, raw, why)
	}
}

func (c *converter) at(column, raw string) time.Time {
	parsed, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil {
		c.fail(column, raw, "is not a timestamp app/ wrote")
	}
	return parsed.UTC()
}

func (c *converter) maybeAt(column string, raw *string) *time.Time {
	if raw == nil || *raw == "" {
		return nil
	}
	parsed := c.at(column, *raw)
	return &parsed
}

func (c *converter) document(column string, raw *string, fallback string) db.JSON[json.RawMessage] {
	if raw == nil || *raw == "" {
		return db.NewJSON(json.RawMessage(fallback))
	}
	if !json.Valid([]byte(*raw)) {
		c.fail(column, *raw, "is not JSON")
	}
	return db.NewJSON(json.RawMessage(*raw))
}

func (c *converter) maybeDocument(column string, raw *string) *db.JSON[json.RawMessage] {
	if raw == nil || *raw == "" {
		return nil
	}
	document := c.document(column, raw, "")
	return &document
}

func (c *converter) tags(column string, raw *string) db.JSON[[]string] {
	tags := []string{}
	if raw != nil && *raw != "" {
		if err := json.Unmarshal([]byte(*raw), &tags); err != nil {
			c.fail(column, *raw, "is not a JSON list of tags")
		}
	}
	if tags == nil {
		tags = []string{}
	}
	return db.NewJSON(tags)
}

func (c *converter) row(table, key string) error {
	if c.err != nil {
		return fmt.Errorf("%s %s: %w", table, key, c.err)
	}
	return nil
}
