# Orca

Orca is a small to-do list that sits between a markdown vault (Obsidian) and Claude Code. Tasks come from the vault. Any task can be started as a headless Claude Code run, and you approve that run's tool use from Orca.

The repo has two parts:

- `orcad/`: the backend daemon, written in Go. It is built and tested.
- `ui/windows/`: the Windows UI, written in WPF (see [Windows UI](#windows-ui)). The macOS UI (SwiftUI) is not built yet. Without a UI you can still talk to the daemon over its IPC pipe (see [Talk to the daemon](#talk-to-the-daemon)).

Design: [docs/superpowers/specs/2026-11-25-orca-design.md](docs/superpowers/specs/2026-11-25-orca-design.md). IPC contract: [docs/protocol.md](docs/protocol.md).

## Requirements

- Windows 11 (macOS builds and runs the daemon, but `task.open` is Windows only).
- Go 1.27.4 or later, to build.
- [Claude Code](https://claude.com/claude-code) CLI on `PATH`, logged in with your subscription. Orca does not use an API key.
- Git, if the vault is a git repo and you want orcad to sync its `Tasks.md` edits.
- Prompts and tasks pulled out of session logs come from the same Claude Code CLI on Haiku. Ollama support is disabled for now.
- Windows Terminal (`wt.exe`), to open a running or finished session in a terminal.

## Build

```powershell
cd orcad
go build -o bin/orcad.exe ./cmd/orcad
```

`bin/` is git-ignored. For macOS:

```bash
cd orcad
GOOS=darwin GOARCH=arm64 go build -o bin/orcad ./cmd/orcad
```

Run the tests:

```powershell
cd orcad
go test ./...
```

## Windows UI

Requires the [.NET 8 Desktop Runtime](https://dotnet.microsoft.com/download/dotnet/8.0) (and the .NET 8 SDK to build).

Build both orcad and the UI into `ui/windows/dist`:

```powershell
powershell -ExecutionPolicy Bypass -File ui\windows\publish.ps1
```

Run `ui\windows\dist\Orca.App.exe`. It starts orcad if it is not running.

Click the orca to open the panel. Right-click it for Settings or Quit. Drag it to move it.

Quitting the UI leaves orcad and its runs going.

## Configure

The first run writes `settings.json` with defaults, in the Orca config folder:

- Windows: `%AppData%\Orca\settings.json`
- macOS: `~/Library/Application Support/Orca/settings.json`

Edit it with the daemon stopped. Fields:

| Field | Default | Meaning |
|---|---|---|
| `vault_path` | `C:\Users\andre\GitHub\Odin` | Root of the markdown vault |
| `projects_dir` | `10_Projects` | Folder in the vault with one subfolder per project |
| `sessions_dir` | `20_Memory/Sessions` | Folder in the vault with `YYYY-MM-DD-log.md` session logs |
| `repos_root` | `C:\Users\andre\GitHub` | A project named `X` runs in `<repos_root>\X` if that folder exists |
| `project_folders` | `{}` | Project name to working folder, for projects outside `repos_root` |
| `ollama_url` | `http://100.93.71.27:11434` | Ollama server |
| `ollama_model` | `gemma4:e4b` | Ollama model |
| `llm_backend` | `claude` | Ignored for now: orcad always uses Claude (Claude Code subscription, Haiku, no tools). Ollama is disabled. |
| `default_mode` | `ask` | `ask`: edits, commands and web access need your approval. `auto`: `acceptEdits` plus `auto_allowed_tools`; anything else still asks |
| `skip_mode_picker` | `false` | Tells the UI to use `default_mode` without asking |
| `auto_allowed_tools` | `["Read","Grep","Glob"]` | Tools allowed without a prompt in `auto` mode |
| `git_sync` | `true` | Commit, pull and push orcad's own `Tasks.md` edits |
| `claude_path` | `claude` | Claude Code executable |

To use a different config folder (for example, a test setup), set `ORCA_CONFIG_DIR` before you start orcad.

The config folder also holds files orcad writes itself: `mcp.json` (the permission tool for Claude Code), `state.json` (how far each session log was scanned) and `sessions/<task-id>.jsonl` (session output).

## Vault layout

Each project has a `Tasks.md` in its folder, for example `10_Projects/Orca/Tasks.md`:

```markdown
# Orca

## Inbox

## Active
- [ ] Add dark mode

## Backlog
- [ ] Write the macOS UI
```

- Only `- [ ]` and `- [x]` lines under `## Inbox`, `## Active` or `## Backlog` are tasks. orcad leaves every other line alone.
- orcad adds an ID comment to each task, such as `<!-- orca:id=99fb1739 -->`. Do not remove it.
- New tasks found in session logs go under `## Inbox` in the project's `Tasks.md`. A session log names the project with a `## ` heading, such as `## Orca: UI work` or `## Project: Tyr`. Tasks for an unknown project go to `10_Projects/_Inbox/Tasks.md`.
- On its first run orcad only marks how far each existing log goes. It scans only text written after that.

## Run

```powershell
.\orcad\bin\orcad.exe serve
```

`serve` is also the default when you give no command. Stop it with Ctrl+C. Only one daemon runs per user; a second one fails with `listen (is orcad already running?)`.

Stop orcad before you rename or move the vault, `10_Projects` or a project folder. On Windows its file watches keep those folders open.

Other commands, used by orcad itself:

- `orcad mcp-permission`: the MCP server that Claude Code calls for each permission prompt. orcad writes it into `mcp.json`; you do not run it.
- `orcad tail <task-id>`: prints a session's live output. `task.open` opens it in Windows Terminal.

## Talk to the daemon

orcad listens on a named pipe that only your user can open: `\\.\pipe\orcad-<DOMAIN>_<user>` (for example `orcad-DESKTOP-1_andre`). On macOS it is a Unix socket at `~/Library/Application Support/Orca/orcad.sock`. No TCP port is opened.

Each message is one JSON object per line. This PowerShell snippet lists the tasks:

```powershell
$pipe = New-Object System.IO.Pipes.NamedPipeClientStream(".", "orcad-$($env:USERDOMAIN)_$($env:USERNAME)", [System.IO.Pipes.PipeDirection]::InOut)
$pipe.Connect(3000)
$w = New-Object System.IO.StreamWriter($pipe); $w.AutoFlush = $true
$r = New-Object System.IO.StreamReader($pipe)
$w.WriteLine('{"id":1,"op":"tasks.list"}')
$r.ReadLine()
$pipe.Dispose()
```

To run a task, send `task.prompt` to get a prompt from Claude Haiku, then `task.start` with that prompt and a mode. In `ask` mode, each tool use arrives as a `permission.requested` event; reply with `permission.answer`. Every op and event is in [docs/protocol.md](docs/protocol.md).

## Troubleshooting

- `needs folder` from `task.start`: the project has no folder under `repos_root` and no entry in `project_folders`. Send `project.setFolder`, then start again.
- `sync.status` with `ok:false`: vault sync stopped, for example because a file you changed locally was also changed upstream. Commit or discard that change, then send `sync.resume`.
- `task.prompt` takes a few seconds (one Haiku call). orcad waits up to 180 seconds.
- Headless sessions load your global `~/.claude/CLAUDE.md`, so any rules there also apply to the runs Orca starts.
