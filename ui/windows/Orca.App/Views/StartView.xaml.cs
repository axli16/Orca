using System.Windows;
using System.Windows.Controls;

namespace Orca.App.Views;

public partial class StartView : UserControl
{
    public event Action? Back;

    public StartView() => InitializeComponent();

    void OnBack(object sender, RoutedEventArgs e) => Back?.Invoke();
}
