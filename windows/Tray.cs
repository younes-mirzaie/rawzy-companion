// This Source Code Form is subject to the terms of the Mozilla Public License, v. 2.0.
// If a copy of the MPL was not distributed with this file, You can obtain one at https://mozilla.org/MPL/2.0/.

using System.Runtime.InteropServices;

namespace RawPhotosSync;

/// <summary>The icon in the notification area while Rawzy syncs in the background. WinUI has none of
/// its own, so this is Windows' own icon and menu.</summary>
sealed class Tray : IDisposable
{
    const uint Called = 0x8001, OpenItem = 1, QuitItem = 2;
    readonly nint _window;
    readonly Action _open, _quit;
    readonly WindowProc _proc;   // held here, because Windows keeps only a pointer to it
    readonly uint _taskbarCreated = RegisterWindowMessageW("TaskbarCreated");
    IconData _icon;

    public Tray(nint window, string icon, Action open, Action quit)
    {
        (_window, _open, _quit, _proc) = (window, open, quit, Proc);
        int side = GetSystemMetricsForDpi(49, GetDpiForWindow(window));   // SM_CXSMICON
        _icon = new IconData
        {
            Size = (uint)Marshal.SizeOf<IconData>(),
            Window = window,
            Id = 1,
            Flags = 1 | 2 | 4 | 0x80,   // message, icon, tip, and the tip shown as usual
            Message = Called,
            Icon = LoadImageW(0, icon, 1, side, side, 0x10),   // an icon from a file
            Tip = "Rawzy Companion",
            Version = 4,
        };
        SetWindowSubclass(window, _proc, 1, 0);
        Add();
    }

    /// <summary>Windows shows it as a notification, unless the person turned those off.</summary>
    public void Tell(string text)
    {
        var icon = _icon;
        icon.Flags = 0x10;   // the text of a notification
        icon.Info = text;
        icon.InfoTitle = "Rawzy Companion";
        icon.InfoFlags = 0x80;   // not while the person is busy
        Shell_NotifyIconW(1, ref icon);
    }

    void Add()
    {
        Shell_NotifyIconW(0, ref _icon);
        Shell_NotifyIconW(4, ref _icon);   // the newer behavior, with the keyboard
    }

    public void Dispose()
    {
        Shell_NotifyIconW(2, ref _icon);
        RemoveWindowSubclass(_window, _proc, 1);
        DestroyIcon(_icon.Icon);
    }

    nint Proc(nint window, uint message, nint w, nint l, nuint id, nuint data)
    {
        if (message == _taskbarCreated) Add();   // Explorer started again
        else if (message == Called)
        {
            switch ((uint)l & 0xffff)
            {
                case 0x400: case 0x401: case 0x405: _open(); break;   // clicked, chosen with the keyboard, or its notification clicked
                case 0x7b: Menu((short)w, (short)(w >> 16)); break;
            }
            return 0;
        }
        return DefSubclassProc(window, message, w, l);
    }

    void Menu(int x, int y)
    {
        nint menu = CreatePopupMenu();
        AppendMenuW(menu, 0, OpenItem, "Open Rawzy Companion");
        AppendMenuW(menu, 0, QuitItem, "Quit");
        SetMenuDefaultItem(menu, OpenItem, 0);
        SetForegroundWindow(_window);   // or the menu stays when one clicks elsewhere
        uint chosen = TrackPopupMenuEx(menu, 0x100 | 2, x, y, _window, 0);   // return the choice; either button
        DestroyMenu(menu);
        if (chosen == OpenItem) _open();
        else if (chosen == QuitItem) _quit();
    }

    delegate nint WindowProc(nint window, uint message, nint w, nint l, nuint id, nuint data);

    [StructLayout(LayoutKind.Sequential, CharSet = CharSet.Unicode)]
    struct IconData
    {
        public uint Size;
        public nint Window;
        public uint Id, Flags, Message;
        public nint Icon;
        [MarshalAs(UnmanagedType.ByValTStr, SizeConst = 128)] public string Tip;
        public uint State, StateMask;
        [MarshalAs(UnmanagedType.ByValTStr, SizeConst = 256)] public string Info;
        public uint Version;
        [MarshalAs(UnmanagedType.ByValTStr, SizeConst = 64)] public string InfoTitle;
        public uint InfoFlags;
        public Guid Item;
        public nint BalloonIcon;
    }

    [DllImport("shell32.dll", CharSet = CharSet.Unicode)] static extern bool Shell_NotifyIconW(uint what, ref IconData icon);
    [DllImport("comctl32.dll")] static extern bool SetWindowSubclass(nint window, WindowProc proc, nuint id, nuint data);
    [DllImport("comctl32.dll")] static extern bool RemoveWindowSubclass(nint window, WindowProc proc, nuint id);
    [DllImport("comctl32.dll")] static extern nint DefSubclassProc(nint window, uint message, nint w, nint l);
    [DllImport("user32.dll", CharSet = CharSet.Unicode)] static extern uint RegisterWindowMessageW(string name);
    [DllImport("user32.dll", CharSet = CharSet.Unicode)] static extern nint LoadImageW(nint module, string name, uint type, int width, int height, uint how);
    [DllImport("user32.dll")] static extern bool DestroyIcon(nint icon);
    [DllImport("user32.dll")] static extern int GetSystemMetricsForDpi(int index, uint dpi);
    [DllImport("user32.dll")] static extern uint GetDpiForWindow(nint window);
    [DllImport("user32.dll")] static extern nint CreatePopupMenu();
    [DllImport("user32.dll", CharSet = CharSet.Unicode)] static extern bool AppendMenuW(nint menu, uint flags, nuint id, string text);
    [DllImport("user32.dll")] static extern bool SetMenuDefaultItem(nint menu, uint item, uint byPosition);
    [DllImport("user32.dll")] static extern uint TrackPopupMenuEx(nint menu, uint flags, int x, int y, nint window, nint area);
    [DllImport("user32.dll")] static extern bool DestroyMenu(nint menu);
    [DllImport("user32.dll")] static extern bool SetForegroundWindow(nint window);
}
