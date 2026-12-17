import Foundation
import Testing
@testable import PCNKit

@Suite("Go duration strings")
struct GoDurationTests {
    @Test(arguments: [
        ("30m0s", 1800.0),
        ("1h0m0s", 3600.0),
        ("2h45m30s", 9930.0),
        ("1m30s", 90.0),
        ("1.5h", 5400.0),
        ("90s", 90.0),
        ("0s", 0.0),
        ("0", 0.0),
        ("250ms", 0.25),
        ("1h2m3.5s", 3723.5),
        ("100us", 0.0001),
        ("100\u{00B5}s", 0.0001),
        ("100\u{03BC}s", 0.0001),
        ("1500ns", 0.0000015),
        ("-1m", -60.0),
        ("+2s", 2.0),
        (".5s", 0.5),
        ("1.s", 1.0),
    ])
    func parses(text: String, seconds: Double) throws {
        let value = try #require(GoDuration.parse(text))
        #expect(abs(value - seconds) < 1e-9)
    }

    @Test(arguments: ["", "30", "m", "1x", "1h-2m", "abc", "1..5s", "-", "."])
    func rejects(text: String) {
        #expect(GoDuration.parse(text) == nil)
    }
}
