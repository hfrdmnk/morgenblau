package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func dropVideoTranscriptsTable(ctx context.Context) error {
	return schema.Drop(ctx, "video_transcripts")
}
