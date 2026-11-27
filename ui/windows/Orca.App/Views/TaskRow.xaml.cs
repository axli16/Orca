using System.Diagnostics;
using System.Windows;
using System.Windows.Automation;
using System.Windows.Controls;
using System.Windows.Input;
using System.Windows.Media;
using System.Windows.Media.Effects;
using System.Windows.Threading;
using Orca.App.Core;

namespace Orca.App.Views;

public partial class TaskRow : UserControl
{
    static readonly Color GoldColor = (Color)ColorConverter.ConvertFromString("#d4af5f");
    static readonly Brush DimText = Frozen("#8a8a96"), FailedText = Frozen("#CCE0414B"), HoverFill = Frozen("#09FFFFFF");
    static readonly Brush RingFill = Frozen("#24242e"), Ring = Frozen("#4a4a56"), DimDot = Frozen("#3a3a44");
    static readonly Effect RunGlow = Glow(10, 0.6), NeedGlow = Glow(12, 0.7), GoGlow = Glow(10, 0.45);

    readonly AppState _state;
    readonly TaskActions _actions;
    TaskItem _task = null!;
    PermissionRequest? _prompt;
    IReadOnlyList<RowAction> _shown = Array.Empty<RowAction>();
    Button? _delete;
    DispatcherTimer? _confirm; // runs only during the 3 s Delete? confirm

    public event Action<TaskItem>? StartRequested;

    public TaskRow(AppState state, TaskActions actions)
    {
        _state = state;
        _actions = actions;
        InitializeComponent();
        MouseEnter += (_, _) => UpdateHover();
        MouseLeave += (_, _) => UpdateHover();
        IsKeyboardFocusWithinChanged += (_, _) => UpdateHover();
    }

    public void Update(TaskItem t, RowState s, IReadOnlyList<PermissionRequest>? prompts, bool needsFolder)
    {
        _task = t;
        // WPF has no letter spacing and Typography.CapitalSpacing shows nothing in Segoe UI, so hair spaces give the 0.12 em tracking.
        Project.Text = string.Join(' ',t.Project.ToUpperInvariant().ToCharArray());
        AutomationProperties.SetName(Project, t.Project);
        Body.Text = t.Text;
        var settled = s is RowState.Finished or RowState.Failed or RowState.RanBefore;
        Body.Foreground = settled ? DimText : (Brush)FindResource("TextPrimary");

        var mono = Rows.MonoLine(t, s);
        Mono.Text = mono;
        Mono.ToolTip = string.IsNullOrEmpty(mono) ? null : mono;
        Mono.Visibility = string.IsNullOrEmpty(mono) ? Visibility.Collapsed : Visibility.Visible;
        Mono.Foreground = s == RowState.Failed ? FailedText : (Brush)FindResource("MonoText");

        SetDot(s);

        _prompt = prompts is { Count: > 0 } ? prompts[0] : null; // oldest first
        Prompt.Visibility = _prompt == null ? Visibility.Collapsed : Visibility.Visible;
        if (_prompt != null)
        {
            var summary = Rows.PromptSummary(_prompt);
            var head = _prompt.ToolName + ": ";
            PromptTool.Text = summary.StartsWith(head) ? head : "";
            PromptArg.Text = summary[PromptTool.Text.Length..];
            PromptText.ToolTip = Rows.PromptDetail(_prompt);
            PromptMore.Text = prompts!.Count > 1 ? $"+{prompts.Count - 1} more" : "";
            PromptMore.Visibility = prompts.Count > 1 ? Visibility.Visible : Visibility.Collapsed;
        }

        Folder.Visibility = needsFolder ? Visibility.Visible : Visibility.Collapsed;
        FolderProject.Text = t.Project;

        var acts = Rows.ActionsFor(t, prompts is { Count: > 0 });
        if (!acts.SequenceEqual(_shown)) BuildActions(acts);
    }

    void SetDot(RowState s)
    {
        Halo.Visibility = s == RowState.NeedsYou ? Visibility.Visible : Visibility.Collapsed;
        Dot.Stroke = null;
        Dot.Effect = null;
        switch (s)
        {
            case RowState.NotStarted:
                Dot.Fill = RingFill;
                Dot.Stroke = Ring;
                Dot.StrokeThickness = 1.5;
                break;
            case RowState.Running or RowState.Queued or RowState.NeedsYou:
                Dot.Fill = (Brush)FindResource("Gold");
                Dot.Effect = s == RowState.NeedsYou ? NeedGlow : RunGlow;
                break;
            default:
                Dot.Fill = DimDot;
                break;
        }
    }

