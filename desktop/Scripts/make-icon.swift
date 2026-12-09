// 生成 1024×1024 的 App 图标。
// 用法：swift make-icon.swift <输出路径.png>
import AppKit

let outputPath = CommandLine.arguments.count > 1 ? CommandLine.arguments[1] : "icon-1024.png"
let side = 1024
let size = CGFloat(side)

guard let rep = NSBitmapImageRep(
    bitmapDataPlanes: nil,
    pixelsWide: side,
    pixelsHigh: side,
    bitsPerSample: 8,
    samplesPerPixel: 4,
    hasAlpha: true,
    isPlanar: false,
    colorSpaceName: .deviceRGB,
    bytesPerRow: 0,
    bitsPerPixel: 0
) else {
    fatalError("无法创建位图")
}

NSGraphicsContext.saveGraphicsState()
NSGraphicsContext.current = NSGraphicsContext(bitmapImageRep: rep)
NSGraphicsContext.current?.imageInterpolation = .high

let full = NSRect(x: 0, y: 0, width: size, height: size)
NSColor.clear.setFill()
full.fill()

// 圆角底板
let inset: CGFloat = 48
let bgRect = full.insetBy(dx: inset, dy: inset)
let bgPath = NSBezierPath(roundedRect: bgRect, xRadius: 216, yRadius: 216)

let top = NSColor(srgbRed: 0.16, green: 0.62, blue: 0.46, alpha: 1)
let bottom = NSColor(srgbRed: 0.04, green: 0.24, blue: 0.20, alpha: 1)
if let gradient = NSGradient(starting: top, ending: bottom) {
    gradient.draw(in: bgPath, angle: -90)
}

// 顶部柔光
if let glow = NSGradient(colors: [
    NSColor.white.withAlphaComponent(0.22),
    NSColor.white.withAlphaComponent(0.0)
]) {
    let glowRect = NSRect(x: bgRect.minX, y: bgRect.midY, width: bgRect.width, height: bgRect.height / 2)
    glow.draw(in: glowRect, angle: -90)
}

// 细边框
NSColor.white.withAlphaComponent(0.14).setStroke()
bgPath.lineWidth = 6
bgPath.stroke()

// 四角星（清理 / 闪亮）
func sparkle(center: NSPoint, radius: CGFloat, waist: CGFloat) -> NSBezierPath {
    let path = NSBezierPath()
    let points = [
        NSPoint(x: center.x, y: center.y + radius),
        NSPoint(x: center.x + radius, y: center.y),
        NSPoint(x: center.x, y: center.y - radius),
        NSPoint(x: center.x - radius, y: center.y)
    ]
    let controls = [
        NSPoint(x: center.x + waist, y: center.y + waist),
        NSPoint(x: center.x + waist, y: center.y - waist),
        NSPoint(x: center.x - waist, y: center.y - waist),
        NSPoint(x: center.x - waist, y: center.y + waist)
    ]
    path.move(to: points[0])
    for index in 0..<4 {
        let next = points[(index + 1) % 4]
        path.curve(to: next, controlPoint1: controls[index], controlPoint2: controls[index])
    }
    path.close()
    return path
}

let mainSparkle = sparkle(center: NSPoint(x: 512, y: 590), radius: 268, waist: 46)
NSColor.white.withAlphaComponent(0.96).setFill()
mainSparkle.fill()

// 小星点
for (center, radius) in [
    (NSPoint(x: 296, y: 786), CGFloat(62)),
    (NSPoint(x: 742, y: 812), CGFloat(44))
] {
    let star = sparkle(center: center, radius: radius, waist: radius * 0.18)
    NSColor.white.withAlphaComponent(0.55).setFill()
    star.fill()
}

// 底部磁盘条
let barRect = NSRect(x: 300, y: 236, width: 424, height: 118)
let bar = NSBezierPath(roundedRect: barRect, xRadius: 59, yRadius: 59)
NSColor.black.withAlphaComponent(0.18).setFill()
bar.fill()

let innerBar = barRect.insetBy(dx: 7, dy: 7)
let innerPath = NSBezierPath(roundedRect: innerBar, xRadius: 52, yRadius: 52)
NSColor.white.withAlphaComponent(0.16).setFill()
innerPath.fill()

// 磁盘槽与指示灯
let slot = NSBezierPath(roundedRect: NSRect(x: 342, y: 288, width: 250, height: 16), xRadius: 8, yRadius: 8)
NSColor.white.withAlphaComponent(0.5).setFill()
slot.fill()

let ledRect = NSRect(x: 628, y: 284, width: 24, height: 24)
let led = NSBezierPath(ovalIn: ledRect)
NSColor(srgbRed: 0.55, green: 0.95, blue: 0.72, alpha: 0.95).setFill()
led.fill()

NSGraphicsContext.restoreGraphicsState()

guard let data = rep.representation(using: .png, properties: [:]) else {
    fatalError("无法编码 PNG")
}
try data.write(to: URL(fileURLWithPath: outputPath))
print("icon written: \(outputPath)")
