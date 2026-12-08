# Contributing to Kimai CLI

Use a small, reproducible example when reporting a bug. Include the CLI version, operating system, CPU architecture, Kimai version, the command you ran, and what you expected. Replace real customers, project IDs, descriptions, URLs, and times with fictional values. Report security issues through the [security policy](SECURITY.md).

## Local setup

Use Go 1.26. The version in `mise.toml` matches CI. Run the following from the repository root on Linux or macOS.

```sh
go mod download
go build -o bin/kimai ./cmd/kimai
./bin/kimai commands --json
./bin/kimai budget --help --agent
```

On Windows, build with `go build -o bin/kimai.exe ./cmd/kimai` and use `.\bin\kimai.exe` in the examples. The catalog and structured help work without credentials.

## Making changes

- Register commands in `internal/cli` so Cobra can expose them in the command catalog. Keep HTTP behavior in `internal/kimai`, time rules in `internal/tracking`, and report calculations in `internal/report`.
- Preserve personal ownership checks and confirmation prompts. Keep project budget queries isolated from personal reports. Never include API tokens or individual team entries in diagnostics.
- Test new behavior with synthetic data. Use a local HTTPS test server for API interactions. Include a failure case when changing writes, pagination, authentication, or access checks.
- Update the README and the [agent skill](skills/kimai/SKILL.md) when commands or the JSON contract change. Keep human-facing CLI messages consistent with the existing French interface.

## Checks before a pull request

```sh
go fmt ./...
go mod tidy -diff
go mod verify
go vet ./...
go test ./...
go test -race ./...
go run ./scripts/smoke ./bin/kimai
```

The standard tests run without a Kimai account. The race detector needs a supported platform, CGO, and a C compiler. The smoke test uses a loopback HTTPS server. It verifies certificate rejection on all targets and an authenticated request on Linux.

The optional Linux integration test starts GNOME Keyring on a private D-Bus session. With D-Bus and GNOME Keyring installed, run `go test -tags=keyring_integration -count=1 ./internal/auth`. The macOS and Windows keyring tests target disposable GitHub-hosted runners.

For an integration check against Kimai, use a dedicated test instance and disposable records. Do not include production data or captured credentials in fixtures, logs, or screenshots.

## Packaging

When dependencies or the Go toolchain change, review [third-party notices](THIRD_PARTY_NOTICES.md) against the packages linked on all supported targets. A local GoReleaser v2 snapshot rebuilds the contents of `dist/`. Use a disposable checkout if you need to preserve existing files.

```sh
goreleaser check
goreleaser release --snapshot --clean
```

Check the six archives and their SHA-256 digests in `dist/checksums.txt`. A snapshot stays local. The GitHub Actions workflow publishes only on a pushed version tag matching `v*` after the tests and archive checks pass.
