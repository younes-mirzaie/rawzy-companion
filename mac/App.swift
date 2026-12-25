// This Source Code Form is subject to the terms of the Mozilla Public License, v. 2.0.
// If a copy of the MPL was not distributed with this file, You can obtain one at https://mozilla.org/MPL/2.0/.

import SwiftUI

@main
struct RawPhotosSync: App {
    @NSApplicationDelegateAdaptor(Delegate.self) var delegate
    @StateObject var core = Core()

    var body: some Scene {
        Window("Rawzy Companion", id: "main") {
            Content(core: core)
        }
        .windowResizability(.contentSize)
        Settings {
            Options(core: core)
        }
        MenuBarExtra("Rawzy Companion", systemImage: "photo.on.rectangle.angled",
                     isInserted: Binding(get: { core.page.background }, set: { _ in })) {
            MenuItems(core: core)
        }
    }
}

/// In the background, Rawzy is only in the menu bar: it leaves the Dock with its last window.
final class Delegate: NSObject, NSApplicationDelegate {
    func applicationDidFinishLaunching(_ note: Notification) {
        NotificationCenter.default.addObserver(forName: NSWindow.willCloseNotification, object: nil, queue: .main) { _ in
            DispatchQueue.main.async {
                if Core.inBackground && !Delegate.hasWindow { NSApp.setActivationPolicy(.accessory) }
            }
        }
        guard Core.startedHidden else { return }
        for window in NSApp.windows where window.styleMask.contains(.titled) { window.close() }
        NSApp.setActivationPolicy(.accessory)
    }

    static var hasWindow: Bool {
        NSApp.windows.contains { ($0.isVisible || $0.isMiniaturized) && $0.styleMask.contains(.titled) }
    }

    func applicationShouldTerminateAfterLastWindowClosed(_ app: NSApplication) -> Bool { !Core.inBackground }

    func applicationShouldHandleReopen(_ app: NSApplication, hasVisibleWindows: Bool) -> Bool {
        app.setActivationPolicy(.regular)
        return true
    }
}

struct MenuItems: View {
    @ObservedObject var core: Core
    @Environment(\.openWindow) private var openWindow

    var body: some View {
        Text(core.page.title)
        if !core.page.button.isEmpty && core.page.ask.isEmpty && !core.page.pick {
            Button(core.page.button) { core.reply("") }
        }
        Divider()
        Button("Open Rawzy Companion") {
            NSApp.setActivationPolicy(.regular)
            openWindow(id: "main")
            NSApp.activate(ignoringOtherApps: true)
        }
        Button("Quit Rawzy Companion") { NSApp.terminate(nil) }
    }
}

struct Content: View {
    @ObservedObject var core: Core
    @State private var answer = ""
    @FocusState private var typing: Bool

    var body: some View {
        let page = core.page
        VStack(alignment: .leading, spacing: 16) {
            VStack(alignment: .leading, spacing: 4) {
                Text(page.title).font(.title2.weight(.semibold))
                if !page.detail.isEmpty {
                    Text(page.detail).foregroundStyle(.secondary).textSelection(.enabled)
                }
            }
            .fixedSize(horizontal: false, vertical: true)
            if page.busy {
                ProgressView().progressViewStyle(.linear)
            } else if page.progress >= 0 {
                ProgressView(value: min(page.progress, 1))
            }
            HStack(alignment: .top, spacing: 20) {
                if let code = page.qr.flatMap(NSImage.init(data:)) {
                    Image(nsImage: code).resizable().interpolation(.none)
                        .frame(width: 176, height: 176)
                        .background(.white)
                        .clipShape(RoundedRectangle(cornerRadius: 6))
                        .accessibilityLabel("QR code for the phone")
                }
                VStack(alignment: .leading, spacing: 16) {
                    if !page.ask.isEmpty {
                        VStack(alignment: .leading, spacing: 4) {
                            Text(page.ask)
                            TextField(page.ask, text: $answer, prompt: Text(page.hint))
                                .textFieldStyle(.roundedBorder)
                                .labelsHidden()
                                .frame(maxWidth: 280)
                                .focused($typing)
                            if !page.error.isEmpty {
                                Text(page.error).font(.callout).foregroundStyle(.red)
                                    .fixedSize(horizontal: false, vertical: true)
                            }
                        }
                    }
                    if !page.place.isEmpty {
                        VStack(alignment: .leading, spacing: 4) {
                            Text("Photo folder")
                            Text(page.place).font(.callout).foregroundStyle(.secondary)
                                .lineLimit(2).truncationMode(.middle).help(page.place)
                            Button("Change…") { core.choosePlace() }.accessibilityLabel("Change the photo folder")
                        }
                    }
                    if !page.button.isEmpty {
                        Button(page.button) {
                            if page.pick { core.chooseFolder() } else { core.reply(page.ask.isEmpty ? "" : answer) }
                        }
                        .keyboardShortcut(.defaultAction)
                    }
                }
            }
            Spacer(minLength: 0)
            HStack {
                if !page.folder.isEmpty {
                    Text("Photos go to \(FileManager.default.displayName(atPath: page.folder))")
                        .lineLimit(1).truncationMode(.middle).help(page.folder)
                        .font(.caption).foregroundStyle(.secondary)
                }
                Spacer()
                SettingsButton()
            }
        }
        .padding(20)
        .frame(width: 460, height: 380, alignment: .topLeading)
        .onChange(of: page.ask) { _ in
            answer = core.page.answer
            typing = core.page.digits || !core.page.place.isEmpty
        }
    }
}

