using System.Text.Json;
using Orca.App.Core;

namespace Orca.App.Tests;

public class RowsTests
{
    static SessionInfo S(string state, string last = "", string result = "") => new("i", "P", "d", "", "ask", state, last, result, false);
    static TaskItem T(string id = "i", string section = "Active", bool done = false, string result = "", string sid = "", SessionInfo? s = null) =>
        new(id, "P", "text", section, done, result, sid, s);

    [Theory]
    [InlineData("NeedsYou", RowState.NeedsYou)]
    [InlineData("Running", RowState.Running)]
    [InlineData("Queued", RowState.Queued)]
    [InlineData("Finished", RowState.Finished)]
    [InlineData("Failed", RowState.Failed)]
    public void ClassifySession(string state, RowState expected) => Assert.Equal(expected, Rows.Classify(T(s: S(state)), false, false));

    [Fact]
    public void ClassifyOverrides()
    {
        Assert.Equal(RowState.NeedsYou, Rows.Classify(T(s: S("Running")), true, false));
        Assert.Equal(RowState.NeedsYou, Rows.Classify(T(), false, true));
    }

    [Fact]
    public void FolderRequestRowKeepsItsOwnActions()
    {
        var t = T();
        Assert.Equal(RowState.NeedsYou, Rows.Classify(t, false, true)); // dot and order
        Assert.Equal(new[] { RowAction.Start, RowAction.Done, RowAction.Backlog, RowAction.Delete }, Rows.ActionsFor(t, false));
        Assert.Equal(new[] { RowAction.Resume, RowAction.Start, RowAction.Done, RowAction.Delete }, Rows.ActionsFor(T(s: S("Failed")), false));
        Assert.Equal(new[] { RowAction.Watch, RowAction.Stop }, Rows.ActionsFor(T(), true)); // a prompt still means a live session
    }

    [Fact]
    public void ClassifyNoSession()
    {
        Assert.Equal(RowState.RanBefore, Rows.Classify(T(sid: "abc"), false, false));
        Assert.Equal(RowState.NotStarted, Rows.Classify(T(), false, false));
    }

    [Fact]
    public void ForTabFiltersAndOrders()
    {
        var states = new Dictionary<string, RowState>
        {
            ["a"] = RowState.Finished, ["b"] = RowState.NotStarted, ["c"] = RowState.Running,
            ["d"] = RowState.NeedsYou, ["e"] = RowState.Queued, ["f"] = RowState.NotStarted,
            ["g"] = RowState.Running, ["h"] = RowState.Running,
        };
        var all = new[]
        {
            T("a"), T("b"), T("c"), T("d"), T("e"), T("f"),
            T("g", done: true), T("h", section: "Inbox"),
        };
        var r = Rows.ForTab(all, "Active", t => states[t.ID]);
        Assert.Equal(new[] { "d", "c", "e", "b", "f", "a" }, r.Select(t => t.ID));
    }

    [Theory]
    [InlineData(RowState.NotStarted, "Active", new[] { RowAction.Start, RowAction.Done, RowAction.Backlog, RowAction.Delete })]
    [InlineData(RowState.NotStarted, "Inbox", new[] { RowAction.Start, RowAction.Keep, RowAction.Backlog, RowAction.Delete })]
    [InlineData(RowState.NotStarted, "Backlog", new[] { RowAction.Start, RowAction.Activate, RowAction.Delete })]
    [InlineData(RowState.NotStarted, "Only you", new[] { RowAction.Done, RowAction.Delete })]
    [InlineData(RowState.Running, "Active", new[] { RowAction.Watch, RowAction.Stop })]
    [InlineData(RowState.Queued, "Inbox", new[] { RowAction.Watch, RowAction.Stop })]
    [InlineData(RowState.NeedsYou, "Backlog", new[] { RowAction.Watch, RowAction.Stop })]
    [InlineData(RowState.Finished, "Active", new[] { RowAction.Resume, RowAction.Start, RowAction.Done, RowAction.Delete })]
    [InlineData(RowState.Failed, "Inbox", new[] { RowAction.Resume, RowAction.Start, RowAction.Done, RowAction.Delete })]
    [InlineData(RowState.RanBefore, "Backlog", new[] { RowAction.Resume, RowAction.Start, RowAction.Done, RowAction.Delete })]
    public void Actions(RowState s, string section, RowAction[] expected) => Assert.Equal(expected, Rows.ActionsFor(s, section));

