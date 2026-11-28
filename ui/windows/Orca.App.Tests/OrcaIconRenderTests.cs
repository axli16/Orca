using System.IO;
using System.Runtime.ExceptionServices;
using System.Windows;
using System.Windows.Media;
using System.Windows.Media.Imaging;
using Orca.App.Core;
using Orca.App.Views;

namespace Orca.App.Tests;

public class OrcaIconRenderTests
{
    static void Sta(Action a)
    {
        ExceptionDispatchInfo? err = null;
        var t = new Thread(() => { try { a(); } catch (Exception e) { err = ExceptionDispatchInfo.Capture(e); } });
        t.SetApartmentState(ApartmentState.STA);
        t.Start();
        t.Join();
        err?.Throw();
    }

    [Fact]
    public void EveryArtPathHasSwimFramesAroundTheRing() => Sta(() =>
    {
        var icon = new OrcaIcon();
        Assert.Equal(7, icon.SwimPathCount); // body x4 (two rim copies, fill, outline), fin, saddle, white
        foreach (var k in new[] { "OrcaBody", "OrcaPec", "OrcaSaddle", "OrcaWhite" })
        {
            Assert.Equal(12, ((Array)icon.Resources[k + "Swim"]).Length);
            Assert.Equal(12, ((Array)icon.Resources[k + "Drag"]).Length);
        }
        var b = (Rect)icon.Resources["OrcaBounds"];
        Assert.Equal(0, b.X + b.Width / 2, 2); // centred on the bend's centre, so the lap rotates about it
        Assert.Equal(0, b.Y + b.Height / 2, 2);
        icon.Spin(); // starts without throwing
        icon.SwimAlong(new Vector(-6, 2));
        Assert.True(icon.FacingLeft);
        icon.SwimAlong(new Vector(0.5, -8)); // mostly vertical: keeps facing left
        Assert.True(icon.FacingLeft);
        icon.SwimEnd();
        icon.SwimAlong(new Vector(6, 0));
        Assert.False(icon.FacingLeft);
        icon.Splash(); // starts without throwing
    });

    [Fact]
    public void MouthLeadsTheWayItFaces() => Sta(() =>
    {
        var icon = new OrcaIcon { Width = 70, Height = 70 };
        icon.Measure(new Size(70, 70));
        icon.Arrange(new Rect(0, 0, 70, 70));
        Assert.True(icon.Mouth.X > 55, $"mouth {icon.Mouth}"); // right-hand edge when facing right
        Assert.InRange(icon.Mouth.Y, 30, 40);
        icon.Face(true, animate: false);
        Assert.True(icon.Mouth.X < 15, $"mouth {icon.Mouth}");
    });

    [Fact]
    public void RendersIdleOrca() => Sta(() =>
    {
        var icon = new OrcaIcon { Width = 140, Height = 140, State = IconState.Idle };
        icon.Measure(new Size(140, 140));
        icon.Arrange(new Rect(0, 0, 140, 140));
        icon.UpdateLayout();
        var rtb = new RenderTargetBitmap(140, 140, 96, 96, PixelFormats.Pbgra32);
        rtb.Render(icon);

        var enc = new PngBitmapEncoder();
        enc.Frames.Add(BitmapFrame.Create(rtb));
        using (var f = File.Create(Path.Combine(AppContext.BaseDirectory, "orca-icon.png"))) enc.Save(f);

        var bmp = new FormatConvertedBitmap(rtb, PixelFormats.Bgra32, null, 0);
        var px = new byte[140 * 140 * 4];
        bmp.CopyPixels(px, 140 * 4, 0);
        int opaque = 0; var gold = false;
        for (var i = 0; i < px.Length; i += 4)
        {
            byte b = px[i], g = px[i + 1], r = px[i + 2], a = px[i + 3];
            if (a > 0) opaque++;
            if (a > 0 && r > 150 && g > 120 && b < 120) gold = true;
        }
        Assert.True(opaque >= 140 * 140 * 0.15, $"only {opaque} non-transparent pixels");
        Assert.True(gold, "no gold-ish pixel");
    });

    static byte[] Render(OrcaIcon icon)
    {
        icon.Measure(new Size(140, 140));
        icon.Arrange(new Rect(0, 0, 140, 140));
        icon.UpdateLayout();
        var rtb = new RenderTargetBitmap(140, 140, 96, 96, PixelFormats.Pbgra32);
        rtb.Render(icon);
        var px = new byte[140 * 140 * 4];
        rtb.CopyPixels(px, 140 * 4, 0);
        return px;
    }

    [Fact]
    public void FacingLeftIsTheMirrorImage() => Sta(() =>
    {
        var right = Render(new OrcaIcon { Width = 140, Height = 140 });
        var icon = new OrcaIcon { Width = 140, Height = 140 };
        icon.Face(true, animate: false);
        var left = Render(icon);
        int off = 0, lit = 0;
        for (var y = 0; y < 140; y++)
            for (var x = 0; x < 140; x++)
            {
                var a = right[(y * 140 + x) * 4 + 3];
                var b = left[(y * 140 + 139 - x) * 4 + 3];
                if (a > 0) lit++;
                if (Math.Abs(a - b) > 40) off++;
            }
        Assert.True(lit > 0);
        Assert.True(off < lit / 50, $"{off} of {lit} pixels differ from the mirror");
    });
}
