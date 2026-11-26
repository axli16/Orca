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

    // The visible panel sits below-right of the icon so the orca overlaps its top-left corner
    // (mockup: slot at -10,-4, panel 40 below the slot top); it flips when there is no room.
    public static Rect PlacePanel(Rect icon, Size panel, Rect workArea)
    {
        var left = icon.Left + 10;
        if (left + panel.Width > workArea.Right) left = icon.Right - 10 - panel.Width;
        var top = icon.Top + 44;
        if (top + panel.Height > workArea.Bottom) top = icon.Bottom - 44 - panel.Height;
        return Clamp(new Rect(left, top, panel.Width, panel.Height), workArea);
    }

    static Rect Clamp(Rect r, Rect area) => new(
        Math.Max(area.Left, Math.Min(r.X, area.Right - r.Width)),
        Math.Max(area.Top, Math.Min(r.Y, area.Bottom - r.Height)),
        r.Width, r.Height);
}
