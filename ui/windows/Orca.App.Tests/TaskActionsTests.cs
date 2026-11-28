using System.Text.Json;
using Orca.App.Core;
using Orca.App.Ipc;

namespace Orca.App.Tests;

public class TaskActionsTests
{
    static readonly TimeSpan T = TimeSpan.FromSeconds(5);
    const string Tasks = "[{\"ID\":\"a\",\"Project\":\"Tyr\",\"Text\":\"raw\",\"Section\":\"Active\",\"Done\":false,\"Result\":\"\",\"SessionID\":\"\",\"session\":null}]";

    static async Task<(FakeOrcad, AppState, TaskActions)> Make(Func<string, object?, Task<JsonElement?>>? h = null)
    {
        var f = new FakeOrcad();
        f.Handler = (op, a) => op == "tasks.list" ? Task.FromResult(FakeOrcad.Json(Tasks))
            : op == "settings.get" ? Task.FromResult(FakeOrcad.Json("{\"default_mode\":\"auto\"}"))
            : h?.Invoke(op, a) ?? Task.FromResult<JsonElement?>(null);
        var s = new AppState(f, null);
        await s.OnConnectedAsync().WaitAsync(T);
        f.Calls.Clear();
        return (f, s, new TaskActions(f, s));
    }

    [Fact]
    public async Task FailedActionSetsLastError()
    {
        var (_, s, a) = await Make((op, _) => throw new OrcadException("task a already Running"));
        int changed = 0; s.Changed += () => changed++;
        Assert.False(await a.StartAsync("a", "p", "ask").WaitAsync(T));
        Assert.Equal("task a already Running", s.LastError);
        Assert.True(changed > 0);
    }

    [Fact]
    public async Task SuccessClearsLastError()
    {
        var fail = true;
        var (_, s, a) = await Make((op, _) => fail ? throw new OrcadException("x") : Task.FromResult<JsonElement?>(null));
        await a.DoneAsync("a").WaitAsync(T);
        Assert.Equal("x", s.LastError);
        fail = false;
        await a.DoneAsync("a").WaitAsync(T);
        Assert.Null(s.LastError);
    }

    [Fact]
    public async Task LatePromptAfterCancelIsIgnored()
    {
        var tcs = new TaskCompletionSource<JsonElement?>();
        var (f, _, a) = await Make((op, _) => tcs.Task);
        using var cts = new CancellationTokenSource();
        var t = a.BeginStartAsync("a", cts.Token);
        cts.Cancel();
        tcs.SetResult(FakeOrcad.Json("{\"prompt\":\"p\",\"mode\":\"ask\",\"skip_picker\":false}"));
        Assert.Null(await t.WaitAsync(T));
        Assert.Equal(0, f.Count("task.start"));
    }

    [Fact]
    public async Task PromptFailureFallsBackToRawText()
    {
        var (_, s, a) = await Make((op, _) => throw new OrcadException("ollama down"));
        var r = await a.BeginStartAsync("a", default).WaitAsync(T);
        Assert.Equal(new PromptReply("raw", "auto", false), r);
        Assert.Null(s.LastError);
    }

    [Fact]
    public async Task NeedsFolderThenChooseFolderRestarts()
    {
        var first = true;
        var (f, s, a) = await Make((op, _) =>
        {
            if (op == "task.start" && first) { first = false; throw new OrcadException("needs folder"); }
            return Task.FromResult<JsonElement?>(null);
        });
        Assert.True(await a.StartAsync("a", "do it", "auto").WaitAsync(T));
        Assert.Contains("a", s.FolderRequests);
        await a.ChooseFolderAsync("a", "C:\\r").WaitAsync(T);
        Assert.Equal("project.setFolder", f.Calls[1].Op);
        Assert.Equal("{\"project\":\"Tyr\",\"folder\":\"C:\\\\r\"}", f.Calls[1].Args);
        Assert.Equal("task.start", f.Calls[2].Op);
        Assert.Equal("{\"id\":\"a\",\"prompt\":\"do it\",\"mode\":\"auto\"}", f.Calls[2].Args);
        Assert.DoesNotContain("a", s.FolderRequests);
    }

    [Fact]
    public async Task RunStartsInDefaultModeThenOpensTerminal()
    {
        var (f, _, a) = await Make();
        Assert.True(await a.RunAsync(new TaskItem("a", "Tyr", "raw", "Active", false, "", "", null)).WaitAsync(T));
        Assert.Equal(new[] { "task.start", "task.open" }, f.Calls.Select(c => c.Op));
        Assert.Equal("{\"id\":\"a\",\"minimized\":true}", f.Calls[1].Args); // opens in the background
        Assert.Equal("{\"id\":\"a\",\"prompt\":\"\",\"mode\":\"auto\"}", f.Calls[0].Args); // orcad picks the hidden prompt; settings default_mode
    }

    [Fact]
    public async Task DenySendsMessage()
    {
        var (f, _, a) = await Make();
        await a.AnswerAsync(new PermissionRequest("p1", "a", "Bash", default), false).WaitAsync(T);
        Assert.Equal(("permission.answer", "{\"id\":\"p1\",\"allow\":false,\"message\":\"Denied in Orca\"}"), f.Calls[0]);
    }

    [Fact]
    public async Task SaveSettingsFetchesFreshThenSets()
    {
        var (f, _, a) = await Make();
        var orig = new OrcaSettings { DefaultMode = "auto" };
        var edited = orig.Clone(); edited.DefaultMode = "ask"; edited.GitSync = true;
        Assert.True(await a.SaveSettingsAsync(orig, edited).WaitAsync(T));
        Assert.Equal(new[] { "settings.get", "settings.set" }, f.Calls.Select(c => c.Op));
        Assert.Contains("\"git_sync\":true", f.Calls[1].Args);
    }

    [Fact]
    public async Task ChooseFolderForMissingTaskSetsError()
    {
        var (f, s, a) = await Make();
        await a.ChooseFolderAsync("zzz", "C:\r").WaitAsync(T);
        Assert.Equal("task not found", s.LastError);
        Assert.Empty(f.Calls);
    }

    [Fact]
    public async Task ChooseFolderNeedsFolderAgainReaddsRequest()
    {
        var (_, s, a) = await Make((op, _) => op == "task.start" ? throw new OrcadException("needs folder") : Task.FromResult<JsonElement?>(null));
        Assert.True(await a.StartAsync("a", "p", "ask").WaitAsync(T)); // a folder request still counts as success
        await a.ChooseFolderAsync("a", "C:\r").WaitAsync(T);
        Assert.Null(s.LastError);
        Assert.Contains("a", s.FolderRequests);
    }

    [Fact]
    public async Task NullSettingsReplySetsErrorAndSkipsSet()
    {
        var f = new FakeOrcad();
        var s = new AppState(f, null);
        var a = new TaskActions(f, s);
        Assert.False(await a.SaveSettingsAsync(new OrcaSettings(), new OrcaSettings()).WaitAsync(T));
        Assert.Equal("settings unavailable", s.LastError);
        Assert.Equal(0, f.Count("settings.set"));
    }

    [Fact]
    public async Task LoadSettingsReturnsFreshAndFailureSetsError()
    {
        var (f, s, a) = await Make();
        Assert.Equal("auto", (await a.LoadSettingsAsync().WaitAsync(T))!.DefaultMode);
        Assert.Equal(1, f.Count("settings.get"));
        f.Handler = (_, _) => throw new OrcadException("nope");
        Assert.Null(await a.LoadSettingsAsync().WaitAsync(T));
        Assert.Equal("nope", s.LastError);
    }
}
