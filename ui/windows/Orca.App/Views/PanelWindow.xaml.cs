using System.Windows;
using System.Windows.Input;
using System.Windows.Interop;
using System.Windows.Media;
using System.Windows.Media.Animation;
using Microsoft.Win32;
using Orca.App.Core;
using Orca.App.Interop;

namespace Orca.App.Views;

public enum PanelView { List, Start, Settings }

public partial class PanelWindow : Window
{
    const double Shadow = 40, ShadowBottom = 84; // transparent margins around the visible panel, as in the XAML
    static readonly Duration Fast = TimeSpan.FromMilliseconds(150);

    readonly AppState _state;
    readonly TaskListView _list;
    readonly StartView _start;
    readonly SettingsView _settings;
    Rect _icon, _area;
    bool _closing, _inDialog;

    public PanelWindow(AppState state, TaskActions actions)
    {
        InitializeComponent();
        _state = state;
        state.Changed += RefreshError;
        SourceInitialized += (_, _) =>
        {
            // Tool window: no Alt+Tab entry. Unlike the icon it activates, so it gets Esc and focus.
            var hwnd = new WindowInteropHelper(this).Handle;
            var ex = (long)NativeMethods.GetWindowLongPtr(hwnd, NativeMethods.GWL_EXSTYLE);
            NativeMethods.SetWindowLongPtr(hwnd, NativeMethods.GWL_EXSTYLE, (IntPtr)(ex | NativeMethods.WS_EX_TOOLWINDOW));
        };
        _list = new TaskListView(state, actions);
        _start = new StartView(state, actions);
        _settings = new SettingsView(state, actions);
        _list.StartRequested += t => { _start.Begin(t); ShowView(PanelView.Start); };
        _list.SettingsRequested += () => ShowView(PanelView.Settings);
        _start.Back += () => ShowView(PanelView.List);
        _settings.Back += () => ShowView(PanelView.List);
        Host.Content = _list;
        Deactivated += (_, _) => { if (!_inDialog && !PressOnIcon()) ClosePanel(); };
        KeyDown += (_, e) => { if (e.Key == Key.Escape) { e.Handled = true; ClosePanel(); } };
        SizeChanged += (_, _) => { if (IsVisible) Place(); };
    }

    // The list's offline panel already shows the error itself.
    void RefreshError()
    {
        var show = !string.IsNullOrEmpty(_state.LastError) && !(Host.Content == _list && !_state.Connected);
        ErrorLine.Visibility = show ? Visibility.Visible : Visibility.Collapsed;
        ErrorLine.Text = _state.LastError;
        ErrorLine.ToolTip = _state.LastError;
    }

    void OnErrorClick(object sender, MouseButtonEventArgs e) => _state.SetError(null);

    public bool IsOpen => IsVisible && !_closing;

    // Set by the app. A press on the orca deactivates the panel; it stays open so a drag can carry it.
    // The orca's click then closes it; a drag ends by activating it again.
    public Func<bool> PressOnIcon { get; set; } = () => false;

    // Keeps the open panel on the orca while it is dragged.
    public void Follow(Rect iconRect)
    {
        if (!IsOpen) return;
        SetIcon(iconRect);
        Place();
    }

    void SetIcon(Rect iconRect)
    {
        _icon = iconRect;
        var dpi = VisualTreeHelper.GetDpi(this);
        var c = new Point(iconRect.X + iconRect.Width / 2, iconRect.Y + iconRect.Height / 2);
        _area = NativeMethods.WorkAreas()
            .Select(m => new Rect(m.Work.X / dpi.DpiScaleX, m.Work.Y / dpi.DpiScaleY, m.Work.Width / dpi.DpiScaleX, m.Work.Height / dpi.DpiScaleY))
            .Where(a => a.Contains(c)).DefaultIfEmpty(SystemParameters.WorkArea).First();
        Card.MaxHeight = _area.Height * 0.7;
    }

