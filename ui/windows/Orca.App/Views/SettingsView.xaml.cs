using System.Windows;
using System.Windows.Controls;

namespace Orca.App.Views;

public partial class SettingsView : UserControl
{
    public event Action? Back;

    public SettingsView() => InitializeComponent();

    void OnBack(object sender, RoutedEventArgs e) => Back?.Invoke();
}
