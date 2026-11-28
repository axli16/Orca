# orcad IPC protocol

The contract between the orcad daemon and its clients (the native UI, `orcad tail`, `orcad mcp-permission`).

## Transport

- Windows: named pipe `\\.\pipe\orcad-<user>`. `<user>` is the account name from Go `os/user` with every character outside `[A-Za-z0-9._-]` replaced by `_` (a domain account `PC\andre` becomes `PC_andre`). The pipe ACL grants access to the current user only.
- macOS/Unix: Unix socket `<UserConfigDir>/Orca/orcad.sock`, mode 0600 (macOS: `~/Library/Application Support/Orca/orcad.sock`).
- No TCP port. Only one daemon per user: a second daemon fails to listen.

## Framing

One JSON object per line, UTF-8, terminated by `\n`. Maximum line length is 1 MiB. A longer line is discarded and answered with an error reply (`id` null); the connection stays open.

Three message shapes:

- Request (client to daemon): `{"id":1,"op":"tasks.list","args":{}}`. `id` is any JSON value chosen by the client (number or string); `args` is optional.
- Reply (daemon to client): `{"id":1,"ok":true,"result":...}` or `{"id":1,"ok":false,"error":"message"}`. The reply carries the request `id`. `result` is omitted when an op returns null.
- Event (daemon to client, unsolicited): `{"event":"tasks.changed","data":...}`. Events have no `id`.

Requests on one connection run concurrently, so replies can arrive out of order; match them by `id`. A blocking op (`permission.request`) does not delay other requests.

## Errors

- Handler failure (including an unknown op): `{"id":1,"ok":false,"error":"..."}`.
- Unparseable line or missing `op`: `{"id":<id or null>,"ok":false,"error":"malformed request"}`.
- Line over 1 MiB: `{"id":null,"ok":false,"error":"line too long"}`.
- The connection is never closed because of a bad request.

Error strings a UI may want to recognize:

| Op | Error | Meaning |
|---|---|---|
| `task.start` | `needs folder` | the project has no folder; see `project.needsFolder` |
| `task.start` | `task <id> already Queued` / `already Running` / `already NeedsYou` | the task already has a live session |
| `task.open` | `no session` | the task never ran (or its folder is unknown) |
| `task.open` | `not supported` | not on Windows |
| `task.stop` | `not running` | the task has no queued or live session |
| any `task.*` | `task not found` | no task with that `id` |

## Connect behavior

On connect, before any reply or broadcast, the daemon sends one `permission.requested` event for every permission request still pending, then, if vault syncing is stopped on an error, one `sync.status` event with `ok:false` and the last error. A UI that reconnects therefore always sees open prompts and a paused sync again. Clients should then call `tasks.list` and `settings.get` to load current state.

## Data types

Go structs without JSON tags serialize with their Go field names.

Task (inside `tasks.list`):

| Field | Type | Notes |
|---|---|---|
| `ID` | string | 8 hex chars |
| `Project` | string | |
| `Text` | string | short title; the run prompt stays hidden in Tasks.md and is not sent |
| `Section` | string | `Inbox`, `Active`, `Backlog`, `Only you` (tasks only the user can do; never started) |
| `Done` | bool | |
| `Result` | string | summary line, may be empty |
| `SessionID` | string | Claude session id, may be empty |

`tasks.list` entries are Task objects plus a `session` field: the Session object (below) or `null` when the task has no session.

Session (also the `session.updated` data):

| Field | Type | Notes |
|---|---|---|
| `TaskID` | string | |
| `Project` | string | |
| `Dir` | string | working folder |
| `SessionID` | string | Claude session id |
| `Mode` | string | `ask` or `auto` |
| `State` | string | `Queued`, `Running`, `NeedsYou`, `Finished`, `Failed` |
| `LastLine` | string | latest output line |
| `Result` | string | final result text |
| `IsError` | bool | |

Permission request (inside `permission.requested`):

| Field | Type | Notes |
|---|---|---|
| `ID` | string | use in `permission.answer` |
| `TaskID` | string | |
| `ToolName` | string | |
| `Input` | object | the tool input, raw JSON |

Settings (snake_case tags):

