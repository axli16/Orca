using System.Diagnostics;
using System.IO;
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
        var actions = new TaskActions(client, state);
        var icon = new IconWindow(state, actions);
        var panel = new PanelWindow(state, actions);
        void RaiseIcon() { icon.Topmost = false; icon.Topmost = true; } // keeps the orca on the panel's corner
        void Open(PanelView v)
        {
            if (!panel.IsOpen) icon.Art.Spin();
            panel.ShowView(v);
            panel.ShowAt(new Rect(icon.Left, icon.Top, icon.Width, icon.Height));
            RaiseIcon();
        }
        panel.Folding += () => icon.Art.Spin();
        panel.Activated += (_, _) => RaiseIcon(); // activation (e.g. after the folder picker) lifts the panel over the icon
        // Pressing the icon deactivates the panel before this preview runs. The panel stays open
        // (PressOnIcon), so a click closes it here and a drag carries it along.
        // shortcut: any deactivation with the cursor over the orca keeps the panel (e.g. Alt+Tab while hovering), fine for now.
        panel.PressOnIcon = () => icon.IsMouseOver;
        var openAtPress = false;
        icon.PreviewMouseLeftButtonDown += (_, _) => openAtPress = panel.IsVisible;
        icon.PreviewMouseRightButtonDown += (_, _) => panel.ClosePanel(); // the context menu used to close it by deactivation
        icon.TogglePanel += () => { if (openAtPress) panel.ClosePanel(); else Open(PanelView.List); };
        icon.LocationChanged += (_, _) => panel.Follow(new Rect(icon.Left, icon.Top, icon.Width, icon.Height));
        icon.Moved += () => { if (panel.IsOpen) { panel.Activate(); RaiseIcon(); } };
        icon.SettingsRequested += () => Open(PanelView.Settings);
        client.ConnectionChanged += up => { if (up) _ = StateTasks.ConnectAsync(state, TimeSpan.FromSeconds(2)); else state.OnDisconnected(); };
        client.EventReceived += (name, data) => _ = StateTasks.ObserveAsync(state, state.OnEventAsync(name, data));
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
}
