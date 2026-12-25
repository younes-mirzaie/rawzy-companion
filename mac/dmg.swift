// This Source Code Form is subject to the terms of the Mozilla Public License, v. 2.0.
// If a copy of the MPL was not distributed with this file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Draws the disk image's background, for plain and Retina screens, into the folder it is given.
// The places fit those in dmg.py.
import AppKit

let size = NSSize(width: 560, height: 360)
for scale in [1, 2] {
    let picture = NSBitmapImageRep(bitmapDataPlanes: nil, pixelsWide: Int(size.width) * scale, pixelsHigh: Int(size.height) * scale,
                                   bitsPerSample: 8, samplesPerPixel: 4, hasAlpha: true, isPlanar: false,
                                   colorSpaceName: .deviceRGB, bytesPerRow: 0, bitsPerPixel: 0)!
    picture.size = size
    NSGraphicsContext.current = NSGraphicsContext(bitmapImageRep: picture)
    // Finder writes the names in black or white, and both can be read on this gray
    NSColor(white: 0.47, alpha: 1).setFill()
    NSRect(origin: .zero, size: size).fill()

    let text = NSAttributedString(string: "Drag Rawzy Companion to Applications", attributes: [
        .font: NSFont.systemFont(ofSize: 22, weight: .semibold), .foregroundColor: NSColor.white])
    text.draw(at: NSPoint(x: (size.width - text.size().width) / 2, y: 290))

    let arrow = NSBezierPath()  // y counts from the bottom here
    arrow.move(to: NSPoint(x: 250, y: 150))
    arrow.line(to: NSPoint(x: 310, y: 150))
    arrow.move(to: NSPoint(x: 294, y: 166))
    arrow.line(to: NSPoint(x: 310, y: 150))
    arrow.line(to: NSPoint(x: 294, y: 134))
    arrow.lineWidth = 5
    arrow.lineCapStyle = .round
    arrow.lineJoinStyle = .round
    NSColor.white.setStroke()
    arrow.stroke()

    let name = scale == 1 ? "background.png" : "background@2x.png"
    let file = URL(fileURLWithPath: CommandLine.arguments[1]).appendingPathComponent(name)
    try picture.representation(using: .png, properties: [:])!.write(to: file)
}
