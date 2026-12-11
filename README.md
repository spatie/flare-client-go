# Send Go errors, logs and traces to Flare

[![Run tests](https://github.com/spatie/flare-client-go/actions/workflows/test.yml/badge.svg)](https://github.com/spatie/flare-client-go/actions/workflows/test.yml)

Send errors, panics, logs and traces from Go applications to [Flare](https://flareapp.io).

Create a client with the API key of your Flare project. Without a key, Flare is disabled.

```go
client, err := flare.New(os.Getenv("FLARE_KEY"))
if err != nil {
	log.Fatal(err)
}

// Flare reports the panic, then lets it continue.
defer client.Recover(ctx)

if err := chargeCard(ctx, order); err != nil {
	client.Report(ctx, err)
}
```

## Support us

[<img src="https://spatie.be/github-ad-image/flare-client-php.jpg" width="419px" />](https://spatie.be/github-ad-click/flare-client-php)

We invest a lot of resources into creating [best in class open source packages](https://spatie.be/open-source). You can support us by [buying one of our paid products](https://spatie.be/open-source/support-us).

We highly appreciate you sending us a postcard from your hometown, mentioning which of our package(s) you are using. You'll find our address on [our contact page](https://spatie.be/about-us). We publish all received postcards on [our virtual postcard wall](https://spatie.be/open-source/postcards).

## Documentation

- [Getting started](docs/getting-started.md): errors, logs, traces and options.
- [net/http](docs/net-http.md): middleware for the standard library.
- [Gin](docs/gin.md): middleware for the Gin framework.
- [Laravel Go](docs/laravel-go.md): integration with the Laravel Go framework.

You can install the package with `go get`:

```sh
go get github.com/spatie/flare-client-go
```

## Testing

```bash
make test
```

## Changelog

Please see [the releases](https://github.com/spatie/flare-client-go/releases) for more information on what has changed recently.

## Contributing

Please see [CONTRIBUTING](https://github.com/spatie/.github/blob/main/CONTRIBUTING.md) for details.

## Security vulnerabilities

If you discover any security related issues, please email support@flareapp.io instead of using the issue tracker.

## Credits

- [All contributors](https://github.com/spatie/flare-client-go/graphs/contributors)

## License

The MIT License (MIT). Please see [License File](LICENSE.md) for more information.
