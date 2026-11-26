using System.Text.Json;
using Orca.App.Ipc;

namespace Orca.App.Tests;

public sealed class FakeOrcad : IOrcad
{
    public readonly List<(string Op, string Args)> Calls = new();
    public Func<string, object?, Task<JsonElement?>> Handler { get; set; } = (_, _) => Task.FromResult<JsonElement?>(null);

    public static JsonElement? Json(string json) => JsonDocument.Parse(json).RootElement.Clone();

    public Task<JsonElement?> RequestAsync(string op, object? args = null, CancellationToken ct = default)
    {
        Calls.Add((op, args == null ? "" : JsonSerializer.Serialize(args)));
        return Handler(op, args);
    }

    public int Count(string op) => Calls.Count(c => c.Op == op);
}