    void BuildActions(IReadOnlyList<RowAction> acts)
    {
        EndConfirm();
        _shown = acts;
        _delete = null;
        Acts.Children.Clear();
        foreach (var a in acts)
        {
            var (glyph, name) = a switch
            {
                RowAction.Start => ("▶", "Start"),
                RowAction.Done => ("✓", "Mark done"),
                RowAction.Backlog => ("⇣", "Move to Backlog"),
                RowAction.Keep => ("⇡", "Keep"),
                RowAction.Activate => ("⇡", "Move to Active"),
                RowAction.Delete => ("✕", "Delete"),
                RowAction.Watch => ("↗", "Watch in terminal"),
                RowAction.Resume => ("↗", "Resume in terminal"),
                _ => ("■", "Stop"),
            };
            var b = new Button { Content = glyph, ToolTip = name, Margin = new Thickness(0, 0, 5, 0), Style = (Style)FindResource("RoundAction") };
            AutomationProperties.SetName(b, name);
            if (a == RowAction.Start) GoldFace(b);
            if (a == RowAction.Delete) _delete = b;
            b.Click += (_, _) => OnAction(a);
            Acts.Children.Add(b);
        }
        Acts.Children.Add(new TextBlock { Text = "Delete?", Foreground = (Brush)FindResource("Gold"), FontSize = 11.5, VerticalAlignment = VerticalAlignment.Center, Visibility = Visibility.Collapsed });
    }

    void GoldFace(Button b)
    {
        b.Background = (Brush)FindResource("Gold");
        b.Foreground = (Brush)FindResource("GoldButtonText");
        b.Effect = GoGlow;
    }

    void OnAction(RowAction a)
    {
        var id = _task.ID;
        switch (a)
        {
            case RowAction.Start: StartRequested?.Invoke(_task); break;
            case RowAction.Done: Guard(Acts, () => _actions.DoneAsync(id)); break;
            case RowAction.Backlog: Guard(Acts, () => _actions.MoveAsync(id, "Backlog")); break;
            case RowAction.Keep or RowAction.Activate: Guard(Acts, () => _actions.MoveAsync(id, "Active")); break;
            case RowAction.Watch or RowAction.Resume: Guard(Acts, () => _actions.OpenAsync(id)); break;
            case RowAction.Stop: Guard(Acts, () => _actions.StopAsync(id)); break;
            case RowAction.Delete when _confirm == null:
                GoldFace(_delete!);
                Acts.Children[^1].Visibility = Visibility.Visible;
                _confirm = new DispatcherTimer { Interval = TimeSpan.FromSeconds(3) };
                _confirm.Tick += (_, _) => EndConfirm();
                _confirm.Start();
                break;
            case RowAction.Delete:
                EndConfirm();
                Guard(Acts, () => _actions.DeleteAsync(id));
                break;
        }
    }

    void EndConfirm()
    {
        if (_confirm == null) return;
        _confirm.Stop();
        _confirm = null;
        if (_delete == null) return;
        foreach (var p in new[] { BackgroundProperty, ForegroundProperty, EffectProperty }) _delete.ClearValue(p);
        Acts.Children[^1].Visibility = Visibility.Collapsed;
    }

    // The buttons stay disabled until the call returns, so a double click sends once. TaskActions only
    // catches OrcadException; anything else lands on the error line instead of crashing an async void.
    async void Guard(UIElement buttons, Func<Task> work)
    {
        buttons.IsEnabled = false;
        try { await work(); }
        catch (Exception e)
        {
            Trace.WriteLine($"Orca: row action failed: {e}");
            _state.SetError(e.Message);
        }
        finally { buttons.IsEnabled = true; }
    }

    void OnAnswer(bool allow)
    {
        if (_prompt is { } p) Guard(PromptButtons, () => _actions.AnswerAsync(p, allow));
    }

    void OnDeny(object sender, RoutedEventArgs e) => OnAnswer(false);
    void OnAllow(object sender, RoutedEventArgs e) => OnAnswer(true);

    void OnChooseFolder(object sender, RoutedEventArgs e) => Guard(FolderButton, async () =>
    {
        if (Window.GetWindow(this) is PanelWindow panel && panel.PickFolder() is { } folder)
            await _actions.ChooseFolderAsync(_task.ID, folder);
    });

    void UpdateHover()
    {
        // Keyboard focus shows the actions only when the keyboard moved it there, not the focus set on open.
        var on = IsMouseOver || (IsKeyboardFocusWithin && InputManager.Current.MostRecentInputDevice is KeyboardDevice);
        Acts.Visibility = on ? Visibility.Visible : Visibility.Collapsed;
        Bg.Background = on ? HoverFill : Brushes.Transparent;
    }

    static Effect Glow(double blur, double opacity)
    {
        var e = new DropShadowEffect { Color = GoldColor, ShadowDepth = 0, BlurRadius = blur, Opacity = opacity };
        e.Freeze();
        return e;
    }

    static Brush Frozen(string hex)
    {
        var b = new SolidColorBrush((Color)ColorConverter.ConvertFromString(hex));
        b.Freeze();
        return b;
    }
}
