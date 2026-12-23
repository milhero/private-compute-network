import Foundation

/// Whether this Mac can be set up from the app, which brings the programs along.
public enum SetupState: Sendable, Equatable {
    /// The app has no programs with it, as one built from source.
    case unavailable
    /// The app runs from the disk image, or from where macOS put it for the moment. Services that start
    /// from there would lose their programs.
    case moveFirst
    /// This Mac is in a network but runs no jobs, so there is no agent to ask.
    case sendsOnly
    case ready
}

/// Sets this Mac up with the programs in the app. `pcn setup` asks its questions in Terminal, where it
/// can also ask for the password.
public struct Setup: Sendable {
    public static let programs = ["pcn", "pcn-hub", "pcn-agent"]
    static let services = ["pcn.hub", "pcn.agent"]

    let bundle: URL
    let config: URL
    let home: URL

    public init(bundle: URL = Bundle.main.bundleURL,
                config: URL = LocalAPIConfig.defaultFileURL().deletingLastPathComponent(),
                home: URL = FileManager.default.homeDirectoryForCurrentUser) {
        self.bundle = bundle
        self.config = config
        self.home = home
    }

    private var helpers: URL { bundle.appending(path: "Contents/Helpers") }

    /// Asked while there is no local-api.json, which the agent writes when it starts for the first time.
    public var state: SetupState {
        if exists(config, "client.crt") { return .sendsOnly }
        guard Self.programs.allSatisfy({ exists(helpers, $0) }) else { return .unavailable }
        return Self.staysAt(bundle.path(percentEncoded: false)) ? .ready : .moveFirst
    }

    static func staysAt(_ path: String) -> Bool {
        !path.hasPrefix("/Volumes/") && !path.contains("/AppTranslocation/")
    }

    private func exists(_ folder: URL, _ name: String) -> Bool {
        FileManager.default.fileExists(atPath: folder.appending(path: name).path(percentEncoded: false))
    }

    /// What Terminal runs. Programs that are there already, from Homebrew for example, stay in charge.
    var script: String {
        """
        #!/bin/bash
        # Written by the Private Compute Network app.
        clear
        programs=\(Self.quoted(helpers.path(percentEncoded: false)))
        if ! command -v pcn >/dev/null; then
            echo "pcn, pcn-hub and pcn-agent become commands in /usr/local/bin. macOS asks for your password."
            sudo mkdir -p /usr/local/bin || exit 1
            for p in \(Self.programs.joined(separator: " ")); do
                sudo ln -sf "$programs/$p" "/usr/local/bin/$p" || exit 1
            done
            PATH="/usr/local/bin:$PATH"
        fi
        exec pcn setup

        """
    }

    /// Writes the script where only this user can change it and returns the file to open.
    public func write(to folder: URL = FileManager.default.temporaryDirectory) throws -> URL {
        let file = folder.appending(path: "Set up Private Compute Network.command")
        try Data(script.utf8).write(to: file, options: .atomic)
        try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: file.path(percentEncoded: false))
        return file
    }

    static func quoted(_ s: String) -> String {
        "'" + s.replacingOccurrences(of: "'", with: "'\\''") + "'"
    }

    /// The services that run a program out of this app. After an update they still run the old one.
    public var ownServices: [String] {
        let own = Self.programs.map { Self.real(helpers.appending(path: $0)) }
        return Self.services.filter { label in
            let file = home.appending(path: "Library/LaunchAgents/\(label).plist")
            guard let data = try? Data(contentsOf: file),
                  let plist = try? PropertyListSerialization.propertyList(from: data, format: nil) as? [String: Any],
                  let program = (plist["ProgramArguments"] as? [String])?.first else { return false }
            return own.contains(Self.real(URL(filePath: program)))
        }
    }

    private static func real(_ file: URL) -> String {
        file.resolvingSymlinksInPath().path(percentEncoded: false)
    }
}
