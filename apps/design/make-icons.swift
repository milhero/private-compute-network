// Renders every icon of both desktop apps from the SVG templates in apps/design/logo and the
// colors in apps/design/tokens.json. macOS only (AppKit draws the SVGs); the results are
// committed, so building the apps needs nothing of this.
//
// Run from the repository root:  swift apps/design/make-icons.swift
//
// Writes
//   apps/windows/PCN.Tray/Assets/AppIcon.ico and AppIcon.png
//   apps/windows/PCN.Tray/Assets/Tray/<state>-<taskbar>.ico, with state idle, paused, blocked,
//     error or computing-<accent>, and taskbar light or dark (the color of the taskbar it sits on)
//   apps/macos/Resources/AppIcon.icns
//   apps/macos/Resources/MenuBar/<idle|computing|dimmed|problem>[@2x].png, template images (only
//     alpha counts): hollow when ready, filled while computing, the hollow one faded while paused
//     or not taking jobs, and a screen with "!" when the hub or the agent cannot be reached
import AppKit

let root = URL(filePath: FileManager.default.currentDirectoryPath)
let logo = root.appending(path: "apps/design/logo")
let windowsAssets = root.appending(path: "apps/windows/PCN.Tray/Assets")
let macResources = root.appending(path: "apps/macos/Resources")

// MARK: Colors from tokens.json

let tokens = try JSONSerialization.jsonObject(with: Data(contentsOf: root.appending(path: "apps/design/tokens.json"))) as! [String: Any]
let meaning = tokens["meaning"] as! [String: [String: String]]
let tray = tokens["tray"] as! [String: String]
let accents = (tokens["accents"] as! [[String: String]]).map { ($0["name"]!, $0["light"]!, $0["dark"]!) }

// MARK: Drawing

func template(_ name: String) throws -> String {
    try String(contentsOf: logo.appending(path: name), encoding: .utf8)
}

func fill(_ svg: String, _ values: [String: String]) -> String {
    values.reduce(svg) { $0.replacingOccurrences(of: "{\($1.key)}", with: $1.value) }
}

/// Draws an SVG into a square bitmap; `inset` leaves that share of the edge free on each side.
func render(_ svg: String, pixels: Int, inset: CGFloat = 0, shadow: Bool = false) -> NSBitmapImageRep {
    guard let image = NSImage(data: Data(svg.utf8)) else { fatalError("cannot read SVG") }
    let rep = NSBitmapImageRep(
        bitmapDataPlanes: nil, pixelsWide: pixels, pixelsHigh: pixels, bitsPerSample: 8,
        samplesPerPixel: 4, hasAlpha: true, isPlanar: false, colorSpaceName: .deviceRGB,
        bytesPerRow: pixels * 4, bitsPerPixel: 32)!
    NSGraphicsContext.saveGraphicsState()
    NSGraphicsContext.current = NSGraphicsContext(bitmapImageRep: rep)
    NSGraphicsContext.current?.imageInterpolation = .high
    let edge = CGFloat(pixels)
    let body = NSRect(x: edge * inset, y: edge * inset, width: edge * (1 - 2 * inset), height: edge * (1 - 2 * inset))
    if shadow {
        let s = NSShadow()
        s.shadowColor = NSColor.black.withAlphaComponent(0.3)
        s.shadowOffset = NSSize(width: 0, height: -edge * 0.01)
        s.shadowBlurRadius = edge * 0.024
        s.set()
    }
    image.draw(in: body)
    NSGraphicsContext.restoreGraphicsState()
    return rep
}

func png(_ rep: NSBitmapImageRep) -> Data { rep.representation(using: .png, properties: [:])! }

/// A 32-bit bottom-up bitmap with straight alpha and an empty mask, as an .ico frame.
func dib(_ rep: NSBitmapImageRep) -> Data {
    let n = rep.pixelsWide
    var d = Data()
    func u32(_ v: UInt32) { withUnsafeBytes(of: v.littleEndian) { d.append(contentsOf: $0) } }
    func u16(_ v: UInt16) { withUnsafeBytes(of: v.littleEndian) { d.append(contentsOf: $0) } }
    u32(40); u32(UInt32(n)); u32(UInt32(2 * n)); u16(1); u16(32); u32(0)
    u32(UInt32(n * n * 4)); u32(0); u32(0); u32(0); u32(0)
    let p = rep.bitmapData!
    for y in (0..<n).reversed() {
        for x in 0..<n {
            let i = y * rep.bytesPerRow + x * 4
            let a = p[i + 3]
            let un = { (c: UInt8) -> UInt8 in a == 0 ? 0 : UInt8(min(255, (Int(c) * 255 + Int(a) / 2) / Int(a))) }
            d.append(contentsOf: [un(p[i + 2]), un(p[i + 1]), un(p[i]), a])
        }
    }
    d.append(Data(count: ((n + 31) / 32) * 4 * n))
    return d
}

