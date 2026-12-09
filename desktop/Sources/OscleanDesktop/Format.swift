import Foundation

enum ByteFormat {
    static func string(_ bytes: Int64) -> String {
        if bytes <= 0 { return "0 B" }
        let units = ["B", "KB", "MB", "GB", "TB", "PB"]
        var value = Double(bytes)
        var index = 0
        while value >= 1024 && index < units.count - 1 {
            value /= 1024
            index += 1
        }
        if index == 0 { return "\(Int(value)) B" }
        let digits: Int = value >= 100 ? 0 : (value >= 10 ? 1 : 2)
        return String(format: "%.\(digits)f %@", value, units[index])
    }

    static func short(_ bytes: Int64) -> String { string(bytes) }
}

enum CountFormat {
    static func string(_ n: Int64) -> String {
        let f = NumberFormatter()
        f.numberStyle = .decimal
        return f.string(from: NSNumber(value: n)) ?? "\(n)"
    }
}

extension Int64 {
    var bytesText: String { ByteFormat.string(self) }
}

extension String {
    var prettyPath: String { CleanTarget.prettyPath(self) }
}
