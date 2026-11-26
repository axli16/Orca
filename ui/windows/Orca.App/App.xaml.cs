using System.Diagnostics;
using System.IO;
using System.Text.Json;
using System.Windows;
using System.Windows.Threading;
using Orca.App.Core;
using Orca.App.Ipc;
using Orca.App.Views;

namespace Orca.App;

public partial class App : Application
{
    Mutex? _single; // held for the process lifetime

    protected override void OnStartup(StartupEventArgs e)
    {
        base.OnStartup(e);
        _single = new Mutex(true, @"Local\Orca.App", out var first);
        if (!first) { Shutdown(); return; }

        var client = OrcadClient.ForCurrentUser();
        var state = new AppState(client, new DispatcherSynchronizationContext(Dispatcher));
        var icon = new IconWindow(state, new TaskActions(client, state));
        client.ConnectionChanged += up => { if (up) Observe(state.OnConnectedAsync()); else state.OnDisconnected(); };
        client.EventReceived += (name, data) => Observe(state.OnEventAsync(name, data));
        icon.Show();
        _ = client.RunAsync(CancellationToken.None);
        StartOrcadIfMissing(client);
    }

    // The first connect waits up to 1 s for the pipe. If it failed, start orcad; RunAsync keeps
    // retrying (1 s, 2 s, 5 s), which covers the 5 s orcad needs to come up.
    static async void StartOrcadIfMissing(OrcadClient client)
    {
        await Task.Delay(TimeSpan.FromSeconds(1.5));
        if (!client.IsConnected) TryStartOrcad();
    }

    // Starts orcad.exe from the app folder, hidden. A second orcad exits on its own: the pipe is taken.
    public static bool TryStartOrcad()
    {
        var exe = Path.Combine(AppContext.BaseDirectory, "orcad.exe");
        if (!File.Exists(exe)) return false;
        try
        {
            using var p = Process.Start(new ProcessStartInfo(exe, "serve") { CreateNoWindow = true, UseShellExecute = false });
            return p != null;
        }
        catch (Exception) { return false; }
    }

    // State refreshes run off the UI thread; a failed request or bad reply must not escape as an async-void crash.
    static async void Observe(Task t)
    {
        try { await t; }
        catch (Exception e) when (e is OrcadException or JsonException) { }
    }
}
