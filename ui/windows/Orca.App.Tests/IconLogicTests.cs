using Orca.App.Core;

namespace Orca.App.Tests;

public class IconLogicTests
{
    [Fact] public void Offline() => Assert.Equal((IconState.Offline, 0), IconLogic.For(false, new[] { RowState.NeedsYou }, 2, 1));
    [Fact] public void NeedsYouRow() => Assert.Equal((IconState.NeedsYou, 0), IconLogic.For(true, new[] { RowState.NeedsYou }, 0, 0));
    [Fact] public void PromptsAndFolders() => Assert.Equal((IconState.NeedsYou, 3), IconLogic.For(true, new RowState[0], 2, 1));
    [Fact] public void Running() => Assert.Equal((IconState.Running, 0), IconLogic.For(true, new[] { RowState.Finished, RowState.Queued }, 0, 0));
    [Fact] public void Idle() => Assert.Equal((IconState.Idle, 0), IconLogic.For(true, new[] { RowState.NotStarted, RowState.Finished }, 0, 0));
}
