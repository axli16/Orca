using System.Windows;
using System.Windows.Controls;
using System.Windows.Media;
using System.Windows.Media.Animation;
using System.Windows.Media.Effects;
using Orca.App.Core;

namespace Orca.App.Views;

public partial class OrcaIcon : UserControl
{
    public static readonly DependencyProperty StateProperty = DependencyProperty.Register(
        nameof(State), typeof(IconState), typeof(OrcaIcon),
        new PropertyMetadata(IconState.Idle, (d, _) => ((OrcaIcon)d).ApplyState()));

    public static readonly DependencyProperty BadgeProperty = DependencyProperty.Register(
        nameof(Badge), typeof(int), typeof(OrcaIcon),
        new PropertyMetadata(0, (d, _) => ((OrcaIcon)d).ApplyBadge()));

    public IconState State { get => (IconState)GetValue(StateProperty); set => SetValue(StateProperty, value); }
    public int Badge { get => (int)GetValue(BadgeProperty); set => SetValue(BadgeProperty, value); }

    public OrcaIcon()
    {
        InitializeComponent();
        var b = (Rect)Resources["OrcaBounds"];
        Art.Width = b.Width;
        Art.Height = b.Height;
        Shift.X = -b.X;
        Shift.Y = -b.Y;
    }

    // Stops every animation of the old state first, so nothing ticks in Idle or Offline.
    void ApplyState()
    {
        BobMove.BeginAnimation(TranslateTransform.YProperty, null);
        BobRotate.BeginAnimation(RotateTransform.AngleProperty, null);
        WakeMove.BeginAnimation(TranslateTransform.XProperty, null);
        Swim.Effect = null;
        Wake.Visibility = Visibility.Collapsed;
        Opacity = State == IconState.Offline ? 0.4 : 1;

        switch (State)
        {
            case IconState.Running: // Bob and Wake
                var ease = new SineEase { EasingMode = EasingMode.EaseInOut };
                BobMove.BeginAnimation(TranslateTransform.YProperty, Loop(0, -4, 1.3, true, ease));
                BobRotate.BeginAnimation(RotateTransform.AngleProperty, Loop(-4, 4, 1.3, true, ease));
                Wake.Visibility = Visibility.Visible;
                WakeMove.BeginAnimation(TranslateTransform.XProperty, Loop(-1, 1, 1.4, false));
                break;
            case IconState.NeedsYou: // Glow
                var glow = new DropShadowEffect { Color = (Color)Resources["GoldColor"], ShadowDepth = 0 };
                Swim.Effect = glow;
                glow.BeginAnimation(DropShadowEffect.BlurRadiusProperty, Loop(2, 12, 0.9, true));
                glow.BeginAnimation(DropShadowEffect.OpacityProperty, Loop(0.2, 0.65, 0.9, true));
                break;
        }
    }

    // Auto-reversed loops run half the mockup cycle each way (bob 2.6 s, glow 1.8 s per full cycle).
    static DoubleAnimation Loop(double from, double to, double seconds, bool reverse, IEasingFunction? ease = null) =>
        new(from, to, TimeSpan.FromSeconds(seconds))
        {
            AutoReverse = reverse,
            RepeatBehavior = RepeatBehavior.Forever,
            EasingFunction = ease,
        };

    void ApplyBadge()
    {
        BadgeText.Text = Badge.ToString();
        BadgeHost.Visibility = Badge > 0 ? Visibility.Visible : Visibility.Collapsed;
    }
}