struct SettingsButton: View {
    var body: some View {
        Group {
            if #available(macOS 14, *) {
                SettingsLink { label }
            } else {
                Button { NSApp.sendAction(Selector(("showSettingsWindow:")), to: nil, from: nil) } label: { label }
            }
        }
        .buttonStyle(.borderless).help("Settings")
    }

    private var label: some View { Label("Settings", systemImage: "gearshape").labelStyle(.iconOnly) }
}

struct Options: View {
    @ObservedObject var core: Core
    @Environment(\.openWindow) private var openWindow
    @State private var unlinking: LinkedPhone?

    var body: some View {
        let page = core.page
        Form {
            Section {
                if page.phones.isEmpty {  // each phone has its own folder
                    row("Photo folder", page.folder.isEmpty ? "Not chosen yet" : page.folder) {
                        Button("Change…") { core.chooseFolder() }.accessibilityLabel("Change the photo folder")
                    }
                    row("Linked phone", "None") {}
                }
                ForEach(page.phones) { phone in
                    row(phone.name, phone.folder, error: phone.error) {
                        Button("Change Folder…") { core.chooseFolder(for: phone) }.accessibilityLabel("Change the folder for \(phone.name)")
                        Button { unlinking = phone } label: { Image(systemName: "minus.circle") }
                            .buttonStyle(.borderless).help("Unlink").accessibilityLabel("Unlink \(phone.name)")
                    }
                }
                if !page.phones.isEmpty {
                    Button("Link another phone") {
                        core.linkAnother()
                        openWindow(id: "main")  // it shows the QR code
                    }
                }
                Toggle("Update automatically", isOn: Binding(get: { page.updates }, set: { core.setUpdates($0) }))
                Toggle(isOn: Binding(get: { page.background }, set: { core.setBackground($0) })) {
                    Text("Sync in the background")
                    if core.loginRefused {
                        Text("macOS didn't let Rawzy Companion open at login. Add it in System Settings, General, Login Items.")
                    }
                }
            } footer: {
                HStack {
                    Text(page.version.isEmpty ? "" : "Version \(page.version)")
                    Link("Open source, Mozilla Public License 2.0",
                         destination: URL(string: "https://github.com/younes-mirzaie/rawzy-companion")!)
                    Spacer()
                }
                .font(.caption).foregroundStyle(.secondary)
            }
        }
        .formStyle(.grouped)
        .frame(width: 460)
        .fixedSize(horizontal: false, vertical: true)
        .confirmationDialog("Unlink \(unlinking?.name ?? "phone")?", isPresented: Binding(get: { unlinking != nil }, set: { if !$0 { unlinking = nil } }),
                            presenting: unlinking) { phone in
            Button("Unlink phone", role: .destructive) { core.unlink(phone) }
        } message: { phone in
            Text("This Mac stops syncing \(phone.name) until you link it again. Your copied photos stay. This Mac stays in the phone's list until you unlink it there too.")
        }
    }

    /// Like LabeledContent, which would have VoiceOver call the button by the row's name.
    private func row(_ name: String, _ value: String, error: String = "", @ViewBuilder button: () -> some View) -> some View {
        HStack {
            VStack(alignment: .leading, spacing: 2) {
                Text(name)
                Text(value).font(.subheadline).foregroundStyle(.secondary)
                if !error.isEmpty { Text(error).font(.subheadline).foregroundStyle(.red) }
            }
            Spacer()
            button()
        }
    }
}