| Field | Type |
|---|---|
| `vault_path`, `sessions_dir`, `projects_dir`, `repos_root`, `ollama_url`, `ollama_model`, `claude_path` | string |
| `llm_backend` | string: `ollama` or `claude` (default). Ignored for now: orcad always uses Claude (Claude Code CLI on Haiku) |
| `project_folders` | object, project name to folder |
| `default_mode` | `"ask"` or `"auto"` |
| `skip_mode_picker`, `git_sync` | bool |
| `auto_allowed_tools` | array of string |

## Ops

Each op lists args and result. Unlisted results are null (the reply has no `result`).

The daemon does not send an event in reply to the UI's own `task.*` edits. They change `Tasks.md`, and the file watcher reports that with a `tasks.changed` event about 0.5 s later, as for any other edit.

### tasks.list

Args: none. Result: array of Task plus `session`.

```
{"id":1,"op":"tasks.list"}
{"id":1,"ok":true,"result":[{"ID":"a1b2c3d4","Project":"Orca","Text":"Add dark mode","Section":"Active","Done":false,"Result":"","SessionID":"","session":{"TaskID":"a1b2c3d4","Project":"Orca","Dir":"C:\\Users\\andre\\GitHub\\Orca","SessionID":"","Mode":"ask","State":"Running","LastLine":"Reading files","Result":"","IsError":false}}]}
```

### task.move

Args: `{id, section}` (`Inbox`, `Active`, `Backlog`, `Only you`).

```
{"id":2,"op":"task.move","args":{"id":"a1b2c3d4","section":"Backlog"}}
{"id":2,"ok":true}
```

### task.delete

Args: `{id}`.

```
{"id":3,"op":"task.delete","args":{"id":"a1b2c3d4"}}
{"id":3,"ok":true}
```

### task.done

Args: `{id, done}`. When marking done, the result summary is taken from the task's session.

```
{"id":4,"op":"task.done","args":{"id":"a1b2c3d4","done":true}}
{"id":4,"ok":true}
```

### task.prompt

Args: `{id}`. Result: `{prompt, mode, skip_picker}`: the generated prompt, the default mode, and whether the UI should skip the mode picker.

```
{"id":5,"op":"task.prompt","args":{"id":"a1b2c3d4"}}
{"id":5,"ok":true,"result":{"prompt":"Add dark mode to the settings page.","mode":"ask","skip_picker":false}}
```

### task.start

Args: `{id, prompt, mode}` (`mode` is `ask` or `auto`). An empty `prompt` runs the task's hidden prompt from Tasks.md (`  <!-- orca:prompt "<JSON string>" -->` under the task line), or its `Text` if it has none. Starts a session, or queues it if the project folder is busy. If the project has no folder the daemon emits `project.needsFolder` instead of starting and replies with error `needs folder`.

```
{"id":6,"op":"task.start","args":{"id":"a1b2c3d4","prompt":"Add dark mode.","mode":"auto"}}
{"id":6,"ok":true}
```

### task.open

Args: `{id, minimized}` (`minimized` optional). Queued, running or waiting session: opens Windows Terminal with the `tail` view of its output (`wt.exe -d <dir> <orcad> tail <id>`). Finished or failed session: opens `wt.exe -d <dir> <claude> --resume <session-id>`. With `minimized` true the same command runs in a classic console window (`conhost.exe`) that starts minimized and does not take focus, because Windows Terminal ignores minimize requests; the UI uses this right after a start. On macOS it fails with `not supported`.

```
{"id":7,"op":"task.open","args":{"id":"a1b2c3d4"}}
{"id":7,"ok":true}
```

### task.stop

Args: `{id}`. Queued session: the task goes back to not started and its `Tasks.md` session id is cleared; there is no `session.updated`, and the file edit raises `tasks.changed`. Running or waiting session: the process tree is killed and `session.updated` arrives with `Failed`, `IsError` true and `Result` `"Stopped"`.

```
{"id":14,"op":"task.stop","args":{"id":"a1b2c3d4"}}
{"id":14,"ok":true}
```

### project.setFolder

Args: `{project, folder}`. Saves the project's working folder.

```
{"id":8,"op":"project.setFolder","args":{"project":"Orca","folder":"C:\\Users\\andre\\GitHub\\Orca"}}
{"id":8,"ok":true}
```

### permission.answer

Args: `{id, allow, message}`. `id` is the permission request `ID`; `message` is shown to Claude on a denial.

