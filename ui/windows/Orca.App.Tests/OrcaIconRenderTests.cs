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
            Assert.Equal(12, ((Array)icon.Resources[k + "Swim"]).Length);
        var b = (Rect)icon.Resources["OrcaBounds"];
        Assert.Equal(0, b.X + b.Width / 2, 2); // centred on the bend's centre, so the lap rotates about it
        Assert.Equal(0, b.Y + b.Height / 2, 2);
        icon.Spin(); // starts without throwing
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
}
