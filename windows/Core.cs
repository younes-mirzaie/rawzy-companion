// This Source Code Form is subject to the terms of the Mozilla Public License, v. 2.0.
// If a copy of the MPL was not distributed with this file, You can obtain one at https://mozilla.org/MPL/2.0/.

using System.Diagnostics;
using System.Text;
using System.Text.Json;

namespace RawPhotosSync;

/// <summary>What the core (../core/main.go) wants shown.</summary>
public sealed record View(string Title, string Detail = "", bool Problem = false, bool Busy = false, double Progress = -1,
    string Ask = "", bool Digits = false, string Button = "", bool Restart = false, string Folder = "", string Version = "");

/// <summary>Runs the core and passes views and answers between it and the window.</summary>
sealed class Core
{
    static readonly JsonSerializerOptions Names = new(JsonSerializerDefaults.Web);
    readonly Process _process;

    /// <param name="show">Called on a background thread; null when the core ended by itself.</param>
    public Core(Action<View?> show)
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
        if (Environment.GetCommandLineArgs().Contains("--updated")) start.ArgumentList.Add("-updated");
        _process = Process.Start(start)!;
        new Thread(() =>
        {
            while (_process.StandardOutput.ReadLine() is { } line) show(JsonSerializer.Deserialize<View>(line, Names));
            show(null);
        }) { IsBackground = true }.Start();
    }

    public void Answer(string text)
    {
        try
        {
            _process.StandardInput.WriteLine(JsonSerializer.Serialize(new { text }));
            _process.StandardInput.Flush();
        }
        catch (IOException) { }   // it ended; the reader says so
    }

    /// <summary>Starts the program that an update put in this one's place.</summary>
    public static void StartUpdated()
    {
        var start = new ProcessStartInfo(Environment.ProcessPath!, "--updated");
        start.Environment.Remove(App.RuntimeFolder);   // the new version unpacks into another one
        Process.Start(start);
    }
}
