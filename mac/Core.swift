// This Source Code Form is subject to the terms of the Mozilla Public License, v. 2.0.
// If a copy of the MPL was not distributed with this file, You can obtain one at https://mozilla.org/MPL/2.0/.

import AppKit
import ServiceManagement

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
            Core.inBackground = page.background
            if Core.startedHidden && !page.background && !Delegate.hasWindow { NSApp.terminate(nil) }  // it was turned off
        }
    }
    @Published private(set) var loginRefused = false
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
    private var checkedLogin = false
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

    /// Once, because macOS loses track of an app that got a new name or place. When the person turned it
    /// off in System Settings, it stays off.
    private func startAtLogin() {
        guard !checkedLogin else { return }
        checkedLogin = true
        guard page.background else { return }
        let login = SMAppService.mainApp
        if login.status != .enabled && login.status != .requiresApproval { try? login.register() }
        if login.status == .notFound || login.status == .notRegistered {
            // macOS still has an entry of an older build, whose signature is another one
            try? login.unregister()
            try? login.register()
        }
        loginRefused = login.status != .enabled
    }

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
        send(["background": on])
        do {
            if on { try SMAppService.mainApp.register() } else { try SMAppService.mainApp.unregister() }
            loginRefused = false
        } catch { loginRefused = on }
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
        page = Page(folder: page.folder, phones: page.phones, updates: page.updates, background: page.background, version: page.version)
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
                    folder: page.folder, phones: page.phones, updates: page.updates, background: page.background, version: page.version)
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
