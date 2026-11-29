using System.IO;
using System.Windows;
using Orca.App.Core;

namespace Orca.App.Tests;

public class PlacementTests
{
    static readonly Size Icon = new(70, 70);
    static readonly Rect A = new(0, 0, 1920, 1040);
    static readonly Rect B = new(2000, 0, 1920, 1040); // second monitor, with a gap

    [Fact] public void SmallMoveIsClick() => Assert.True(Placement.IsClick(new Point(0, 0), new Point(3, 3)));
    [Fact] public void FourDipIsDrag() => Assert.False(Placement.IsClick(new Point(0, 0), new Point(4, 0)));

    [Fact] public void ClampsBottomRight() => Assert.Equal(new Point(1850, 970), Placement.ClampToWorkArea(new Point(5000, 5000), Icon, [A]));
    [Fact] public void ClampsLeft() => Assert.Equal(new Point(0, 100), Placement.ClampToWorkArea(new Point(-200, 100), Icon, [A]));
    [Fact] public void InsideSecondMonitorStays() => Assert.Equal(new Point(2500, 300), Placement.ClampToWorkArea(new Point(2500, 300), Icon, [A, B]));
    [Fact] public void BetweenMonitorsSnapsToNearest()
    {
        Assert.Equal(new Point(2000, 100), Placement.ClampToWorkArea(new Point(1960, 100), Icon, [A, B]));
        Assert.Equal(new Point(1850, 100), Placement.ClampToWorkArea(new Point(1880, 100), Icon, [A, B]));
    }

    [Fact] public void IconIs70On1080p() => Assert.Equal(70, Placement.IconSize(A));
    [Fact] public void IconScalesWithScreenHeight() => Assert.Equal(140, Placement.IconSize(new Rect(0, 0, 3840, 2080)));
    [Fact] public void AreaAtPicksHolderElseNearest()
    {
        Assert.Equal(B, Placement.AreaAt(new Point(2500, 300), [A, B]));
        Assert.Equal(B, Placement.AreaAt(new Point(1990, 300), [A, B]));
    }

    static readonly Size Panel = new(330, 400);
    [Fact] public void PanelOffsetsScaleWithIcon() =>
        Assert.Equal(new Rect(120, 188, 330, 400), Placement.PlacePanel(new Rect(100, 100, 140, 140), Panel, A));
    static Rect IconAt(double x, double y) => new(x, y, 70, 70);

    [Fact] public void PanelBelowRight() => Assert.Equal(new Rect(110, 144, 330, 400), Placement.PlacePanel(IconAt(100, 100), Panel, A));
    [Fact] public void PanelFlipsLeft() => Assert.Equal(new Rect(1530, 144, 330, 400), Placement.PlacePanel(IconAt(1800, 100), Panel, A));
    [Fact] public void PanelFlipsUp() => Assert.Equal(new Rect(110, 526, 330, 400), Placement.PlacePanel(IconAt(100, 900), Panel, A));
    [Fact] public void PanelClamped()
    {
        var r = Placement.PlacePanel(IconAt(-50, -60), Panel, A);
        Assert.True(A.Contains(r), r.ToString());
    }

    [Fact] public void UiSettingsRoundTripAndInvalid()
    {
        var dir = Path.Combine(Path.GetTempPath(), "orca-ui-" + Guid.NewGuid());
        var path = Path.Combine(dir, "ui.json");
        try
        {
            Assert.Null(UiSettings.Load(path));
            new UiSettings(12.5, -40).Save(path);
            Assert.Equal(new UiSettings(12.5, -40), UiSettings.Load(path));
            new UiSettings(1, 2, FacingLeft: true).Save(path);
            Assert.True(UiSettings.Load(path)!.FacingLeft);
            File.WriteAllText(path, "{\"X\":1,\"Y\":2}"); // older file without facing
            Assert.Equal(new UiSettings(1, 2), UiSettings.Load(path));
            File.WriteAllText(path, "{not json");
            Assert.Null(UiSettings.Load(path));
        }
        finally { Directory.Delete(dir, true); }
    }
}
