using Orca.App.Ipc;

namespace Orca.App.Tests;

public class PipeNameTests
{
    [Fact]
    public void ReplacesBackslash() => Assert.Equal("orcad-PC_andre", PipeName.ForUser("PC\\andre"));

    [Fact]
    public void ReplacesIllegalChars() => Assert.Equal("orcad-CORP_a.b-c_d", PipeName.ForUser("CORP\\a.b-c d"));
}
