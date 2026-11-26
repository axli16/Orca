using System.Text.Json;
using Orca.App.Core;

namespace Orca.App.Tests;

public class AppStateTests
{
    static readonly TimeSpan T = TimeSpan.FromSeconds(5);
    static string Sess(string state) =>
        "{\"TaskID\":\"a\",\"Project\":\"Tyr\",\"Dir\":\"\",\"SessionID\":\"\",\"Mode\":\"ask\",\"State\":\"" + state + "\",\"LastLine\":\"\",\"Result\":\"\",\"IsError\":false}";
    static string Task1(string state = "") =>
        "{\"ID\":\"a\",\"Project\":\"Tyr\",\"Text\":\"t\",\"Section\":\"Active\",\"Done\":false,\"Result\":\"\",\"SessionID\":\"\",\"session\":" +
        (state == "" ? "null" : Sess(state)) + "}";
    static JsonElement J(string s) => JsonDocument.Parse(s).RootElement.Clone();
    const string Perm = "{\"ID\":\"p1\",\"TaskID\":\"a\",\"ToolName\":\"Bash\",\"Input\":{\"command\":\"x\"}}";

    static (FakeOrcad f, AppState s) Make(string tasks = "[]")
    {
        var f = new FakeOrcad();
        f.Handler = (op, _) => Task.FromResult(op == "tasks.list" ? FakeOrcad.Json(tasks)
            : op == "settings.get" ? FakeOrcad.Json("{\"default_mode\":\"ask\"}") : null);
        return (f, new AppState(f, null));
    }

    [Fact]
    public async Task ConnectLoads()
    {
        var (f, s) = Make("[" + Task1() + "]");
        await s.OnConnectedAsync().WaitAsync(T);
        Assert.True(s.Connected);
        Assert.Single(s.Tasks);
        Assert.Equal("ask", s.Settings!.DefaultMode);
        Assert.Equal(new[] { "tasks.list", "settings.get" }, f.Calls.Select(c => c.Op));
    }

    [Fact]
    public async Task ReplayedPromptIsDeduped()
    {
        var (_, s) = Make();
        await s.OnEventAsync("permission.requested", J(Perm)).WaitAsync(T);
        await s.OnEventAsync("permission.requested", J(Perm)).WaitAsync(T);
        Assert.Single(s.PromptsByTask["a"]);
    }

    [Theory]
    [InlineData("Finished")]
    [InlineData("Failed")]
    public async Task PromptsDroppedOnSessionEnd(string state)
    {
        var (_, s) = Make("[" + Task1("Running") + "]");
        await s.OnConnectedAsync().WaitAsync(T);
        await s.OnEventAsync("permission.requested", J(Perm)).WaitAsync(T);
        await s.OnEventAsync("project.needsFolder", J("{\"task_id\":\"a\",\"project\":\"Tyr\"}")).WaitAsync(T);
        await s.OnEventAsync("session.updated", J(Sess(state))).WaitAsync(T);
        Assert.False(s.PromptsByTask.ContainsKey("a"));
        Assert.DoesNotContain("a", s.FolderRequests);
    }

    [Fact]
    public async Task TasksChangedRefreshes()
    {
        var (f, s) = Make("[]");
        await s.OnConnectedAsync().WaitAsync(T);
        f.Calls.Clear();
        f.Handler = (_, _) => Task.FromResult(FakeOrcad.Json("[" + Task1() + "]"));
        await s.OnEventAsync("tasks.changed", default).WaitAsync(T);
        Assert.Equal(1, f.Count("tasks.list"));
        Assert.Single(s.Tasks);
    }

    [Fact]
    public async Task SessionUpdatedPatches()
    {
        var (f, s) = Make("[" + Task1() + "]");
        await s.OnConnectedAsync().WaitAsync(T);
        f.Calls.Clear();
        await s.OnEventAsync("session.updated", J(Sess("Running"))).WaitAsync(T);
        Assert.Equal("Running", s.Tasks[0].Session!.State);
        Assert.Empty(f.Calls);
    }

    [Fact]
    public async Task SyncStatusTracked()
    {
        var (_, s) = Make();
        await s.OnEventAsync("sync.status", J("{\"ok\":false,\"message\":\"boom\"}")).WaitAsync(T);
        Assert.Equal((false, "boom"), s.Sync);
        await s.OnEventAsync("sync.status", J("{\"ok\":true,\"message\":\"\"}")).WaitAsync(T);
        Assert.True(s.Sync.Ok);
    }

    [Fact]
    public async Task NeedsFolderEventAddsRequest()
    {
        var (_, s) = Make();
        await s.OnEventAsync("project.needsFolder", J("{\"task_id\":\"a\",\"project\":\"Tyr\"}")).WaitAsync(T);
        Assert.Contains("a", s.FolderRequests);
    }

    [Fact]
    public async Task DisconnectClearsPrompts()
    {
        var (_, s) = Make();
        await s.OnConnectedAsync().WaitAsync(T);
        await s.OnEventAsync("permission.requested", J(Perm)).WaitAsync(T);
        s.OnDisconnected();
        Assert.False(s.Connected);
        Assert.Empty(s.PromptsByTask);
    }
}
