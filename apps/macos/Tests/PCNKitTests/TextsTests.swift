import Foundation
import Testing
@testable import PCNKit

@Suite("Texts in the chosen language and formats")
struct TextsTests {
    private let en = try! Catalog.texts("en")
    private let de = try! Catalog.texts("de")

    private func date(_ text: String) -> Date { RFC3339.parse(text)! }

    // MARK: Language and formats

    @Test func germanWhileTheMacIsEnglish() throws {
        let texts = try Texts.make(language: .de, formats: .language, systemLocale: Locale(identifier: "en_US"), catalog: Catalog.url)
        #expect(texts[.headerReady] == "Bereit")
        #expect(texts.bytes(ByteCount(3_435_973_837)) == "3,2 GB")
    }

    @Test func theSystemLanguageFollowsTheMac() throws {
        let german = try Texts.make(language: .system, formats: .language, systemLocale: Locale(identifier: "de_AT"), catalog: Catalog.url)
        #expect(german[.headerReady] == "Bereit")
        let french = try Texts.make(language: .system, formats: .language, systemLocale: Locale(identifier: "fr_FR"), catalog: Catalog.url)
        #expect(french[.headerReady] == "Ready")
    }

    @Test func formatsLikeTheSystemKeepTheMacsNumbers() throws {
        let texts = try Texts.make(language: .de, formats: .system, systemLocale: Locale(identifier: "en_US"), catalog: Catalog.url)
        #expect(texts[.headerReady] == "Bereit")
        #expect(texts.bytes(ByteCount(3_435_973_837)) == "3.2 GB")
    }

    // MARK: Header

