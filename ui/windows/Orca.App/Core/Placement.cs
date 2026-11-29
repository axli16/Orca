using System.Windows;

namespace Orca.App.Core;

public static class Placement
{
    public static bool IsClick(Point down, Point up) => Math.Abs(up.X - down.X) < 4 && Math.Abs(up.Y - down.Y) < 4;

    // Keeps the window fully inside a work area: the one holding it, else the nearest by centre distance.
    public static Point ClampToWorkArea(Point topLeft, Size size, IReadOnlyList<Rect> workAreas)
    {
        if (workAreas.Count == 0) return topLeft;
        var rect = new Rect(topLeft, size);
        if (workAreas.Any(a => a.Contains(rect))) return topLeft;
        var c = new Point(rect.X + size.Width / 2, rect.Y + size.Height / 2);
        var area = workAreas.MinBy(a => (new Point(a.X + a.Width / 2, a.Y + a.Height / 2) - c).LengthSquared);
        return Clamp(rect, area).TopLeft;
    }

    // The icon is 70 DIP on a 1080p screen's work area (1040 tall) and keeps that share of any other work area's height.
    public static double IconSize(Rect workArea) => Math.Round(70 * workArea.Height / 1040);

    // The work area holding p, else the nearest by centre distance.
    public static Rect AreaAt(Point p, IReadOnlyList<Rect> workAreas) =>
        workAreas.FirstOrDefault(a => a.Contains(p), workAreas.MinBy(a => (new Point(a.X + a.Width / 2, a.Y + a.Height / 2) - p).LengthSquared));

    // The visible panel sits below-right of the icon so the orca overlaps its top-left corner
    // (mockup: slot at -10,-4, panel 40 below the slot top); it flips when there is no room.
    // Offsets are for the 70 DIP icon and scale with it.
    public static Rect PlacePanel(Rect icon, Size panel, Rect workArea)
    {
        var k = icon.Height / 70;
        var left = icon.Left + 10 * k;
        if (left + panel.Width > workArea.Right) left = icon.Right - 10 * k - panel.Width;
        var top = icon.Top + 44 * k;
        if (top + panel.Height > workArea.Bottom) top = icon.Bottom - 44 * k - panel.Height;
        return Clamp(new Rect(left, top, panel.Width, panel.Height), workArea);
    }

    static Rect Clamp(Rect r, Rect area) => new(
        Math.Max(area.Left, Math.Min(r.X, area.Right - r.Width)),
        Math.Max(area.Top, Math.Min(r.Y, area.Bottom - r.Height)),
        r.Width, r.Height);
}
