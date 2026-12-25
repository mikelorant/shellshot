<h1 id="shellshot" align="left"><picture><source media="(prefers-color-scheme: dark)" srcset="docs/assets/logo-dark.svg"><img alt="Shellshot" src="docs/assets/logo.svg" width="720"></picture></h1>

[![Release][release-badge]][release]
[![GoReleaser][goreleaser-badge]][goreleaser]
[![Licence][license-badge]][license]
[![ai: coded][ai-badge]][ai]
[![model: claude sonnet 5.5][model-badge]][model]

[release]: https://github.com/mikelorant/shellshot/releases
[release-badge]: https://img.shields.io/github/v/release/mikelorant/shellshot
[goreleaser]: https://github.com/mikelorant/shellshot/actions/workflows/release.yml
[goreleaser-badge]: https://github.com/mikelorant/shellshot/actions/workflows/release.yml/badge.svg
[license]: LICENSE
[license-badge]: https://img.shields.io/github/license/mikelorant/shellshot
[ai]: https://www.anthropic.com/claude
[ai-badge]: https://img.shields.io/badge/ai-coded-6e56cf?logo=data%3Aimage%2Fsvg%2Bxml%3Bbase64%2CPHN2ZyB4bWxucz0iaHR0cDovL3d3dy53My5vcmcvMjAwMC9zdmciIHZpZXdCb3g9IjAgMCAyNCAyNCI%2BPHBhdGggZmlsbD0id2hpdGUiIGQ9Ik0xMiwyQTIsMiAwIDAsMSAxNCw0QzE0LDQuNzQgMTMuNiw1LjM5IDEzLDUuNzNWN0gxNEE3LDcgMCAwLDEgMjEsMTRIMjJBMSwxIDAgMCwxIDIzLDE1VjE4QTEsMSAwIDAsMSAyMiwxOUgyMVYyMEEyLDIgMCAwLDEgMTksMjJINUEyLDIgMCAwLDEgMywyMFYxOUgyQTEsMSAwIDAsMSAxLDE4VjE1QTEsMSAwIDAsMSAyLDE0SDNBNyw3IDAgMCwxIDEwLDdIMTFWNS43M0MxMC40LDUuMzkgMTAsNC43NCAxMCw0QTIsMiAwIDAsMSAxMiwyTTcuNSwxM0EyLjUsMi41IDAgMCwwIDUsMTUuNUEyLjUsMi41IDAgMCwwIDcuNSwxOEEyLjUsMi41IDAgMCwwIDEwLDE1LjVBMi41LDIuNSAwIDAsMCA3LjUsMTNNMTYuNSwxM0EyLjUsMi41IDAgMCwwIDE0LDE1LjVBMi41LDIuNSAwIDAsMCAxNi41LDE4QTIuNSwyLjUgMCAwLDAgMTksMTUuNUEyLjUsMi41IDAgMCwwIDE2LjUsMTNaIi8%2BPC9zdmc%2B
[model]: https://www.anthropic.com/claude
[model-badge]: https://img.shields.io/badge/model-claude_sonnet_5.5-D97757?logo=anthropic&logoColor=white

Shellshot records a terminal session, your shell or one command, into a small `.shot` log. Replay it
in your terminal, or export it as an animated PNG, GIF, WebP or SVG. A script can drive the session.