    [Fact]
    public void MonoLines()
    {
        Assert.Equal("last", Rows.MonoLine(T(s: S("Running", last: "last")), RowState.Running));
        Assert.Equal("last", Rows.MonoLine(T(s: S("NeedsYou", last: "last")), RowState.NeedsYou));
        Assert.Equal("sr", Rows.MonoLine(T(result: "tr", s: S("Finished", result: "sr")), RowState.Finished));
        Assert.Equal("tr", Rows.MonoLine(T(result: "tr", s: S("Failed")), RowState.Failed));
        Assert.Equal("tr", Rows.MonoLine(T(result: "tr", sid: "x"), RowState.RanBefore));
        Assert.Equal("Ran before · result unknown", Rows.MonoLine(T(sid: "x"), RowState.RanBefore));
        Assert.Null(Rows.MonoLine(T(), RowState.NotStarted));
    }

    static PermissionRequest P(string tool, string json) => new("p", "t", tool, JsonDocument.Parse(json).RootElement.Clone());

    [Theory]
    [InlineData("Bash", "{\"command\":\"npm test\"}", "Bash: npm test")]
    [InlineData("Write", "{\"file_path\":\"C:\\\\x.txt\",\"content\":\"CONTENT\"}", "Write: C:\\x.txt")]
    [InlineData("WebFetch", "{\"url\":\"https://a\"}", "WebFetch: https://a")]
    [InlineData("Edit", "{\"file_path\":\"C:\\\\a.cs\",\"old_string\":\"x\",\"new_string\":\"y\"}", "Edit: C:\\a.cs")]
    [InlineData("Read", "{\"file_path\":\"C:\\\\b.md\"}", "Read: C:\\b.md")]
    [InlineData("Grep", "[]", "Grep: []")]
    [InlineData("Grep", "\"s\"", "Grep: \"s\"")]
    public void PromptSummaryKnown(string tool, string json, string expected) =>
        Assert.Equal(expected, Rows.PromptSummary(P(tool, json.Replace("CONTENT", new string('a', 10240)))));

    [Fact]
    public void PromptSummaryGrepTruncated()
    {
        var s = Rows.PromptSummary(P("Grep", "{\"pattern\":\"x\",\"path\":\"" + new string('p', 300) + "\"}"));
        Assert.StartsWith("Grep: {\"pattern\":\"x\"", s);
        Assert.Equal(160, s.Length);
        Assert.EndsWith("…", s);
    }

    [Fact]
    public void PromptSummaryGrepShort() =>
        Assert.Equal("Grep: {\"pattern\":\"x\",\"path\":\"src\"}", Rows.PromptSummary(P("Grep", "{\"pattern\":\"x\",\"path\":\"src\"}")));

    [Fact]
    public void PromptDetailFullFields()
    {
        var long_ = new string('c', 500);
        Assert.Equal(long_, Rows.PromptDetail(P("Bash", "{\"command\":\"" + long_ + "\"}")));
        Assert.Equal("C:\\x.txt", Rows.PromptDetail(P("Write", "{\"file_path\":\"C:\\\\x.txt\",\"content\":\"z\"}")));
        Assert.Equal("https://a", Rows.PromptDetail(P("WebFetch", "{\"url\":\"https://a\"}")));
    }

    [Fact]
    public void PromptDetailOtherToolIsIndentedJson()
    {
        var d = Rows.PromptDetail(P("Grep", "{\"pattern\":\"x\"}"));
        Assert.Contains("\"pattern\": \"x\"", d);
        Assert.Contains("\n", d);
        Assert.Equal("[]", Rows.PromptDetail(P("Bash", "[]")));
    }

    [Fact]
    public void PromptDetailMissingInput()
    {
        var p = JsonSerializer.Deserialize<PermissionRequest>("{\"ID\":\"p\",\"TaskID\":\"t\",\"ToolName\":\"Bash\"}")!;
        Assert.Equal("{}", Rows.PromptDetail(p));
    }

    [Fact]
    public void PromptSummaryMissingInput()
    {
        var p = JsonSerializer.Deserialize<PermissionRequest>("{\"ID\":\"p\",\"TaskID\":\"t\",\"ToolName\":\"Bash\"}")!;
        Assert.Equal("Bash: {}", Rows.PromptSummary(p));
    }
}
