package main

import (
	"fmt"
	"os"

	laravel "go.laravel.com"

	flare "github.com/spatie/flare-client-go"
	"github.com/spatie/flare-client-go/flarelaravel"

	"app/bootstrap"
	"app/models"
)

func main() {
	laravel.Run(flarelaravel.Install(bootstrap.Options(),
		flare.WithTraceSampleRate(1),
		flarelaravel.WithUser(func(user *models.User) flarelaravel.User {
			return flarelaravel.User{Email: user.Email, Name: user.Name}
		}),
		flare.WithErrorHandler(func(err error) { _, _ = fmt.Fprintln(os.Stderr, err) }),
	))
}
