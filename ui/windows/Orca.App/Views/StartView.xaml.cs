using System.Diagnostics;
using System.Windows;
using System.Windows.Controls;
using System.Windows.Media.Animation;
using Orca.App.Core;

namespace Orca.App.Views;

public partial class StartView : UserControl
{
    readonly AppState _state;
    readonly TaskActions _actions;
    CancellationTokenSource? _cts;
    int _gen; // bumped whenever the view is left or reused, so a late await cannot navigate
    TaskItem? _task;

    public event Action? Back;

    public StartView(AppState state, TaskActions actions)
    {
        _state = state;
        _actions = actions;
        InitializeComponent();
        // Spin only while visible: a running clock keeps WPF rendering.
        Busy.IsVisibleChanged += (_, _) => Spin.BeginAnimation(System.Windows.Media.RotateTransform.AngleProperty,
            Busy.IsVisible ? new DoubleAnimation(0, 360, TimeSpan.FromSeconds(1.2)) { RepeatBehavior = RepeatBehavior.Forever } : null);
    }

    public void SetIconOnRight(bool right) =>
        BackButton.Margin = right ? new Thickness(16, 14, 70, 8) : new Thickness(70, 14, 16, 8);

    // Cancels a prompt that is still being built (Back, Cancel, closing the panel).
    public void Cancel()
    {
        _gen++;
        _cts?.Cancel();
        _cts = null;
    }

    public async void Begin(TaskItem t)
    {
        Cancel();
        var cts = _cts = new CancellationTokenSource();
        var gen = _gen;
        _task = t;
        ProjectLabel.Text = string.Join(' ', t.Project.ToUpperInvariant().ToCharArray());
        TaskText.Text = t.Text;
        Busy.Visibility = Visibility.Visible;
        Editor.Visibility = Visibility.Collapsed;
        try
        {
            var reply = await _actions.BeginStartAsync(t.ID, cts.Token);
            if (reply == null || gen != _gen) return; // cancelled
            if (reply.SkipPicker)
            {
                _cts = null;
                if (await _actions.StartAsync(t.ID, reply.Prompt, reply.Mode))
                {
                    if (gen == _gen) Back?.Invoke();
                    return;
                }
                if (gen != _gen) return;
            }
            // Also the landing spot when a skip-picker start failed: the prompt stays editable.
            PromptBox.Text = reply.Prompt;
            (reply.Mode == "auto" ? AutoMode : AskMode).IsChecked = true;
            Busy.Visibility = Visibility.Collapsed;
            Editor.Visibility = Visibility.Visible;
            PromptBox.Focus();
        }
        catch (Exception e)
        {
            Trace.WriteLine($"Orca: start flow failed: {e}");
            _state.SetError(e.Message);
            if (gen == _gen) Back?.Invoke();
        }
    }

    string Mode => AutoMode.IsChecked == true ? "auto" : "ask";

    void OnMode(object sender, RoutedEventArgs e) =>
        ModeLine.Text = ViewText.ModeLine(Mode, _state.Settings?.AutoAllowedTools ?? new());

    void OnBack(object sender, RoutedEventArgs e)
    {
        Cancel();
        Back?.Invoke();
    }

    async void OnStart(object sender, RoutedEventArgs e)
    {
        if (_task is not { } t) return;
        var gen = _gen;
        Buttons.IsEnabled = BackButton.IsEnabled = false;
        try
        {
            if (await _actions.StartAsync(t.ID, PromptBox.Text, Mode) && gen == _gen) Back?.Invoke();
        }
        catch (Exception ex)
        {
            Trace.WriteLine($"Orca: start failed: {ex}");
            _state.SetError(ex.Message);
        }
        finally { Buttons.IsEnabled = BackButton.IsEnabled = true; }
    }
}
