// This Source Code Form is subject to the terms of the Mozilla Public License, v. 2.0.
// If a copy of the MPL was not distributed with this file, You can obtain one at https://mozilla.org/MPL/2.0/.

import Foundation
import Network

/// Direct Wi-Fi between this Mac and an iPhone nearby, the kind AirDrop uses. It is much faster than a
/// slow network. For each iPhone with Rawzy there is an address on this Mac that leads to it; the core
/// makes sure that it is the linked one.
@MainActor
final class Direct {
    private var browser: NWBrowser?
    private var doors: [NWEndpoint: Door] = [:]
    /// Told the address of each new link.
    var found: (String) -> Void = { _ in }

    /// Looks for iPhones, or ends all links.
    func look(_ yes: Bool) {
        guard yes != (browser != nil) else { return }
        guard yes else {
            browser?.cancel()
            browser = nil
            doors.values.forEach { $0.close() }
            doors = [:]
            return
        }
        let nearby = NWParameters()
        nearby.includePeerToPeer = true
        let browser = NWBrowser(for: .bonjour(type: "_rawzy._tcp", domain: nil), using: nearby)
        browser.browseResultsChangedHandler = { [weak self] results, _ in
            MainActor.assumeIsolated { self?.open(results) }
        }
        browser.start(queue: .main)
        self.browser = browser
    }

    private func open(_ results: Set<NWBrowser.Result>) {
        guard browser != nil else { return }
        for result in results where doors[result.endpoint] == nil {
            // without naming the interface, macOS picks the normal Wi-Fi
            guard let direct = result.interfaces.first(where: { $0.name.hasPrefix("awdl") }) else { continue }
            doors[result.endpoint] = Door(to: result.endpoint, over: direct) { [weak self] port in
                DispatchQueue.main.async { [weak self] in self?.found("127.0.0.1:\(port)") }
            }
        }
    }
}

/// A port on this Mac, for this Mac only, that passes connections on to a phone.
/// It can be shared between threads because its relays are only used on its queue.
private final class Door: @unchecked Sendable {
    private let listener: NWListener
    private let queue = DispatchQueue(label: "direct")
    private var relays: [ObjectIdentifier: Relay] = [:]  // only on the queue

    init?(to phone: NWEndpoint, over interface: NWInterface, ready: @escaping @Sendable (UInt16) -> Void) {
        let here = NWParameters.tcp
        here.requiredLocalEndpoint = .hostPort(host: "127.0.0.1", port: .any)
        guard let listener = try? NWListener(using: here) else { return nil }
        self.listener = listener
        listener.stateUpdateHandler = { [weak listener] state in
            if case .ready = state, let port = listener?.port { ready(port.rawValue) }
        }
        listener.newConnectionHandler = { [weak self, queue] core in
            let direct = NWParameters.tcp
            direct.includePeerToPeer = true
            direct.requiredInterface = interface
            let relay = Relay(core, NWConnection(to: phone, using: direct))
            self?.relays[ObjectIdentifier(relay)] = relay
            relay.start(on: queue) { [weak self] in self?.relays[ObjectIdentifier($0)] = nil }
        }
        listener.start(queue: queue)
    }

    func close() {
        queue.async { [self] in
            listener.cancel()
            relays.values.forEach { $0.end() }
        }
    }
}

/// Two connections joined to one. When either ends, so does the other. Everything in it runs on the
/// queue of its door.
private final class Relay: @unchecked Sendable {
    private let core, phone: NWConnection
    private var ended: (@Sendable (Relay) -> Void)?

    init(_ core: NWConnection, _ phone: NWConnection) {
        self.core = core
        self.phone = phone
    }

    func start(on queue: DispatchQueue, ended: @escaping @Sendable (Relay) -> Void) {
        self.ended = ended
        for connection in [core, phone] {
            connection.stateUpdateHandler = { [weak self] in
                if case .failed = $0 { self?.end() }
            }
            connection.start(queue: queue)
        }
        queue.asyncAfter(deadline: .now() + 5) { [weak self] in
            if let self, self.phone.state != .ready { self.end() }
        }
        pass(core, phone)
        pass(phone, core)
    }

    private func pass(_ from: NWConnection, _ to: NWConnection) {
        from.receive(minimumIncompleteLength: 1, maximumLength: 256 << 10) { [weak self] data, _, last, error in
            guard let self else { return }
            guard let data, !data.isEmpty else { return self.end() }
            // the next part is only taken once this one is on its way, so that nothing piles up
            to.send(content: data, completion: .contentProcessed { [weak self] failed in
                if last || error != nil || failed != nil { self?.end() } else { self?.pass(from, to) }
            })
        }
    }

    func end() {
        core.cancel()
        phone.cancel()
        ended?(self)
        ended = nil
    }
}
