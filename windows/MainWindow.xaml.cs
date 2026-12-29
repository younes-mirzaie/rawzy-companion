// This Source Code Form is subject to the terms of the Mozilla Public License, v. 2.0.
// If a copy of the MPL was not distributed with this file, You can obtain one at https://mozilla.org/MPL/2.0/.

using System.Runtime.InteropServices;
using Microsoft.UI.Windowing;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Automation.Peers;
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
    bool? _atSignIn;
    readonly Bell _bell;
    IReadOnlyList<LinkedPhone> _phones = [];
    readonly string _icon = Path.Combine(AppContext.BaseDirectory, "icon.ico");

    public MainWindow(bool hidden)
    {
        _hidden = hidden;
        InitializeComponent();
        _bell = new Bell(DispatcherQueue, (bell, says) => _core?.Hear(bell, says), ShowTip);
        ExtendsContentIntoTitleBar = true;
        SetTitleBar(Bar);
        AppWindow.TitleBar.PreferredHeightOption = TitleBarHeightOption.Tall;   // room for the settings button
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
        AppWindow.Resize(new((int)(520 * scale), (int)(520 * scale)));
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

    /// <summary>The icon in the notification area follows the setting.</summary>
    void StayInBackground(bool yes)
    {
        if (yes == (_tray != null)) return;
        if (yes) _tray = new Tray(WinRT.Interop.WindowNative.GetWindowHandle(this), _icon, ShowAgain, Quit);
        else { _tray!.Dispose(); _tray = null; }
    }

    static void StartAtSignIn(bool yes)
    {
        try { RawPhotosSync.Background.StartAtSignIn(yes); }
        catch (Exception e) when (e is UnauthorizedAccessException or IOException) { }   // a managed PC may not allow it
    }

    void ShowTip() => Tip.Text = _bell.Works ? "Turn it on in Rawzy on your phone too."
        : "Less reliable with an iPhone without Bluetooth.";

    void Start(params string[] change)
    {
        Show(new View("Starting", Busy: true, Folder: _view.Folder, Phones: _view.Phones, Updates: _view.Updates, Background: _view.Background, Startup: _view.Startup, Notify: _view.Notify, Version: _view.Version));
        int run = ++_run;   // an earlier core may still have something to say
        try { _core = new Core(change, v => DispatcherQueue.TryEnqueue(() => { if (run == _run) Show(v); })); }
        catch (System.ComponentModel.Win32Exception) { Show(null); }
        _bell.TellAgain();
    }

    /// <summary>Lets the person choose the folder, for one phone or for all to come, and starts over with it.</summary>
    async Task ChooseFolderAsync(LinkedPhone? phone = null)
    {
        if (_changing || _view.Restart) return;
        _changing = true;
        try
        {
            var picked = await PickFolderAsync();
            if (picked != null) await StartOverAsync(phone == null ? ["-folder", picked.Path] : ["-folder", picked.Path, "-phone", phone.Id]);
        }
        finally { _changing = false; }
    }

    async Task<PickFolderResult?> PickFolderAsync() =>
        await new FolderPicker(AppWindow.Id) { CommitButtonText = "Choose folder" }.PickSingleFolderAsync();

    /// <summary>For the phone that was just linked, which the core is still asking about.</summary>
    async void ChangePlace_Click(object sender, RoutedEventArgs e)
    {
        if (_changing) return;
        _changing = true;
        try
        {
            var picked = await PickFolderAsync();
            if (picked != null && _view.Place != "") _core?.SetPlace(picked.Path);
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
        v ??= new View("Rawzy Companion stopped", "Quit and reopen it.", State: "problem", Folder: _view.Folder, Phones: _view.Phones, Updates: _view.Updates, Background: _view.Background, Startup: _view.Startup, Notify: _view.Notify, Version: _view.Version);
        bool newQuestion = v.Ask != "" && v.Ask != _view.Ask;
        bool newButton = v.Button != "" && v.Button != _view.Button;   // not when only the time of the last sync changed
        if (v.Restart)
        {
            _view = v;
            if (Core.StartUpdated(_hidden))
            {
                Quit();
                return;
            }
            v = v with { Detail = "Quit and reopen it.", Busy = false, State = "done" };
        }
        _view = v;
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
        Code.Visibility = Seen(v.Qr != null);
        if (v.Qr != null) ShowCode(v.Qr);
        ShowSymbol(v);
        if (Choice.Visibility == Visibility.Collapsed) BackgroundChoice.IsOn = v.Background;
        Place.Visibility = Choice.Visibility = Seen(v.Place != "");
        PlacePath.Text = v.Place;
        Go.Content = v.Button;
        Go.Visibility = Seen(v.Button != "");
        Go.Style = (Style)Application.Current.Resources[v.Qr == null && v.Button != "Cancel" ? "AccentButtonStyle" : "DefaultButtonStyle"];
        Folder.Text = Path.GetFileName(v.Folder) is { Length: > 0 } name ? name : v.Folder;
        AutomationProperties.SetName(Folder, "Photo folder: " + Folder.Text);
        ToolTipService.SetToolTip(Folder, v.Folder);
        OpenFolder.Visibility = Seen(v.Phones is { Count: > 0 } && v.Qr == null);
        ShowFoot();
        FolderPath.Text = v.Folder == "" ? "None" : v.Folder;
        ShowPhones(v.Phones ?? []);
        if (Settings.Visibility == Visibility.Collapsed)   // while they are open, the person's choice counts
        {
            AutoUpdate.IsOn = v.Updates;
            InBackground.IsOn = v.Background;
            AtStartup.IsOn = v.Startup;
            AtStartup.IsEnabled = v.Background;
            Notes.IsOn = v.Notify;
            Notes.IsEnabled = v.Background;
        }
        else if (v.Version != "" && v.Startup != _atSignIn) AtStartup.IsOn = v.Startup;   // it comes back with the other one
        if (v.Version != "")   // without one, the core hasn't said yet
        {
            StayInBackground(v.Background);
            if (v.Startup != _atSignIn) StartAtSignIn((_atSignIn = v.Startup).Value);
            _bell.Offer(v.Bells ?? [], v.Ring ?? []);
            if (v.Note != "" && GetForegroundWindow() != WinRT.Interop.WindowNative.GetWindowHandle(this)) _tray?.Tell(v.Note);
            if (_hidden && !v.Background) Quit();   // started at sign-in although it was turned off
        }
        VersionText.Text = v.Version == "" ? "" : "Version " + v.Version;
        if (newQuestion) Answer.Text = v.Answer;
        if (newQuestion && v.Place != "") { Answer.Focus(FocusState.Programmatic); Answer.SelectAll(); }
        else if (newButton) Go.Focus(FocusState.Programmatic);
    }

    static Visibility Seen(bool yes) => yes ? Visibility.Visible : Visibility.Collapsed;

    void ShowSymbol(View v)
    {
        Symbol.Visibility = Seen(v.Qr == null);
        Symbol.Glyph = v.Pick ? "\uE8B7" : v.State switch
        {
            "done" => "\uE930",      // Completed
            "problem" => "\uE7BA",   // Warning
            "phone" => "\uE8EA",     // CellPhone
            _ => "\uE895",           // Sync
        };
        // from the resources of the theme that is on now
        Symbol.Style = (Style)Root.Resources[v.State == "problem" ? "ProblemSymbol" : "Symbol"];
    }

    void ShowFoot() => Foot.Visibility = Seen(Settings.Visibility == Visibility.Collapsed && _view.Folder != "");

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

    async void OpenFolder_Click(object sender, RoutedEventArgs e)
    {
        if (_changing) return;
        _changing = true;
        try
        {
            string folder = _view.Folder;
            if (await Task.Run(() => Directory.Exists(folder)) && await Launcher.LaunchFolderPathAsync(folder)) return;   // a network drive can take a while
            await new ContentDialog
            {
                XamlRoot = Content.XamlRoot,
                Title = "Photo folder not found",
                Content = "Connect its drive or choose another in Settings.",
                CloseButtonText = "OK"
            }.ShowAsync();
        }
        finally { _changing = false; }
    }

    async void Change_Click(object sender, RoutedEventArgs e) => await ChooseFolderAsync();

    void Settings_Click(object sender, RoutedEventArgs e) => ShowSettings(true);

    void Bar_BackRequested(TitleBar sender, object args) => ShowSettings(false);

    void ShowSettings(bool yes)
    {
        Settings.Visibility = Seen(yes);
        Sync.Visibility = OpenSettings.Visibility = Seen(!yes);
        ShowFoot();
        ShowTip();
        Bar.IsBackButtonVisible = yes;
    }

    /// <summary>A card for each linked phone. They are made anew only when something about them changed,
    /// so that a sync in the meantime doesn't close the question about unlinking.</summary>
    void ShowPhones(IReadOnlyList<LinkedPhone> phones)
    {
        FolderCard.Visibility = Seen(phones.Count == 0);   // each phone has its own folder
        LinkAnother.Visibility = Seen(phones.Count > 0);
        if (phones.SequenceEqual(_phones)) return;
        _phones = phones;
        Phones.Children.Clear();
        foreach (var p in phones)
        {
            var text = new StackPanel { VerticalAlignment = VerticalAlignment.Center };
            text.Children.Add(new TextBlock { Text = p.Name, TextTrimming = TextTrimming.CharacterEllipsis });
            text.Children.Add(new TextBlock { Text = p.Folder, TextWrapping = TextWrapping.Wrap, Style = (Style)Root.Resources["Note"] });
            if (p.Error != "") text.Children.Add(new TextBlock { Text = p.Error, TextWrapping = TextWrapping.Wrap, Style = (Style)Root.Resources["Problem"] });

            var folder = new Button { Content = "Change folder" };
            AutomationProperties.SetName(folder, "Change the folder for " + p.Name);
            folder.Click += async (_, _) => await ChooseFolderAsync(p);

            var unlink = new Button { Content = new FontIcon { Glyph = "\uECC9", FontSize = 16 }, Height = 32, Padding = new Thickness(8, 0, 8, 0) };   // RemoveFrom
            AutomationProperties.SetName(unlink, "Unlink " + p.Name);
            ToolTipService.SetToolTip(unlink, "Unlink");
            unlink.Click += async (_, _) => { if (await AskUnlinkAsync(p)) await ChangeAsync("-unlink", p.Id); };
            var buttons = new StackPanel { Orientation = Orientation.Horizontal, Spacing = 8, VerticalAlignment = VerticalAlignment.Center, Children = { folder, unlink } };
            Grid.SetColumn(buttons, 2);
            Grid.SetColumn(text, 1);
            var icon = new FontIcon { Glyph = "\uE8EA", FontSize = 20 };   // CellPhone
            AutomationProperties.SetAccessibilityView(icon, AccessibilityView.Raw);

            var card = new Grid { Style = (Style)Root.Resources["Card"] };
            card.ColumnDefinitions.Add(new ColumnDefinition { Width = GridLength.Auto });
            card.ColumnDefinitions.Add(new ColumnDefinition());
            card.ColumnDefinitions.Add(new ColumnDefinition { Width = GridLength.Auto });
            card.Children.Add(icon);
            card.Children.Add(text);
            card.Children.Add(buttons);
            Phones.Children.Add(card);
        }
    }

    async Task<bool> AskUnlinkAsync(LinkedPhone phone)
    {
        if (_changing) return false;
        _changing = true;
        try
        {
            var ask = new ContentDialog
            {
                XamlRoot = Content.XamlRoot,
                Title = "Unlink " + phone.Name + "?",
                Content = "Copied photos stay. Unlink on the phone too.",
                PrimaryButtonText = "Unlink",
                CloseButtonText = "Cancel",
                DefaultButton = ContentDialogButton.None   // a red Cancel would look like the dangerous one
            };
            bool focused = false;
            ask.GotFocus += (_, _) =>   // on Cancel at first; when it opens, the buttons may not take it yet
            {
                if (focused || FocusManager.FindLastFocusableElement(ask) is not Control cancel) return;
                focused = true;
                cancel.Focus(FocusState.Programmatic);
            };
            return await ask.ShowAsync() == ContentDialogResult.Primary;
        }
        finally { _changing = false; }
    }

    async void LinkAnother_Click(object sender, RoutedEventArgs e)
    {
        ShowSettings(false);
        await ChangeAsync("-link");
    }

    async Task ChangeAsync(params string[] change)
    {
        if (_changing) return;
        _changing = true;
        try { await StartOverAsync(change); }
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
        SetBackground(InBackground.IsOn);
        AtStartup.IsEnabled = Notes.IsEnabled = InBackground.IsOn;
        if (!InBackground.IsOn) AtStartup.IsOn = false;
    }

    void BackgroundChoice_Toggled(object sender, RoutedEventArgs e)
    {
        if (BackgroundChoice.IsOn != _view.Background) SetBackground(BackgroundChoice.IsOn);   // otherwise Show set it
    }

    void SetBackground(bool on)
    {
        _view = _view with { Background = on };
        _core?.SetBackground(on);
        StayInBackground(on);
    }

    void AtStartup_Toggled(object sender, RoutedEventArgs e)
    {
        if (Settings.Visibility == Visibility.Collapsed) return;   // Show set it
        // when syncing in the background is turned off, this only shows that it doesn't start either
        if (InBackground.IsOn) _core?.SetStartup(AtStartup.IsOn);
    }

    void Notes_Toggled(object sender, RoutedEventArgs e)
    {
        if (Settings.Visibility == Visibility.Collapsed) return;   // Show set it
        _core?.SetNotify(Notes.IsOn);
    }

    [DllImport("user32.dll")]
    static extern nint GetForegroundWindow();

    [DllImport("user32.dll")]
    static extern bool SetForegroundWindow(nint window);

    [DllImport("user32.dll")]
    static extern uint GetDpiForWindow(nint window);
}
