// This Source Code Form is subject to the terms of the Mozilla Public License, v. 2.0.
// If a copy of the MPL was not distributed with this file, You can obtain one at https://mozilla.org/MPL/2.0/.

using System.Runtime.InteropServices;
using Microsoft.UI.Windowing;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Input;
using Microsoft.UI.Xaml.Media.Imaging;
using Microsoft.Windows.Storage.Pickers;
using Windows.System;

namespace RawPhotosSync;

public sealed partial class MainWindow : Window
{
    Core? _core;
    View _view = new("");
    int _run;
    bool _changing, _quitting;
    bool _hidden;
    Tray? _tray;
    readonly string _icon = Path.Combine(AppContext.BaseDirectory, "icon.ico");

    public MainWindow(bool hidden)
    {
        _hidden = hidden;
        InitializeComponent();
        ExtendsContentIntoTitleBar = true;
        SetTitleBar(Bar);
        AppWindow.TitleBar.PreferredTheme = TitleBarTheme.UseDefaultAppMode;
        AppWindow.SetIcon(_icon);
        BarIcon.ImageSource = new BitmapImage(new Uri(_icon));
        AppWindow.Closing += (_, e) =>
        {
            if (_quitting || !_view.Background) return;
            e.Cancel = true;
            _hidden = true;
            AppWindow.Hide();
        };
        Closed += (_, _) => _tray?.Dispose();

        double scale = GetDpiForWindow(WinRT.Interop.WindowNative.GetWindowHandle(this)) / 96.0;
        AppWindow.Resize(new((int)(520 * scale), (int)(460 * scale)));
        if (AppWindow.Presenter is OverlappedPresenter p)
        {
            p.PreferredMinimumWidth = (int)(480 * scale);
            p.PreferredMinimumHeight = (int)(320 * scale);
        }

        Start();
    }

    /// <summary>From the notification area, or when Rawzy is opened a second time.</summary>
    public void ShowAgain()
    {
        _hidden = false;
        AppWindow.Show();
        if (AppWindow.Presenter is OverlappedPresenter { State: OverlappedPresenterState.Minimized } p) p.Restore();
        Activate();
        SetForegroundWindow(WinRT.Interop.WindowNative.GetWindowHandle(this));
    }

    void Quit()
    {
        _quitting = true;
        Close();
    }

    /// <summary>The icon in the notification area and starting at sign-in follow the setting.</summary>
    void StayInBackground(bool yes)
    {
        if (yes == (_tray != null)) return;
        if (yes) _tray = new Tray(WinRT.Interop.WindowNative.GetWindowHandle(this), _icon, ShowAgain, Quit);
        else { _tray!.Dispose(); _tray = null; }
        try { RawPhotosSync.Background.StartAtSignIn(yes); }
        catch (Exception e) when (e is UnauthorizedAccessException or IOException) { }   // a managed PC may not allow it
    }

    void Start(params string[] change)
    {
        Show(new View("Starting", Busy: true, Folder: _view.Folder, Phone: _view.Phone, Updates: _view.Updates, Background: _view.Background, Version: _view.Version));
        int run = ++_run;   // an earlier core may still have something to say
        try { _core = new Core(change, v => DispatcherQueue.TryEnqueue(() => { if (run == _run) Show(v); })); }
        catch (System.ComponentModel.Win32Exception) { Show(null); }
    }

    /// <summary>Lets the person choose the folder and starts over with it.</summary>
    async Task ChooseFolderAsync()
    {
        if (_changing || _view.Restart) return;
        _changing = true;
        try
        {
            var picked = await new FolderPicker(AppWindow.Id) { CommitButtonText = "Choose folder" }.PickSingleFolderAsync();
            if (picked != null) await StartOverAsync("-folder", picked.Path);
        }
        finally { _changing = false; }
    }

    async Task StartOverAsync(params string[] change)
    {
        if (_view.Restart) return;
        _run++;
        if (_core != null) await _core.StopAsync();
        Start(change);
    }