    @Test func theHeaderFollowsTheConnection() {
        #expect(en.headerTitle(connection: .starting, state: .idle) == "Connecting…")
        #expect(en.headerTitle(connection: .notConfigured(.ready), state: .agentNotRunning) == "Not set up")
        #expect(en.headerTitle(connection: .notConfigured(.sendsOnly), state: .agentNotRunning) == "Only sends jobs")
        // The command only where there is no button for it.
        #expect(en.headerSubtitle(connection: .notConfigured(.unavailable), state: .agentNotRunning, thisMac: nil, lastHubUpdate: nil).contains("pcn setup"))
        #expect(!en.headerSubtitle(connection: .notConfigured(.ready), state: .agentNotRunning, thisMac: nil, lastHubUpdate: nil).contains("pcn setup"))
        #expect(de.headerTitle(connection: .connected, state: .computing) == "Rechnet")
        #expect(en.headerTitle(connection: .connected, state: .hubUnreachable) == "Hub unreachable")
        #expect(en.headerSubtitle(connection: .agentUnreachable, state: .agentNotRunning, thisMac: nil, lastHubUpdate: nil)
            == "Start pcn-agent. This window updates by itself.")
    }

    @Test func theHeaderNamesTheJobsOnThisMac() {
        var me = LocalStatus(device: "mac")
        me.running = [
            Job(id: "a", spec: Job.Spec(project: "web", name: "build"), state: .running),
            Job(id: "b", spec: Job.Spec(project: "web", name: "lint"), state: .running),
        ]
        #expect(en.headerSubtitle(connection: .connected, state: .computing, thisMac: me, lastHubUpdate: nil) == "build · web and 1 more")
        me.paused = .afterJob
        #expect(de.headerSubtitle(connection: .connected, state: .computing, thisMac: me, lastHubUpdate: nil) == "Pausiert nach build · web.")
    }

    @Test func withoutTheHubTheHeaderSaysWhatItLastKnew() {
        let last = date("2026-12-18T13:32:00Z")
        #expect(de.headerSubtitle(connection: .connected, state: .hubUnreachable, thisMac: nil, lastHubUpdate: last)
            == "Letzter bekannter Stand von 14:32.")
        #expect(en.headerSubtitle(connection: .connected, state: .hubUnreachable, thisMac: nil, lastHubUpdate: nil)
            == "Jobs already on this Mac continue.")
    }

    // MARK: Devices and jobs

    @Test func deviceStatusInWords() {
        let now = date("2026-12-18T12:00:00Z")
        var device = Device(name: "pc", online: false, lastSeen: date("2026-12-18T11:55:00Z"))
        #expect(en.deviceStatus(device, jobs: [], now: now) == "Offline · last seen 5 min ago")
        device.online = true
        device.blocked = "gaming"
        #expect(de.deviceStatus(device, jobs: [], now: now) == "Spiel läuft")
        device.blockedReason = Reason(code: "process", args: ["name": "train.py"])
        #expect(de.deviceStatus(device, jobs: [], now: now) == "train.py läuft")
        device.running = ["a"]
        let job = Job(id: "a", spec: Job.Spec(project: "web", name: "build"), state: .running)
        #expect(en.deviceStatus(device, jobs: [job], now: now) == "build · web")
    }

    /// The window hands over every job of the network; each device names its own.
    @Test func aComputingDeviceNamesItsOwnJobAmongAll() {
        let now = date("2026-12-18T12:00:00Z")
        let device = Device(name: "pc", online: true, running: ["b"])
        let jobs = [
            Job(id: "a", spec: Job.Spec(project: "web", name: "build"), state: .running),
            Job(id: "b", spec: Job.Spec(project: "docs", name: "unit"), state: .running),
        ]
        #expect(en.deviceStatus(device, jobs: jobs, now: now) == "unit · docs")
    }

    @Test func jobNamesAndStates() {
        let job = Job(id: "j-1", spec: Job.Spec(project: "web", name: "e2e", shards: 4, shard: 2), state: .timedOut)
        #expect(Texts.jobTitle(job) == "e2e 2/4")
        #expect(Texts.jobName(job) == "e2e 2/4 · web")
        #expect(Texts.jobTitle(Job(id: "j-2")) == "j-2")
        #expect(en.stateName(.timedOut) == "Timed out")
        #expect(de.stateName(.queued) == "Wartet")
    }

    @Test func estimatesForAWaitingJob() {
        var job = Job(id: "q", state: .queued)
        job.estimates = [
            DeviceEstimate(device: "pc", eligible: true, busy: true, wait: 540, finish: 1080),
            DeviceEstimate(device: "mac", eligible: true, wake: 90, finish: 1500),
            DeviceEstimate(device: "vps", eligible: false, reason: "no GPU", reasonCode: Reason(code: "no_gpu")),
        ]
        #expect(en.jobEstimates(job) == "pc 18 min (waits 9 min) · mac 25 min (wakes up) · not on vps")
        #expect(de.jobEstimateReasons(job) == "vps: Keine Grafikkarte")
    }

    // MARK: Reasons

    @Test func knownReasonsAreTranslated() {
        #expect(de.reason("gaming") == "Spiel läuft")
        #expect(de.reason("GPU busy (85 %)") == "GPU ausgelastet (85 %)")
        #expect(en.reason("train.py running") == "train.py running")
        #expect(en.reason("something new") == "Something new")
    }

    @Test func anUnknownCodeShowsTheHubsText() {
        #expect(de.reason(Reason(code: "brand_new"), fallback: "the hub's words") == "The hub's words")
        #expect(de.reason(Reason(code: "brand_new"), fallback: nil) == "Brand_new")
        #expect(en.reason(nil, fallback: "on battery") == "On battery")
    }

    @Test func reasonsWithValues() {
        #expect(de.reason(Reason(code: "disk_low", args: ["free": "1.5 GiB", "need": "4.0 GiB"]), fallback: nil)
            == "Speicher fast voll (1,5 GB frei, braucht 4 GB)")
        #expect(en.reason(Reason(code: "runs_here", args: ["runs": "1"]), fallback: nil) == "1 run here")
        #expect(en.reason(Reason(code: "runs_here", args: ["runs": "5", "busy_percent": "40"]), fallback: nil) == "5 runs here, 40 % busy")
    }

    @Test(arguments: ["en", "de"])
    func everyDocumentedReasonCodeHasAText(language: String) throws {
        let api = URL(filePath: #filePath).deletingLastPathComponent().appending(path: "../../../../docs/api.md").standardized
        let lines = try String(contentsOf: api, encoding: .utf8).components(separatedBy: "\n")
            .drop { $0 != "### Reason codes" }.prefix { !$0.hasPrefix("## ") }.filter { $0.hasPrefix("- ") }
        // Arguments stand in parentheses, and "each with ..." names an argument too.
        let codes = Set(lines.flatMap { line in
            line.components(separatedBy: ", each with")[0].replacing(#/\([^)]*\)/#, with: "")
                .matches(of: #/`([a-z_]+)`/#).map { String($0.output.1) }
        })
        #expect(codes.count >= 25)
        let texts = try Catalog.texts(language)
        let args = ["name": "train.py", "percent": "93", "free": "1.5 GiB", "need": "4.0 GiB", "runtime": "docker",
                    "runs": "5", "kind": "tests", "text": "odd"]
        for code in codes.sorted() {
            let text = texts.reason(Reason(code: code, args: args), fallback: "FALLBACK")
            #expect(text != "FALLBACK" && !text.contains("{") && !text.hasPrefix("Code_"), "\(language) \(code): \(text)")
        }
    }

    // MARK: Problems

    @Test func loadProblemsInPlainWords() {
        #expect(de.loadProblem(BackendError.hubUnreachable) == "Der Hub ist gerade nicht erreichbar.")
        #expect(en.loadProblem(BackendError.agentUnreachable) == "The pcn agent on this Mac isn't answering.")
        #expect(en.loadProblem(BackendError.unavailable) == "This agent version can't do this yet.")
        #expect(de.loadProblem(BackendError.server(status: 500, code: "internal")) == "Der Agent meldet einen Fehler (500).")
        #expect(de.loadProblem(BackendError.server(status: 409, code: "not_wakeable"))
            == "Für dieses Gerät ist keine Wake-on-LAN-Adresse bekannt.")
        #expect(en.loadProblem(BackendError.busy) == "Not while a job is running; try again when it's done.")
        #expect(en.loadProblem(URLError(.timedOut)) == "The pcn agent on this Mac isn't answering.")
    }

    @Test func aRefusedSettingSaysWhatTheAgentAllows() {
        let cpus = BackendError.refused(fields: ["limits.cpus": "must be from 1 to 12"], message: "settings out of bounds")
        #expect(de.settingRefused(cpus, field: "limits.cpus") == "Nicht gespeichert: erlaubt sind 1 bis 12")
        let memory = BackendError.refused(fields: ["limits.memory": "must be at most 22.0 GiB, 2.0 GiB less than the 24.0 GiB this device has"],
                                          message: "settings out of bounds")
        #expect(de.settingRefused(memory, field: "limits.memory")
            == "Nicht gespeichert: höchstens 22 GB, 2 GB weniger als die 24 GB dieses Geräts")
        #expect(en.settingRefused(memory, field: "cache_limit") == "Not saved: The agent did not accept this value.")
        #expect(en.settingRefused(BackendError.server(status: 409, code: "not_wakeable"), field: "auto")
            == "Not saved: No Wake-on-LAN address is known for this device.")
    }

    // MARK: Numbers, durations and times

    @Test func clocksLengthsAndSpans() {
        #expect(Texts.clock(252) == "4:12")
        #expect(Texts.clock(3852) == "1:04:12")
        #expect(en.length(45) == "45 sec")
        #expect(en.length(1800) == "30 min")
        #expect(de.length(5400) == "1 Std. 30 Min.")
        #expect(en.minutesUp(61) == "2 min")
        #expect(en.span(130) == "2 min")
        #expect(de.span(7300) == "2 Std.")
    }

    @Test func howLongAgo() {
        let now = date("2026-12-18T12:00:00Z")
        #expect(en.ago(now.addingTimeInterval(-20), now: now) == "just now")
        #expect(de.ago(now.addingTimeInterval(-300), now: now) == "vor 5 Min.")
        #expect(en.ago(now.addingTimeInterval(-30 * 3600), now: now) == "yesterday")
        #expect(de.ago(now.addingTimeInterval(-3 * 86400), now: now) == "vor 3 Tagen")
    }

    @Test func percentAndSizes() {
        #expect(en.percent(43.4) == "43%")
        #expect(de.percent(43.5) == "44 %")
        #expect(en.bytes(ByteCount(512 << 20)) == "512 MB")
        #expect(de.bytes(ByteCount(3_435_973_837)) == "3,2 GB")
        #expect(en.bytes(ByteCount(12 << 30)) == "12 GB")
    }

    @Test func changesAgainstThePreviousPeriod() {
        #expect(en.delta(3, period: .today) == "+3 vs. yesterday")
        #expect(en.delta(-2, period: .week) == "\u{2212}2 vs. last week")
        #expect(de.delta(0, period: .today) == "\u{00B1}0 zu gestern")
    }

    @Test func barLabelsAndTimes() {
        let monday = date("2026-12-14T13:00:00Z")
        #expect(de.barLabel(monday, bucket: .hour) == "14")
        #expect(de.barLabel(monday, bucket: .day) == "Mo")
        #expect(en.barLabel(monday, bucket: .day) == "Mon")
        #expect(de.barLabel(monday, bucket: .day, month: true) == "14")
        #expect(de.timeOfDay(date("2026-12-18T13:32:00Z")) == "14:32")
        #expect(de.dateAndTime(date("2026-12-18T13:32:00Z")) == "18.12.2026, 14:32")
        #expect(de.dateAndTime(date("2026-12-18T13:32:00Z"), now: date("2026-12-20T13:32:00Z")) == "18.12., 14:32")
        #expect(de.dateAndTime(date("2026-12-18T13:32:00Z"), now: date("2027-01-02T13:32:00Z")) == "18.12.2026, 14:32")
        #expect(Texts.brief("GPU ausgelastet (93 %)") == "GPU ausgelastet")
        #expect(Texts.brief("(Pause)") == "(Pause)")
        #expect(de.day(date("2026-12-18T23:32:00Z")) == "19.12.2026")
        #expect(en.format(.timelineDay, en.day(date("2026-12-18T13:32:00Z"))).hasPrefix("Activity on 12/18/2026"))
    }

    @Test func aFinishTimeNamesTheDayWhenItWasNotToday() {
        let now = date("2026-12-19T01:30:00Z")
        #expect(de.finishedAt(date("2026-12-19T00:15:00Z"), now: now) == "1:15")
        #expect(de.finishedAt(date("2026-12-18T22:15:00Z"), now: now) == "18.12., 23:15")
    }

    // MARK: Settings

    @Test func coresMemoryModesAndColors() {
        #expect(en.ofCores(4, of: 16) == "4 of 16 cores")
        #expect(de.ofMemory(ByteCount(8 << 30), of: ByteCount((24 << 30) - (600 << 20))) == "8 GB von 24 GB")
        #expect(en.modeName(.gentle) == "Only spare power")
        #expect(en.modeDetail(.away) == "While someone works at the Mac, no new job starts.")
        #expect(de.colorName("teal") == "Petrol")
        #expect(en.colorName("weird") == "weird")
    }

    // MARK: Notifications

    @Test func aFinishedJobsNotification() {
        let now = date("2026-12-18T12:00:00Z")
        var job = Job(id: "a", spec: Job.Spec(project: "web", name: "build"), state: .failed, device: "pc")
        job.exitCode = 2
        job.started = now.addingTimeInterval(-252)
        job.finished = now
        let note = en.notification(for: job, now: now)
        #expect(note.title == "build failed")
        #expect(note.body == "web · pc · 4:12 · exit code 2")
        job.state = .succeeded
        #expect(de.notification(for: job, now: now).title == "build ist fertig")
        #expect(de.place(job) == "pc")
        job.device = nil
        job.reused = "j-abcdefghij"
        #expect(en.notification(for: job, now: now).body == "web · Reused")
        #expect(de.place(job) == "Übernommen")
        #expect(HistoryPage.rows([job], now: now)[0].duration == nil)
    }
}
