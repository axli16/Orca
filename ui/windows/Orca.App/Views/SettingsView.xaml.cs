using System.Diagnostics;
using System.Windows;
using System.Windows.Automation;
using System.Windows.Controls;
using System.Windows.Media;
using Orca.App.Core;

namespace Orca.App.Views;

public partial class SettingsView : UserControl
{
    readonly AppState _state;
    readonly TaskActions _actions;
    readonly Dictionary<string, TextBox> _text = new();
    OrcaSettings? _original, _edited;
    readonly Dictionary<string, string> _loaded = new(); // what each box showed on load, to spot real edits
    int _load;

    public event Action? Back;

    public SettingsView(AppState state, TaskActions actions)
    {
        _state = state;
        _actions = actions;
        InitializeComponent();
        Field("vault", "Vault", folder: true);
        Field("repos", "Repos folder", folder: true);
        Field("claude", "Claude path", folder: false);
        // Ollama URL and model are hidden while orcad uses Claude only.
    }

    public void SetIconOnRight(bool right) =>
        BackButton.Margin = right ? new Thickness(16, 14, 70, 8) : new Thickness(70, 14, 16, 8);

    void Field(string key, string label, bool? folder = null)
    {
        Fields.Children.Add(new TextBlock { Text = label, Style = (Style)FindResource("SectionLabel") });
        var box = new TextBox { Style = (Style)FindResource("FieldBox") };
        AutomationProperties.SetName(box, label);
        _text[key] = box;
        if (folder == null) { Fields.Children.Add(box); return; }
        var browse = Browse($"Browse {label}");
        browse.Click += (_, _) =>
        {
            if (Window.GetWindow(this) is not PanelWindow p) return;
            var picked = folder == true ? p.PickFolder() : p.PickFile();
            if (picked != null) box.Text = picked;
        };
        var row = new DockPanel();
        DockPanel.SetDock(browse, Dock.Right);
        row.Children.Add(browse);
        row.Children.Add(box);
        Fields.Children.Add(row);
    }

    Button Browse(string name)
    {
        var b = new Button { Content = "…", Style = (Style)FindResource("PlainButton"), Margin = new Thickness(6, 0, 0, 0), Padding = new Thickness(9, 4, 9, 4) };
        AutomationProperties.SetName(b, name);
        return b;
    }

    // Called each time the view is shown: edits start from a fresh settings.get.
    public async void Open()
    {
        var load = ++_load;
        Main.IsEnabled = false;
        Main.Visibility = Visibility.Visible;
        Folders.Visibility = Visibility.Collapsed;
        try
        {
            var s = await _actions.LoadSettingsAsync();
            if (load != _load || s == null) return;
            _original = s.Clone();
            _edited = s.Clone();
            Show("vault", s.VaultPath);
            Show("repos", s.ReposRoot);
            Show("claude", s.ClaudePath);
            (s.LlmBackend == "claude" ? ClaudeBackend : OllamaBackend).IsChecked = true;
            (s.DefaultMode == "auto" ? AutoMode : AskMode).IsChecked = true;
            SkipPicker.IsChecked = s.SkipModePicker;
            GitSync.IsChecked = s.GitSync;
            Show("tools", string.Join(", ", s.AutoAllowedTools), AutoTools);
            Main.IsEnabled = true;
        }
        catch (Exception e)
        {
            Trace.WriteLine($"Orca: settings load failed: {e}");
            _state.SetError(e.Message);
        }
    }

    void Show(string key, string value, TextBox? box = null)
    {
        (box ?? _text[key]).Text = value;
        _loaded[key] = value;
    }

    bool Changed(string key) => (key == "tools" ? AutoTools : _text[key]).Text != _loaded[key];

    void OnBack(object sender, RoutedEventArgs e) => Back?.Invoke();

    async void OnSave(object sender, RoutedEventArgs e)
    {
        if (_original == null || _edited == null) return;
        Main.IsEnabled = false;
        try
        {
            var s = _edited; // carries the ProjectFolders edits
            // A field the user did not touch keeps its exact original value (no trimming, no re-parsing).
            if (Changed("vault")) s.VaultPath = _text["vault"].Text.Trim();
            if (Changed("repos")) s.ReposRoot = _text["repos"].Text.Trim();
            if (Changed("claude")) s.ClaudePath = _text["claude"].Text.Trim();
            var backend = ClaudeBackend.IsChecked == true ? "claude" : "ollama";
            if (backend != (_original.LlmBackend == "claude" ? "claude" : "ollama")) s.LlmBackend = backend; // untouched keeps the original value
            s.DefaultMode = AutoMode.IsChecked == true ? "auto" : "ask";
            s.SkipModePicker = SkipPicker.IsChecked == true;
            s.GitSync = GitSync.IsChecked == true;
            if (Changed("tools")) s.AutoAllowedTools = ViewText.ParseTools(AutoTools.Text);
            if (await _actions.SaveSettingsAsync(_original, s)) Back?.Invoke(); // on failure the edits stay on screen
        }
        catch (Exception ex)
        {
            Trace.WriteLine($"Orca: settings save failed: {ex}");
            _state.SetError(ex.Message);
        }
        finally { Main.IsEnabled = true; }
    }

    void OnProjectFolders(object sender, RoutedEventArgs e)
    {
        if (_edited == null) return;
        BuildFolderRows();
        Main.Visibility = Visibility.Collapsed;
        Folders.Visibility = Visibility.Visible;
    }

    void OnFoldersDone(object sender, RoutedEventArgs e)
    {
        Folders.Visibility = Visibility.Collapsed;
        Main.Visibility = Visibility.Visible;
    }

    void BuildFolderRows()
    {
        FolderRows.Children.Clear();
        var map = _edited!.ProjectFolders;
        NoFolders.Visibility = map.Count == 0 ? Visibility.Visible : Visibility.Collapsed;
        foreach (var project in map.Keys.OrderBy(k => k).ToList())
        {
            var box = new TextBox
            {
                Style = (Style)FindResource("FieldBox"), Text = map[project], IsReadOnly = true,
                FontFamily = (FontFamily)FindResource("MonoFont"), FontSize = 11,
            };
            AutomationProperties.SetName(box, $"Folder for {project}");
            var remove = new Button { Content = "✕", Style = (Style)FindResource("RoundAction"), Margin = new Thickness(6, 0, 0, 0) };
            AutomationProperties.SetName(remove, $"Remove {project}");
            remove.Click += (_, _) => { map.Remove(project); BuildFolderRows(); };
            var browse = Browse($"Browse {project}");
            browse.Click += (_, _) =>
            {
                if (Window.GetWindow(this) is PanelWindow p && p.PickFolder() is { } f) { map[project] = f; box.Text = f; }
            };
            var row = new DockPanel { Margin = new Thickness(0, 0, 0, 8) };
            DockPanel.SetDock(remove, Dock.Right);
            DockPanel.SetDock(browse, Dock.Right);
            row.Children.Add(remove);
            row.Children.Add(browse);
            var stack = new StackPanel();
            stack.Children.Add(new TextBlock { Text = project, FontSize = 11, Foreground = (Brush)FindResource("TextBody"), Margin = new Thickness(0, 0, 0, 3) });
            stack.Children.Add(box);
            row.Children.Add(stack);
            FolderRows.Children.Add(row);
        }
    }
}
