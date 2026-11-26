using System.Diagnostics;

namespace Orca.App.Core;

// Runs AppState work started from pipe callbacks. A failure never escapes: it is traced and shown
// on the error line, so the app neither crashes nor hides it.
public static class StateTasks
{
    public static async Task<bool> ObserveAsync(AppState state, Task work)
    {
        try { await work; return true; }
        catch (Exception e)
        {
            Trace.WriteLine($"Orca: state update failed: {e}");
            state.SetError(e.Message);
            return false;
        }
    }

    // A failed connect snapshot would leave the UI "Connected" but empty, so retry it once while still connected.
    public static async Task ConnectAsync(AppState state, TimeSpan retryDelay)
    {
        if (await ObserveAsync(state, state.OnConnectedAsync())) return;
        await Task.Delay(retryDelay);
        if (state.Connected) await ObserveAsync(state, state.OnConnectedAsync());
    }
}
