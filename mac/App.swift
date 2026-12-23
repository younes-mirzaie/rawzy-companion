// This Source Code Form is subject to the terms of the Mozilla Public License, v. 2.0.
// If a copy of the MPL was not distributed with this file, You can obtain one at https://mozilla.org/MPL/2.0/.

import SwiftUI

@main
struct RawPhotosSync: App {
    @NSApplicationDelegateAdaptor(Delegate.self) var delegate
    @StateObject var core = Core()

    var body: some Scene {
        Window("Raw Photos Sync", id: "main") {
            Content(core: core)
        }
        .windowResizability(.contentSize)
    }
}

final class Delegate: NSObject, NSApplicationDelegate {
    func applicationShouldTerminateAfterLastWindowClosed(_ app: NSApplication) -> Bool { true }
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
            if !page.ask.isEmpty {
                VStack(alignment: .leading, spacing: 4) {
                    Text(page.ask)
                    TextField(page.ask, text: $answer, prompt: Text(page.hint))
                        .textFieldStyle(.roundedBorder)
                        .labelsHidden()
                        .frame(width: 280)
                        .focused($typing)
                    if !page.error.isEmpty {
                        Text(page.error).font(.callout).foregroundStyle(.red)
                    }
                }
            }
            if !page.button.isEmpty {
                Button(page.button) { core.reply(page.ask.isEmpty ? "" : answer) }
                    .keyboardShortcut(.defaultAction)
            }
            Spacer(minLength: 0)
            HStack {
                Text(page.folder.isEmpty ? "" : "Photos go to \(FileManager.default.displayName(atPath: page.folder))")
                    .lineLimit(1).truncationMode(.middle).help(page.folder)
                Spacer()
                Text(page.version.isEmpty ? "" : "Version \(page.version)")
            }
            .font(.caption).foregroundStyle(.secondary)
        }
        .padding(20)
        .frame(width: 440, height: 290, alignment: .topLeading)
        .onChange(of: page.ask) { _ in
            answer = ""
            typing = page.digits
        }
    }
}
