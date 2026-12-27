// This Source Code Form is subject to the terms of the Mozilla Public License, v. 2.0.
// If a copy of the MPL was not distributed with this file, You can obtain one at https://mozilla.org/MPL/2.0/.

using System.Diagnostics;
using System.Text;
using System.Text.Json;
using System.Text.Json.Serialization;

namespace RawPhotosSync;

/// <summary>What the core (../core/main.go) wants shown.</summary>
public sealed record View(string Title, string Detail = "", bool Busy = false, double Progress = -1,
    string Ask = "", string Hint = "", string Answer = "", string Error = "", byte[]? Qr = null, string Button = "", bool Pick = false, string Place = "", bool Restart = false, string Folder = "", IReadOnlyList<LinkedPhone>? Phones = null, bool Updates = true, bool Background = false, bool Startup = false, bool Notify = true, string Note = "", IReadOnlyList<string>? Bells = null, IReadOnlyList<string>? Ring = null, string Version = "", string State = "");

/// <summary>A phone in the settings.</summary>
public sealed record LinkedPhone(string Id, string Name, string Folder, string Error);

/// <summary>What the core is told: one of these at a time.</summary>
sealed record Message(string? Text = null, string? Place = null, bool? Updates = null, bool? Background = null, bool? Startup = null,
    bool? Notify = null, string? Bell = null, string? Says = null);

/// <summary>Reads and writes them without looking at the types while it runs, because the build leaves out what isn't used.</summary>
[JsonSourceGenerationOptions(JsonSerializerDefaults.Web, DefaultIgnoreCondition = JsonIgnoreCondition.WhenWritingNull)]
[JsonSerializable(typeof(View)), JsonSerializable(typeof(Message))]
sealed partial class Lines : JsonSerializerContext;

/// <summary>Runs the core and passes views and answers between it and the window.</summary>
sealed class Core
{
    readonly Process _process;

    /// <param name="change">A setting to change first: -folder and the folder, with -phone and its id when it is for one phone, -unlink and a phone's id, or -link.</param>
    /// <param name="show">Called on a background thread; null when the core ended by itself.</param>
    public Core(string[] change, Action<View?> show)
    {
        var start = new ProcessStartInfo(Path.Combine(AppContext.BaseDirectory, "sync-core.exe"))
        {
            CreateNoWindow = true,
            RedirectStandardInput = true,
            RedirectStandardOutput = true,
            StandardInputEncoding = new UTF8Encoding(false),
            StandardOutputEncoding = Encoding.UTF8,
        };
        start.ArgumentList.Add("-app");
        start.ArgumentList.Add(Environment.ProcessPath!);
        foreach (string arg in change) start.ArgumentList.Add(arg);
        if (Environment.GetCommandLineArgs().Contains("--updated"))
        {
            start.ArgumentList.Add("-updated");
            _ = Task.Run(RemoveOldFiles);
        }
        _process = Process.Start(start)!;
        new Thread(() =>
        {
            while (_process.StandardOutput.ReadLine() is { } line) show(JsonSerializer.Deserialize(line, Lines.Default.View));
            show(null);
        }) { IsBackground = true }.Start();
    }

    public void Answer(string text) => Send(new(Text: text));

    /// <summary>The folder for the phone that was just linked, which it is still asking about.</summary>
    public void SetPlace(string place) => Send(new(Place: place));

    public void SetUpdates(bool updates) => Send(new(Updates: updates));

    public void SetBackground(bool background) => Send(new(Background: background));

    public void SetStartup(bool startup) => Send(new(Startup: startup));

    public void SetNotify(bool notify) => Send(new(Notify: notify));

    /// <summary>What a phone does with its bell (Bell.cs).</summary>
    public void Hear(string bell, string says) => Send(new(Bell: bell, Says: says));

    void Send(Message message)
    {
        try
        {
            _process.StandardInput.WriteLine(JsonSerializer.Serialize(message, Lines.Default.Message));
            _process.StandardInput.Flush();
        }
        catch (IOException) { }   // it ended; the reader says so
    }

    /// <summary>Ends it; it removes a half copied photo first.</summary>
    public async Task StopAsync()
    {
        try { _process.StandardInput.Close(); } catch (IOException) { }
        await _process.WaitForExitAsync();
    }

    /// <summary>Removes what the version before this update had unpacked, once it has closed.</summary>
    public static async Task RemoveOldFiles()
    {
        var mine = new DirectoryInfo(AppContext.BaseDirectory.TrimEnd('\\'));
        if (mine.Parent?.Parent?.Name != ".net") return;   // .net's own place for unpacked programs
        foreach (var old in mine.Parent.GetDirectories().Where(d => d.Name != mine.Name))
            for (int i = 0; i < 10; i++)
                try { old.Delete(true); break; }
                catch (Exception e) when (e is IOException or UnauthorizedAccessException) { await Task.Delay(1000); }
    }

    /// <summary>Starts the program that an update put in this one's place. False when Windows doesn't let it.</summary>
    public static bool StartUpdated(bool hidden)
    {
        var start = new ProcessStartInfo(Environment.ProcessPath!, hidden ? "--updated " + RawPhotosSync.Background.Hidden : "--updated");
        start.Environment.Remove(App.RuntimeFolder);   // the new version unpacks into another one
        try { return Process.Start(start) != null; }
        catch (System.ComponentModel.Win32Exception) { return false; }   // a virus scanner may hold it
    }
}