    void Show(View? v)
    {
        if (_view.Restart) return;
        v ??= new View("Rawzy stopped", "Close it and open it again.", Folder: _view.Folder, Phone: _view.Phone, Updates: _view.Updates, Background: _view.Background, Version: _view.Version);
        bool newQuestion = v.Ask != "" && v.Ask != _view.Ask;
        _view = v;
        if (v.Restart)
        {
            Core.StartUpdated(_hidden);
            Quit();
            return;
        }
        if (Heading.Text != v.Title) Heading.Text = v.Title;
        Detail.Text = v.Detail;
        Detail.Visibility = Seen(v.Detail != "");
        Bars.IsIndeterminate = v.Busy;
        Bars.Value = Math.Max(v.Progress, 0);
        Bars.Visibility = Seen(v.Busy || v.Progress >= 0);
        Answer.Header = v.Ask;
        Answer.PlaceholderText = v.Hint;
        Question.Visibility = Seen(v.Ask != "");
        Wrong.Text = v.Error;
        Wrong.Visibility = Seen(v.Error != "");
        Answer.InputScope = new InputScope { Names = { new InputScopeName(v.Digits ? InputScopeNameValue.Number : InputScopeNameValue.Url) } };
        Code.Visibility = Seen(v.Qr != null);
        if (v.Qr != null) ShowCode(v.Qr);
        Go.Content = v.Button;
        Go.Visibility = Seen(v.Button != "");
        Go.Style = (Style)Application.Current.Resources[v.Ask != "" || v.Pick ? "AccentButtonStyle" : "DefaultButtonStyle"];
        Folder.Text = v.Folder == "" ? "" : "Photos go to " + (Path.GetFileName(v.Folder) is { Length: > 0 } name ? name : v.Folder);
        FolderPath.Text = v.Folder == "" ? "Not chosen yet" : v.Folder;
        Phone.Text = v.Phone == "" ? "None" : "Last found at " + v.Phone;
        Unlink.Visibility = Seen(v.Phone != "");
        if (Settings.Visibility == Visibility.Collapsed)   // while they are open, the person's choice counts
        {
            AutoUpdate.IsOn = v.Updates;
            InBackground.IsOn = v.Background;
        }
        if (v.Version != "")   // without one, the core hasn't said yet
        {
            StayInBackground(v.Background);
            if (_hidden && !v.Background) Quit();   // started at sign-in although it was turned off
        }
        VersionText.Text = v.Version == "" ? "" : "Version " + v.Version;
        if (newQuestion) Answer.Text = "";
        if (v.Digits) { Answer.Focus(FocusState.Programmatic); Answer.SelectAll(); }
        else if (v.Button != "") Go.Focus(FocusState.Programmatic);
    }

    static Visibility Seen(bool yes) => yes ? Visibility.Visible : Visibility.Collapsed;

    async void ShowCode(byte[] png)
    {
        var image = new BitmapImage();
        CodeImage.Source = image;
        await image.SetSourceAsync(new MemoryStream(png).AsRandomAccessStream());
    }

    async void Go_Click(object sender, RoutedEventArgs e)
    {
        if (_view.Pick) await ChooseFolderAsync(); else Send();
    }

    async void Change_Click(object sender, RoutedEventArgs e) => await ChooseFolderAsync();

    void Settings_Click(object sender, RoutedEventArgs e) => ShowSettings(true);

    void Bar_BackRequested(TitleBar sender, object args) => ShowSettings(false);

    void ShowSettings(bool yes)
    {
        Settings.Visibility = Seen(yes);
        Sync.Visibility = Foot.Visibility = Seen(!yes);
        Bar.IsBackButtonVisible = yes;
    }

    async void Unlink_Click(object sender, RoutedEventArgs e)
    {
        UnlinkFlyout.Hide();
        if (_changing) return;
        _changing = true;
        try { await StartOverAsync("-unlink"); }
        finally { _changing = false; }
    }

    void AutoUpdate_Toggled(object sender, RoutedEventArgs e)
    {
        if (Settings.Visibility == Visibility.Collapsed) return;   // Show set it
        _view = _view with { Updates = AutoUpdate.IsOn };
        _core?.SetUpdates(AutoUpdate.IsOn);
    }

    void Answer_KeyDown(object sender, KeyRoutedEventArgs e)
    {
        if (e.Key != VirtualKey.Enter) return;
        e.Handled = true;
        Send();
    }

    void Send()
    {
        if (_view.Button == "") return;
        _view = _view with { Button = "" };   // one answer for each question
        _core?.Answer(_view.Ask != "" ? Answer.Text : "");
    }

    void InBackground_Toggled(object sender, RoutedEventArgs e)
    {
        if (Settings.Visibility == Visibility.Collapsed) return;   // Show set it
        _view = _view with { Background = InBackground.IsOn };
        _core?.SetBackground(InBackground.IsOn);
        StayInBackground(InBackground.IsOn);
    }

    [DllImport("user32.dll")]
    static extern bool SetForegroundWindow(nint window);

    [DllImport("user32.dll")]
    static extern uint GetDpiForWindow(nint window);
}
