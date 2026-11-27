using System.Windows;
using System.Windows.Controls;
using System.Windows.Input;
using Orca.App.Core;

namespace Orca.App.Views;

public partial class TaskListView : UserControl
{
    readonly AppState _state;
    readonly TaskActions _actions;
    readonly Dictionary<string, TaskRow> _rows = new();
    string _tab = "Active";

    public event Action<TaskItem>? StartRequested;
    public event Action? SettingsRequested;

    public TaskListView(AppState state, TaskActions actions)
    {
        _state = state;
        _actions = actions;
        InitializeComponent();
        state.Changed += Refresh;
        Refresh();
    }

    public void FocusFirstRow()
    {
        if (RowsHost.Children.Count > 0) RowsHost.Children[0].Focus();
        else MoveFocus(new TraversalRequest(FocusNavigationDirection.First));
    }

    // The orca covers the top corner on its side, so the header keeps clear of it.
    public void SetIconOnRight(bool right) =>
        Header.Margin = Offline.Margin = right ? new Thickness(16, 14, 70, 8) : new Thickness(70, 14, 16, 8);

    void Refresh()
    {
        var online = _state.Connected;
        Offline.Visibility = online ? Visibility.Collapsed : Visibility.Visible;
        Header.Visibility = Scroller.Visibility = online ? Visibility.Visible : Visibility.Collapsed;
        OfflineError.Text = _state.LastError ?? "";
        OfflineError.Visibility = string.IsNullOrEmpty(_state.LastError) ? Visibility.Collapsed : Visibility.Visible;

        var (syncOk, syncMessage) = _state.Sync;
        Banner.Visibility = online && !syncOk ? Visibility.Visible : Visibility.Collapsed;
        BannerText.Text = syncMessage;
        ErrorLine.Visibility = online && !string.IsNullOrEmpty(_state.LastError) ? Visibility.Visible : Visibility.Collapsed;
        ErrorLine.Text = _state.LastError;
        ErrorLine.ToolTip = _state.LastError;
        if (!online) return;

        foreach (var tab in new[] { TabActive, TabInbox, TabBacklog })
        {
            var section = (string)tab.Tag;
            var rows = Rows.ForTab(_state.Tasks, section, _state.StateOf);
            var parts = ((StackPanel)tab.Content).Children;
            ((TextBlock)parts[0]).Text = rows.Count > 0 ? $"{section} {rows.Count}" : section;
            var current = section == _tab;
            parts[1].Visibility = !current && rows.Any(t => _state.StateOf(t) == RowState.NeedsYou) ? Visibility.Visible : Visibility.Collapsed;
            if (current) tab.Foreground = (System.Windows.Media.Brush)FindResource("Gold");
            else tab.ClearValue(ForegroundProperty);
        }

        var list = Rows.ForTab(_state.Tasks, _tab, _state.StateOf);
        foreach (var gone in _rows.Keys.Except(list.Select(t => t.ID)).ToList()) _rows.Remove(gone);
        foreach (var t in list)
        {
            if (!_rows.TryGetValue(t.ID, out var row))
            {
                row = new TaskRow(_state, _actions);
                row.StartRequested += task => StartRequested?.Invoke(task);
                _rows[t.ID] = row;
            }
            row.Update(t, _state.StateOf(t), _state.PromptsByTask.GetValueOrDefault(t.ID), _state.FolderRequests.Contains(t.ID));
        }
        // Re-adding a focused row drops its focus, so the children change only when the order does.
        if (!RowsHost.Children.Cast<TaskRow>().SequenceEqual(list.Select(t => _rows[t.ID])))
        {
            RowsHost.Children.Clear();
            foreach (var t in list) RowsHost.Children.Add(_rows[t.ID]);
        }
        Empty.Visibility = list.Count == 0 ? Visibility.Visible : Visibility.Collapsed;
    }

    void OnTab(object sender, RoutedEventArgs e)
    {
        _tab = (string)((Button)sender).Tag;
        Refresh();
    }

    void OnSettings(object sender, RoutedEventArgs e) => SettingsRequested?.Invoke();

    void OnResumeSync(object sender, RoutedEventArgs e) => _ = StateTasks.ObserveAsync(_state, _actions.ResumeSyncAsync());

    void OnErrorClick(object sender, MouseButtonEventArgs e) => _state.SetError(null);

    void OnStartOrcad(object sender, RoutedEventArgs e)
    {
        if (!App.TryStartOrcad()) _state.SetError("orcad.exe could not be started from the Orca folder");
    }
}
