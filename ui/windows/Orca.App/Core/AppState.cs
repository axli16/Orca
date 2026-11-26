using System.Text.Json;
using Orca.App.Ipc;

namespace Orca.App.Core;

public sealed class AppState
{
    readonly IOrcad _orcad;
    readonly SynchronizationContext? _ui;
    readonly Dictionary<string, List<PermissionRequest>> _prompts = new();
    readonly HashSet<string> _folders = new();

    public AppState(IOrcad orcad, SynchronizationContext? ui) { _orcad = orcad; _ui = ui; }

    public bool Connected { get; private set; }
    public IReadOnlyList<TaskItem> Tasks { get; private set; } = Array.Empty<TaskItem>();
    public OrcaSettings? Settings { get; internal set; }
    public IReadOnlyDictionary<string, List<PermissionRequest>> PromptsByTask => _prompts;
    public IReadOnlySet<string> FolderRequests => _folders;
    public (bool Ok, string Message) Sync { get; private set; } = (true, "");
    public string? LastError { get; private set; }
    public event Action? Changed;

    internal void AddFolderRequest(string id) { _folders.Add(id); Raise(); }
    internal void RemoveFolderRequest(string id) { _folders.Remove(id); Raise(); }
    internal void RemovePrompt(PermissionRequest p)
    {
        if (_prompts.TryGetValue(p.TaskID, out var l) && l.RemoveAll(x => x.ID == p.ID) > 0 && l.Count == 0) _prompts.Remove(p.TaskID);
        Raise();
    }
    internal void SetError(string? message) { LastError = message; Raise(); }
    internal void Raise()
    {
        if (_ui != null) _ui.Post(_ => Changed?.Invoke(), null);
        else Changed?.Invoke();
    }

    public async Task OnConnectedAsync()
    {
        Connected = true;
        await RefreshTasksAsync();
        Settings = Deserialize<OrcaSettings>(await _orcad.RequestAsync("settings.get"));
        Raise();
    }

    public void OnDisconnected()
    {
        Connected = false;
        _prompts.Clear(); // replayed on reconnect
        Raise();
    }

    public async Task OnEventAsync(string name, JsonElement data)
    {
        switch (name)
        {
            case "tasks.changed":
                await RefreshTasksAsync();
                break;
            case "session.updated":
                var s = data.Deserialize<SessionInfo>()!;
                Tasks = Tasks.Select(t => t.ID == s.TaskID ? t with { Session = s } : t).ToList();
                if (s.State is "Finished" or "Failed") { _prompts.Remove(s.TaskID); _folders.Remove(s.TaskID); }
                break;
            case "permission.requested":
                var p = data.Deserialize<PermissionRequest>()!;
                if (!_prompts.TryGetValue(p.TaskID, out var l)) _prompts[p.TaskID] = l = new();
                if (!l.Any(x => x.ID == p.ID)) l.Add(p);
                break;
            case "sync.status":
                Sync = (data.GetProperty("ok").GetBoolean(), data.TryGetProperty("message", out var m) ? m.GetString() ?? "" : "");
                break;
            case "project.needsFolder":
                _folders.Add(data.GetProperty("task_id").GetString()!);
                break;
            default:
                return;
        }
        Raise();
    }

    public RowState StateOf(TaskItem t) => Rows.Classify(t, _prompts.ContainsKey(t.ID), _folders.Contains(t.ID));

    async Task RefreshTasksAsync() =>
        Tasks = Deserialize<List<TaskItem>>(await _orcad.RequestAsync("tasks.list")) ?? new();

    internal static T? Deserialize<T>(JsonElement? e) => e is { } v ? v.Deserialize<T>() : default;
}
