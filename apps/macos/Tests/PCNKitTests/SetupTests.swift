import Foundation
import Testing
@testable import PCNKit

@Suite("Setting this Mac up")
struct SetupTests {
    let root: URL
    let config: URL
    let setup: Setup

    init() throws {
        root = FileManager.default.temporaryDirectory.appending(path: "it's \(UUID().uuidString)")
        config = root.appending(path: "config")
        setup = Setup(bundle: root.appending(path: "PCN.app"), config: config, home: root)
        try FileManager.default.createDirectory(at: config, withIntermediateDirectories: true)
    }

    private func add(_ path: String, _ content: String = "") throws {
        let file = root.appending(path: path)
        try FileManager.default.createDirectory(at: file.deletingLastPathComponent(), withIntermediateDirectories: true)
        try Data(content.utf8).write(to: file)
    }

    private func addPrograms() throws {
        for p in Setup.programs { try add("PCN.app/Contents/Helpers/\(p)") }
    }

    @Test func needsTheProgramsInTheApp() throws {
        #expect(setup.state == .unavailable)
        try addPrograms()
        #expect(setup.state == .ready)
    }

    @Test func notFromWhereTheAppWillNotStay() {
        #expect(!Setup.staysAt("/Volumes/Private Compute Network/PCN.app/"))
        #expect(!Setup.staysAt("/private/var/folders/x/AppTranslocation/1/d/PCN.app/"))
        #expect(Setup.staysAt("/Applications/PCN.app/"))
    }

    @Test func onlySends() throws {
        try addPrograms()
        try add("config/client.crt")
        #expect(setup.state == .sendsOnly)
    }

    @Test func scriptIsForThisUserAlone() throws {
        let file = try setup.write(to: root)
        let mode = try FileManager.default.attributesOfItem(atPath: file.path(percentEncoded: false))[.posixPermissions] as? Int
        #expect(mode == 0o700)
        #expect(try String(contentsOf: file, encoding: .utf8).contains("exec pcn setup"))
    }

    @Test func scriptIsGoodShell() throws {
        let file = try setup.write(to: root)
        let bash = Process()
        bash.executableURL = URL(filePath: "/bin/bash")
        bash.arguments = ["-n", file.path(percentEncoded: false)]
        try bash.run()
        bash.waitUntilExit()
        #expect(bash.terminationStatus == 0)
        #expect(Setup.quoted("it's") == #"'it'\''s'"#)
    }

    @Test func knowsWhichServicesRunFromTheApp() throws {
        try addPrograms()
        let mine = root.appending(path: "PCN.app/Contents/Helpers/pcn-agent").path(percentEncoded: false)
        func plist(_ program: String) throws -> String {
            let data = try PropertyListSerialization.data(fromPropertyList: ["ProgramArguments": [program, "run"]], format: .xml, options: 0)
            return String(decoding: data, as: UTF8.self)
        }
        try add("Library/LaunchAgents/pcn.agent.plist", plist(mine))
        try add("Library/LaunchAgents/pcn.hub.plist", plist("/opt/homebrew/bin/pcn-hub"))
        #expect(setup.ownServices == ["pcn.agent"])
    }
}
