// This Source Code Form is subject to the terms of the Mozilla Public License, v. 2.0.
// If a copy of the MPL was not distributed with this file, You can obtain one at https://mozilla.org/MPL/2.0/.

import AppKit

/// What the core (../core/main.go) wants shown.
struct Page: Decodable {
    var title = "Starting"
    var detail = ""
    var busy = true
    var progress = -1.0
    var ask = ""
    var hint = ""
    var error = ""
    var qr: Data?
    var digits = false
    var pick = false
    var button = ""
    var restart = false
    var folder = ""
    var version = ""
}

/// Runs the core and passes pages and answers between it and the window.
@MainActor
final class Core: ObservableObject {
    @Published private(set) var page = Page()
    private var process = Process()
    private var answers = Pipe()
    private var run = 0
    private let app = Core.whereItIs()

    init() {
        signal(SIGPIPE, SIG_IGN)  // answering a core that ended is no reason to quit
        start(folder: nil)
    }

    private func start(folder: String?) {
        run += 1  // an earlier core may still have something to say
        let run = run
        process = Process()
        answers = Pipe()
        let pages = Pipe()
        process.executableURL = Bundle.main.url(forAuxiliaryExecutable: "sync-core")
        process.arguments = ["-app", app.path] + (folder.map { ["-folder", $0] } ?? []) + (CommandLine.arguments.contains("--updated") ? ["-updated"] : [])
        process.standardInput = answers
        process.standardOutput = pages
        do { try process.run() } catch {
            stopped()
            return
        }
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

    func reply(_ text: String) {
        guard !page.button.isEmpty, let line = try? JSONEncoder().encode(["text": text]) else { return }
        page.button = ""  // one answer for each question
        try? answers.fileHandleForWriting.write(contentsOf: line + Data("\n".utf8))
    }

    /// Lets the person choose the folder and starts over with it.
    func chooseFolder() {
        let panel = NSOpenPanel()
        panel.canChooseFiles = false
        panel.canChooseDirectories = true
        panel.canCreateDirectories = true
        panel.prompt = "Choose"
        panel.message = "Choose the folder for your raw photos."
        guard panel.runModal() == .OK, let folder = panel.url, !page.restart else { return }
        let old = process
        run += 1
        page = Page(folder: folder.path, version: page.version)
        try? answers.fileHandleForWriting.close()  // it removes a half copied photo, then ends
        Task {
            await Task.detached { if old.isRunning { old.waitUntilExit() } }.value
            start(folder: folder.path)
        }
    }

    private func show(_ next: Page) {
        page = next
        guard next.restart else { return }
        let how = NSWorkspace.OpenConfiguration()
        how.createsNewApplicationInstance = true
        how.arguments = ["--updated"]
        NSWorkspace.shared.openApplication(at: app, configuration: how) { _, _ in
            DispatchQueue.main.async { NSApp.terminate(nil) }
        }
    }

    private func stopped() {
        guard !page.restart else { return }
        page = Page(title: "Raw Photos Sync stopped", detail: "Quit it and open it again.", busy: false,
                    folder: page.folder, version: page.version)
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
