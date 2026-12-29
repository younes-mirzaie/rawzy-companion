// This Source Code Form is subject to the terms of the Mozilla Public License, v. 2.0.
// If a copy of the MPL was not distributed with this file, You can obtain one at https://mozilla.org/MPL/2.0/.

import AppKit
import CoreBluetooth

/// Wakes Rawzy on iPhones nearby over Bluetooth, because iOS suspends it when it isn't on the screen.
/// Each linked iPhone connects to a service of its own, the bell, and stays connected; the core says
/// when to ring (../core/bell.go). Nothing else goes over Bluetooth.
@MainActor
final class Bell: NSObject, ObservableObject {
    /// macOS doesn't let Rawzy use Bluetooth.
    @Published private(set) var refused = false
    /// Bluetooth is turned off, or this Mac has none.
    @Published private(set) var off = false
    /// Told what an iPhone does with its bell: "near", "gone" "called", or "at" and its address.
    var says: (_ bell: String, _ what: String) -> Void = { _, _ in }

    private var manager: CBPeripheralManager?
    private var bells: [String] = []
    private var ringing: Set<String> = []
    private var clappers: [String: CBMutableCharacteristic] = [:]
    private var services: [String: CBMutableService] = [:]
    private var listeners: [String: Set<UUID>] = [:]
    private var timer: Timer?
    /// Services that macOS hasn't put up yet. An iPhone that connects before that finds no bell.
    private var hanging = 0
    private var again: Task<Void, Never>?
    /// iOS lets an app run for about ten seconds after each ring.
    private static let every = 4.0
    /// The same in every service.
    private static let clapper = CBUUID(string: "5B0C8F2E-7A41-4D0B-9C63-52A77E0D1B96")
    /// Every Rawzy Companion offers this empty service, because iOS shows only computers with a number that
    /// it knows beforehand when an iPhone looks for one to connect to.
    private static let door = CBUUID(string: "5B0C8F2E-7A41-4D0B-9C63-52A77E0D1B95")

    /// The first bell makes macOS ask whether Rawzy may use Bluetooth.
    func offer(_ bells: [String], ring: [String]) {
        if bells != self.bells {
            self.bells = bells
            if manager == nil {
                manager = CBPeripheralManager(delegate: self, queue: .main)
                NSWorkspace.shared.notificationCenter.addObserver(forName: NSWorkspace.didWakeNotification, object: nil, queue: .main) { [weak self] _ in
                    MainActor.assumeIsolated { self?.advertise() }
                }
            } else {
                hang()
            }
        }
        let next = Set(ring)
        guard next != ringing else { return }
        send(0, to: ringing.subtracting(next))  // so that those iPhones can sleep again
        let new = next.subtracting(ringing)
        ringing = next
        send(1, to: new)
        timer?.invalidate()
        timer = next.isEmpty ? nil : Timer.scheduledTimer(withTimeInterval: Self.every, repeats: true) { [weak self] _ in
            MainActor.assumeIsolated {
                guard let self else { return }
                self.send(1, to: self.ringing)
            }
        }
    }

    /// For a core that has just started.
    func tellAgain() {
        if manager?.isAdvertising == true { sayOffered() }
        for (bell, who) in listeners where !who.isEmpty { says(bell, "near") }
    }

    private func send(_ value: UInt8, to bells: Set<String>) {
        for bell in bells {
            guard let clapper = clappers[bell], listeners[bell]?.isEmpty == false else { continue }
            _ = manager?.updateValue(Data([value]), for: clapper, onSubscribedCentrals: nil)
        }
    }

    /// Offers the services of now, instead of those before.
    private func hang() {
        for bell in listeners.keys { leave(bell) }
        clappers = [:]
        services = [:]
        guard let manager, manager.state == .poweredOn else { return }
        manager.stopAdvertising()
        manager.removeAllServices()
        guard !bells.isEmpty else { return }
        hanging = 1 + bells.count
        manager.add(CBMutableService(type: Self.door, primary: true))
        for bell in bells { hang(bell) }
    }

    private func hang(_ bell: String) {
        let clapper = CBMutableCharacteristic(type: Self.clapper, properties: [.notify, .write], value: nil, permissions: .writeable)
        let service = CBMutableService(type: CBUUID(string: bell), primary: true)
        service.characteristics = [clapper]
        clappers[bell] = clapper
        services[bell] = service
        manager?.add(service)
    }

    /// Hangs the bells that no iPhone listens to once more, a few times. iOS tells Rawzy about that, also in the
    /// background, when the iPhone is connected but missed them.
    private func hangAgain() {
        again?.cancel()
        again = Task {
            for wait in [5, 15, 40] {
                try? await Task.sleep(for: .seconds(wait))
                guard !Task.isCancelled, let manager, manager.state == .poweredOn else { return }
                for bell in bells where listeners[bell] == nil {
                    if let service = services[bell] { manager.remove(service) }
                    hang(bell)
                }
            }
        }
    }

    private func advertise() {
        guard let manager, manager.state == .poweredOn, !bells.isEmpty else { return }
        hangAgain()
        manager.stopAdvertising()
        manager.startAdvertising([CBAdvertisementDataServiceUUIDsKey: [Self.door] + bells.map { CBUUID(string: $0) }])
    }

    private func sayOffered() {
        for bell in clappers.keys { says(bell, "offered") }
    }

    private func leave(_ bell: String) {
        if listeners.removeValue(forKey: bell)?.isEmpty == false { says(bell, "gone") }
    }
}

// The manager calls these on the main queue, as it was made with that.
extension Bell: @preconcurrency CBPeripheralManagerDelegate {
    func peripheralManagerDidUpdateState(_ manager: CBPeripheralManager) {
        refused = manager.state == .unauthorized
        off = manager.state == .poweredOff || manager.state == .unsupported
        hang()
    }

    func peripheralManager(_ manager: CBPeripheralManager, didAdd service: CBService, error: Error?) {
        guard hanging > 0 else { return }
        hanging -= 1
        if hanging == 0 { advertise() }
    }

    func peripheralManagerDidStartAdvertising(_ manager: CBPeripheralManager, error: Error?) {
        if error == nil { sayOffered() }
    }

    func peripheralManager(_ manager: CBPeripheralManager, central: CBCentral, didSubscribeTo characteristic: CBCharacteristic) {
        guard let bell = bell(of: characteristic) else { return }
        listeners[bell, default: []].insert(central.identifier)
        says(bell, "near")
        if ringing.contains(bell) { send(1, to: [bell]) }
    }

    func peripheralManager(_ manager: CBPeripheralManager, central: CBCentral, didUnsubscribeFrom characteristic: CBCharacteristic) {
        guard let bell = bell(of: characteristic) else { return }
        listeners[bell]?.remove(central.identifier)
        if listeners[bell]?.isEmpty == true {
            listeners[bell] = nil
            says(bell, "gone")
        }
    }

    /// The sync button on the iPhone, a 1, or a 2 and where it is on the Wi-Fi.
    func peripheralManager(_ manager: CBPeripheralManager, didReceiveWrite requests: [CBATTRequest]) {
        guard let first = requests.first else { return }
        manager.respond(to: first, withResult: .success)
        for request in requests {
            guard let bell = bell(of: request.characteristic), let value = request.value else { continue }
            if value.first == 2 {
                says(bell, "at " + String(decoding: value.dropFirst(), as: UTF8.self))
            } else {
                says(bell, "called")
            }
        }
    }

    private func bell(of characteristic: CBCharacteristic) -> String? {
        clappers.first { $0.value === characteristic || $0.value.service?.uuid == characteristic.service?.uuid }?.key
    }
}