[![Highlights][highlights-badge]](#-highlights-)
[![Why Shellshot][why-shellshot-badge]](#-why-shellshot-)
[![First Steps][first-steps-badge]](#-first-steps-)
[![Installation][installation-badge]](#-installation-)
[![Common Tasks][common-tasks-badge]](#-common-tasks-)
[![Usage][usage-badge]](#-usage-)
[![Scripting][scripting-badge]](#-scripting-)
[![Documentation][documentation-badge]](#-documentation-)
[![Built With][built-with-badge]](#-built-with-)

[highlights-badge]: https://img.shields.io/badge/-💡_Highlights-ff0000
[why-shellshot-badge]: https://img.shields.io/badge/-💬_Why_Shellshot-ffa500
[first-steps-badge]: https://img.shields.io/badge/-🐾_First_Steps-ffff00
[installation-badge]: https://img.shields.io/badge/-💾_Installation-008000
[common-tasks-badge]: https://img.shields.io/badge/-🧰_Common_Tasks-0000ff
[usage-badge]: https://img.shields.io/badge/-🎛_Usage-4b0082
[scripting-badge]: https://img.shields.io/badge/-📜_Scripting-ee82ee
[documentation-badge]: https://img.shields.io/badge/-📚_Documentation-ff69b4
[built-with-badge]: https://img.shields.io/badge/-🧱_Built_With-808080

<img src="docs/assets/showcase.svg" width="736" alt="A shellshot export of a terminal session: someone makes a directory, asks a coding agent to build a small dashboard, builds it, and runs it.">

## 💡 Highlights [⭡](#shellshot)

- **Records any session:** Captures your shell or a single command.
- **Compact `.shot` log:** Keeps the full session in a small, compressed file.
- **Replay in your terminal:** Plays back with the original timing.
- **Exports four formats:** Animated PNG, GIF, WebP or SVG, with no browser or ffmpeg.
- **Faithful rendering:** Colours, wide characters, emoji and Nerd Font symbols.
- **Scriptable recordings:** A `.script` file drives the session for you.
- **Runs on macOS and Linux:** Release binaries and a container image.

## 💬 Why Shellshot? [⭡](#shellshot)

Many tools that make terminal images drive a headless browser, such as Chrome, to draw the
terminal. That is heavy to install and to run. The result can also be unreliable: the timing or the
drawing often does not match what a real terminal shows. Many of these tools also tie recording and
image-making together, so a small change to the image means a new recording.

Shellshot takes a different route. It uses cvt, a terminal emulator library for Go from Charm, so the
screen is accurate. It also splits recording from encoding. Record once to a small `.shot` file,
then export it as many times, and in as many formats, as you like. You never run the session again.
Shellshot is one self-contained program. It needs no browser and no ffmpeg, so there are few outside
parts to install or break.

## 🐾 First steps [⭡](#shellshot)

1. Go to the [latest release](https://github.com/mikelorant/shellshot/releases/latest) and download
   the archive for your platform: macOS (Apple silicon or Intel) or Linux (amd64 or arm64). Extract
   it in the folder you are working in, so that `./shellshot` is there. Opening the archive in a
   file manager or running `tar -xzf` on it both work.

2. Record a session. This starts your shell. Run a few commands, then type `exit` to stop.

   ```sh
   ./shellshot record --output example.shot
   ```

3. Replay the recording to check it.

   ```sh
   ./shellshot replay example.shot
   ```

4. Export the recording as an image. This writes `example.png` next to the recording.

   ```sh
   ./shellshot export example.shot
   ```

## 💾 Installation [⭡](#shellshot)

With Homebrew:

```sh
brew install mikelorant/shellshot/shellshot
```

Or download an archive.

Go to the [latest release](https://github.com/mikelorant/shellshot/releases/latest) and download
the archive for your platform: macOS (Apple silicon or Intel) or Linux (amd64 or arm64). Extract it
in the folder you are working in, so that `./shellshot` is there. Opening the archive in a file
manager or running `tar -xzf` on it both work.

## 🧰 Common tasks [⭡](#shellshot)

### Record

Run one command instead of a shell. The recording ends when the command does.

```sh
./shellshot record --command 'ls -la' --output ls.shot
```

Fix the terminal size, in columns and rows.

```sh
./shellshot record --cols 100 --rows 30 --output wide.shot
```

Choose the file name with `--output`. Without it, the name comes from the start time, such as
`shellshot-20261108-093045.shot`.

Record a full-screen program, such as `vim`. Put the command after `--`. The recording ends when you
quit the program.

```sh
./shellshot record --output vim.shot -- vim notes.txt
```

### Export

Pick a format: `png` (the default), `gif`, `webp` or `svg`. The file takes the recording's name with
the format's extension.

```sh
./shellshot export example.shot --format gif
```

Choose the still image that viewers without animation support show, such as macOS Preview. Use
`first`, `last` (the default), `none` or a time. This works for PNG only.

```sh
./shellshot export example.shot --poster first
```

Change the theme (`dark` or `light`), the font size and the emoji artwork (`apple` or `noto`).

```sh
./shellshot export example.shot --theme light --font-size 18 --emoji-set noto
```

Play faster, and cap the pauses. `--idle-limit 0` keeps every pause.

```sh
./shellshot export example.shot --speed 2 --idle-limit 1s
```

## 🎛 Usage [⭡](#shellshot)

Run `./shellshot` on its own to see the commands:

```text
Record and replay terminal screen snapshots

Usage:
  shellshot [command]

Available Commands:
  completion  Generate the autocompletion script for the specified shell
  edit        Interactively trim, hide, split, and rename spans in a recording
  export      Render a recording as an animated PNG
  help        Help about any command
  info        Show the header and statistics of a recording
  record      Record an interactive shell or command to a file
  replay      Play a recording to stdout with its original timing
  version     Print the shellshot version

Flags:
  -h, --help[=true|false]   help for shellshot

Use "shellshot [command] --help" for more information about a command.
```

### record

```text
Record runs $SHELL (or /bin/sh), or the command given with -c or after --, on a live terminal and records its output with timing. Recording ends when the command exits.

Keystrokes are not recorded unless --record-input is set.

With --script FILE the session is run by a script (see docs/scripting.md) instead of by you. --list prints what the script would do and runs nothing. -o, --cols and --rows given on the command line win over the script's output and size.

Usage:
  shellshot record [-o file] [-c command] [--cols N] [--rows N] [--record-input] [--coalesce DURATION] [--codec none|flate|zstd] [--ignore-exit-status] [-- command [args...]]
       shellshot record --script FILE [--list] [--watch] [-o file] [--cols N] [--rows N] [--record-input] [flags]

Flags:
      --coalesce duration                 merge output events closer together than this (0 keeps every read separate)
      --codec string                      block compression: none, flate or zstd (default "zstd")
      --cols int                          terminal width in cells
  -c, --command string                    shell command string to run with $SHELL -c
  -h, --help[=true|false]                 help for record
      --ignore-exit-status[=true|false]   exit 0 even if the command exits non-zero
      --list[=true|false]                 with --script: print the plan and its estimated duration, run nothing
  -o, --output string                     recording file (default shellshot-YYYYMMDD-HHMMSS.shot)
      --record-input[=true|false]         also record the keystrokes sent to the command
      --rows int                          terminal height in cells
      --script FILE                       run the script FILE and record it instead of an interactive shell
      --watch[=true|false]                with --script: show the terminal output on stdout while the script runs
```

### replay

```text
Play a recording to stdout with its original timing

Usage:
  shellshot replay FILE [--speed f] [--idle-limit d] [--keep-leading-blank] [--show-hidden] [--no-hints] [--fps n] [--clear] [--no-crop] [-q] [--color auto|always|never] [flags]

Flags:
      --clear[=true|false]                clear the screen before each frame (default: only when stdout is a terminal)
      --color string                      colour output: auto (terminal and NO_COLOR unset), always or never (default "auto")
      --fps int                           frame sampling rate in frames per second (default 60)
  -h, --help[=true|false]                 help for replay
      --idle-limit duration               longest pause between frames, before --speed (0 for no limit); when given, replaces the idle limit of every scene (default 2s)
      --keep-leading-blank[=true|false]   keep a blank screen at the start of the animation
      --no-crop[=true|false]              do not crop frames larger than the terminal (they scroll and wrap on every redraw)
      --no-hints[=true|false]             ignore the speed, idle and hold hints stored in the recording's scenes (hidden spans are still cut)
  -q, --quiet[=true|false]                do not print the summary shown on stderr after a replay that draws in place
      --show-hidden[=true|false]          play hidden spans like the rest of the recording instead of cutting them
      --speed float                       playback speed multiplier (2 plays twice as fast); when given, replaces the speed of every scene (default 1)
```

### edit

Interactive terminal editor for `.shot` recordings. Trim In/Out bounds non-destructively,
hide/unhide/split/rename spans, add or delete named scenes, inspect the output activity graph and
`KindMark` (`◆`) ruler markers, and preview frames with Kitty graphics (automatic ANSI text
fallback, or opt in to `--graphics halfblock`). In standard layout, side panels show `Details`
(source size, recorded date, file size, kept duration, counts) and `Settings` (speed, loop, show
hidden). The selected span card uses a highlighted background and `▌` bar independently of the
white `▼` playhead indicator; press `v` to toggle showing hidden spans.

```sh
shellshot edit demo.shot
shellshot edit demo.shot -o trimmed.shot
```

Essential controls:

| Key | Action |
|---|---|
| `Space` | Play / pause |
| `,` / `.` | Step 1 frame |
| `←` / `→` (`Shift+←` / `Shift+→`) | Scrub 250ms (1s) |
| `Home` / `End` (`Shift+Home` / `Shift+End`) | Jump to trim bounds (absolute start / end) |
| `p` / `n` | Jump to previous / next boundary |
| `↑` / `↓` (or `k` / `j`) | Select previous / next span (skips hidden spans when `Hidden` is `OFF`; toggle `v` to include them) |
| `Shift+↑` / `Shift+↓` | Jump to selected span's exact `Start` / `End` |
| `+` / `-` / `0` | Zoom timeline (`<` / `>` pan) |
| `m` | Toggle selection mark at playhead (scrub to extend) |
| `Shift+Click` | Select from playhead to clicked position (`Drag ruler / ▼` scrubs, `Drag track` selects) |
| `[` / `]` | Set trim In / Out at playhead |
| `{` / `}` | Clear trim In / Out |
| `h` / `u` | Hide / unhide active span |
| `x` | Split span at playhead |
| `r` | Rename selected span |
| `a` | Add named scene from active selection |
| `d` / `Delete` | Delete selected scene |
| `Ctrl+S` | Save atomically |
| `Ctrl+Z` / `Ctrl+Y` | Undo / redo |
| Double-click preview | Open recording info overlay |
| `?` | Toggle keyboard shortcuts help |

Trim In/Out is stored in dedicated `shellshot.trim_in_ns` / `shellshot.trim_out_ns` metadata
(separate from hidden spans, and honoured by `info`, `replay`, and `export`). Touching hidden
spans sharing the same parent merge on load (while `x` split halves remain distinct). Non-`SPAN`
events, unrelated metadata, theme chunks, and preset zstd `DICT` chunks are preserved on save.

```text
Open a .shot recording in the interactive terminal editor. Edits are
non-destructive: non-SPAN events and unrelated metadata are copied
verbatim on atomic save (Ctrl+S). By default, saving overwrites the
input file in place; pass -o to write elsewhere.

Usage:
  shellshot edit <file.shot> [flags]

Flags:
      --fps int             preview and playback frame rate (default 30)
      --graphics string     preview graphics mode (auto|kitty|halfblock|text) (default "auto")
  -h, --help[=true|false]   help for edit
  -o, --output string       output .shot path (default: overwrite input atomically)
      --theme string        built-in theme name (dark, light) or a theme JSON file (default: dark)
```

### export

```text
Render a recording as an animated PNG

Usage:
  shellshot export FILE [-o OUT.png] [flags]

Flags:
      --adjust-cell-height string         change the cell height after --scale, in pixels or percent; text stays vertically centred, like Ghostty's adjust-cell-height; the result must be 1 px to 10x the font cell (default "0")
      --adjust-cell-width string          change the cell width after --scale, in pixels (-1, 2) or percent (-7%), like Ghostty's adjust-cell-width; the result must be 1 px to 10x the font cell (default "0")
      --cursor string                     cursor shape: block, bar, underline or none (default "block")
      --emoji-font file                   COLR v0 or CBDT/CBLC colour emoji font file, tried before the --emoji-set fonts for every emoji (png, gif, webp, and svg with --svg-emoji image)
      --emoji-set string                  colour emoji artwork (png, gif, webp, and svg with --svg-emoji image): apple or noto. apple draws Apple Color Emoji, whose artwork belongs to Apple Inc. and is not open source, and takes the few emoji it lacks from Noto. noto draws Noto Color Emoji only (SIL OFL 1.1): the licence-clean choice for exports you share (default "apple")
      --fallback-font file                TTF/OTF/TTC file for glyphs the built-in fonts lack (repeatable; tried in order, after the built-in fonts)
      --font-size float                   font size in pixels, before --scale (12 matches Ghostty font-size = 12 on a 2x display with --scale 2) (default 15)
      --format string                     output format: png, gif, svg, webp (default: from the extension of -o, else png)
      --fps int                           frame sampling rate in frames per second (default 60)
      --frame string                      write one frame as a still instead of the animation (svg only): first, last, or a time on the output clock such as 1.5s
      --gif-colors int                    gif: largest number of picture colours in the palette (2 to 255; one more entry is transparent) (default 255)
      --gif-dither[=true|false]           gif: dither when the animation has more colours than the palette (adds noise, so files grow)
  -h, --help[=true|false]                 help for export
      --hold duration                     how long the final frame stays on screen; when given, scene holds are ignored (without it a scene hold is added to this one where a scene ends) (default 2s)
      --idle-limit duration               longest pause between frames, before --speed (0 for no limit); when given, replaces the idle limit of every scene (default 2s)
      --keep-leading-blank[=true|false]   keep a blank screen at the start of the animation
      --loops int                         number of times the animation plays (0 for forever)
      --min-delay duration                shortest frame delay; shorter frames are merged into the previous one (0 to keep all) (default 20ms)
      --no-hints[=true|false]             ignore the speed, idle and hold hints stored in the recording's scenes (hidden spans are still cut)
  -o, --output string                     output file, written as-is (default: FILE with the extension of the format, .png for png)
      --padding int                       border around the screen in pixels (at least 1), before --scale (default 8)
      --poster string                     png only: the frame viewers without animation support show (Preview, Quick Look, chat previews): first, last, none or a time such as 12s on the output clock. A poster other than the first frame adds one full frame to the file (default "last")
      --scale int                         integer scale factor for font size and padding (default 1)
      --show-hidden[=true|false]          render hidden spans like the rest of the recording instead of cutting them
      --speed float                       playback speed multiplier (2 plays twice as fast); when given, replaces the speed of every scene (default 1)
      --svg-emoji string                  how svg draws emoji: text (small, drawn by the viewer's emoji font, so the artwork varies; --emoji-set and --emoji-font are ignored) or image (embedded PNG images from the --emoji-set and --emoji-font fonts, the same everywhere but larger) (default "text")
      --svg-text string                   how svg draws text: text (small, selectable, drawn in the viewer's monospace font) or paths (glyph outlines of the built-in fonts, exact but larger) (default "text")
      --system-fonts[=true|false]         also use installed CJK and symbol fonts (macOS and Linux font folders); the output then depends on this machine's fonts
      --theme string                      built-in theme name (dark, light) or a theme JSON file (default: dark)
```

## 📜 Scripting [⭡](#shellshot)

A script lets shellshot type into a shell for you, so a recording does not depend on your typing.
A `.script` file lists settings first, then steps. Steps run in order and can be grouped into
scenes. A hidden block is recorded, but export can drop it. A script has no conditions, loops or
variables. Shellshot checks the whole file before it starts anything.

This script records a small Go program being written in `vim`, built and run. It needs Go and `vim`
on your machine. Save it as `hello.script`:

```text
# hello.script
size 80x24
typing 40ms
timeout 10s

hidden setup {
  run mkdir -p /tmp/hello
  run cd /tmp/hello
  run clear
}

scene edit {
  run vim main.go
  press i
  type lines {
    package main

    import "fmt"

    func main() {
    fmt.Println("Hello, Shellshot")
    }
  }
  press esc
  type ":wq\n"
}

scene build {
  hidden {
    run go mod init hello
  }
  run go build -o hello
  run ./hello
}
```

Run it. The script leaves its files in `/tmp/hello`.

```sh
./shellshot record --script hello.script --output hello.shot
```

Add `--list` to check a script and see its plan without running it. Add `--watch` to see the
terminal while it runs.

### Where settings go

- Process settings (`size`, `shell`, `env`, `cwd`, `seed`, `output`) go before the first step.
- Behaviour settings (`typing`, `jitter`, `timeout`, `settle`, `linger`) go anywhere. Inside a
  block, one applies until the closing `}` and then reverts.
- Export hints (`speed`, `idle`, `hold`) go before the first step, or inside a scene.

### Commands

| Command | What it does |
|---|---|
| `run TEXT` | Types the text, presses Enter, then waits for the screen to go quiet. |
| `type TEXT` | Types the text without pressing Enter. |
| `press KEY...` | Presses keys, such as `enter`, `esc` or `ctrl+c`. Add `x3` after a key to repeat it. |
| `wait PATTERN [TIMEOUT]` | Waits until the screen shows a quoted text or matches a `/regex/`. With `0s` it checks once and fails at once if there is no match. |
| `wait idle [DURATION]` | Waits until the screen has had no output for the duration. |
| `wait done [TIMEOUT]` | Waits until the command running in the shell has finished and the prompt is back. |
| `sleep DURATION` | Pauses. |
| `mark LABEL` | Adds a named marker to the recording. |

A duration needs a unit: `500ms`, `2s` or `1m`.

### Options

| Option | Default | What it does |
|---|---|---|
| `size` | your terminal's size, else `80x24` | Sets the terminal size, as `COLSxROWS`. |
| `shell` | `$SHELL`, else `/bin/sh` | Sets the program to start, with optional arguments. |
| `env` | inherited | Sets a variable, as `KEY=VALUE`. Repeat the line for more. |
| `cwd` | the current folder | Sets the folder to start in. |
| `seed` | `1` | Seeds the random variation of `jitter`, so a run can be repeated. |
| `output` | `shellshot-YYYYMMDD-HHMMSS.shot` | Sets the recording file. `--output` on the command line wins. |
| `typing` | `50ms` | Sets the delay between typed characters. |
| `jitter` | `0%` | Varies `typing` by up to this much, from `0%` to `100%`. |
| `timeout` | `15s` | Sets how long `wait` and `run` wait before they fail. |
| `settle` | `200ms` | Sets how long the screen must stay quiet after `run`. `off` turns it off. |
| `linger` | `0s` | Pauses after every step, so a viewer can read. |
| `speed` | the export's speed | Sets the export's playback speed, such as `8x`, for a span. |
| `idle` | none | Caps each pause in the export, for a span. |
| `hold` | none | Adds time on the last screen of a span in the export. |

### Blocks

A block groups steps. It holds at least one step. Names use letters, digits, `_` and `-`, and each
name can be used once.

A `scene` gives a group of steps a name. `./shellshot info` lists the scenes, and export hints can
apply to one scene.

```text
scene greet {
  run echo hello
  run echo goodbye
}
```

A `hidden` block runs and is recorded, but export cuts it out. The name is optional.

```text
hidden {
  run clear
}

hidden setup {
  run mkdir -p /tmp/demo
  run cd /tmp/demo
}
```

A hidden block can sit inside a scene. This is the only nesting allowed.

```text
scene build {
  hidden {
    run go mod init demo
  }
  run go build
}
```

A behaviour setting inside a block applies until the closing `}`, then goes back to its old value.
Here `typing` is slow in `slow` and back to `40ms` in `normal`.

```text
typing 40ms

scene slow {
  typing 120ms
  run echo typed slowly
}

scene normal {
  run echo typed at 40ms again
}
```

A text block types many lines as one step. With `lines`, each line is typed with Enter after it.

```text
run lines {
  echo one
  echo two
}
```

With `paragraphs`, the lines of a paragraph join into one line, and a blank line starts a new
paragraph.

```text
type paragraphs {
  This is one sentence
  on two lines.

  This is a second paragraph.
}
```

At the end of every script, shellshot exits the shell for you, without recording the exit.

## 📚 Documentation [⭡](#shellshot)

- [Export reference](docs/export.md): every export option, including formats, fonts, sizes and
  themes.
- [Script reference](docs/scripting.md): the full `.script` language.
- [Recording format](docs/format.md): how a `.shot` file is laid out.
- [Examples](contrib/examples/README.md): demo programs and scripts to record and try.
- [Development](docs/development.md): building from source, tests, releases and containers.
- [Architecture](docs/ARCHITECTURE.md): how the code is organised.

## 🧱 Built with [⭡](#shellshot)

| Component | Used for | Licence |
|---|---|---|
| [charm.land/cvt](https://pkg.go.dev/charm.land/cvt) | The terminal engine. Pure Go, no cgo. | Apache-2.0 |
| [charmbracelet/ultraviolet](https://github.com/charmbracelet/ultraviolet), [charmbracelet/x/ansi](https://github.com/charmbracelet/x) | Read the screen cells from cvt and handle escape sequences. | MIT |
| JetBrains Mono | The text font. | SIL OFL 1.1 |
| Symbols Nerd Font Mono | Icon and symbol glyphs. | MIT |
| Noto Sans Mono CJK SC (subset) | Chinese, Japanese and Korean characters. | SIL OFL 1.1 |
| Apple Color Emoji (compact derivative) | The default colour emoji. | Apple Inc., not open source |
| Noto Color Emoji | The other colour emoji set, and a fallback for the Apple set. | SIL OFL 1.1 |
| [nativewebp](https://github.com/HugoSmits86/nativewebp) | Writes lossless WebP. | MIT |
| [klauspost/compress](https://github.com/klauspost/compress) | The zstd compression in `.shot` files. | BSD-3-Clause |

The Apple emoji artwork belongs to Apple Inc. The MIT licence does not cover it. Use
`--emoji-set noto` to avoid it. See [NOTICE](NOTICE) for details.

The PNG and GIF encoders use Go's standard library. The animated PNG and SVG writers are part of
this project. [NOTICE](NOTICE) lists every Go module and every licence.
