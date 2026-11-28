using System.Text.Json;

namespace Orca.App.Core;

public enum RowState { NotStarted, Queued, Running, NeedsYou, Finished, Failed, RanBefore }

public enum RowAction { Start, Done, Backlog, Keep, Activate, Delete, Watch, Stop, Resume }

public static class Rows
{
    public static RowState Classify(TaskItem t, bool hasPrompt, bool needsFolder)
    {
        if (hasPrompt || needsFolder) return RowState.NeedsYou;
        switch (t.Session?.State)
        {
            case "NeedsYou": return RowState.NeedsYou;
            case "Running": return RowState.Running;
            case "Queued": return RowState.Queued;
            case "Finished": return RowState.Finished;
            case "Failed": return RowState.Failed;
        }
        return string.IsNullOrEmpty(t.SessionID) ? RowState.NotStarted : RowState.RanBefore;
    }

    static int Rank(RowState s) => s switch
    {
        RowState.NeedsYou => 0,
        RowState.Running or RowState.Queued => 1,
        RowState.NotStarted => 2,
        _ => 3,
    };

    public static IReadOnlyList<TaskItem> ForTab(IEnumerable<TaskItem> all, string section, Func<TaskItem, RowState> state) =>
        all.Where(t => !t.Done && t.Section == section).OrderBy(t => Rank(state(t))).ToList(); // OrderBy is stable

    public static IReadOnlyList<RowAction> ActionsFor(RowState s, string section) => s switch
    {
        RowState.NotStarted => section switch
        {
            "Inbox" => new[] { RowAction.Start, RowAction.Keep, RowAction.Backlog, RowAction.Delete },
            "Backlog" => new[] { RowAction.Start, RowAction.Activate, RowAction.Delete },
            "Only you" => new[] { RowAction.Done, RowAction.Delete }, // Claude cannot do these: no Start
            _ => new[] { RowAction.Start, RowAction.Done, RowAction.Backlog, RowAction.Delete },
        },
        RowState.Queued or RowState.Running or RowState.NeedsYou => new[] { RowAction.Watch, RowAction.Stop },
        _ => new[] { RowAction.Resume, RowAction.Start, RowAction.Done, RowAction.Delete },
    };

    // A folder request has no session to watch or stop, so a row's actions ignore it; its dot and order still say NeedsYou.
    public static IReadOnlyList<RowAction> ActionsFor(TaskItem t, bool hasPrompt) => ActionsFor(Classify(t, hasPrompt, false), t.Section);

    public static string? MonoLine(TaskItem t, RowState s) => s switch
    {
        RowState.Running or RowState.NeedsYou => t.Session?.LastLine,
        RowState.Finished or RowState.Failed => string.IsNullOrEmpty(t.Session?.Result) ? t.Result : t.Session!.Result,
        RowState.RanBefore => string.IsNullOrEmpty(t.Result) ? "Ran before · result unknown" : t.Result,
        _ => null,
    };

    const int Max = 160;

    public static string PromptSummary(PermissionRequest p)
    {
        var s = $"{p.ToolName}: {PromptText(p)}";
        return s.Length <= Max ? s : s[..(Max - 1)] + "…";
    }

    // The full, untruncated request for the tooltip: the same field PromptSummary picks, or the indented Input JSON.
    public static string PromptDetail(PermissionRequest p)
    {
        if (PromptKey(p.ToolName) is { } key && Field(p, key) is { } v) return v;
        return p.Input.ValueKind == JsonValueKind.Undefined ? "{}" : JsonSerializer.Serialize(p.Input, new JsonSerializerOptions { WriteIndented = true });
    }

    static string? PromptKey(string tool) => tool switch { "Bash" => "command", "Write" or "Edit" or "Read" => "file_path", "WebFetch" => "url", _ => null };

    static string? Field(PermissionRequest p, string key) =>
        p.Input.ValueKind == JsonValueKind.Object && p.Input.TryGetProperty(key, out var v) && v.ValueKind == JsonValueKind.String ? v.GetString() : null;

    static string PromptText(PermissionRequest p) =>
        PromptKey(p.ToolName) is { } key && Field(p, key) is { } v ? v : p.Input.ValueKind == JsonValueKind.Undefined ? "{}" : p.Input.GetRawText();
}
