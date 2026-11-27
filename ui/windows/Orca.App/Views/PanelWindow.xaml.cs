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

    readonly TaskListView _list;
    readonly StartView _start = new();
    readonly SettingsView _settings = new();
    Rect _icon, _area;
    bool _closing, _inDialog;

    public PanelWindow(AppState state, TaskActions actions)
    {
        InitializeComponent();
        SourceInitialized += (_, _) =>
        {
            // Tool window: no Alt+Tab entry. Unlike the icon it activates, so it gets Esc and focus.
            var hwnd = new WindowInteropHelper(this).Handle;
            var ex = (long)NativeMethods.GetWindowLongPtr(hwnd, NativeMethods.GWL_EXSTYLE);
            NativeMethods.SetWindowLongPtr(hwnd, NativeMethods.GWL_EXSTYLE, (IntPtr)(ex | NativeMethods.WS_EX_TOOLWINDOW));
        };
        _list = new TaskListView(state, actions);
        _list.StartRequested += _ => ShowView(PanelView.Start);
        _list.SettingsRequested += () => ShowView(PanelView.Settings);
        _start.Back += () => ShowView(PanelView.List);
        _settings.Back += () => ShowView(PanelView.List);
        Host.Content = _list;
        Deactivated += (_, _) => { if (!_inDialog) ClosePanel(); };
        KeyDown += (_, e) => { if (e.Key == Key.Escape) { e.Handled = true; ClosePanel(); } };
        SizeChanged += (_, _) => { if (IsVisible) Place(); };
    }

    public bool IsOpen => IsVisible && !_closing;

    public void ShowAt(Rect iconRect)
    {
        _icon = iconRect;
        var dpi = VisualTreeHelper.GetDpi(this);
        var c = new Point(iconRect.X + iconRect.Width / 2, iconRect.Y + iconRect.Height / 2);
        _area = NativeMethods.WorkAreas()
            .Select(m => new Rect(m.Work.X / dpi.DpiScaleX, m.Work.Y / dpi.DpiScaleY, m.Work.Width / dpi.DpiScaleX, m.Work.Height / dpi.DpiScaleY))
            .Where(a => a.Contains(c)).DefaultIfEmpty(SystemParameters.WorkArea).First();
        Card.MaxHeight = _area.Height * 0.7;

        var wasOpen = IsOpen;
        _closing = false;
        Place();
        if (!IsVisible) { Root.Opacity = 0; Show(); }
        UpdateLayout();
        Place();
        Activate();
        FocusView();
        if (wasOpen) return;
        Animate(0, 1, 0.96, 1, null);
    }

    public void ClosePanel()
    {
        if (!IsOpen) return;
        _closing = true;
        Animate(1, 0, 1, 0.96, () => { if (_closing) Hide(); });
    }

    public void ShowView(PanelView v)
    {
        FrameworkElement next = v switch { PanelView.Start => _start, PanelView.Settings => _settings, _ => _list };
        if (Host.Content == next) return;
        Host.Content = next;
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
    internal string? PickFolder()
    {
        var d = new OpenFolderDialog();
        _inDialog = true;
        try { return d.ShowDialog(this) == true ? d.FolderName : null; }
        finally { _inDialog = false; }
    }

    void Place()
    {
        var size = new Size(Width - 2 * Shadow, Math.Max(0, ActualHeight - Shadow - ShadowBottom));
        var r = Placement.PlacePanel(_icon, size, _area);
        Left = r.X - Shadow;
        Top = r.Y - Shadow;
        _list.SetIconOnRight(_icon.X + _icon.Width / 2 > r.X + r.Width / 2);
        // Open and close scale around the icon's centre, relative to the visible panel.
        if (r.Width > 0 && r.Height > 0)
            Root.RenderTransformOrigin = new Point(
                (_icon.X + _icon.Width / 2 - r.X) / r.Width,
                (_icon.Y + _icon.Height / 2 - r.Y) / r.Height);
    }

    void Animate(double fromOpacity, double toOpacity, double fromScale, double toScale, Action? done)
    {
        var fade = new DoubleAnimation(fromOpacity, toOpacity, Fast);
        if (done != null) fade.Completed += (_, _) => done();
        Root.BeginAnimation(OpacityProperty, fade);
        var scale = new DoubleAnimation(fromScale, toScale, Fast) { EasingFunction = new CubicEase() };
        Zoom.BeginAnimation(ScaleTransform.ScaleXProperty, scale);
        Zoom.BeginAnimation(ScaleTransform.ScaleYProperty, scale);
    }
}
