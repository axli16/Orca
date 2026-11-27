using System.Text.Json;
using Orca.App.Ipc;

namespace Orca.App.Core;

// All state mutation runs on the ui context (inline when null). Collections are immutable
// snapshots replaced wholesale, so readers on any thread never see a collection change.
public sealed class AppState
{
    sealed record SyncInfo(bool Ok, string Message);

    readonly IOrcad _orcad;
    readonly SynchronizationContext? _ui;
    Dictionary<string, IReadOnlyList<PermissionRequest>> _prompts = new();
    HashSet<string> _folders = new();
    SyncInfo _sync = new(true, "");
    int _refreshGen;

    public AppState(IOrcad orcad, SynchronizationContext? ui) { _orcad = orcad; _ui = ui; }

    public bool Connected { get; private set; }
    public IReadOnlyList<TaskItem> Tasks { get; private set; } = Array.Empty<TaskItem>();
    public OrcaSettings? Settings { get; private set; }
    public IReadOnlyDictionary<string, IReadOnlyList<PermissionRequest>> PromptsByTask => _prompts;
    public IReadOnlySet<string> FolderRequests => _folders;
    public (bool Ok, string Message) Sync => (_sync.Ok, _sync.Message);
    public string? LastError { get; private set; }
    public event Action? Changed;

    void Apply(Action a)
    {
        void Run() { a(); Changed?.Invoke(); }
        if (_ui == null) Run(); else _ui.Send(_ => Run(), null);
    }

    internal void AddFolderRequest(string id) => Apply(() => _folders = new(_folders) { id });
    internal void RemoveFolderRequest(string id) => Apply(() => { var f = new HashSet<string>(_folders); f.Remove(id); _folders = f; });
    internal void SetError(string? message) => Apply(() => LastError = message);
    internal void SetSettings(OrcaSettings s) => Apply(() => Settings = s);
    internal void RemovePrompt(PermissionRequest p) => Apply(() =>
    {
        if (!_prompts.TryGetValue(p.TaskID, out var l)) return;
        var rest = l.Where(x => x.ID != p.ID).ToList();
        var d = new Dictionary<string, IReadOnlyList<PermissionRequest>>(_prompts);
        if (rest.Count == 0) d.Remove(p.TaskID); else d[p.TaskID] = rest;
        _prompts = d;
    });

    public async Task OnConnectedAsync()
    {
        Apply(() => Connected = true);
        await RefreshTasksAsync();
        var settings = Deserialize<OrcaSettings>(await _orcad.RequestAsync("settings.get"));
        Apply(() => { Settings = settings; LastError = null; }); // a stale "disconnected" must not outlive the reconnect
    }

    public void OnDisconnected() => Apply(() =>
    {
        Connected = false;
        _prompts = new(); // replayed on reconnect
    });

    public async Task OnEventAsync(string name, JsonElement data)
    {
        switch (name)
        {
            case "tasks.changed":
                await RefreshTasksAsync();
                break;
            case "session.updated":
                var s = Parse<SessionInfo>(data);
                if (string.IsNullOrEmpty(s?.TaskID)) return;
                var known = false;
                Apply(() =>
                {
                    known = Tasks.Any(t => t.ID == s.TaskID);
                    Tasks = Tasks.Select(t => t.ID == s.TaskID ? t with { Session = s } : t).ToList();
                    if (s.State is "Finished" or "Failed")
                    {
                        var d = new Dictionary<string, IReadOnlyList<PermissionRequest>>(_prompts);
                        d.Remove(s.TaskID);
                        _prompts = d;
                        var f = new HashSet<string>(_folders); f.Remove(s.TaskID); _folders = f;
                    }
                });
                if (!known) await RefreshTasksAsync();
                break;
            case "permission.requested":
                var p = Parse<PermissionRequest>(data);
                if (string.IsNullOrEmpty(p?.ID) || string.IsNullOrEmpty(p.TaskID)) return;
                Apply(() =>
                {
                    var cur = _prompts.TryGetValue(p.TaskID, out var l) ? l : Array.Empty<PermissionRequest>();
                    if (cur.Any(x => x.ID == p.ID)) return;
                    var d = new Dictionary<string, IReadOnlyList<PermissionRequest>>(_prompts) { [p.TaskID] = cur.Append(p).ToList() };
                    _prompts = d;
                });
                break;
            case "sync.status":
                if (data.ValueKind != JsonValueKind.Object || !data.TryGetProperty("ok", out var ok)
                    || ok.ValueKind is not (JsonValueKind.True or JsonValueKind.False)) return;
                var msg = data.TryGetProperty("message", out var m) && m.ValueKind == JsonValueKind.String ? m.GetString()! : "";
                Apply(() => _sync = new(ok.GetBoolean(), msg));
                break;
            case "project.needsFolder":
                if (data.ValueKind != JsonValueKind.Object || !data.TryGetProperty("task_id", out var id)
                    || id.ValueKind != JsonValueKind.String || string.IsNullOrEmpty(id.GetString())) return;
                AddFolderRequest(id.GetString()!);
                break;
        }
    }

    public RowState StateOf(TaskItem t) => Rows.Classify(t, _prompts.ContainsKey(t.ID), _folders.Contains(t.ID));

    // Only the newest request's reply is applied, so a slow stale reply cannot overwrite a newer list.
    async Task RefreshTasksAsync()
    {
        var gen = Interlocked.Increment(ref _refreshGen);
        var list = Deserialize<List<TaskItem>>(await _orcad.RequestAsync("tasks.list")) ?? new();
        Apply(() =>
        {
            if (gen == Volatile.Read(ref _refreshGen)) Tasks = list;
        });
    }

    internal static T? Deserialize<T>(JsonElement? e) => e is { } v ? v.Deserialize<T>() : default;

    static T? Parse<T>(JsonElement d)
    {
        try { return d.ValueKind is JsonValueKind.Undefined or JsonValueKind.Null ? default : d.Deserialize<T>(); }
        catch (Exception e) when (e is JsonException or InvalidOperationException) { return default; }
    }
}
