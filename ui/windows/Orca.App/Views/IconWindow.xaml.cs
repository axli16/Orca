using System.IO;
using System.Windows;
using System.Windows.Input;
using System.Windows.Interop;
using System.Windows.Media;
using Microsoft.Win32;
using Orca.App.Core;
using Orca.App.Interop;

namespace Orca.App.Views;

public partial class IconWindow : Window
{
    readonly AppState _state;

    public event Action? TogglePanel;
    public event Action? SettingsRequested;

    public TaskActions Actions { get; }

    public IconWindow(AppState state, TaskActions actions)
    {
        _state = state;
        Actions = actions;
        InitializeComponent();
        SourceInitialized += (_, _) =>
        {
            var hwnd = new WindowInteropHelper(this).Handle;
            var ex = (long)NativeMethods.GetWindowLongPtr(hwnd, NativeMethods.GWL_EXSTYLE);
            NativeMethods.SetWindowLongPtr(hwnd, NativeMethods.GWL_EXSTYLE,
                (IntPtr)(ex | NativeMethods.WS_EX_TOOLWINDOW | NativeMethods.WS_EX_NOACTIVATE));
            // Placed before the window is first shown; default is the top right of the primary work area, inset 24.
            var wa = SystemParameters.WorkArea;
            var saved = UiSettings.Load(UiSettings.DefaultPath);
            MoveInside(saved is { } s ? new Point(s.X, s.Y) : new Point(wa.Right - 24 - Width, wa.Top + 24));
        };
        SystemEvents.DisplaySettingsChanged += OnDisplaySettingsChanged;
        Closed += (_, _) => SystemEvents.DisplaySettingsChanged -= OnDisplaySettingsChanged;
        state.Changed += UpdateIcon;
        UpdateIcon();
    }

    void OnDisplaySettingsChanged(object? sender, EventArgs e) =>
        Dispatcher.BeginInvoke(() => MoveInside(new Point(Left, Top)));

    // shortcut: every monitor is converted with this window's DPI; mixed-DPI setups can be off near
    // monitor edges until WPF rescales the window. Upgrade to per-monitor GetDpiForMonitor if it bites.
    void MoveInside(Point p)
    {
        var dpi = VisualTreeHelper.GetDpi(this);
        var areas = NativeMethods.WorkAreas()
            .Select(m => new Rect(m.Work.X / dpi.DpiScaleX, m.Work.Y / dpi.DpiScaleY, m.Work.Width / dpi.DpiScaleX, m.Work.Height / dpi.DpiScaleY))
            .ToList();
        var to = Placement.ClampToWorkArea(p, new Size(Width, Height), areas);
        Left = to.X;
        Top = to.Y;
    }

    void UpdateIcon()
    {
        var (state, badge) = IconLogic.For(_state.Connected,
            _state.Tasks.Where(t => !t.Done).Select(_state.StateOf),
            _state.PromptsByTask.Values.Sum(l => l.Count),
            _state.FolderRequests.Count);
        Art.State = state;
        Art.Badge = badge;
    }

    // DragMove runs a modal move loop until the button is released, so the move is known when it returns.
    void OnLeftButtonDown(object sender, MouseButtonEventArgs e)
    {
        var down = new Point(Left, Top);
        try { DragMove(); }
        catch (InvalidOperationException) { } // button already released: a click
        var up = new Point(Left, Top);
        if (Placement.IsClick(down, up)) { TogglePanel?.Invoke(); return; }
        try { new UiSettings(Left, Top).Save(UiSettings.DefaultPath); }
        catch (Exception ex) when (ex is IOException or UnauthorizedAccessException) { } // position is only a nicety
    }

    void OnSettings(object sender, RoutedEventArgs e) => SettingsRequested?.Invoke();

    void OnQuit(object sender, RoutedEventArgs e) => Application.Current.Shutdown();
}