```
{"id":9,"op":"permission.answer","args":{"id":"p1","allow":false,"message":"Not now"}}
{"id":9,"ok":true}
```

### permission.request

Used by `orcad mcp-permission`. Args: `{task_id, tool_name, input}`. Blocks until the user answers. Result: `{allow, message}`.

```
{"id":10,"op":"permission.request","args":{"task_id":"a1b2c3d4","tool_name":"Bash","input":{"command":"npm test"}}}
{"id":10,"ok":true,"result":{"allow":true,"message":""}}
```

### settings.get

Args: none. Result: Settings.

```
{"id":11,"op":"settings.get"}
{"id":11,"ok":true,"result":{"vault_path":"C:\\Users\\andre\\GitHub\\Odin","sessions_dir":"20_Memory/Sessions","projects_dir":"10_Projects","repos_root":"C:\\Users\\andre\\GitHub","project_folders":{},"ollama_url":"http://100.93.71.27:11434","ollama_model":"gemma4:e4b","default_mode":"ask","skip_mode_picker":false,"auto_allowed_tools":["Read","Grep","Glob"],"git_sync":true,"claude_path":"claude"}}
```

### settings.set

Args: `{settings}` (a full Settings object; it replaces the current settings, it is not merged). Call `settings.get` immediately before `settings.set` and change only the fields the user edited: a `project_folders` mapping saved by `project.setFolder` in between would otherwise be lost. `default_mode` must be `ask` or `auto`; `llm_backend` must be empty, `ollama` or `claude`. The daemon saves and applies it. `vault_path`, `sessions_dir`, `projects_dir`, `ollama_url`, `ollama_model` and `llm_backend` take effect after a daemon restart.

```
{"id":12,"op":"settings.set","args":{"settings":{"vault_path":"C:\\Users\\andre\\GitHub\\Odin","sessions_dir":"20_Memory/Sessions","projects_dir":"10_Projects","repos_root":"C:\\Users\\andre\\GitHub","project_folders":{},"ollama_url":"http://100.93.71.27:11434","ollama_model":"gemma4:e4b","default_mode":"auto","skip_mode_picker":false,"auto_allowed_tools":["Read","Grep","Glob"],"git_sync":true,"claude_path":"claude"}}}
{"id":12,"ok":true}
```

### sync.resume

Args: none. Resumes vault git syncing after it stopped on an error.

```
{"id":13,"op":"sync.resume"}
{"id":13,"ok":true}
```

## Events

### tasks.changed

Data: null. The task list changed; call `tasks.list`.

```
{"event":"tasks.changed","data":null}
```

### session.updated

Data: Session. `LastLine` is the first line (at most 120 characters) of Claude's latest assistant text message.

```
{"event":"session.updated","data":{"TaskID":"a1b2c3d4","Project":"Orca","Dir":"C:\\Users\\andre\\GitHub\\Orca","SessionID":"","Mode":"ask","State":"NeedsYou","LastLine":"I'll start by reading the settings page.","Result":"","IsError":false}}
```

### permission.requested

Data: Permission request. Resent on every new connection while pending. The same request can arrive twice on one connection (the on-connect replay can race the live broadcast), so UIs must dedupe by `ID`. A session's pending permission prompts are withdrawn (denied "session ended") when it ends; UIs drop prompts for a task on `session.updated` with `Finished` or `Failed`.

```
{"event":"permission.requested","data":{"ID":"p1","TaskID":"a1b2c3d4","ToolName":"Bash","Input":{"command":"npm test"}}}
```

### sync.status

Data: `{ok, message}`. When `ok` is false, syncing is stopped until `sync.resume`.

```
{"event":"sync.status","data":{"ok":false,"message":"uncommitted changes to files changed upstream: .obsidian/workspace.json"}}
```

### project.needsFolder

Data: `{task_id, project}`. The UI should ask for a folder, call `project.setFolder`, then call `task.start` again.

```
{"event":"project.needsFolder","data":{"task_id":"a1b2c3d4","project":"Orca"}}
```

## Operational notes

- Stop orcad before renaming or moving the vault, the projects folder (`10_Projects`) or a project folder. On Windows orcad's file watches hold these folders open, so the rename fails while it runs.
- Vault sync refuses to rebase while a file with uncommitted changes was also changed upstream; it reports `sync.status` `ok:false` naming the files. Commit or discard those changes, then call `sync.resume`.
