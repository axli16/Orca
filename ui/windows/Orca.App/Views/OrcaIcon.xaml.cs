using System.Windows;
using System.Windows.Controls;
using System.Windows.Shapes;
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
        _swim = SwimPaths();
    }

    public int SwimPathCount => _swim.Length;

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

    // When the panel opens the orca swims one lap of the ring (the art is centred on the bend's centre),
    // beating its tail through the generated swim frames. Its own transform, so it stacks on the Running bob.
    public void Spin()
    {
        if (!SystemParameters.ClientAreaAnimation) return; // Windows "Animation effects" off
        SpinRotate.BeginAnimation(RotateTransform.AngleProperty,
            new DoubleAnimation(0, 360, SpinTime) { EasingFunction = new CubicEase { EasingMode = EasingMode.EaseInOut } });
        foreach (var (path, frames, _) in _swim)
            // Stop drops back to the rest pose in the XAML when the lap ends.
            path.BeginAnimation(Path.DataProperty, TailBeat(frames, SpinTime, Beats));
    }

    static ObjectAnimationUsingKeyFrames TailBeat(Geometry[] frames, TimeSpan time, int beats)
    {
        var a = new ObjectAnimationUsingKeyFrames { Duration = time, FillBehavior = FillBehavior.Stop };
        var n = beats * frames.Length;
        for (var i = 0; i < n; i++)
            a.KeyFrames.Add(new DiscreteObjectKeyFrame(frames[i % frames.Length], KeyTime.FromTimeSpan(time * i / n)));
        return a;
    }

    public static readonly TimeSpan SpinTime = TimeSpan.FromMilliseconds(600);
    const int Beats = 2; // tail beats per lap
    static readonly TimeSpan DragBeat = TimeSpan.FromMilliseconds(400), TurnTime = TimeSpan.FromMilliseconds(200);

    // Mirrored, the orca faces left; Spin then runs counter-clockwise because Mirror is the last transform.
    public bool FacingLeft { get; private set; }

    public void Face(bool left, bool animate = true)
    {
        if (left == FacingLeft) return;
        FacingLeft = left;
        double to = left ? -1 : 1;
        if (!animate || !SystemParameters.ClientAreaAnimation)
        {
            Mirror.BeginAnimation(ScaleTransform.ScaleXProperty, null);
            Mirror.ScaleX = to;
            return;
        }
        // Through 0, so the turn reads as the orca rolling round.
        Mirror.BeginAnimation(ScaleTransform.ScaleXProperty, new DoubleAnimation(to, TurnTime) { EasingFunction = new SineEase() });
    }

    bool _dragSwim;

    // While dragged the orca beats its tail and points its head along v, the smoothed drag velocity.
    public void SwimAlong(Vector v)
    {
        if (Math.Abs(v.X) > 1.5) Face(v.X < 0); // a mostly vertical drag keeps the last facing
        if (!SystemParameters.ClientAreaAnimation) return;
        if (!_dragSwim)
        {
            _dragSwim = true;
            Heading.BeginAnimation(RotateTransform.AngleProperty, null); // drop the hold of the last return to level
            foreach (var (path, _, flat) in _swim) // straight frames: the orca flattens out while dragged
            {
                var a = TailBeat(flat, DragBeat, 1);
                a.RepeatBehavior = RepeatBehavior.Forever;
                path.BeginAnimation(Path.DataProperty, a);
            }
        }
        // Angle in the unmirrored art, so up stays up after Mirror.
        Heading.Angle = Math.Clamp(Math.Atan2(v.Y, Math.Abs(v.X)) * 180 / Math.PI, -70, 70);
    }

    // Back to the rest pose, still facing the last way it swam.
    public void SwimEnd()
    {
        if (!_dragSwim) return;
        _dragSwim = false;
        foreach (var (path, _, _) in _swim) path.BeginAnimation(Path.DataProperty, null);
        Heading.BeginAnimation(RotateTransform.AngleProperty, new DoubleAnimation(0, TurnTime) { EasingFunction = new SineEase() });
    }

    static readonly string[] Parts = ["OrcaBody", "OrcaPec", "OrcaSaddle", "OrcaWhite"];

    // Every path of the art, with the lap and drag swim frames of the geometry it draws.
    (Path, Geometry[], Geometry[])[] SwimPaths()
    {
        IEnumerable<Path> All(DependencyObject d) => LogicalTreeHelper.GetChildren(d).OfType<DependencyObject>()
            .SelectMany(c => c is Path p ? [p] : All(c));
        return All(Art)
            .Select(p => (p, part: Parts.FirstOrDefault(k => ReferenceEquals(p.Data, Resources[k]))))
            .Where(x => x.part != null)
            .Select(x => (x.p, Frames(x.part + "Swim"), Frames(x.part + "Drag")))
            .ToArray();
    }

    Geometry[] Frames(string key) => ((Array)Resources[key]).Cast<Geometry>().ToArray();

    readonly (Path, Geometry[], Geometry[])[] _swim;

    // A point of the straight (drag) art, in this control's coordinates, after Heading and Mirror.
    Point ArtToLocal(Point art)
    {
        var b = (Rect)Resources["OrcaBounds"];
        var k = Math.Min(ActualWidth, ActualHeight) / b.Width; // Viewbox Uniform, art centred on (0,0)
        var t = Heading.Angle * Math.PI / 180;
        var x = art.X * Math.Cos(t) - art.Y * Math.Sin(t);
        var y = art.X * Math.Sin(t) + art.Y * Math.Cos(t);
        if (FacingLeft) x = -x;
        return new Point(ActualWidth / 2 + x * k, ActualHeight / 2 + y * k);
    }

    // Where the snout is while dragged, so the window can keep it under the cursor.
    public Point Mouth => ArtToLocal((Point)Resources["OrcaMouth"]);

    static readonly Random Rng = new();
    static readonly Brush Drop = Freeze(new SolidColorBrush(Color.FromRgb(0xdf, 0xe9, 0xf2)));
    static Brush Freeze(Brush b) { b.Freeze(); return b; }

    // A few droplets thrown up and back off the flukes, falling and fading within half a second.
    public void Splash()
    {
        if (!SystemParameters.ClientAreaAnimation || Drops.Children.Count > 30) return; // cap the live droplets
        var tail = ArtToLocal((Point)Resources["OrcaTail"]);
        var back = FacingLeft ? 1 : -1;
        for (var i = 0; i < 3; i++)
        {
            var size = 1.5 + Rng.NextDouble() * 2;
            var move = new TranslateTransform();
            var drop = new Ellipse { Width = size, Height = size, Fill = Drop, RenderTransform = move };
            Canvas.SetLeft(drop, tail.X - size / 2);
            Canvas.SetTop(drop, tail.Y - size / 2);
            Drops.Children.Add(drop);
            var time = TimeSpan.FromMilliseconds(380 + Rng.Next(160));
            var rise = 5 + Rng.NextDouble() * 9;
            move.BeginAnimation(TranslateTransform.XProperty, new DoubleAnimation(0, back * (3 + Rng.NextDouble() * 9), time));
            var arc = new DoubleAnimationUsingKeyFrames { Duration = time };
            arc.KeyFrames.Add(new EasingDoubleKeyFrame(-rise, KeyTime.FromPercent(0.4), new QuadraticEase { EasingMode = EasingMode.EaseOut }));
            arc.KeyFrames.Add(new EasingDoubleKeyFrame(rise * 0.4, KeyTime.FromPercent(1), new QuadraticEase { EasingMode = EasingMode.EaseIn }));
            move.BeginAnimation(TranslateTransform.YProperty, arc);
            var fade = new DoubleAnimation(0.9, 0, time) { EasingFunction = new QuadraticEase { EasingMode = EasingMode.EaseIn } };
            fade.Completed += (_, _) => Drops.Children.Remove(drop);
            drop.BeginAnimation(OpacityProperty, fade);
        }
    }

    void ApplyBadge()
    {
        BadgeText.Text = Badge.ToString();
        BadgeHost.Visibility = Badge > 0 ? Visibility.Visible : Visibility.Collapsed;
    }
}
