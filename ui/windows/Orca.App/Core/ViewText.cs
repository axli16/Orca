namespace Orca.App.Core;

// Pure text rules for the Start and Settings views.
public static class ViewText
{
    public static string ModeLine(string mode, IEnumerable<string> autoTools) => mode == "auto"
        ? $"Auto: edits and {string.Join(", ", autoTools)} run without asking; anything else still asks."
        : "Ask: edits, commands and web access wait for your Allow.";

    // "git status, , npm test " -> ["git status", "npm test"]
    public static List<string> ParseTools(string text) =>
        text.Split(',').Select(s => s.Trim()).Where(s => s.Length > 0).ToList();
}