/// An .ico with bitmaps up to 64 px (every Windows API reads those) and PNG above.
func ico(_ reps: [NSBitmapImageRep]) -> Data {
    let payloads = reps.map { $0.pixelsWide > 64 ? png($0) : dib($0) }
    var d = Data()
    func u32(_ v: UInt32) { withUnsafeBytes(of: v.littleEndian) { d.append(contentsOf: $0) } }
    func u16(_ v: UInt16) { withUnsafeBytes(of: v.littleEndian) { d.append(contentsOf: $0) } }
    u16(0); u16(1); u16(UInt16(reps.count))
    var offset = 6 + 16 * reps.count
    for (rep, payload) in zip(reps, payloads) {
        let side = UInt8(rep.pixelsWide >= 256 ? 0 : rep.pixelsWide)
        d.append(contentsOf: [side, side, 0, 0]); u16(1); u16(32)
        u32(UInt32(payload.count)); u32(UInt32(offset))
        offset += payload.count
    }
    payloads.forEach { d.append($0) }
    return d
}

func write(_ data: Data, _ url: URL) throws {
    try FileManager.default.createDirectory(at: url.deletingLastPathComponent(), withIntermediateDirectories: true)
    try data.write(to: url)
    print("wrote", url.path(percentEncoded: false).replacingOccurrences(of: root.path(percentEncoded: false), with: ""))
}

// MARK: Windows

let app = try template("app-dark.svg")
try write(ico([16, 20, 24, 32, 40, 48, 64, 256].map { render(app, pixels: $0) }), windowsAssets.appending(path: "AppIcon.ico"))
try write(png(render(app, pixels: 256)), windowsAssets.appending(path: "AppIcon.png"))

let trayDir = windowsAssets.appending(path: "Tray")
try? FileManager.default.removeItem(at: trayDir)
let hollow = try template("small-hollow.svg"), filled = try template("small-filled.svg")
for (taskbar, ink, theme) in [("light", tray["on_light"]!, "light"), ("dark", tray["on_dark"]!, "dark")] {
    var states: [(String, String)] = [("idle", fill(hollow, ["fg": ink]))]
    for (state, key) in [("paused", "paused"), ("blocked", "waiting"), ("error", "failure")] {
        states.append((state, fill(filled, ["fg": ink, "screen": meaning[key]![theme]!])))
    }
    for (name, light, dark) in accents {
        states.append(("computing-\(name)", fill(filled, ["fg": ink, "screen": theme == "light" ? light : dark])))
    }
    for (state, svg) in states {
        try write(ico([16, 20, 24, 32, 40, 48, 64].map { render(svg, pixels: $0) }), trayDir.appending(path: "\(state)-\(taskbar).ico"))
    }
}

// MARK: macOS

let iconset = URL(filePath: NSTemporaryDirectory()).appending(path: "AppIcon.iconset")
try? FileManager.default.removeItem(at: iconset)
try FileManager.default.createDirectory(at: iconset, withIntermediateDirectories: true)
for points in [16, 32, 128, 256, 512] {
    for scale in [1, 2] {
        // Apple's grid: an 824 body centred on a 1024 canvas.
        let rep = render(app, pixels: points * scale, inset: 100.0 / 1024, shadow: points * scale >= 64)
        let suffix = scale == 2 ? "@2x" : ""
        try png(rep).write(to: iconset.appending(path: "icon_\(points)x\(points)\(suffix).png"))
    }
}
let iconutil = Process()
iconutil.executableURL = URL(filePath: "/usr/bin/iconutil")
iconutil.arguments = ["-c", "icns", iconset.path(percentEncoded: false), "-o", macResources.appending(path: "AppIcon.icns").path(percentEncoded: false)]
try iconutil.run()
iconutil.waitUntilExit()
print("wrote /apps/macos/Resources/AppIcon.icns")

/// The same bitmap with every pixel's alpha scaled, for the faded menu bar icon.
func faded(_ rep: NSBitmapImageRep, _ share: Double) -> NSBitmapImageRep {
    let p = rep.bitmapData!
    for i in stride(from: 0, to: rep.bytesPerRow * rep.pixelsHigh, by: 4) {
        // Premultiplied: colour and alpha scale together.
        for c in 0..<4 { p[i + c] = UInt8((Double(p[i + c]) * share).rounded()) }
    }
    return rep
}

let problem = try template("small-problem.svg")
let menuBar: [(String, String, Double)] = [
    ("idle", fill(hollow, ["fg": "#000000"]), 1),
    // In one ink the frame is drawn without its hole, so no hairline shows where frame and screen meet.
    ("computing", fill(filled, ["fg": "#000000", "screen": "#000000"]).replacingOccurrences(of: "M4.75 5v4h6.5V5z", with: ""), 1),
    ("dimmed", fill(hollow, ["fg": "#000000"]), 0.45),
    ("problem", fill(problem, ["fg": "#000000"]), 1),
]
for (state, svg, share) in menuBar {
    try write(png(faded(render(svg, pixels: 18), share)), macResources.appending(path: "MenuBar/\(state).png"))
    try write(png(faded(render(svg, pixels: 36), share)), macResources.appending(path: "MenuBar/\(state)@2x.png"))
}
