namespace Orca.App.Core;

public enum IconState { Offline, Idle, Running, NeedsYou }

public static class IconLogic
{
    public static (IconState State, int Badge) For(bool connected, IEnumerable<RowState> rows, int pendingPrompts, int folderRequests)
    {
        if (!connected) return (IconState.Offline, 0);
        var list = rows.ToList();
        if (list.Contains(RowState.NeedsYou) || pendingPrompts > 0 || folderRequests > 0)
            return (IconState.NeedsYou, pendingPrompts + folderRequests);
        if (list.Any(r => r is RowState.Running or RowState.Queued)) return (IconState.Running, 0);
        return (IconState.Idle, 0);
    }
}
