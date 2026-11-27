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
    public async Task ReconnectClearsStaleError()
    {
        var (f, s) = Make();
        await s.OnConnectedAsync().WaitAsync(T);
        f.Handler = (_, _) => throw new Ipc.OrcadException("disconnected");
        await new TaskActions(f, s).DoneAsync("a").WaitAsync(T);
        Assert.Equal("disconnected", s.LastError);
        f.Handler = (op, _) => Task.FromResult(op == "tasks.list" ? FakeOrcad.Json("[]") : FakeOrcad.Json("{\"default_mode\":\"ask\"}"));
        await s.OnConnectedAsync().WaitAsync(T);
        Assert.Null(s.LastError);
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

    [Theory]
    [InlineData("session.updated")]
    [InlineData("permission.requested")]
    [InlineData("sync.status")]
    [InlineData("project.needsFolder")]
    public async Task MalformedEventDataIsIgnored(string name)
    {
        var (_, s) = Make();
        await s.OnEventAsync(name, default).WaitAsync(T);
        await s.OnEventAsync(name, J("null")).WaitAsync(T);
        await s.OnEventAsync(name, J("\"garbage\"")).WaitAsync(T);
        await s.OnEventAsync(name, J("{}")).WaitAsync(T);
        await s.OnEventAsync(name, J("[1]")).WaitAsync(T);
        Assert.Empty(s.PromptsByTask);
        Assert.Empty(s.FolderRequests);
        Assert.Equal((true, ""), s.Sync);
    }

    [Fact]
    public async Task StaleRefreshReplyIsDropped()
    {
        var first = new TaskCompletionSource<JsonElement?>();
        var second = new TaskCompletionSource<JsonElement?>();
        var n = 0;
        var f = new FakeOrcad { Handler = (_, _) => ++n == 1 ? first.Task : second.Task };
        var s = new AppState(f, null);
        var e1 = s.OnEventAsync("tasks.changed", default);
        var e2 = s.OnEventAsync("tasks.changed", default);
        second.SetResult(FakeOrcad.Json("[" + Task1() + "]"));
        await e2.WaitAsync(T);
        first.SetResult(FakeOrcad.Json("[]"));
        await e1.WaitAsync(T);
        Assert.Single(s.Tasks);
    }

    [Fact]
    public async Task SessionForUnknownTaskRefreshes()
    {
        var (f, s) = Make("[" + Task1() + "]");
        await s.OnEventAsync("session.updated", J(Sess("Running"))).WaitAsync(T);
        Assert.Equal(1, f.Count("tasks.list"));
        Assert.Single(s.Tasks);
    }

    [Fact]
    public async Task MutationRunsOnUiContext()
    {
        using var ctx = new PumpContext();
        var f = new FakeOrcad();
        var s = new AppState(f, ctx);
        var threads = new List<int>();
        var counts = new List<int>();
        s.Changed += () => { threads.Add(Environment.CurrentManagedThreadId); counts.Add(s.PromptsByTask.Count); };
        await Task.Run(() => s.OnEventAsync("permission.requested", J(Perm))).WaitAsync(T);
        Assert.Equal(new[] { ctx.ThreadId }, threads);
        Assert.Equal(new[] { 1 }, counts);
        Assert.NotEqual(Environment.CurrentManagedThreadId, ctx.ThreadId);
    }
}

sealed class PumpContext : SynchronizationContext, IDisposable
{
    readonly System.Collections.Concurrent.BlockingCollection<Action> _q = new();
    readonly Thread _t;
    public int ThreadId => _t.ManagedThreadId;

    public PumpContext()
    {
        _t = new Thread(() => { SetSynchronizationContext(this); foreach (var a in _q.GetConsumingEnumerable()) a(); }) { IsBackground = true };
        _t.Start();
    }

    public override void Post(SendOrPostCallback d, object? state) => _q.Add(() => d(state));

    public override void Send(SendOrPostCallback d, object? state)
    {
        if (Environment.CurrentManagedThreadId == ThreadId) { d(state); return; }
        using var done = new ManualResetEventSlim();
        Exception? err = null;
        _q.Add(() => { try { d(state); } catch (Exception e) { err = e; } finally { done.Set(); } });
        done.Wait();
        if (err != null) throw err;
    }

    public void Dispose() => _q.CompleteAdding();
}
