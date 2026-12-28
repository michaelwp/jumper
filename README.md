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

You need Go 1.25.5 or later and macOS or Linux.

```sh
git clone https://github.com/michaelwp/jumper.git && cd jumper
go install .     # puts jumper in $(go env GOPATH)/bin, which must be on your PATH
ant auth login   # or set ANTHROPIC_API_KEY, ant CLI: https://platform.claude.com/docs/en/cli-sdks-libraries/cli/quickstart
```

To build it in this folder instead, run `go build -o jumper .` and start it with `./jumper`.

## Use

Run it from the project you want to work on:

```sh
jumper                          # interactive
jumper -p "explain this repo"   # one prompt, then exit
jumper < task.txt               # piped input is the prompt (ignored with -p)
jumper -continue                # resume the latest session in this directory
jumper -resume <id>             # resume a session by id, in its own directory
```

| Flag | Default | Meaning |
| --- | --- | --- |
| `-model` | `claude-opus-5-6` | Model id. A resumed session keeps its own unless you set this |
| `-effort` | `medium` | `low`, `medium`, `high`, `xhigh` or `max` |
| `-max-steps` | 100 | Model requests allowed for each message |
| `-max-tokens` | 128000 | Output limit for each response |
| `-yes` | off | Run every tool without asking |

In a session:

| Input | Effect |
| --- | --- |
| `/new` | Start a new conversation |
| `/usage` | Show tokens used since launch |
| `/welcome` | Show the welcome screen again |
| `/help` | List the commands |
| `/exit` | Quit. The session is already saved |
| Ctrl-C | Stop the current turn. At the prompt: clear the message, or quit if it is empty |
| Up, Down | Go through earlier messages |
| Alt-Enter | Start a new line in the message |
| Ctrl-L | Draw the screen again |

The whole session is drawn inside a frame, with your message at the bottom. You can type while Claude works: Enter puts the message in line for the next turn. Before a change is made it is shown with removed lines in red and new lines in green.

Answers go to standard output; tool activity and questions go to standard error, so `jumper -p "..." > answer.txt` saves only what Claude says.

An interactive start shows a short welcome screen, with a flea that hops along the name. While Claude thinks or a tool runs, a smaller flea shows what is happening and for how long.

The frame is for interactive use. `-p` and pipes give plain text, and so do terminals smaller than 40 by 14 or with `NO_COLOR` set.

If the directory has an `AGENTS.md` (or else a `CLAUDE.md`), it is added to the system prompt when a session starts.

Sessions are saved in `~/.jumper/sessions`, readable only by you. They hold the full conversation, including the content of files that Claude read. Delete a file there to delete that session.

## Permissions

| Tool | Asks first? |
| --- | --- |
| `read_file`, `glob`, `grep` | Only outside the working directory |
| `write_file`, `edit_file` | Yes. "Always" covers the working directory for this run |
| `bash` | Yes. "Always" covers that exact command for this run |

When input does not come from a terminal, as in a pipe or a CI job, there is nobody to ask, so those calls are denied. `-p` in a terminal still asks. `-yes` allows everything.

**This is not a sandbox.** An approved command can do whatever you can. Use `-yes` only in a container or VM. Files that Claude reads, including any secrets in the working directory, are sent to the API.

`ANTHROPIC_API_KEY` and `ANTHROPIC_AUTH_TOKEN` are removed from the environment of commands.

## Layout

| Path | What it does |
| --- | --- |
| `main.go` | Entry point |
| `internal/cli` | Flags, startup, the interactive prompt, welcome screen, progress animation, approval questions, system prompt |
| `internal/agent` | The loop between Claude and the tools |
| `internal/tools` | One file per tool, plus the path checks and output limits they share |
| `internal/session` | Saved conversations |
| `internal/term` | Terminal helpers, such as making control characters visible |

In `internal/cli`, `console.go` chooses between the two ways to talk to the user: `box.go` draws the frame, with `keys.go`, `editor.go` and `wrap.go` for typing and line breaks, and `plain.go` only writes lines.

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

## License

[MIT](LICENSE)
