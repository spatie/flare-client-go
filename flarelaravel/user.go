package flarelaravel

import (
	"context"

	"go.laravel.com/auth"

	flare "github.com/spatie/flare-client-go"
)

// User is what Flare shows of the logged-in user.
type User struct {
	Email string
	Name  string
	// Attributes holds other values to show, such as a plan or a team.
	Attributes map[string]any
}

// WithUser tells Flare what to show of the logged-in user. U is the user
// model of the application, the one that auth.Session logs in:
//
//	flarelaravel.Install(bootstrap.Options(),
//		flarelaravel.WithUser(func(user *models.User) flarelaravel.User {
//			return flarelaravel.User{Email: user.Email, Name: user.Name}
//		}),
//	)
//
// Without it, reports only have the ID of the user.
func WithUser[U any](describe func(user *U) User) flare.Option {
	return flare.WithContextAttributes(func(ctx context.Context) map[string]any {
		user := userOf[U](ctx)
		if user == nil {
			return nil
		}

		described := describe(user)
		attrs := map[string]any{}
		if described.Email != "" {
			attrs["user.email"] = described.Email
		}
		if described.Name != "" {
			attrs["user.full_name"] = described.Name
		}
		if len(described.Attributes) > 0 {
			attrs["user.attributes"] = described.Attributes
		}

		return attrs
	})
}

// userAttributes returns the ID of the logged-in user of ctx.
func userAttributes(ctx context.Context) map[string]any {
	if ctx == nil {
		return nil
	}
	if id := auth.ID(ctx); id != "" {
		return map[string]any{"user.id": id}
	}

	return nil
}

// userOf returns the logged-in user of ctx, or nil. auth.User panics when
// ctx logs in another type than U.
func userOf[U any](ctx context.Context) (user *U) {
	if ctx == nil || auth.ID(ctx) == "" {
		return nil
	}
	defer func() {
		if recover() != nil {
			user = nil
		}
	}()

	return auth.User[U](ctx)
}
