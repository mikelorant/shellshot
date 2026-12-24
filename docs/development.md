# Development

## Build

shellshot is pure Go. The terminal engine is [charm.land/cvt](https://pkg.go.dev/charm.land/cvt),
a Go module, so the binary builds with `CGO_ENABLED=0` and needs no C toolchain, zig or pkg-config.

| Command | Effect |
|---|---|
| `make build` | `CGO_ENABLED=0 go build -o bin/shellshot ./cmd/shellshot` |
| `make test` | `make check-showcase`, then `go test ./...` |
| `make vet` | `go vet ./...` |
| `make examples` | Records and exports every `contrib/examples/*.sh` into `build/examples/` (fast speed, 80x24) |
| `make test-scripts` | Runs every `contrib/examples/scripts/*.script` with `--list` and for real (about a minute); not part of `make test` |
| `make noto-asset`, `make emoji-asset` | Rebuild the embedded colour emoji fonts; see `scripts/README.md`. Needs network, and `uv` for the Apple one |
| `make showcase` | Records the agent demo and exports the README image `docs/assets/showcase.svg` (on demand; see below) |
| `make check-showcase` | Fails if `docs/assets/showcase.svg` is stale (see "Regenerating the README image") |
| `make test-examples` | Runs every `contrib/examples/*.sh` under dash, bash, sh and zsh (takes a few minutes); it checks exit status, terminal restore and Ctrl-C handling |
| `make check-examples` | Records every `contrib/examples/*.sh` at 80x24 with the real binary, follows the cursor through the raw output to find lines that auto-wrap, and lists every non-ASCII character the demos print, flagging those no embedded font has (they render blank). Takes about a minute; needs `bin/shellshot` (it builds it) and `uv`. Not part of `make test` |
| `make docker-build` | Builds the container image `shellshot:dev` (see "Container image") |
| `make docker-smoke` | Runs that image: version, a `record -c`, an `export` to PNG, and `file` on the result |
| `make fmt` | `gofmt -w .` |
| `make clean` | Removes `bin/` and `dist/` |
| `make distclean` | Removes `bin/`, `dist/` and `build/` |

Requirements: Go 1.27.4 or newer and `git`. `go test -race` needs cgo and so a C toolchain; nothing else
does.

`.gitmodules` lists one submodule, `third_party/apple-emoji-ttf`. The build does not need it; only
`make emoji-asset` initialises it.

## Tests

- `make test` runs everything. Run `go vet` (`make vet`) and `make build` before committing.
- Race detector: `go test -race ./...` (needs cgo, so a C compiler).
- Tests run in parallel. Packages run side by side (`go test -p N`, default `GOMAXPROCS`), and
  the tests of `internal/cli`, `internal/recording` and `internal/export` call `t.Parallel()`
  (`go test -parallel N` caps them, default `GOMAXPROCS`). A parallel-safe test:
  - calls `t.Parallel()` first and uses nothing shared that it mutates: no package variables
    (`cli.Version`), no `t.Setenv`, `os.Setenv` or `t.Chdir` (these panic or race), no fixed
    ports, PTY names or file paths. Use `t.TempDir()` and pass absolute paths.
  - drives time with a fake clock. A real deadline must leave generous slack for a loaded
    machine. Measure delays from an event the test observes, not from when the test started.
  - does not measure allocation (`testing.AllocsPerRun`, `runtime.MemStats`): other tests
    allocate meanwhile, and `AllocsPerRun` panics in a parallel test.

  Tests that cannot follow these rules stay serial. The serial tests of a package run first, then
  the parallel ones together, so keep the serial ones cheap. To split a long loop, use
  `t.Run` subtests that call `t.Parallel()`; do not call `t.Fatal` from your own goroutines.
  `-cpu 1,4` checks that a package does not depend on `GOMAXPROCS`.
- Fuzz targets cover the format and script parsers. List them with `grep -rn 'func Fuzz' internal`.
  Run one for a short time; `-fuzzminimizetime 0` skips minimisation of new inputs:

  ```sh
  go test ./internal/recording/bin/varint -run '^$' -fuzz FuzzUvarint -fuzztime 30s -fuzzminimizetime 0
  ```

- Golden image tests live in `internal/render/raster` and `internal/render/sprite`. After an
  intentional rendering change, regenerate them and review the diff in `testdata/`:

  ```sh
  go test ./internal/render/raster ./internal/render/sprite -update
  ```

## Regenerating the README image

`make showcase` builds the binary, records `contrib/examples/agent.sh` at 80x24 and speed
`normal` into `build/showcase.shot`, and exports it to `docs/assets/showcase.svg` with every
look and timing flag pinned (`scripts/build-showcase.sh` has the list): the dark theme, normal
speed, pauses capped at 1 s and a 2 s final hold. That gives about 57 s and 1.6 MB. The SVG draws
text and emoji as text, which is the smallest output, so the look of the glyphs and emoji depends
on the reader's fonts. It is 736 pixels wide, the same as the `width` in `README.md`; if you change
`--font-size`, update that `width`.

It runs only on demand, never as part of `make build`, because the image is committed and a new
1.6 MB file on every build would bloat the history. Regenerate it when the demo or the export
flags change, and commit it deliberately. The demo runs in real time, so two runs can differ byte for byte
(frame boundaries move by a few milliseconds) while looking the same.

`docs/assets/showcase.svg.src` holds a sha256 of `agent.sh`, `lib.sh` and the record and export
settings. `make check-showcase` recomputes it and fails with `showcase.svg is stale: run make showcase`
when they differ; `make test` runs it too. It is a hash comparison, so it is fast.

## Container image

The `Dockerfile` builds shellshot in a container: it builds the Go binary with `CGO_ENABLED=0` on
`golang:1.27-bookworm` and copies it into a `debian:bookworm-slim` image that runs as the non-root
user `shellshot` (uid 1000) in `/work`. The image holds only the base image, the shellshot binary
and that user, with no extra packages; `bash` comes from the base image and fonts are embedded in
the binary.

Prerequisite: Docker with BuildKit. Builds reuse cache mounts for the Go module and build caches.

```sh
make docker-build     # docker build, tag shellshot:dev, VERSION from git describe
make docker-smoke     # version, record -c 'echo hi', export to PNG in a temp dir
```

`docker-compose.yaml` at the repository root runs the published image
`ghcr.io/mikelorant/shellshot:latest`, so trying shellshot needs only Docker and that file (files go
to `./recordings`, which is git-ignored). `record -c` and `export` need no `-t`; a bare `record`
starts a shell and needs `-it`. The `demo` profile mounts `./contrib/examples`, so it needs the
checkout:

```sh
mkdir -p recordings
docker compose run --rm shellshot record -o demo.shot -c 'echo hello'
docker compose run --rm shellshot export demo.shot -o demo.png
docker compose run --rm -it shellshot record -o session.shot
docker compose run --rm demo      # profile `demo`: records and exports contrib/examples/showcase.sh
docker compose pull               # update to the newest published image
SHELLSHOT_IMAGE=ghcr.io/mikelorant/shellshot:0.1.0 docker compose run --rm shellshot --version   # pin a version
```

To run your own build instead, add the `docker-compose.build.yaml` override (it sets
`image: shellshot:dev` plus a `build:` section):

```sh
docker compose -f docker-compose.yaml -f docker-compose.build.yaml build
docker compose -f docker-compose.yaml -f docker-compose.build.yaml run --rm shellshot --version
```

`export COMPOSE_FILE=docker-compose.yaml:docker-compose.build.yaml` makes plain `docker compose`
commands use the pair.

Ownership: Docker Desktop and OrbStack show bind-mounted files as yours. On Linux the container
writes as uid 1000; run with `SHELLSHOT_UID=$(id -u) SHELLSHOT_GID=$(id -g)` set to write as yourself.

Multi-arch (needs a buildx builder; the non-native platform builds under QEMU and is slow):

```sh
docker buildx build --platform linux/amd64,linux/arm64 \
  --build-arg VERSION="$(git describe --tags --always --dirty)" -t shellshot:dev .
```

The GoReleaser archives are a separate path: they ship the binary per platform, built outside the
container. The image build does not use them; it compiles the source itself. Release images are built from the release archives instead (see "Continuous integration and releases").

## Releases

[GoReleaser](https://goreleaser.com) (`.goreleaser.yaml`, version 2) builds one archive per target
into `dist/`: macOS and Linux, each for amd64 and arm64. The workflows below run it on GitHub; this section is the local build.

Prerequisites: `goreleaser` (`brew install goreleaser`) and `git`. All four targets build on any
host. No tag, network access or secrets are needed.

| Command | Effect |
|---|---|
| `make release-check` | `goreleaser check` (validates `.goreleaser.yaml`) |
| `make snapshot` | `goreleaser release --snapshot --clean --skip=publish`: builds everything into `dist/` without a tag, the network or publishing; the version looks like `0.0.0-SNAPSHOT-<commit>` |

`make snapshot` leaves this in `dist/`:

- `shellshot_<os>_<arch>.tar.gz` for `darwin_amd64`, `darwin_arm64`, `linux_amd64` and `linux_arm64`.
  The name has no version, so `releases/latest/download/<name>` never changes. Each contains
  `shellshot`, `README.md`, `LICENSE` and `NOTICE`;
- `checksum.txt` (sha256 of the four archives);
- one directory per target with the bare binary (`dist/shellshot_linux_arm64_v8.0/shellshot`), plus
  goreleaser's `config.yaml`, `artifacts.json` and `metadata.json`.

How the builds work:

- Every target is cross-compiled from one machine with `CGO_ENABLED=0`, `-trimpath`, `-s -w` and
  the version injected into `internal/cli.Version`.
- The binaries are static. They do not depend on glibc, so they run on musl systems such as Alpine
  as well.
- `shellshot` is about 36 MB per binary (the fonts are embedded) and about 29 MB per archive.

## Continuous integration and releases

Two workflows live in `.github/workflows/`. Neither needs a secret beyond the built-in
`GITHUB_TOKEN`. Actions are pinned by major version, and Go comes from `go.mod`.

**`ci.yml`** runs on pushes to `main` and on pull requests; a newer push cancels the older run.
`test` runs on `macos-latest` (arm64) and `ubuntu-latest`: it runs `go vet ./...`,
`CGO_ENABLED=0 go build ./...`, `go test -count=1 -race ./...`, `go mod tidy -diff` and
`make check-showcase`. `release-check` runs `goreleaser check`. Read-only permissions.

**`release.yml`** runs on a `v*` tag push (a real release) and on manual `workflow_dispatch` (a dry
run):

- `archives` (`contents: write`) runs GoReleaser on `ubuntu-latest`. On a tag it publishes a GitHub
  Release with the four archives, `checksum.txt` and a changelog of the `feat` and `fix` commits.
  In a dry run it runs `release --snapshot`, which publishes nothing. Both modes upload the archives
  and `checksum.txt` as the `archives` workflow artifact (kept 14 days).
- `image` (Linux runner, `packages: write`) takes the Linux binaries out of those archives, so the
  image holds exactly the release bits, and assembles `Dockerfile.release` for linux/amd64 and
  linux/arm64 (QEMU only runs `useradd` in the arm64 base image; nothing is compiled). It smoke-tests
  the amd64 image (`version`, `record`, `export`, `file` on the PNG) and pushes
  `ghcr.io/mikelorant/shellshot` on tags only: `X.Y.Z`, `X.Y` and `latest` for a stable tag, just
  `X.Y.Z-rc.1` for a prerelease. A dry run builds the image and pushes nothing.

To cut a release: make sure `main` is green, then `git tag vX.Y.Z && git push origin vX.Y.Z`. The
release is public when the workflow finishes; edit the notes on the repository's Releases page if
needed. To rehearse, run the `release` workflow from
the Actions tab (Run workflow) and download the `archives` artifact.

Repository settings: nothing beyond the defaults, because the jobs ask for their own permissions
(`contents: write`, `packages: write`). If the repository's Actions setting for workflow permissions
is "read-only" that is still enough, since job-level `permissions` override it. The first push
creates the GHCR package linked to the repository (the image carries
`org.opencontainers.image.source=https://github.com/mikelorant/shellshot`), but new packages start
private: make it public once.

One-time manual step after the first image push (GitHub has no API for this with `GITHUB_TOKEN`):

1. Open <https://github.com/users/mikelorant/packages/container/shellshot/settings> (or Profile >
   Packages > shellshot > Package settings).
2. Under "Manage Actions access" / repository connection, check the package is connected to
   `mikelorant/shellshot` and "Inherit access from repository" is set.
3. Under "Danger Zone" choose "Change visibility" > Public.

The code is MIT licensed (`LICENSE`); the embedded Apple emoji font is Apple artwork, see `NOTICE`
before making the image public.

## Worktrees

1. Work in a worktree under `.worktrees/<task>` (git-ignored) on branch `task/<task>`:
   `git worktree add .worktrees/<task> -b task/<task>`.
2. Commit in small steps with [Conventional Commits](https://www.conventionalcommits.org/)
   (`feat:`, `fix:`, `docs:`, `test:`, `refactor:`).
3. Before merging, run `make vet test build`.
4. Merge the branch into `main`, then remove the worktree with `git worktree remove`.

## Bumping cvt

```sh
go get charm.land/cvt@<version> && go mod tidy
make vet test build
```

The tests in `internal/vt/cvt` assert the exact bytes cvt answers queries with and sends for keys,
so rerun them after a bump and review any change. The recording header stores the cvt module
version as the engine version (`engineVersion` in `internal/cli/recordheader.go`), so no other
file needs the number.

## Troubleshooting

- No colour in `replay` output: `--color auto` disables colour when stdout is not a terminal or
  `NO_COLOR` is set. Pass `--color always`.
- `replay` flickers or scrolls: the recording is probably larger than the terminal. `replay` crops
  to the terminal size; enlarge the terminal or record with `--cols` and `--rows` that fit it.
- The live display of `record` looks wrong (wrapped, scrolled or cleared lines) and shellshot printed
  `your terminal is ... but the recording is ...`: `--cols`/`--rows` (or the script's `size`) differ from
  your terminal's size, and the live display is the recorded output drawn as it is. The recording is
  not affected. Use a terminal of the recorded size, or record at the terminal's size.
