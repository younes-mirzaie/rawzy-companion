// This Source Code Form is subject to the terms of the Mozilla Public License, v. 2.0.
// If a copy of the MPL was not distributed with this file, You can obtain one at https://mozilla.org/MPL/2.0/.

import AppKit
import ServiceManagement
import UserNotifications

/// What the core (../core/main.go) wants shown.
struct Page: Decodable {
    var title = "Starting"
    var detail = ""
    var state = ""
    var busy = true
    var progress = -1.0
    var ask = ""
    var hint = ""
    var answer = ""
    var error = ""
    var qr: Data?
    var pick = false
    var place = ""
    var button = ""
    var restart = false
    var folder = ""
    var phones: [LinkedPhone] = []
    var updates = true
    var background = false
    var startup = false
    var notify = true
    /// To show as a notification, once.
    var note = ""
    var direct = false
    /// Bluetooth services to offer, and those of them to ring; null when there is none.
    var bells: [String]? = []
    var ring: [String]? = []
    var version = ""
}

/// A phone in the settings.
struct LinkedPhone: Decodable, Identifiable {
    let id, name, folder, error: String
}

/// Runs the core and passes pages and answers between it and the window.
@MainActor
final class Core: ObservableObject {
    @Published private(set) var page = Page() {
        didSet {
            direct.look(page.direct)
            guard !page.version.isEmpty else { return }  // the core hasn't said yet
            bell.offer(page.bells ?? [], ring: page.ring ?? [])
            stayAwake()
            startAtLogin()
            if page.background && page.notify { tell(page.note == oldValue.note ? "" : page.note) }
            Core.inBackground = page.background
            if Core.startedHidden && !page.background && !Delegate.hasWindow { NSApp.terminate(nil) }  // it was turned off
        }
    }
    @Published private(set) var loginRefused = false
    /// The person didn't let macOS show notifications.
    @Published private(set) var notesRefused = false
    /// Keeps running without a window.
    private(set) static var inBackground = startedHidden
    /// Opened by macOS at login, or by an update while there was no window.
    static let startedHidden: Bool = {
        if CommandLine.arguments.contains("--background") { return true }
        guard let event = NSAppleEventManager.shared().currentAppleEvent, event.eventID == AEEventID(kAEOpenApplication) else { return false }
        return event.paramDescriptor(forKeyword: AEKeyword(keyAEPropData))?.enumCodeValue == OSType(keyAELaunchedAsLogInItem)
    }()
    private let direct = Direct()
    let bell = Bell()
    /// What macOS was told, and whether that was about copying.
    private var activity: (any NSObjectProtocol)?
    private var isCopying: Bool?
    private var startsAtLogin: Bool?
    private var asked = false
    private var process = Process()
    private var answers = Pipe()
    private var run = 0
    private let app = Core.whereItIs()

    init() {
        direct.found = { [weak self] address in self?.send(["direct": address]) }
        bell.says = { [weak self] bell, what in self?.send(["bell": bell, "says": what]) }
        signal(SIGPIPE, SIG_IGN)  // answering a core that ended is no reason to quit
        start()
    }

    private func start(_ change: [String] = []) {
        run += 1  // an earlier core may still have something to say
        let run = run
        process = Process()
        answers = Pipe()
        let pages = Pipe()
        process.executableURL = Bundle.main.url(forAuxiliaryExecutable: "sync-core")
        process.arguments = ["-app", app.path] + change + (CommandLine.arguments.contains("--updated") ? ["-updated"] : [])
        process.standardInput = answers
        process.standardOutput = pages
        do { try process.run() } catch {
            stopped()
            return
        }
        bell.tellAgain()
        let lines = pages.fileHandleForReading
        Task {
            do {
                for try await line in lines.bytes.lines {
                    guard run == self.run else { return }
                    show(try JSONDecoder().decode(Page.self, from: Data(line.utf8)))
                }
            } catch {}
            if run == self.run { stopped() }
        }
    }

    /// macOS slows down apps that show no window, and the Mac could go to sleep in the middle of a copy.
    private func stayAwake() {
        let copying = page.progress >= 0
        guard copying != isCopying else { return }
        isCopying = copying
        if let activity { ProcessInfo.processInfo.endActivity(activity) }
        activity = ProcessInfo.processInfo.beginActivity(options: copying ? .userInitiated : .userInitiatedAllowingIdleSystemSleep,
                                                         reason: copying ? "Copying photos" : "Waiting for the phone")
    }

    /// Has macOS open the app at login, with a launch agent. macOS ties its own kind of login item to one
    /// build of an app that isn't signed with a name, and refuses the next one.
    private func startAtLogin() {
        guard page.startup != startsAtLogin else { return }
        startsAtLogin = page.startup
        try? SMAppService.mainApp.unregister()  // from before 0.14
        guard page.startup else {
            try? FileManager.default.removeItem(at: Self.agent)
            loginRefused = false
            return
        }
        let job: [String: Any] = ["Label": Self.agent.deletingPathExtension().lastPathComponent, "RunAtLoad": true, "LimitLoadToSessionType": "Aqua",
                                  "ProgramArguments": ["/usr/bin/open", "-g", "-a", app.path, "--args", "--background"]]
        do {
            let data = try PropertyListSerialization.data(fromPropertyList: job, format: .xml, options: 0)
            if (try? Data(contentsOf: Self.agent)) != data {
                try FileManager.default.createDirectory(at: Self.agent.deletingLastPathComponent(), withIntermediateDirectories: true)
                try data.write(to: Self.agent, options: .atomic)
            }
            // when the person turned it off in System Settings
            loginRefused = SMAppService.statusForLegacyPlist(at: Self.agent) == .requiresApproval
        } catch { loginRefused = true }
    }

