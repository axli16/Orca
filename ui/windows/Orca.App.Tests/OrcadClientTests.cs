using System.IO;
using System.IO.Pipes;
using System.Text;
using System.Text.Json;
using Orca.App.Ipc;

namespace Orca.App.Tests;

public class OrcadClientTests
{
    static readonly TimeSpan Limit = TimeSpan.FromSeconds(5);

    sealed class Harness : IAsyncDisposable
    {
        public readonly string Name = "orca-test-" + Guid.NewGuid().ToString("N");
        public readonly OrcadClient Client;
        readonly CancellationTokenSource cts = new();
        Task? run;

        public Harness()
        {
            Client = new OrcadClient(async ct =>
            {
                var c = new NamedPipeClientStream(".", Name, PipeDirection.InOut, PipeOptions.Asynchronous);
                await c.ConnectAsync(500, ct);
                return c;
            });
        }

        public void Start() => run = Client.RunAsync(cts.Token);

        public NamedPipeServerStream NewServer() => new(Name, PipeDirection.InOut, 4,
            PipeTransmissionMode.Byte, PipeOptions.Asynchronous);

        // Server up, client running and connected.
        public async Task<(NamedPipeServerStream, Peer)> Connect()
        {
            var srv = NewServer();
            Start();
            await srv.WaitForConnectionAsync().WaitAsync(Limit);
            while (!Client.IsConnected) await Task.Delay(10).WaitAsync(Limit);
            return (srv, new Peer(srv));
        }

        public async ValueTask DisposeAsync()
        {
            cts.Cancel();
            await Client.DisposeAsync();
            if (run != null) try { await run; } catch (OperationCanceledException) { }
        }
    }

    sealed class Peer(Stream s)
    {
        readonly StreamReader r = new(s, new UTF8Encoding(false));

        public async Task<JsonElement> ReadAsync() =>
            JsonDocument.Parse((await r.ReadLineAsync().WaitAsync(Limit))!).RootElement.Clone();

        public async Task WriteAsync(string line)
        {
            await s.WriteAsync(Encoding.UTF8.GetBytes(line + "\n"));
            await s.FlushAsync();
        }
    }

    [Fact]
    public async Task RequestGetsReply()
    {
        await using var h = new Harness();
        var (srv, p) = await h.Connect();
        using var _ = srv;
        var t = h.Client.RequestAsync("tasks.list");
        var req = await p.ReadAsync();
        Assert.Equal("tasks.list", req.GetProperty("op").GetString());
        Assert.Equal(1, req.GetProperty("id").GetInt32());
        await p.WriteAsync("{\"id\":1,\"ok\":true,\"result\":[]}");
        var res = await t.WaitAsync(Limit);
        Assert.Equal(JsonValueKind.Array, res!.Value.ValueKind);
        Assert.Equal(0, res.Value.GetArrayLength());
    }

    [Fact]
    public async Task RepliesMatchedById()
    {
        await using var h = new Harness();
        var (srv, p) = await h.Connect();
        using var _ = srv;
        var a = h.Client.RequestAsync("a");
        var b = h.Client.RequestAsync("b");
        var r1 = await p.ReadAsync();
        var r2 = await p.ReadAsync();
        var ids = new Dictionary<string, int>
        {
            [r1.GetProperty("op").GetString()!] = r1.GetProperty("id").GetInt32(),
            [r2.GetProperty("op").GetString()!] = r2.GetProperty("id").GetInt32(),
        };
        await p.WriteAsync($"{{\"id\":{ids["b"]},\"ok\":true,\"result\":\"B\"}}");
        await p.WriteAsync($"{{\"id\":{ids["a"]},\"ok\":true,\"result\":\"A\"}}");
        Assert.Equal("A", (await a.WaitAsync(Limit))!.Value.GetString());
        Assert.Equal("B", (await b.WaitAsync(Limit))!.Value.GetString());
    }

    [Fact]
    public async Task ErrorReplyThrows()
    {
        await using var h = new Harness();
        var (srv, p) = await h.Connect();
        using var _ = srv;
        var t = h.Client.RequestAsync("task.start", new { id = "x" });
        await p.ReadAsync();
        await p.WriteAsync("{\"id\":1,\"ok\":false,\"error\":\"needs folder\"}");
        var ex = await Assert.ThrowsAsync<OrcadException>(() => t.WaitAsync(Limit));
        Assert.Equal("needs folder", ex.Message);
    }

    [Fact]
    public async Task NonStringErrorDoesNotKillClient()
    {
        await using var h = new Harness();
        var (srv, p) = await h.Connect();
        using var _ = srv;
        var t1 = h.Client.RequestAsync("a");
        await p.ReadAsync();
        await p.WriteAsync("{\"id\":1,\"ok\":false,\"error\":5}");
        await Assert.ThrowsAsync<OrcadException>(() => t1.WaitAsync(Limit));
        Assert.True(h.Client.IsConnected);
        var t2 = h.Client.RequestAsync("b");
        await p.ReadAsync();
        await p.WriteAsync("{\"id\":2,\"ok\":true,\"result\":\"ok\"}");
        Assert.Equal("ok", (await t2.WaitAsync(Limit))!.Value.GetString());
    }

    [Fact]
    public async Task EventsAreRaised()
    {
        await using var h = new Harness();
        var got = new TaskCompletionSource<string>(TaskCreationOptions.RunContinuationsAsynchronously);
        h.Client.EventReceived += (name, _) => got.TrySetResult(name);
        var (srv, p) = await h.Connect();
        using var _ = srv;
        await p.WriteAsync("{\"event\":\"tasks.changed\",\"data\":null}");
        Assert.Equal("tasks.changed", await got.Task.WaitAsync(Limit));
    }

    [Fact]
    public async Task PendingRequestFailsOnDrop()
    {
        await using var h = new Harness();
        var (srv, p) = await h.Connect();
        var t = h.Client.RequestAsync("x");
        await p.ReadAsync();
        srv.Dispose();
        var ex = await Assert.ThrowsAsync<OrcadException>(() => t.WaitAsync(TimeSpan.FromSeconds(2)));
        Assert.Equal("disconnected", ex.Message);
    }

    [Fact]
    public async Task ReconnectsAfterDrop()
    {
        await using var h = new Harness();
        var states = new List<bool>();
        var three = new TaskCompletionSource(TaskCreationOptions.RunContinuationsAsynchronously);
        h.Client.ConnectionChanged += c =>
        {
            lock (states) { states.Add(c); if (states.Count == 3) three.TrySetResult(); }
        };
        var (srv, _) = await h.Connect();
        srv.Dispose();
        using var srv2 = h.NewServer();
        await srv2.WaitForConnectionAsync().WaitAsync(TimeSpan.FromSeconds(10));
        await three.Task.WaitAsync(Limit);
        lock (states) Assert.Equal(new[] { true, false, true }, states);
    }

    [Fact]
    public async Task RequestWhileOfflineThrows()
    {
        await using var h = new Harness();
        var ex = await Assert.ThrowsAsync<OrcadException>(() => h.Client.RequestAsync("x"));
        Assert.Equal("orcad is not running", ex.Message);
    }
}
