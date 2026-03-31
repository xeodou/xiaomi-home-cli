# CLAUDE.md

## Build & Test

```bash
go build -o main ./cmd/xiaomi-home-cli
go test ./...
```

## Architecture

- Entry point: `cmd/xiaomi-home-cli/main.go`
- CLI dispatch: `internal/app/app.go` -- flat switch-based dispatch, no framework
- MiOT client (cloud API, OAuth, specs): `internal/miot/`
- Config file: `~/.xiaomi-home/config.json` (managed by `internal/miot/config.go`)

## Command Structure

Domain-based top-level commands, each with subcommands:

- `auth login|status` -- Xiaomi OAuth authentication
- `device list|info|spec|scan` -- device management
- `device camera list|info|bridge|live|snapshot` -- camera subcommands
- `home list` -- homes and rooms
- `scene list|run` -- automation scenes
- `prop get|gets|set|sets` -- MiOT properties (supports `--lan`)
- `action run|batch` -- MiOT actions (supports `--lan`)
- `config show|set` -- configuration
- `self-upgrade` -- download and replace binary from latest GitHub release

## Conventions

- Text output by default, `--json` flag for JSON output on any command
- `--json-errors` global flag outputs errors as JSON on stderr
- `--lan` flag on `prop` and `action` commands for LAN control via miIO protocol (UDP:54321)
- Xiaomi Bearer token format has NO space: `Bearer<token>` not `Bearer <token>`
- Device cache stored in config.json; refresh with `device list --force-refresh`
- All commands use `flag.FlagSet` with `ContinueOnError` for testability
- Functions return `int` exit codes (0 success, 1 error, 2 usage error)

## Target Platforms

- `linux/amd64`, `linux/arm64` (Raspberry Pi)
- `darwin/amd64`, `darwin/arm64` (macOS)
- `windows/amd64`
