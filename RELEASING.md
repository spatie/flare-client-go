# Releasing

This repository holds three Go modules, and each has its own tags:

| Module | Folder | Tag |
|---|---|---|
| `github.com/spatie/flare-client-go` | `/` | `vX.Y.Z` |
| `github.com/spatie/flare-client-go/flaregin` | `/flaregin` | `flaregin/vX.Y.Z` |
| `github.com/spatie/flare-client-go/flarelaravel` | `/flarelaravel` | `flarelaravel/vX.Y.Z` |

Go has no publish step. Pushing a tag is the release.

## Rules

- **A pushed tag is permanent.** The Go module proxy and the checksum database keep the first content they see for a tag. Never move, delete or push a tag again. To fix a bad release, see [A bad release](#a-bad-release).
- **Ask before each tag push.** An agent must show the tag and the commit, and wait for a clear yes from a person.
- **Tag only a commit on `main` with green CI.** Check the runs of that exact commit.
- **Release the root module first.** `flaregin` and `flarelaravel` require a released version of the root module.
- The playgrounds are never tagged.

## Choose the version

- Before `v1.0.0`: raise the minor version for a breaking change or a new feature, and the patch version for a fix.
- The modules do not need the same version number.
- A release of the root module does not need a release of `flaregin` or `flarelaravel`. Release one of them when its own code changed, or when it needs the new root version.

## Release the root module

1. Set `Version` in `doc.go` to the new version, without the `v`. The client sends this value to Flare, so it must match the tag. Merge the change to `main` through a pull request.
2. Update `main` and check it:

   ```sh
   git checkout main && git pull
   git status --short                      # must print nothing
   grep 'Version =' doc.go                 # must be the new version
   git ls-remote --tags origin vX.Y.Z      # must print nothing
   gh run list --branch main --commit "$(git rev-parse HEAD)"   # all runs: success
   ```

3. Ask for confirmation. Then tag and push:

   ```sh
   git tag -a vX.Y.Z -m "vX.Y.Z"
   git push origin vX.Y.Z
   ```

4. Check that the proxy serves the version:

   ```sh
   GOPROXY=https://proxy.golang.org GOFLAGS=-mod=mod go list -m github.com/spatie/flare-client-go@vX.Y.Z
   ```

5. Create the GitHub release. The README sends people there for the changelog:

   ```sh
   gh release create vX.Y.Z --generate-notes
   ```

## Release flarelaravel

1. If `flarelaravel` needs a newer root module, raise it on a branch and merge the pull request:

   ```sh
   cd flarelaravel
   go get github.com/spatie/flare-client-go@vX.Y.Z
   cd .. && make tidy && make test && make lint
   ```

   `flarelaravel/go.mod` must not have a `replace` line. A `replace` only works inside this repository, so the module would not build for other people.

2. Update `main` and check it:

   ```sh
   git checkout main && git pull
   git status --short                                   # must print nothing
   grep -n 'replace' flarelaravel/go.mod                # must print nothing
   git ls-remote --tags origin flarelaravel/vX.Y.Z      # must print nothing
   gh run list --branch main --commit "$(git rev-parse HEAD)"   # all runs: success
   ```

3. Ask for confirmation. Then tag and push. The tag needs the folder name in front:

   ```sh
   git tag -a flarelaravel/vX.Y.Z -m "flarelaravel/vX.Y.Z"
   git push origin flarelaravel/vX.Y.Z
   ```

4. Check that a new project can install and build it. Run this in an empty folder outside the repository, with Go 1.27 or later:

   ```sh
   go mod init install-check
   printf 'package main\n\nimport (\n\tlaravel "go.laravel.com"\n\n\t"github.com/spatie/flare-client-go/flarelaravel"\n)\n\nfunc main() { laravel.Run(flarelaravel.Install(laravel.Options{})) }\n' > main.go
   GOPROXY=https://proxy.golang.org go get github.com/spatie/flare-client-go/flarelaravel@vX.Y.Z
   go build -o /dev/null .
   ```

5. Create the GitHub release:

   ```sh
   gh release create flarelaravel/vX.Y.Z --generate-notes
   ```

## Release flaregin

Follow the steps of [Release flarelaravel](#release-flarelaravel), with `flaregin` in place of `flarelaravel` in each folder, tag and module path. Go 1.26 is enough. For step 4, use this `main.go`:

```go
package main

import (
	"github.com/gin-gonic/gin"

	flare "github.com/spatie/flare-client-go"
	"github.com/spatie/flare-client-go/flaregin"
)

func main() {
	client, _ := flare.New("")
	router := gin.Default()
	router.Use(flaregin.Middleware(client))
}
```

## A change that needs both modules

The same applies to `flaregin`. The CI of `flarelaravel` tests against the released root module, not against the root code of the same commit. So a change in both modules takes two pull requests:

1. Change the root module, merge, and release it.
2. Raise the root version in `flarelaravel/go.mod`, change `flarelaravel`, merge, and release it.

To try both changes together before the first release, run `go work init . ./flarelaravel` in the root. Git ignores `go.work`.

## A bad release

Do not touch the tag. Instead:

1. Fix the problem and release a new patch version.
2. In that same release, mark the bad version in the `go.mod` of its module:

   ```
   retract vX.Y.Z // Sends the wrong SDK version to Flare.
   ```

   `go get` then skips the bad version, and people who use it get a warning.
