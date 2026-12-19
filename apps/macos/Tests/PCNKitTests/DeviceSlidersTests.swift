import Foundation
import Testing
@testable import PCNKit

@Suite("The device limit sliders")
struct DeviceSlidersTests {
    private let g = DeviceSliders.gib

    private func s(cpus: Int = 16, memory: Int64? = nil, cpuLimit: Double = 0, memoryLimit: Int64 = 0,
                   cache: Int64? = nil, free: Int64? = nil, used: Int64? = nil) -> LocalSettings {
        LocalSettings(
            limits: LocalLimits(cpus: cpuLimit, memory: ByteCount(memoryLimit)),
            cacheLimit: ByteCount(cache ?? 20 * g),
            hardware: LocalHardware(cpus: cpus, memory: ByteCount(memory ?? 24 * g),
                                    diskFree: ByteCount(free ?? 100 * g), cacheUsed: ByteCount(used ?? 3 * g)))
    }

    @Test func processorRunsFromOneToTheCores() {
        #expect(DeviceSliders.cpus(s()) == 1...16)
        #expect(DeviceSliders.cpus(s(cpus: 0)) == 1...1)
    }

    @Test(arguments: [(0.0, 16), (3.6, 4), (40.0, 16)])
    func processorValueIsAllCoresWithoutALimitAndStaysInRange(limit: Double, value: Int) {
        #expect(DeviceSliders.cpuValue(s(cpuLimit: limit)) == value)
    }

    @Test func memoryLeavesTwoGigabytesToTheSystem() {
        #expect(DeviceSliders.memoryGiB(s()) == 1...22)
        #expect(DeviceSliders.memoryGiB(s(memory: 2 * g)) == 1...1)
    }

    @Test(arguments: [(Int64(0), 22), (Int64(8), 8), (Int64(64), 22)])
    func memoryValueIsTheTopWithoutALimit(limitGiB: Int64, value: Int) {
        #expect(DeviceSliders.memoryValue(s(memoryLimit: limitGiB * g)) == value)
    }

    @Test func cacheRunsFromTwoGigabytesToWhatTheDiskCouldHold() {
        #expect(DeviceSliders.cacheGiB(s()) == 2...103)
        #expect(DeviceSliders.cacheGiB(s(cache: 200 * g, free: 10 * g)) == 2...200)
        #expect(DeviceSliders.cacheValue(s()) == 20)
    }

    @Test func gigabytesBecomeBytes() {
        #expect(DeviceSliders.bytes(8) == ByteCount(8 * g))
    }

    @Test func limitsSayWhatTheyAreOf() throws {
        let de = try Catalog.texts("de")
        let en = try Catalog.texts("en")
        #expect(de.ofCores(4, of: 16) == "4 von 16 Kernen")
        #expect(en.ofCores(4, of: 16) == "4 of 16 cores")
        #expect(en.ofMemory(ByteCount(8 * g), of: ByteCount(24 * g)) == "8 GB of 24 GB")
        // macOS reports a little less than the installed memory; the line names the round amount.
        #expect(de.ofMemory(ByteCount(8 * g), of: ByteCount(24 * g - 600 * 1024 * 1024)) == "8 GB von 24 GB")
    }

    @Test func modesHaveNamesAndDetails() throws {
        let de = try Catalog.texts("de")
        #expect(de.modeName(.full) == "Volle Leistung")
        #expect(de.modeName(.away) == "Nur wenn ich weg bin")
        #expect(!de.modeDetail(.gentle).isEmpty)
    }
}
