using Orca.App.Core;

namespace Orca.App.Tests;

public class SettingsMergeTests
{
    static OrcaSettings S(params (string, string)[] folders)
    {
        var s = new OrcaSettings();
        foreach (var (k, v) in folders) s.ProjectFolders[k] = v;
        return s;
    }

    [Fact]
    public void KeepsFreshFoldersAndAppliesMode()
    {
        var orig = S(("Orca", "C:\\o")); var fresh = S(("Orca", "C:\\o"), ("Tyr", "C:\\t"));
        var ed = orig.Clone(); ed.DefaultMode = "auto";
        var r = SettingsMerge.ApplyEdits(fresh, orig, ed);
        Assert.Equal("auto", r.DefaultMode);
        Assert.Equal("C:\\t", r.ProjectFolders["Tyr"]);
    }

    [Fact]
    public void EditedFolderChangesOnlyThatKey()
    {
        var orig = S(("Orca", "C:\\o")); var fresh = S(("Orca", "C:\\o"), ("Tyr", "C:\\t"));
        var ed = orig.Clone(); ed.ProjectFolders["Orca"] = "C:\\new";
        var r = SettingsMerge.ApplyEdits(fresh, orig, ed);
        Assert.Equal("C:\\new", r.ProjectFolders["Orca"]);
        Assert.Equal("C:\\t", r.ProjectFolders["Tyr"]);
    }

    [Fact]
    public void RemovedFolderIsRemoved()
    {
        var orig = S(("Orca", "C:\\o")); var fresh = S(("Orca", "C:\\o"), ("Tyr", "C:\\t"));
        var ed = orig.Clone(); ed.ProjectFolders.Remove("Orca");
        var r = SettingsMerge.ApplyEdits(fresh, orig, ed);
        Assert.False(r.ProjectFolders.ContainsKey("Orca"));
        Assert.True(r.ProjectFolders.ContainsKey("Tyr"));
    }

    [Fact]
    public void UneditedFieldTakesFresh()
    {
        var orig = new OrcaSettings { OllamaModel = "m1" };
        var fresh = new OrcaSettings { OllamaModel = "m2", AutoAllowedTools = { "Read" } };
        var ed = orig.Clone(); ed.GitSync = true; ed.LlmBackend = "claude";
        var r = SettingsMerge.ApplyEdits(fresh, orig, ed);
        Assert.Equal("m2", r.OllamaModel);
        Assert.Equal("claude", r.LlmBackend);
        Assert.Equal(new[] { "Read" }, r.AutoAllowedTools);
        Assert.True(r.GitSync);
    }
}
