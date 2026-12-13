// 生成字体样张图：CoreText 渲染统一文案，输出 PNG。
// 用法：swift scripts/fonts/gen-previews.swift --font <字体文件> --out <输出 PNG>
import Foundation
import CoreText
import CoreGraphics
import ImageIO
import UniformTypeIdentifiers

func fail(_ message: String) -> Never {
    FileHandle.standardError.write((message + "\n").data(using: .utf8)!)
    exit(1)
}

var fontPath = ""
var outPath = ""
let args = CommandLine.arguments
var index = 1
while index < args.count {
    switch args[index] {
    case "--font":
        guard index + 1 < args.count else { fail("--font 缺少参数") }
        fontPath = args[index + 1]
        index += 2
    case "--out":
        guard index + 1 < args.count else { fail("--out 缺少参数") }
        outPath = args[index + 1]
        index += 2
    default:
        fail("未知参数：\(args[index])")
    }
}
if fontPath.isEmpty || outPath.isEmpty { fail("用法：--font <字体> --out <png>") }

let url = URL(fileURLWithPath: fontPath)
guard let descriptors = CTFontManagerCreateFontDescriptorsFromURL(url as CFURL) as? [CTFontDescriptor],
      let descriptor = descriptors.first else {
    fail("无法读取字体：\(fontPath)")
}
let cjkFont = CTFontCreateWithFontDescriptor(descriptor, 96, nil)
let latinFont = CTFontCreateWithFontDescriptor(descriptor, 50, nil)

let width = 1120
let height = 280
let colorSpace = CGColorSpace(name: CGColorSpace.sRGB)!
guard let ctx = CGContext(
    data: nil,
    width: width,
    height: height,
    bitsPerComponent: 8,
    bytesPerRow: 0,
    space: colorSpace,
    bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue
) else {
    fail("创建画布失败")
}

ctx.setFillColor(CGColor(srgbRed: 0.98, green: 0.973, blue: 0.945, alpha: 1))
ctx.fill(CGRect(x: 0, y: 0, width: CGFloat(width), height: CGFloat(height)))
ctx.setShouldAntialias(true)
ctx.setAllowsAntialiasing(true)
ctx.setShouldSmoothFonts(true)

let ink = CGColor(srgbRed: 0.169, green: 0.169, blue: 0.169, alpha: 1)

func drawLine(_ text: String, font: CTFont, centerY: CGFloat, color: CGColor) {
    let attributes = [
        kCTFontAttributeName: font,
        kCTForegroundColorAttributeName: color,
    ] as CFDictionary
    let attributed = CFAttributedStringCreate(nil, text as CFString, attributes)!
    let line = CTLineCreateWithAttributedString(attributed)
    var ascent: CGFloat = 0
    var descent: CGFloat = 0
    var leading: CGFloat = 0
    let lineWidth = CTLineGetTypographicBounds(line, &ascent, &descent, &leading)
    let x = (CGFloat(width) - CGFloat(lineWidth)) / 2
    let y = centerY - (ascent - descent) / 2
    ctx.textPosition = CGPoint(x: x, y: y)
    CTLineDraw(line, ctx)
}

drawLine("永字八法 春夏秋冬", font: cjkFont, centerY: 178, color: ink)
drawLine("Aa 123 期末复习", font: latinFont, centerY: 76, color: ink)

guard let image = ctx.makeImage() else { fail("生成图像失败") }
let outURL = URL(fileURLWithPath: outPath)
try? FileManager.default.createDirectory(at: outURL.deletingLastPathComponent(), withIntermediateDirectories: true)
guard let destination = CGImageDestinationCreateWithURL(
    outURL as CFURL,
    UTType.png.identifier as CFString,
    1,
    nil
) else {
    fail("创建 PNG 输出失败：\(outPath)")
}
CGImageDestinationAddImage(destination, image, nil)
guard CGImageDestinationFinalize(destination) else { fail("写入 PNG 失败：\(outPath)") }
