<img src="assets/flea.svg" alt="The jumper logo: a jumping flea" width="96">

# jumper

A small coding agent for the terminal, written in Go. It sends your message to Claude, runs the tools Claude asks for, and repeats until the work is done.

```
                                       ▟██▙•
                                       ╱╲╱╲
     ██  ██ ██  ██   ██  ████   █████  ████
     ██  ██ ██  ███ ███  ██ ██  ██     ██ ██
     ██  ██ ██  ███████  ████   ████   ████
  ██ ██  ██ ██  ██ █ ██  ██     ██     ██ ██
   ███    ███   ██   ██  ██     █████  ██ ██
```

## Install

On macOS or Linux, with [Homebrew](https://brew.sh):

```sh
brew install michaelwp/tap/jumper
```

Then sign in to the Claude API, once:

```sh
ant auth login   # or set ANTHROPIC_API_KEY, ant CLI: https://platform.claude.com/docs/en/cli-sdks-libraries/cli/quickstart
```

Later:

```sh
jumper -version         # which version is this?
brew upgrade jumper     # get the newest one
brew uninstall jumper   # remove it; your settings and sessions stay in ~/.jumper
```

### From source

This needs Go 1.25.5 or later. Go downloads the newer version that jumper is built with if you do not have it.

```sh
git clone https://github.com/michaelwp/jumper.git && cd jumper
go install .   # puts jumper in $(go env GOPATH)/bin, which must be on your PATH
```

To build it in this folder instead, run `go build -o jumper .` and start it with `./jumper`. If you also have the Homebrew version, `which -a jumper` shows which one runs first.

## Use

Run it from the project you want to work on:

```sh
jumper                          # interactive
jumper -p "explain this repo"   # one prompt, then exit
jumper < task.txt               # piped input is the prompt (ignored with -p)
jumper -continue                # resume the latest session here without asking
jumper -resume <id>             # resume a session by id, in its own directory
```

| Flag | Default | Meaning |
| --- | --- | --- |
| `-confirm` | `ask` | When to ask first. See [Permissions](#permissions) |
| `-yes` | off | The same as `-confirm never` |
| `-model` | `claude-opus-5-6` | Model id. A resumed session keeps its own unless you set this |
| `-effort` | `medium` | `low`, `medium`, `high`, `xhigh` or `max` |
| `-max-steps` | 100 | Model requests allowed for each message |
| `-max-tokens` | 128000 | Output limit for each response |
| `-version` | | Print the version and exit |

Flags are for one run. To change a setting for good, use `/set` in a session:

```
/set                  show the settings
/set confirm edits    change one, now and for the next runs
/set confirm default  go back to the default
```

The settings are `confirm`, `model`, `effort`, `max-steps` and `max-tokens`. They are saved in `~/.jumper/settings.json`. A flag goes before a saved setting.

In a session:

| Input | Effect |
| --- | --- |
| `/new` | Start a new conversation |
| `/set` | Show, change and save settings |
| `/allowed` | Show what you always allow in this directory. `/allowed remove 1` or `/allowed remove all` takes it back |
| `/usage` | Show tokens used since launch |
| `/welcome` | Show the welcome screen again |
| `/help` | List the commands |
| `/exit` | Quit. The session is already saved |
| Ctrl-C | Stop the current turn. At the prompt: clear the message, or quit if it is empty |
| Up, Down | Go through earlier messages |
| Alt-Enter | Start a new line in the message |
| Ctrl-L | Draw the screen again |

The whole session is drawn inside a frame, with your message at the bottom. You can type while Claude works: Enter puts the message in line for the next turn. Each kind of text has its own color, taken from your terminal's theme:

| Color | Text |
| --- | --- |
| Bold cyan | Your messages |
| Plain | Claude's answers, with headings in bold |
| Light blue | Code: commands, code in answers and unchanged lines around a change |
| Green, red | New code, removed code |
| Cyan | Reading and searching files |
| Magenta | Changing files |
| Yellow | The `$` before a command |
| Black on yellow | Questions |
| Red | Errors |
| Dim | Progress and messages from jumper itself |

Longer code is indented, with an empty line above and below.

Answers go to standard output; tool activity and questions go to standard error, so `jumper -p "..." > answer.txt` saves only what Claude says.

An interactive start shows a short welcome screen, with a flea that hops along the name. While Claude thinks or a tool runs, a smaller flea shows what is happening and for how long.

The frame is for interactive use. `-p` and pipes give plain text, and so do terminals smaller than 40 by 14 or with `NO_COLOR` set.

If the directory has an `AGENTS.md` (or else a `CLAUDE.md`), it is added to the system prompt when a session starts.

When you start jumper in a directory where you used it before, it asks whether to continue the last session or start a new one. If you continue, it shows where you stopped. `-p` and piped input always start a new session, unless you add `-continue`.

Sessions are saved in `~/.jumper/sessions`, readable only by you. They hold the full conversation, including the content of files that Claude read. Delete a file there to delete that session.

## Permissions

| Tool | Asks first? |
| --- | --- |
| `read_file`, `glob`, `grep` | Only outside the working directory |
| `write_file`, `edit_file` | Yes, unless `confirm` is `edits`. "Always" covers the working directory |
| `bash` | Yes. "Always" covers that exact command in this directory |

To answer a question, choose from the list with Up and Down, or type `y`, `n` or `a` (or the whole word), and press Enter. If you are typing a message when a question appears, the keys go to your message until you pause for a moment.

When input does not come from a terminal, as in a pipe or a CI job, there is nobody to ask, so those calls are denied. `-p` in a terminal still asks.

"Yes" counts once. "Always" is saved in `~/.jumper/allowed.json` for the directory you are in, so the same question does not come back, also not in later runs, pipes or CI jobs there. It covers the text of a command, not what the command runs: if you always allow `make test`, it is still allowed after the Makefile changes.

The `confirm` setting changes when jumper asks:

| Value | Effect |
| --- | --- |
| `ask` | As in the table above. This is the default |
| `edits` | Files in the working directory are changed without a question. Commands still ask |
| `never` | Nothing asks, also in pipes and CI jobs |

With `edits`, and after "always", changes inside a `.git` folder or to jumper's own files still ask each time, because they can run programs later or change these rules. Settings are never read from the project you work on.

**This is not a sandbox.** An approved command can do whatever you can. Use `never` only in a container or VM. Files that Claude reads, including any secrets in the working directory, are sent to the API.

`ANTHROPIC_API_KEY` and `ANTHROPIC_AUTH_TOKEN` are removed from the environment of commands.

## Layout

| Path | What it does |
| --- | --- |
| `main.go` | Entry point |
| `internal/cli` | Flags, startup, the interactive prompt, welcome screen, progress animation, approval questions, system prompt |
| `internal/agent` | The loop between Claude and the tools |
| `internal/tools` | One file per tool, plus the path checks and output limits they share |
| `internal/session` | Saved conversations |
| `internal/settings` | Saved settings |
| `internal/term` | Terminal helpers, such as making control characters visible |

In `internal/cli`, `console.go` chooses between the two ways to talk to the user: `box.go` draws the frame, with `keys.go`, `editor.go` and `wrap.go` for typing and line breaks, and `colors.go` has all the colors; `plain.go` only writes lines.

In `internal/agent`, `agent.go` has the loop and stop reasons, `request.go` builds and streams one API request, `toolcalls.go` approves and runs tools, and `history.go` keeps the messages.

To add a tool, write a function that returns a `Tool` in its own file in `internal/tools`, and list it in `All` in `tools.go`. To add an in-session command, edit `command` and `help` in `internal/cli/repl.go`.

Things to keep when changing the loop:

- **History is append-only.** The API ties thinking blocks to everything before them, so messages are stored and resent byte for byte. Removing messages from the end is fine.
- **Every tool call gets a result** in the next message, also when it was denied, interrupted or invalid.
- **Tool input is untrusted.** It is streamed without validation by the API, so each `Plan` checks it before anything runs.

Two beta API features are on: a refused request is retried on another model (`Fallbacks`), and old context is summarized on the server when the conversation gets long (`ContextManagement`).

Claude Opus 5.6, the default model, requires 30-day data retention.

## Develop

```sh
make hooks   # once after cloning: check every commit
make check   # lint and test
make fmt     # format the code
make cover   # test coverage for each package
```

Linting needs [golangci-lint](https://golangci-lint.run) version 2 (`brew install golangci-lint`); its settings are in `.golangci.yml`.

The commit hook, `.githooks/pre-commit`, lints and tests the staged files and stops the commit if either fails. It skips commits that change no Go code, lint settings or hooks. `git commit --no-verify` goes around it.

The tests sit next to the code they cover. They use a fake API server and temporary folders, so they cost nothing and leave your sessions alone.

### Release

[Releases](https://github.com/michaelwp/jumper/releases) are git tags. Homebrew builds them from source with the formula in [michaelwp/homebrew-tap](https://github.com/michaelwp/homebrew-tap).

1. Run `make check` and [`govulncheck ./...`](https://go.dev/doc/security/vuln/). Fix what they find, then push `main`.
2. Tag and publish, with the new version in place of `0.2.0`:

   ```sh
   git tag -a v0.2.0 -m "jumper 0.2.0" && git push origin v0.2.0
   gh release create v0.2.0 --verify-tag --generate-notes
   ```

3. Get the checksum of the source:

   ```sh
   curl -fsSL https://github.com/michaelwp/jumper/archive/refs/tags/v0.2.0.tar.gz | shasum -a 256
   ```

4. In the tap, put the new version in `url` and the checksum in `sha256` of `Formula/jumper.rb`, and push.
5. Check it with `brew update && brew upgrade jumper && brew test jumper`.

## License

[MIT](LICENSE)
