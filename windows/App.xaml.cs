// This Source Code Form is subject to the terms of the Mozilla Public License, v. 2.0.
// If a copy of the MPL was not distributed with this file, You can obtain one at https://mozilla.org/MPL/2.0/.

using Microsoft.UI.Dispatching;
using Microsoft.UI.Xaml;

namespace RawPhotosSync;

public partial class App : Application
{
    internal const string RuntimeFolder = "MICROSOFT_WINDOWSAPPRUNTIME_BASE_DIRECTORY";
    Window? _window;

    public App()
    {
        InitializeComponent();
        // so that the Windows event log names the cause
        UnhandledException += (_, e) => Environment.FailFast(e.Message, e.Exception);
    }

    protected override void OnLaunched(LaunchActivatedEventArgs args)
    {
        bool hidden = Environment.GetCommandLineArgs().Contains(Background.Hidden);
        var window = new MainWindow(hidden);
        _window = window;
        if (!hidden) window.Activate();
        Background.WhenOpenedAgain(() => window.DispatcherQueue.TryEnqueue(window.ShowAgain));
    }

    [STAThread]
    static void Main()
    {
        if (!Background.OnlyOne(Environment.GetCommandLineArgs().Contains("--updated"))) return;
        // a single exe unpacks WinUI into a folder of its own; this tells the Windows App SDK where
        Environment.SetEnvironmentVariable(RuntimeFolder, AppContext.BaseDirectory);
        WinRT.ComWrappersSupport.InitializeComWrappers();
        Start(p =>
        {
            SynchronizationContext.SetSynchronizationContext(
                new DispatcherQueueSynchronizationContext(DispatcherQueue.GetForCurrentThread()));
            _ = new App();
        });
    }
}
