package flarelaravel

import (
	"context"
	"errors"
	"net/http"

	"go.laravel.com/console"

	flare "github.com/spatie/flare-client-go"
)

// testCommand is the flare:test command. It sends a test error to Flare, so
// people can check their setup.
type testCommand struct {
	pkg *Package
}

func (testCommand) Name() string { return "flare:test" }

func (testCommand) Description() string { return "Send a test error to Flare" }

func (t testCommand) Run(ctx context.Context, c *console.Console) error {
	client := t.pkg.started()

	var opts []flare.ReportOption
	for key, value := range contextAttributes(ctx, client) {
		opts = append(opts, flare.WithAttribute(key, value))
	}

	err := client.SendTestReport(ctx, opts...)
	if err == nil {
		c.Success("Sent a test error to Flare. It shows up in your project within a few seconds.")

		return nil
	}

	c.Error(explain(err))

	// An exit code keeps Laravel from reporting this failure to Flare.
	return console.Exit(1)
}

func explain(err error) string {
	if errors.Is(err, flare.ErrNoKey) {
		return "FLARE_KEY is not set. Add the private API key of your Flare project to .env."
	}
	if refused, ok := errors.AsType[*flare.HTTPError](err); ok &&
		(refused.StatusCode == http.StatusUnauthorized || refused.StatusCode == http.StatusForbidden) {
		return "Flare did not accept the API key. Check FLARE_KEY in .env."
	}

	return "The test error was not sent: " + err.Error()
}