    public void ShowAt(Rect iconRect)
    {
        SetIcon(iconRect);
        var wasOpen = IsOpen;
        _closing = false;
        Place();
        if (!IsVisible) { Root.Opacity = 0; Show(); }
        UpdateLayout();
        Place();
        Activate();
        FocusView();
        if (wasOpen) return;
        Animate(true, null);
    }

    // Raised when the panel starts folding back into the orca, so the orca can swim its lap.
    public event Action? Folding;

    public void ClosePanel()
    {
        if (!IsOpen) return;
        _closing = true;
        _start.Cancel();
        if (Host.Content == _start) ShowView(PanelView.List); // leaving Start cancels and returns to the list
        Folding?.Invoke();
        Animate(false, () => { if (_closing) Hide(); });
    }

    public void ShowView(PanelView v)
    {
        if (v == PanelView.Settings) _settings.Open(); // fresh settings.get on every open, even if already shown
        FrameworkElement next = v switch { PanelView.Start => _start, PanelView.Settings => _settings, _ => _list };
        if (Host.Content == next) return;
        Host.Content = next;
        RefreshError();
        if (!IsOpen) { Slide.BeginAnimation(TranslateTransform.XProperty, null); return; }
        // Start and Settings slide in from the right; Back slides the list in from the left.
        Slide.BeginAnimation(TranslateTransform.XProperty, new DoubleAnimation(v == PanelView.List ? -16 : 16, 0, Fast) { EasingFunction = new CubicEase() });
        Dispatcher.BeginInvoke(FocusView); // after the new view is laid out
    }

    void FocusView()
    {
        if (Host.Content == _list) _list.FocusFirstRow();
        else ((UIElement)Host.Content).MoveFocus(new TraversalRequest(FocusNavigationDirection.First));
    }

    // Keeps the panel open while a modal picker owns the focus.
    internal string? PickFolder() => Pick(() => { var d = new OpenFolderDialog(); return d.ShowDialog(this) == true ? d.FolderName : null; });

    internal string? PickFile() => Pick(() => { var d = new OpenFileDialog(); return d.ShowDialog(this) == true ? d.FileName : null; });

    string? Pick(Func<string?> show)
    {
        _inDialog = true;
        try { return show(); }
        finally { _inDialog = false; }
    }

    void Place()
    {
        var size = new Size(Width - 2 * Shadow, Math.Max(0, ActualHeight - Shadow - ShadowBottom));
        var r = Placement.PlacePanel(_icon, size, _area);
        Left = r.X - Shadow;
        Top = r.Y - Shadow;
        var right = _icon.X + _icon.Width / 2 > r.X + r.Width / 2;
        _list.SetIconOnRight(right);
        _start.SetIconOnRight(right);
        _settings.SetIconOnRight(right);
        // Open and close scale around the icon's centre, relative to the visible panel.
        if (r.Width > 0 && r.Height > 0)
            Root.RenderTransformOrigin = new Point(
                (_icon.X + _icon.Width / 2 - r.X) / r.Width,
                (_icon.Y + _icon.Height / 2 - r.Y) / r.Height);
    }

    // Unfolds out of the orca, or folds back into it, during the whole of its lap.
    // The panel scales about the icon's centre; opacity only covers the tiny first (or last) part.
    void Animate(bool open, Action? done)
    {
        var lap = OrcaIcon.SpinTime;
        var fade = new DoubleAnimation(open ? 0 : 1, open ? 1 : 0, lap * 0.2) { BeginTime = open ? TimeSpan.Zero : lap * 0.8 };
        if (done != null) fade.Completed += (_, _) => done();
        Root.BeginAnimation(OpacityProperty, fade);
        var scale = new DoubleAnimation(open ? 0.1 : 1, open ? 1 : 0.1, lap)
        {
            EasingFunction = new CubicEase { EasingMode = open ? EasingMode.EaseOut : EasingMode.EaseIn },
        };
        Zoom.BeginAnimation(ScaleTransform.ScaleXProperty, scale);
        Zoom.BeginAnimation(ScaleTransform.ScaleYProperty, scale);
    }
}
