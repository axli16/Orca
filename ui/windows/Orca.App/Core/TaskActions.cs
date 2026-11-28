using Orca.App.Ipc;

namespace Orca.App.Core;

public sealed class TaskActions
{
    readonly IOrcad _orcad;
    readonly AppState _state;
    readonly Dictionary<string, (string Prompt, string Mode)> _pending = new();

    public TaskActions(IOrcad orcad, AppState state) { _orcad = orcad; _state = state; }

    public async Task<PromptReply?> BeginStartAsync(string id, CancellationToken ct)
    {
        var task = _state.Tasks.FirstOrDefault(t => t.ID == id);
        try
        {
            var reply = AppState.Deserialize<PromptReply>(await _orcad.RequestAsync("task.prompt", new { id }, ct));
            return ct.IsCancellationRequested ? null : reply;
        }
        catch (OperationCanceledException) when (ct.IsCancellationRequested) { return null; }
        catch (OrcadException)
        {
            return ct.IsCancellationRequested ? null : new PromptReply(task?.Text ?? "", _state.Settings?.DefaultMode ?? "ask", false);
        }
    }

    // True when the call worked, including the needs-folder path (the row then asks for a folder).
    public Task<bool> StartAsync(string id, string prompt, string mode) => Run(() => StartCore(id, prompt, mode));

    // Start sends no prompt: orcad runs the task's hidden prompt (or its title) in the default mode.
    public Task<bool> RunAsync(TaskItem t) => StartAsync(t.ID, "", _state.Settings?.DefaultMode ?? "ask");

    // A started session opens straight away in a terminal (the live tail view, in the task's repo),
    // minimized so it does not jump in front of the user's windows.
    async Task StartCore(string id, string prompt, string mode)
    {
        try
        {
            await _orcad.RequestAsync("task.start", new { id, prompt, mode });
            _pending.Remove(id);
            _state.RemoveFolderRequest(id);
            await _orcad.RequestAsync("task.open", new { id, minimized = true });
        }
        catch (OrcadException e) when (e.Message == "needs folder")
        {
            _pending[id] = (prompt, mode);
            _state.AddFolderRequest(id);
        }
    }

    public Task ChooseFolderAsync(string id, string folder) => Run(async () =>
    {
        var project = _state.Tasks.FirstOrDefault(t => t.ID == id)?.Project ?? throw new OrcadException("task not found");
        await _orcad.RequestAsync("project.setFolder", new { project, folder });
        if (_pending.TryGetValue(id, out var p)) await StartCore(id, p.Prompt, p.Mode);
        else _state.RemoveFolderRequest(id);
    });

    public Task MoveAsync(string id, string section) => Run(() => _orcad.RequestAsync("task.move", new { id, section }));
    public Task DeleteAsync(string id) => Run(() => _orcad.RequestAsync("task.delete", new { id }));
    public Task DoneAsync(string id) => Run(() => _orcad.RequestAsync("task.done", new { id, done = true }));
    public Task OpenAsync(string id) => Run(() => _orcad.RequestAsync("task.open", new { id }));
    public Task StopAsync(string id) => Run(() => _orcad.RequestAsync("task.stop", new { id }));
    public Task ResumeSyncAsync() => Run(() => _orcad.RequestAsync("sync.resume"));

    public Task AnswerAsync(PermissionRequest p, bool allow) => Run(async () =>
    {
        await _orcad.RequestAsync("permission.answer", new { id = p.ID, allow, message = allow ? "" : "Denied in Orca" });
        _state.RemovePrompt(p);
    });

    // Fresh settings.get for the editor; null (with LastError set) when orcad refuses.
    public async Task<OrcaSettings?> LoadSettingsAsync()
    {
        try
        {
            var s = AppState.Deserialize<OrcaSettings>(await _orcad.RequestAsync("settings.get"));
            _state.SetError(null);
            return s;
        }
        catch (OrcadException e) { _state.SetError(e.Message); return null; }
    }

    public Task<bool> SaveSettingsAsync(OrcaSettings original, OrcaSettings edited) => Run(async () =>
    {
        var fresh = AppState.Deserialize<OrcaSettings>(await _orcad.RequestAsync("settings.get"))
            ?? throw new OrcadException("settings unavailable");
        var merged = SettingsMerge.ApplyEdits(fresh, original, edited);
        await _orcad.RequestAsync("settings.set", new { settings = merged });
        _state.SetSettings(merged);
    });

    async Task<bool> Run(Func<Task> act)
    {
        try { await act(); _state.SetError(null); return true; }
        catch (OrcadException e) { _state.SetError(e.Message); return false; }
    }
}
