// This Source Code Form is subject to the terms of the Mozilla Public License, v. 2.0.
// If a copy of the MPL was not distributed with this file, You can obtain one at https://mozilla.org/MPL/2.0/.

import SwiftUI

@main
struct RawPhotosSync: App {
    @NSApplicationDelegateAdaptor(Delegate.self) var delegate
    @StateObject private var core = Core()

    var body: some Scene {
        Window("Rawzy Companion", id: "main") {
            Content(core: core)
        }
        .windowResizability(.contentSize)
        Settings {
            Options(core: core, bell: core.bell)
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

    @MainActor static var hasWindow: Bool {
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
            Button(core.page.button.capitalized) { core.reply("") }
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

extension Color {
    /// Rawzy's red, also when another accent color is chosen in System Settings.
    static let rawzy = Color("AccentColor")
}

struct Content: View {
    @ObservedObject var core: Core
    @State private var answer = ""
    @State private var missing = false
    @FocusState private var typing: Bool

    var body: some View {
        let page = core.page
        VStack(spacing: 20) {
            if let code = page.qr.flatMap(NSImage.init(data:)) {
                Image(nsImage: code).resizable().interpolation(.none)
                    .frame(width: 200, height: 200)
                    .background(.white)
                    .clipShape(RoundedRectangle(cornerRadius: 12, style: .continuous))
                    .accessibilityLabel("QR code for the phone")
            } else {
                Image(systemName: symbol(page)).font(.system(size: 44))
                    .symbolRenderingMode(.hierarchical)
                    .foregroundStyle(page.state == "problem" ? Color.orange : .rawzy)
                    .frame(height: 52)
                    .accessibilityHidden(true)
            }
            VStack(spacing: 6) {
                Text(page.title).font(.title2.weight(.semibold))
                if !page.detail.isEmpty {
                    Text(page.detail).foregroundStyle(.secondary).monospacedDigit().textSelection(.enabled)
                }
            }
            .multilineTextAlignment(.center)
            .frame(maxWidth: 360)
            .fixedSize(horizontal: false, vertical: true)
            if page.busy {
                ProgressView().progressViewStyle(.linear).tint(.rawzy).frame(width: 280)
            } else if page.progress >= 0 {
                ProgressView(value: min(page.progress, 1)).tint(.rawzy).frame(width: 280)
            }
            if !page.ask.isEmpty { questions(page) }
            if !page.button.isEmpty { button(page) }
        }
        .padding(20)
        .frame(width: 480, height: 420)
        .overlay(alignment: .bottom) {
            if !page.folder.isEmpty {
                HStack(spacing: 12) {
                    Label(FileManager.default.displayName(atPath: page.folder), systemImage: "folder")
                        .lineLimit(1).truncationMode(.middle).help(page.folder)
                        .font(.callout).foregroundStyle(.secondary)
                        .accessibilityLabel("Photo folder: \(FileManager.default.displayName(atPath: page.folder))")
                    if !page.phones.isEmpty && page.qr == nil {
                        Button("Show in Finder") {
                            missing = !NSWorkspace.shared.open(URL(fileURLWithPath: page.folder, isDirectory: true))
                        }
                        .controlSize(.small)
                    }
                }
                .padding(20)
            }
        }
        .toolbar { SettingsButton() }
        .alert("Photo folder not found", isPresented: $missing) {} message: {
            Text("Connect its drive or choose another in Settings.")
        }
        .onAppear(perform: suggest)  // the question can be older than the window
        .onChange(of: page.ask) { _ in suggest() }
    }

    private func suggest() {
        answer = core.page.answer
        typing = !core.page.place.isEmpty
    }

    private func symbol(_ page: Page) -> String {
        if page.pick { return "folder" }
        switch page.state {
        case "done": return "checkmark.circle.fill"
        case "problem": return "exclamationmark.triangle.fill"
        case "phone": return "iphone"
        default: return "arrow.triangle.2.circlepath"
        }
    }

    private func questions(_ page: Page) -> some View {
        Form {
            Section {
                TextField(page.ask, text: $answer, prompt: Text(page.hint)).focused($typing)
                if !page.place.isEmpty {
                    Row(name: "Photo folder", value: page.place) {
                        Button("Change…") { core.choosePlace() }.accessibilityLabel("Change the photo folder")
                    }
                    Toggle(isOn: Binding(get: { page.background }, set: { core.setBackground($0) })) {
                        Text("Sync in the background")
                        Text("Uses Bluetooth to wake Rawzy on an iPhone.")
                    }
                    .tint(.rawzy)
                }
            } footer: {
                if !page.error.isEmpty { Problem(text: page.error) }
            }
        }
        .formStyle(.grouped)
        .scrollDisabled(true)
        .scrollContentBackground(.hidden)
        .fixedSize(horizontal: false, vertical: true)
        .padding(.vertical, -20)  // the form brings its own margins
    }

    @ViewBuilder private func button(_ page: Page) -> some View {
        if page.qr != nil || page.button == "Cancel" {
            Button(page.button.capitalized) { core.reply("") }
                .controlSize(.large).keyboardShortcut(.cancelAction)
        } else {
            Button(page.button.capitalized + (page.pick ? "…" : "")) {
                if page.pick { core.chooseFolder() } else { core.reply(page.ask.isEmpty ? "" : answer) }
            }
            .buttonStyle(.borderedProminent).tint(.rawzy).controlSize(.large).keyboardShortcut(.defaultAction)
        }
    }
}

/// A name with its value below and buttons beside it. LabeledContent would have VoiceOver call the
/// button by the row's name.
struct Row<Buttons: View>: View {
    let name, value: String
    var error = ""
    @ViewBuilder let buttons: Buttons

    var body: some View {
        HStack {
            VStack(alignment: .leading, spacing: 2) {
                Text(name)
                Text(value).font(.subheadline).foregroundStyle(.secondary)
                    .lineLimit(2).truncationMode(.middle).help(value)
                if !error.isEmpty { Problem(text: error) }
            }
            Spacer()
            buttons
        }
    }
}

/// Has a symbol, because red alone is also the accent color.
struct Problem: View {
    let text: String

    var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: 4) {
            Image(systemName: "exclamationmark.triangle.fill").accessibilityHidden(true)
            Text(text)
        }
        .font(.subheadline).foregroundStyle(.red)
        .fixedSize(horizontal: false, vertical: true)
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
        .help("Settings")
    }

    private var label: some View { Label("Settings", systemImage: "gearshape") }
}

struct Options: View {
    @ObservedObject var core: Core
    @ObservedObject var bell: Bell
    @Environment(\.openWindow) private var openWindow
    @State private var unlinking: LinkedPhone?

    var body: some View {
        let page = core.page
        Form {
            Section {
                if page.phones.isEmpty {  // each phone has its own folder
                    Row(name: "Photo folder", value: page.folder.isEmpty ? "None" : page.folder) {
                        Button("Change…") { core.chooseFolder() }.accessibilityLabel("Change the photo folder")
                    }
                }
                ForEach(page.phones) { phone in
                    Row(name: phone.name, value: phone.folder, error: phone.error) {
                        Button("Change Folder…") { core.chooseFolder(for: phone) }.accessibilityLabel("Change the folder for \(phone.name)")
                        Button { unlinking = phone } label: { Image(systemName: "minus.circle") }
                            .buttonStyle(.borderless).help("Unlink").accessibilityLabel("Unlink \(phone.name)")
                    }
                }
                if !page.phones.isEmpty {
                    Button("Link Another Phone") {
                        core.linkAnother()
                        openWindow(id: "main")  // it shows the QR code
                    }
                }
            }
            Section {
                Toggle("Automatic updates", isOn: Binding(get: { page.updates }, set: { core.setUpdates($0) })).tint(.rawzy)
                Toggle(isOn: Binding(get: { page.background }, set: { core.setBackground($0) })) {
                    Text("Background sync")
                    if bell.refused {
                        Text("Less reliable without Bluetooth. Allow it in System Settings, Privacy & Security.")
                    } else if bell.off {
                        Text("Less reliable without Bluetooth.")
                    } else {
                        Text("Turn it on in Rawzy on your phone too.")
                    }
                }
                .tint(.rawzy)
                Toggle(isOn: Binding(get: { page.startup }, set: { core.setStartup($0) })) {
                    Text("Open at login")
                    if core.loginRefused {
                        Text("Allow it in System Settings, General, Login Items.")
                    } else {
                        Text("Keeps your phone synced after you restart this Mac.")
                    }
                }
                .tint(.rawzy)
                .disabled(!page.background)
                Toggle(isOn: Binding(get: { page.notify }, set: { core.setNotify($0) })) {
                    Text("Notifications")
                    if core.notesRefused && page.notify { Text("Allow them in System Settings, Notifications.") }
                }
                .tint(.rawzy)
                .disabled(!page.background)
            } footer: {
                HStack {
                    Text(page.version.isEmpty ? "" : "Version \(page.version)")
                    Link("Source code (MPL 2.0)",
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
            Button("Unlink", role: .destructive) { core.unlink(phone) }
        } message: { _ in
            Text("Copied photos stay. Unlink on the phone too.")
        }
    }
}
