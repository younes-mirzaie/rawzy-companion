// This Source Code Form is subject to the terms of the Mozilla Public License, v. 2.0.
// If a copy of the MPL was not distributed with this file, You can obtain one at https://mozilla.org/MPL/2.0/.

using System.Runtime.InteropServices;
using Microsoft.Win32;

namespace RawPhotosSync;

/// <summary>What staying in the background takes: one Rawzy at a time, and starting at sign-in.</summary>
static class Background
{
    /// <summary>Starts it without its window.</summary>
    public const string Hidden = "--background";
    const string RunKey = @"Software\Microsoft\Windows\CurrentVersion\Run", Name = "Rawzy";
    static Mutex? _only;   // held until this process ends
    static EventWaitHandle? _show;

    /// <summary>False when Rawzy is already running; that one then shows its window.</summary>
    /// <param name="wait">After an update, the version before is still closing.</param>
    public static bool OnlyOne(bool wait)
    {
        _only = new Mutex(false, @"Local\Rawzy");
        _show = new EventWaitHandle(false, EventResetMode.AutoReset, @"Local\Rawzy show");
        try { if (_only.WaitOne(wait ? 20000 : 0)) return true; }
        catch (AbandonedMutexException) { return true; }   // the other one crashed
        AllowSetForegroundWindow(-1);
        _show.Set();
        return false;
    }

    /// <summary>Calls back, on a background thread, each time someone opens Rawzy again.</summary>
    public static void WhenOpenedAgain(Action show) =>
        new Thread(() => { while (_show!.WaitOne()) show(); }) { IsBackground = true }.Start();

    /// <summary>Turning it off in Windows' own list of startup apps still counts.</summary>
    public static void StartAtSignIn(bool yes)
    {
        using var key = Registry.CurrentUser.CreateSubKey(RunKey);
        if (yes) key.SetValue(Name, $"\"{Environment.ProcessPath}\" {Hidden}");
        else key.DeleteValue(Name, false);
    }

    [DllImport("user32.dll")] static extern bool AllowSetForegroundWindow(int process);
}