    /// Says what was copied, unless the window shows it. The first time, macOS asks whether Rawzy may.
    private func tell(_ note: String) {
        let center = UNUserNotificationCenter.current()
        if !asked {
            asked = true
            center.requestAuthorization(options: .alert) { [weak self] allowed, _ in
                Task { @MainActor in self?.notesRefused = !allowed }
            }
        }
        guard !note.isEmpty, !(NSApp.isActive && Delegate.hasWindow) else { return }
        let content = UNMutableNotificationContent()
        content.body = note
        center.add(UNNotificationRequest(identifier: "synced", content: content, trigger: nil))
    }

    private static let agent = URL.libraryDirectory.appending(path: "LaunchAgents/io.github.younes-mirzaie.rawphotossync.login.plist")

    func reply(_ text: String) {
        guard !page.button.isEmpty else { return }
        page.button = ""  // one answer for each question
        send(["text": text])
    }

    func setUpdates(_ on: Bool) {
        page.updates = on
        send(["updates": on])
    }

    func setBackground(_ on: Bool) {
        page.background = on
        if !on { page.startup = false }  // the core brings it back with the other
        send(["background": on])
    }

    func setStartup(_ on: Bool) {
        page.startup = on
        send(["startup": on])
    }

    func setNotify(_ on: Bool) {
        if on { asked = false }  // it may be allowed by now
        page.notify = on
        send(["notify": on])
    }

    private func send<T: Encodable>(_ message: [String: T]) {
        guard let line = try? JSONEncoder().encode(message) else { return }
        try? answers.fileHandleForWriting.write(contentsOf: line + Data("\n".utf8))
    }

    /// Lets the person choose the folder, for one phone or for all to come, and starts over with it.
    func chooseFolder(for phone: LinkedPhone? = nil) {
        guard let folder = pickFolder() else { return }
        startOver(["-folder", folder.path] + (phone.map { ["-phone", $0.id] } ?? []))
    }

    /// The same for the phone that was just linked, which the core is still asking about.
    func choosePlace() {
        guard let folder = pickFolder(), !page.place.isEmpty else { return }
        send(["place": folder.path])
    }

    private func pickFolder() -> URL? {
        let panel = NSOpenPanel()
        panel.canChooseFiles = false
        panel.canChooseDirectories = true
        panel.canCreateDirectories = true
        panel.prompt = "Choose"
        return panel.runModal() == .OK ? panel.url : nil
    }

    func unlink(_ phone: LinkedPhone) { startOver(["-unlink", phone.id]) }

    func linkAnother() { startOver(["-link"]) }

    /// Ends the core and starts it again with a changed setting.
    private func startOver(_ change: [String]) {
        guard !page.restart else { return }
        let old = process
        run += 1
        let run = run
        page = Page(folder: page.folder, phones: page.phones, updates: page.updates, background: page.background, startup: page.startup, notify: page.notify, version: page.version)
        try? answers.fileHandleForWriting.close()  // it removes a half copied photo, then ends
        Task {
            await Task.detached { if old.isRunning { old.waitUntilExit() } }.value
            guard run == self.run else { return }  // another change came after this one
            start(change)
        }
    }

    private func show(_ next: Page) {
        page = next
        guard next.restart else { return }
        let how = NSWorkspace.OpenConfiguration()
        how.createsNewApplicationInstance = true
        how.arguments = ["--updated"] + (Delegate.hasWindow ? [] : ["--background"])
        NSWorkspace.shared.openApplication(at: app, configuration: how) { [weak self] _, error in
            let failed = error != nil
            DispatchQueue.main.async { [weak self] in
                guard failed else { return NSApp.terminate(nil) }
                self?.page.title = "Updated"
                self?.page.detail = "Quit and reopen it."
                self?.page.state = "done"
                self?.page.busy = false
            }
        }
    }

    private func stopped() {
        guard !page.restart else { return }
        page = Page(title: "Rawzy Companion stopped", detail: "Quit and reopen it.", state: "problem", busy: false,
                    folder: page.folder, phones: page.phones, updates: page.updates, background: page.background, startup: page.startup, notify: page.notify, version: page.version)
    }

    /// The app's own place. macOS runs a downloaded app from a hidden copy until it is allowed or
    /// moved, and only this call, which has no public header, tells where the real one is.
    private static func whereItIs() -> URL {
        let here = Bundle.main.bundleURL
        typealias Original = @convention(c) (CFURL, UnsafeMutablePointer<Unmanaged<CFError>?>?) -> Unmanaged<CFURL>?
        guard let security = dlopen("/System/Library/Frameworks/Security.framework/Security", RTLD_LAZY),
              let call = dlsym(security, "SecTranslocateCreateOriginalPathForURL") else { return here }
        return unsafeBitCast(call, to: Original.self)(here as CFURL, nil)?.takeRetainedValue() as URL? ?? here
    }
}
