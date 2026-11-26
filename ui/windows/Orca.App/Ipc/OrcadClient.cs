using System.Collections.Concurrent;
using System.IO;
using System.IO.Pipes;
using System.Text;
using System.Text.Json;

namespace Orca.App.Ipc;

public sealed class OrcadClient : IOrcad, IAsyncDisposable
{
    static readonly TimeSpan[] Backoff = [TimeSpan.FromSeconds(1), TimeSpan.FromSeconds(2), TimeSpan.FromSeconds(5)];

    readonly Func<CancellationToken, Task<Stream>> connect;
    readonly ConcurrentDictionary<int, TaskCompletionSource<JsonElement?>> pending = new();
    readonly SemaphoreSlim writeLock = new(1);
    readonly object sync = new();
    readonly CancellationTokenSource stop = new();
    Stream? stream; // guarded by sync
    int nextId;

    public event Action<string, JsonElement>? EventReceived;
    public event Action<bool>? ConnectionChanged;

    public OrcadClient(Func<CancellationToken, Task<Stream>> connect) => this.connect = connect;

    public static OrcadClient ForCurrentUser() => new(async ct =>
    {
        var pipe = new NamedPipeClientStream(".", PipeName.Current(), PipeDirection.InOut, PipeOptions.Asynchronous);
        try { await pipe.ConnectAsync(1000, ct); }
        catch { pipe.Dispose(); throw; }
        return pipe;
    });

    public bool IsConnected { get { lock (sync) return stream != null; } }

    public async Task RunAsync(CancellationToken ct)
    {
        using var linked = CancellationTokenSource.CreateLinkedTokenSource(ct, stop.Token);
        var token = linked.Token;
        var failures = 0;
        try
        {
            while (!token.IsCancellationRequested)
            {
                Stream s;
                try { s = await connect(token); }
                catch (OperationCanceledException) when (token.IsCancellationRequested) { return; }
                catch
                {
                    await Task.Delay(Backoff[Math.Min(failures++, Backoff.Length - 1)], token);
                    continue;
                }
                failures = 0;
                await using (s)
                {
                    lock (sync) stream = s;
                    Notify(true);
                    try { await ReadLoop(s, token); }
                    catch { } // any read failure: drop, fail pending, reconnect
                    Drop();
                }
                Notify(false);
                if (!token.IsCancellationRequested)
                {
                    await Task.Delay(Backoff[0], token);
                    failures = 1; // next failed connect waits 2 s, then 5 s
                }
            }
        }
        catch (OperationCanceledException) { }
        finally { Drop(); }
    }

    void Notify(bool up)
    {
        try { ConnectionChanged?.Invoke(up); }
        catch { /* a faulty subscriber must not kill the reconnect loop */ }
    }

    async Task ReadLoop(Stream s, CancellationToken ct)
    {
        using var reader = new StreamReader(s, new UTF8Encoding(false), false, 4096, leaveOpen: true);
        while (await reader.ReadLineAsync(ct) is { } line)
        {
            JsonElement root;
            try { root = JsonDocument.Parse(line).RootElement; }
            catch (JsonException) { continue; }
            if (root.ValueKind != JsonValueKind.Object) continue;

            if (root.TryGetProperty("event", out var ev) && ev.ValueKind == JsonValueKind.String)
            {
                root.TryGetProperty("data", out var data);
                try { EventReceived?.Invoke(ev.GetString()!, data); }
                catch { /* a faulty subscriber must not kill the connection */ }
            }
            else if (root.TryGetProperty("id", out var idEl) && idEl.TryGetInt32(out var id)
                     && pending.TryRemove(id, out var tcs))
            {
                if (root.TryGetProperty("ok", out var ok) && ok.ValueKind == JsonValueKind.True)
                {
                    var has = root.TryGetProperty("result", out var r) && r.ValueKind != JsonValueKind.Null;
                    tcs.TrySetResult(has ? r : null);
                }
                else
                {
                    var msg = root.TryGetProperty("error", out var e)
                        ? (e.ValueKind == JsonValueKind.String ? e.GetString() : e.ToString()) : null;
                    tcs.TrySetException(new OrcadException(msg ?? "request failed"));
                }
            }
        }
    }

    // Marks the connection gone and fails everything waiting on it.
    void Drop()
    {
        List<TaskCompletionSource<JsonElement?>> waiting;
        lock (sync)
        {
            stream = null;
            waiting = pending.Values.ToList();
            pending.Clear();
        }
        foreach (var t in waiting) t.TrySetException(new OrcadException("disconnected"));
    }

    public async Task<JsonElement?> RequestAsync(string op, object? args = null, CancellationToken ct = default)
    {
        var id = Interlocked.Increment(ref nextId);
        var tcs = new TaskCompletionSource<JsonElement?>(TaskCreationOptions.RunContinuationsAsynchronously);
        Stream s;
        lock (sync)
        {
            s = stream ?? throw new OrcadException("orcad is not running");
            pending[id] = tcs;
        }

        var msg = new Dictionary<string, object?> { ["id"] = id, ["op"] = op };
        if (args != null) msg["args"] = args;
        var bytes = JsonSerializer.SerializeToUtf8Bytes(msg).Append((byte)'\n').ToArray();

        using var reg = ct.Register(() => { pending.TryRemove(id, out _); tcs.TrySetCanceled(ct); });
        try
        {
            await writeLock.WaitAsync(ct);
            try { await s.WriteAsync(bytes, CancellationToken.None); await s.FlushAsync(CancellationToken.None); } // never cancel mid-line
            finally { writeLock.Release(); }
        }
        catch (Exception e) when (e is IOException or ObjectDisposedException)
        {
            pending.TryRemove(id, out _);
            throw new OrcadException("disconnected");
        }
        catch
        {
            pending.TryRemove(id, out _);
            throw;
        }
        return await tcs.Task;
    }

    public ValueTask DisposeAsync()
    {
        stop.Cancel();
        Drop();
        return ValueTask.CompletedTask;
    }
}
