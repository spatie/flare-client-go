package jobs

import (
	"context"
	"log/slog"
	"time"

	"go.laravel.com/task"
)

// ResizeImage makes the thumbnails of an image. The job always succeeds.
type ResizeImage struct {
	Image int64
}

func (j ResizeImage) Handle(ctx context.Context) error {
	if err := task.Sleep(ctx, time.Duration(30+j.Image*13%51)*time.Millisecond); err != nil {
		return err
	}
	slog.InfoContext(ctx, "resized the image", "image", j.Image)

	return nil
}
