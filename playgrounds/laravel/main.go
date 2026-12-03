package main

import (
	"fmt"
	"os"

	laravel "go.laravel.com"

	flare "github.com/spatie/flare-client-go"
	"github.com/spatie/flare-client-go/flarelaravel"

	"app/bootstrap"
)

func main() {
	laravel.Run(flarelaravel.Install(bootstrap.Options(),
		flare.WithTraceSampleRate(1),
		flare.WithErrorHandler(func(err error) { _, _ = fmt.Fprintln(os.Stderr, err) }),
	))
}
