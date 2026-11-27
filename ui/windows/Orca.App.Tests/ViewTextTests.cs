using Orca.App.Core;

namespace Orca.App.Tests;

public class ViewTextTests
{
    [Fact]
    public void AskLine() => Assert.Equal("Ask: edits, commands and web access wait for your Allow.", ViewText.ModeLine("ask", new[] { "git" }));

    [Fact]
    public void AutoLineJoinsTools() =>
        Assert.Equal("Auto: edits and git, npm run without asking; anything else still asks.", ViewText.ModeLine("auto", new[] { "git", "npm" }));

    [Fact]
    public void ParseToolsTrimsAndDropsEmpty() =>
        Assert.Equal(new[] { "git status", "npm test" }, ViewText.ParseTools(" git status, , npm test ,"));

    [Fact]
    public void ParseToolsEmpty() => Assert.Empty(ViewText.ParseTools("  "));
}
