namespace Orca.App.Core;

public static class SettingsMerge
{
    // settings.set is a full replace: start from fresh, overlay only what the user changed.
    public static OrcaSettings ApplyEdits(OrcaSettings fresh, OrcaSettings original, OrcaSettings edited)
    {
        var r = fresh.Clone();
        if (edited.VaultPath != original.VaultPath) r.VaultPath = edited.VaultPath;
        if (edited.SessionsDir != original.SessionsDir) r.SessionsDir = edited.SessionsDir;
        if (edited.ProjectsDir != original.ProjectsDir) r.ProjectsDir = edited.ProjectsDir;
        if (edited.ReposRoot != original.ReposRoot) r.ReposRoot = edited.ReposRoot;
        if (edited.OllamaUrl != original.OllamaUrl) r.OllamaUrl = edited.OllamaUrl;
        if (edited.OllamaModel != original.OllamaModel) r.OllamaModel = edited.OllamaModel;
        if (edited.LlmBackend != original.LlmBackend) r.LlmBackend = edited.LlmBackend;
        if (edited.DefaultMode != original.DefaultMode) r.DefaultMode = edited.DefaultMode;
        if (edited.SkipModePicker != original.SkipModePicker) r.SkipModePicker = edited.SkipModePicker;
        if (edited.GitSync != original.GitSync) r.GitSync = edited.GitSync;
        if (edited.ClaudePath != original.ClaudePath) r.ClaudePath = edited.ClaudePath;
        if (!edited.AutoAllowedTools.SequenceEqual(original.AutoAllowedTools)) r.AutoAllowedTools = new(edited.AutoAllowedTools);
        foreach (var (k, v) in edited.ProjectFolders)
            if (!original.ProjectFolders.TryGetValue(k, out var o) || o != v) r.ProjectFolders[k] = v;
        foreach (var k in original.ProjectFolders.Keys)
            if (!edited.ProjectFolders.ContainsKey(k)) r.ProjectFolders.Remove(k);
        return r;
    }
}
