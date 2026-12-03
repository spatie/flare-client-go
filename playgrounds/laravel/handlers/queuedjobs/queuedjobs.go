// Package queuedjobs dispatches jobs in each way that Laravel offers. Run
// queue:work to run the jobs.
package queuedjobs

import (
	"fmt"
	"time"

	"go.laravel.com/queue"
	"go.laravel.com/web"

	"app/jobs"
)

// Job dispatches one job that succeeds.
func Job(r *web.Request) *web.Response {
	id, err := queue.Dispatch(r, jobs.ResizeImage{Image: 1})
	if err != nil {
		return web.Fail(err)
	}

	return web.Text(fmt.Sprintf("Dispatched job %v", id))
}

// Failing dispatches a job that fails on each of its three attempts.
func Failing(r *web.Request) *web.Response {
	id, err := queue.Dispatch(r, jobs.SyncInventory{})
	if err != nil {
		return web.Fail(err)
	}

	return web.Text(fmt.Sprintf("Dispatched job %v, which fails three times", id))
}

// Delayed dispatches a job that runs five seconds later.
func Delayed(r *web.Request) *web.Response {
	id, err := queue.Delay(5*time.Second).Dispatch(r, jobs.ResizeImage{Image: 2})
	if err != nil {
		return web.Fail(err)
	}

	return web.Text(fmt.Sprintf("Dispatched job %v, which runs in five seconds", id))
}

// Chain dispatches a chain of three jobs.
func Chain(r *web.Request) *web.Response {
	_, err := queue.NewChain(
		jobs.ResizeImage{Image: 3},
		jobs.ResizeImage{Image: 4},
		jobs.ResizeImage{Image: 5},
	).Dispatch(r)
	if err != nil {
		return web.Fail(err)
	}

	return web.Text("Dispatched a chain of three jobs")
}

// Batch dispatches a batch of five jobs at once.
func Batch(r *web.Request) *web.Response {
	images := make([]any, 0, 5)
	for image := int64(10); image < 15; image++ {
		images = append(images, jobs.ResizeImage{Image: image})
	}

	if _, err := queue.NewBatch(images...).Name("thumbnails").Dispatch(r); err != nil {
		return web.Fail(err)
	}

	return web.Text("Dispatched a batch of five jobs")
}
