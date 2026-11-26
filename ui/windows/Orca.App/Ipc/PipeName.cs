using System.Security.Principal;
using System.Text.RegularExpressions;

namespace Orca.App.Ipc;

public static class PipeName
{
    // Mirrors orcad: Go's os/user name with chars outside [A-Za-z0-9._-] replaced by '_'.
    public static string ForUser(string identityName) =>
        "orcad-" + Regex.Replace(identityName, "[^A-Za-z0-9._-]", "_");

    public static string Current() => ForUser(WindowsIdentity.GetCurrent().Name);
}
