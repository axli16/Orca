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
    public event Action? Moved; // a drag ended away from where it started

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
            FitToScreen();
            Art.Face(saved?.FacingLeft == true, animate: false);
        };
        SystemEvents.DisplaySettingsChanged += OnDisplaySettingsChanged;
        Closed += (_, _) => SystemEvents.DisplaySettingsChanged -= OnDisplaySettingsChanged;
        state.Changed += UpdateIcon;
        UpdateIcon();
    }

    void OnDisplaySettingsChanged(object? sender, EventArgs e) =>
        Dispatcher.BeginInvoke(() => { MoveInside(new Point(Left, Top)); FitToScreen(); });

    // Moving onto a monitor with other display scaling changes how many DIPs its work area holds.
    protected override void OnDpiChanged(DpiScale oldDpi, DpiScale newDpi)
    {
        base.OnDpiChanged(oldDpi, newDpi);
        if (!_pressed) Dispatcher.BeginInvoke(FitToScreen); // a drag refits when it ends
    }

    // shortcut: every monitor is converted with this window's DPI; mixed-DPI setups can be off near
    // monitor edges until WPF rescales the window. Upgrade to per-monitor GetDpiForMonitor if it bites.
    List<Rect> WorkAreas()
    {
        var dpi = VisualTreeHelper.GetDpi(this);
        return NativeMethods.WorkAreas()
            .Select(m => new Rect(m.Work.X / dpi.DpiScaleX, m.Work.Y / dpi.DpiScaleY, m.Work.Width / dpi.DpiScaleX, m.Work.Height / dpi.DpiScaleY))
            .ToList();
    }

    void MoveInside(Point p)
    {
        var to = Placement.ClampToWorkArea(p, new Size(Width, Height), WorkAreas());
        Left = to.X;
        Top = to.Y;
    }

    // Sizes the icon to the screen under its centre, keeping that centre where it is.
    void FitToScreen()
    {
        var areas = WorkAreas();
        if (areas.Count == 0) return;
        var c = new Point(Left + Width / 2, Top + Height / 2);
        var size = Placement.IconSize(Placement.AreaAt(c, areas));
        if (size == Width && size == Height) return;
        Width = Height = size;
        MoveInside(new Point(c.X - size / 2, c.Y - size / 2));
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

    // A press captures the mouse instead of DragMove, so the window can be placed with the mouth on the cursor.
    bool _pressed, _swimming;
    Point _down, _last;
    Vector _velocity;
    double _splashRun;

    Point CursorAt(MouseEventArgs e)
    {
        var s = PointToScreen(e.GetPosition(this));
        var dpi = VisualTreeHelper.GetDpi(this); // same single-DPI shortcut as MoveInside
        return new Point(s.X / dpi.DpiScaleX, s.Y / dpi.DpiScaleY);
    }

    void OnLeftButtonDown(object sender, MouseButtonEventArgs e)
    {
        _down = _last = CursorAt(e);
        (_velocity, _swimming, _splashRun) = (default, false, 0);
        _pressed = CaptureMouse();
    }

    // Past the click slop the orca swims along the drag, its mouth on the cursor.
    void OnMouseMove(object sender, MouseEventArgs e)
    {
        if (!_pressed) return;
        var c = CursorAt(e);
        _swimming |= !Placement.IsClick(_down, c);
        if (!_swimming) return;
        var step = c - _last;
        _last = c;
        _velocity = _velocity * 0.6 + step * 0.4; // smoothed, so one jittery step does not turn it
        Art.SwimAlong(_velocity);
        if ((_splashRun += step.Length) > 10) { _splashRun = 0; Art.Splash(); }
        var mouth = Art.Mouth;
        Left = c.X - mouth.X;
        Top = c.Y - mouth.Y;
    }

    void OnLeftButtonUp(object sender, MouseButtonEventArgs e)
    {
        if (!_pressed) return;
        var click = !_swimming;
        EndPress();
        ReleaseMouseCapture();
        if (click) TogglePanel?.Invoke();
    }

    // Capture taken away mid-drag (e.g. Alt+Tab) ends the drag where it is; it is never a click.
    void OnLostMouseCapture(object sender, MouseEventArgs e) => EndPress();

    void EndPress()
    {
        if (!_pressed) return;
        _pressed = false;
        Art.SwimEnd();
        if (!_swimming) return;
        MoveInside(new Point(Left, Top)); // the mouth can drag the window past a screen edge
        FitToScreen(); // it may now be on another screen
        Moved?.Invoke();
        try { new UiSettings(Left, Top, Art.FacingLeft).Save(UiSettings.DefaultPath); }
        catch (Exception ex) when (ex is IOException or UnauthorizedAccessException) { } // position is only a nicety
    }

    void OnSettings(object sender, RoutedEventArgs e) => SettingsRequested?.Invoke();

    void OnQuit(object sender, RoutedEventArgs e) => Application.Current.Shutdown();
}
