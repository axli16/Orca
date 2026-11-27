using Orca.App.Core;
using Orca.App.Ipc;

namespace Orca.App.Tests;

public class StateTasksTests
{
    static readonly TimeSpan T = TimeSpan.FromSeconds(5);

    [Fact]
    public async Task AnyFailureIsShownNotThrown()
    {
        var s = new AppState(new FakeOrcad(), null);
        Assert.False(await StateTasks.ObserveAsync(s, Task.FromException(new InvalidOperationException("boom"))).WaitAsync(T));
        Assert.Equal("boom", s.LastError);
    }

    [Fact]
    public async Task FailedConnectRetriesOnce()
    {
        var f = new FakeOrcad();
        var fail = true;
        f.Handler = (op, _) => op == "tasks.list" && fail ? throw new OrcadException("down")
            : Task.FromResult(op == "tasks.list" ? FakeOrcad.Json("[]") : FakeOrcad.Json("{\"default_mode\":\"ask\"}"));
        var s = new AppState(f, null);
        var run = StateTasks.ConnectAsync(s, TimeSpan.FromMilliseconds(50));
        fail = false;
        await run.WaitAsync(T);
        Assert.Null(s.LastError); // the successful retry clears it
        Assert.Equal(2, f.Count("tasks.list"));
        Assert.NotNull(s.Settings);
    }

    [Fact]
    public async Task NoRetryAfterDisconnect()
    {
        var f = new FakeOrcad { Handler = (_, _) => throw new OrcadException("down") };
        var s = new AppState(f, null);
        var run = StateTasks.ConnectAsync(s, TimeSpan.FromMilliseconds(50));
        s.OnDisconnected();
        await run.WaitAsync(T);
        Assert.Equal(1, f.Count("tasks.list"));
    }
}
