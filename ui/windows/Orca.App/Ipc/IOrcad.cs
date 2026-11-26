using System.Text.Json;

namespace Orca.App.Ipc;

public interface IOrcad
{
    Task<JsonElement?> RequestAsync(string op, object? args = null, CancellationToken ct = default);
}
