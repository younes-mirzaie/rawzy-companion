// This Source Code Form is subject to the terms of the Mozilla Public License, v. 2.0.
// If a copy of the MPL was not distributed with this file, You can obtain one at https://mozilla.org/MPL/2.0/.

using System.Runtime.InteropServices;
using Microsoft.UI.Windowing;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Input;
using Microsoft.UI.Xaml.Media.Imaging;
using Windows.System;

namespace RawPhotosSync;

public sealed partial class MainWindow : Window
{
    Core? _core;
    View _view = new("");

    public MainWindow()
    {
        InitializeComponent();
        ExtendsContentIntoTitleBar = true;
        SetTitleBar(Bar);
        AppWindow.TitleBar.PreferredTheme = TitleBarTheme.UseDefaultAppMode;
        string icon = Path.Combine(AppContext.BaseDirectory, "icon.ico");
        AppWindow.SetIcon(icon);
        BarIcon.ImageSource = new BitmapImage(new Uri(icon));

        double scale = GetDpiForWindow(WinRT.Interop.WindowNative.GetWindowHandle(this)) / 96.0;
        AppWindow.Resize(new((int)(480 * scale), (int)(360 * scale)));
        if (AppWindow.Presenter is OverlappedPresenter p)
        {
            p.PreferredMinimumWidth = (int)(320 * scale);
            p.PreferredMinimumHeight = (int)(320 * scale);
        }

        Show(new View("Starting", Busy: true));
        try { _core = new Core(v => DispatcherQueue.TryEnqueue(() => Show(v))); }
        catch (System.ComponentModel.Win32Exception) { Show(null); }
    }

    void Show(View? v)
    {
        if (_view.Restart) return;
        v ??= new View("Raw Photos Sync stopped", "Close it and open it again.", Folder: _view.Folder, Version: _view.Version);
        bool newQuestion = v.Ask != "" && (v.Ask != _view.Ask || _view.Button == "");
        _view = v;
        if (v.Restart)
        {
            Core.StartUpdated();
            Close();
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
        Go.Content = v.Button;
        Go.Visibility = Seen(v.Button != "");
        Go.Style = (Style)Application.Current.Resources[v.Ask != "" ? "AccentButtonStyle" : "DefaultButtonStyle"];
        Folder.Text = v.Folder == "" ? "" : "Photos go to " + (Path.GetFileName(v.Folder) is { Length: > 0 } name ? name : v.Folder);
        ToolTipService.SetToolTip(Folder, v.Folder);
        VersionText.Text = v.Version == "" ? "" : "Version " + v.Version;
        if (newQuestion) Answer.Text = "";
        if (v.Digits) { Answer.Focus(FocusState.Programmatic); Answer.SelectAll(); }
        else if (v.Button != "") Go.Focus(FocusState.Programmatic);
    }

    static Visibility Seen(bool yes) => yes ? Visibility.Visible : Visibility.Collapsed;

    void Go_Click(object sender, RoutedEventArgs e) => Send();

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

    [DllImport("user32.dll")]
    static extern uint GetDpiForWindow(nint window);
}
