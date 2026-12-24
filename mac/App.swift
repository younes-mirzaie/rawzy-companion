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
                    if !page.button.isEmpty {
                        Button(page.button) {
                            if page.pick { core.chooseFolder() } else { core.reply(page.ask.isEmpty ? "" : answer) }
                        }
                        .keyboardShortcut(.defaultAction)
                    }
                }
            }
            Spacer(minLength: 0)
            VStack(alignment: .leading, spacing: 4) {
                if !page.folder.isEmpty {
                    HStack {
                        Text("Photos go to \(FileManager.default.displayName(atPath: page.folder))")
                            .lineLimit(1).truncationMode(.middle).help(page.folder)
                        Button("Change") { core.chooseFolder() }
                            .buttonStyle(.link).accessibilityLabel("Change the photo folder")
                    }
                }
                HStack {
                    Text(page.version.isEmpty ? "" : "Version \(page.version)")
                    Link("Open source, Mozilla Public License 2.0",
                         destination: URL(string: "https://github.com/younes-mirzaie/homebrews-windows/tree/main/raw-photos")!)
                }
            }
            .font(.caption).foregroundStyle(.secondary)
        }
        .padding(20)
        .frame(width: 460, height: 380, alignment: .topLeading)
        .onChange(of: page.ask) { _ in
            answer = ""
            typing = page.digits
        }
    }
}
