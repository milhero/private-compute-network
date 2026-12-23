import Foundation

/// What a device measured over time and what the hub learned from it. Mirrors `api.DeviceMeasurements`.
public struct DeviceMeasurements: Sendable, Hashable {
    /// Minutes or hours, oldest first.
    public var points: [MeasurePoint] = []
    /// How much longer a job takes beside others that use all cores: 0.8 is 80 %.
    public var slowdown: Double = 0
    public var influences: [Influence] = []
    /// How many measured runs the hub could learn from.
    public var runs: Int = 0

    public init(points: [MeasurePoint] = [], slowdown: Double = 0, influences: [Influence] = [], runs: Int = 0) {
        self.points = points
        self.slowdown = slowdown
        self.influences = influences
        self.runs = runs
    }
}

/// One minute or hour of a device, its values by name.
public struct MeasurePoint: Sendable, Hashable, Decodable {
    public var at: Date
    public var values: [String: Measure]

    public init(at: Date, values: [String: Measure]) {
        self.at = at
        self.values = values
    }

    private enum Keys: String, CodingKey { case at, values }

    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: Keys.self)
        at = try c.decode(Date.self, forKey: .at)
        values = c.value(.values, or: [String: Written]()).compactMapValues(\.measure)
    }

    /// A value as the hub writes it: samples, mean, highest. One that cannot be read is left out
    /// and takes no other with it.
    private struct Written: Decodable {
        let measure: Measure?

        init(from decoder: any Decoder) throws {
            guard var list = try? decoder.unkeyedContainer(), let samples = try? list.decode(Double.self),
                  let mean = try? list.decode(Double.self), samples >= 1 else {
                measure = nil
                return
            }
            measure = Measure(samples: Int(samples), mean: mean)
        }
    }
}

public struct Measure: Sendable, Hashable {
    public var samples: Int
    public var mean: Double

    public init(samples: Int, mean: Double) {
        self.samples = samples
        self.mean = mean
    }
}

/// A measured value that changes how long jobs take: by `effect` (0.1 is 10 % longer) when it is
/// one `spread` above its `mean`.
public struct Influence: Sendable, Hashable, Decodable {
    public var sensor: String
    public var effect: Double
    public var mean: Double
    public var spread: Double

    public init(sensor: String, effect: Double, mean: Double, spread: Double) {
        self.sensor = sensor
        self.effect = effect
        self.mean = mean
        self.spread = spread
    }

    private enum Keys: String, CodingKey { case sensor, effect, mean, spread }

    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: Keys.self)
        sensor = try c.decode(String.self, forKey: .sensor)
        effect = c.value(.effect, or: 0)
        mean = c.value(.mean, or: 0)
        spread = c.value(.spread, or: 0)
    }
}

extension DeviceMeasurements: Decodable {
    private enum Keys: String, CodingKey { case points, slowdown, influences, runs }

    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: Keys.self)
        points = (c.optional(.points) as LossyList<MeasurePoint>?)?.elements ?? []
        slowdown = c.value(.slowdown, or: 0)
        influences = (c.optional(.influences) as LossyList<Influence>?)?.elements ?? []
        runs = c.value(.runs, or: 0)
    }
}
