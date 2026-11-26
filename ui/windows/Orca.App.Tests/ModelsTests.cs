using System.Text.Json;
using Orca.App.Core;

namespace Orca.App.Tests;

public class ModelsTests
{
    [Fact]
    public void TasksList()
    {
        var json = "[{\"ID\":\"a1b2c3d4\",\"Project\":\"Orca\",\"Text\":\"Add dark mode\",\"Section\":\"Active\",\"Done\":false,\"Result\":\"\",\"SessionID\":\"\",\"session\":{\"TaskID\":\"a1b2c3d4\",\"Project\":\"Orca\",\"Dir\":\"C:\\\\Users\\\\andre\\\\GitHub\\\\Orca\",\"SessionID\":\"\",\"Mode\":\"ask\",\"State\":\"Running\",\"LastLine\":\"Reading files\",\"Result\":\"\",\"IsError\":false}}]";
        var t = JsonSerializer.Deserialize<List<TaskItem>>(json)![0];
        Assert.Equal("a1b2c3d4", t.ID);
        Assert.Equal("Add dark mode", t.Text);
        Assert.Equal("Active", t.Section);
        Assert.False(t.Done);
        Assert.Equal("Running", t.Session!.State);
        Assert.Equal("Reading files", t.Session.LastLine);
        Assert.Equal(@"C:\Users\andre\GitHub\Orca", t.Session.Dir);
    }

    [Fact]
    public void NullSession()
    {
        var t = JsonSerializer.Deserialize<TaskItem>("{\"ID\":\"x\",\"Project\":\"P\",\"Text\":\"t\",\"Section\":\"Inbox\",\"Done\":false,\"Result\":\"\",\"SessionID\":\"\",\"session\":null}")!;
        Assert.Null(t.Session);
    }

    [Fact]
    public void SettingsGet()
    {
        var json = "{\"vault_path\":\"C:\\\\Users\\\\andre\\\\GitHub\\\\Odin\",\"sessions_dir\":\"20_Memory/Sessions\",\"projects_dir\":\"10_Projects\",\"repos_root\":\"C:\\\\Users\\\\andre\\\\GitHub\",\"project_folders\":{},\"ollama_url\":\"http://100.93.71.27:11434\",\"ollama_model\":\"gemma4:e4b\",\"default_mode\":\"ask\",\"skip_mode_picker\":false,\"auto_allowed_tools\":[\"Read\",\"Grep\",\"Glob\"],\"git_sync\":true,\"claude_path\":\"claude\"}";
        var s = JsonSerializer.Deserialize<OrcaSettings>(json)!;
        Assert.Equal(@"C:\Users\andre\GitHub\Odin", s.VaultPath);
        Assert.Equal("gemma4:e4b", s.OllamaModel);
        Assert.Empty(s.ProjectFolders);
        Assert.Equal(new[] { "Read", "Grep", "Glob" }, s.AutoAllowedTools);
        Assert.True(s.GitSync);
        Assert.Equal("claude", s.ClaudePath);
        Assert.Contains("\"vault_path\"", JsonSerializer.Serialize(s));
    }

    [Fact]
    public void CloneIsDeep()
    {
        var s = new OrcaSettings();
        s.ProjectFolders["a"] = "b";
        s.AutoAllowedTools.Add("Read");
        var c = s.Clone();
        c.ProjectFolders["x"] = "y";
        c.AutoAllowedTools.Add("Grep");
        Assert.Single(s.ProjectFolders);
        Assert.Single(s.AutoAllowedTools);
    }

    [Fact]
    public void PromptReplyParses()
    {
        var r = JsonSerializer.Deserialize<PromptReply>("{\"prompt\":\"p\",\"mode\":\"ask\",\"skip_picker\":true}")!;
        Assert.Equal("p", r.Prompt);
        Assert.True(r.SkipPicker);
    }
}
