using System.Text.Json;
using System.Text.Json.Serialization;

namespace Orca.App.Core;

public record SessionInfo(string TaskID, string Project, string Dir, string SessionID, string Mode, string State, string LastLine, string Result, bool IsError);

public record TaskItem(string ID, string Project, string Text, string Section, bool Done, string Result, string SessionID,
    [property: JsonPropertyName("session")] SessionInfo? Session);

public record PermissionRequest(string ID, string TaskID, string ToolName, JsonElement Input);

public record PromptReply(
    [property: JsonPropertyName("prompt")] string Prompt,
    [property: JsonPropertyName("mode")] string Mode,
    [property: JsonPropertyName("skip_picker")] bool SkipPicker);

public class OrcaSettings
{
    [JsonPropertyName("vault_path")] public string VaultPath { get; set; } = "";
    [JsonPropertyName("sessions_dir")] public string SessionsDir { get; set; } = "";
    [JsonPropertyName("projects_dir")] public string ProjectsDir { get; set; } = "";
    [JsonPropertyName("repos_root")] public string ReposRoot { get; set; } = "";
    [JsonPropertyName("project_folders")] public Dictionary<string, string> ProjectFolders { get; set; } = new();
    [JsonPropertyName("ollama_url")] public string OllamaUrl { get; set; } = "";
    [JsonPropertyName("ollama_model")] public string OllamaModel { get; set; } = "";
    [JsonPropertyName("llm_backend")] public string LlmBackend { get; set; } = "";
    [JsonPropertyName("default_mode")] public string DefaultMode { get; set; } = "ask";
    [JsonPropertyName("skip_mode_picker")] public bool SkipModePicker { get; set; }
    [JsonPropertyName("auto_allowed_tools")] public List<string> AutoAllowedTools { get; set; } = new();
    [JsonPropertyName("git_sync")] public bool GitSync { get; set; }
    [JsonPropertyName("claude_path")] public string ClaudePath { get; set; } = "";

    public OrcaSettings Clone()
    {
        var c = (OrcaSettings)MemberwiseClone();
        c.ProjectFolders = new(ProjectFolders);
        c.AutoAllowedTools = new(AutoAllowedTools);
        return c;
    }
}
