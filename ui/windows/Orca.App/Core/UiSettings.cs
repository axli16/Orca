using System.IO;
using System.Text.Json;

namespace Orca.App.Core;

// UI-owned settings, kept apart from orcad's settings.json.
public sealed record UiSettings(double X, double Y, bool FacingLeft = false)
{
    public static string DefaultPath { get; } =
        Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.ApplicationData), "Orca", "ui.json");

    public static UiSettings? Load(string path)
    {
        try { return JsonSerializer.Deserialize<UiSettings>(File.ReadAllText(path)); }
        catch (Exception e) when (e is IOException or JsonException or UnauthorizedAccessException) { return null; }
    }

    public void Save(string path)
    {
        Directory.CreateDirectory(Path.GetDirectoryName(path)!);
        File.WriteAllText(path, JsonSerializer.Serialize(this));
    }
}
