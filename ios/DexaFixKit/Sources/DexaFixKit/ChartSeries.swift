public enum ChartRange: String, Sendable, CaseIterable, Codable {
    case month
    case threeMonths
    case year
    case all

    var days: Int? {
        switch self {
        case .month: return 31
        case .threeMonths: return 92
        case .year: return 366
        case .all: return nil
        }
    }
}

public struct ChartPoint: Sendable, Equatable {
    public let day: Day
    public let value: Double
    public let sd: Double?
    /// A DEXA scan was done on this day.
    public let isScan: Bool
    public let origin: String

    public var lower: Double? { sd.map { value - $0 } }
    public var upper: Double? { sd.map { value + $0 } }
}

public struct ChartSeries: Sendable, Equatable {
    public let field: String
    /// Oldest first.
    public let points: [ChartPoint]

    public init(field: String, points: [ChartPoint]) {
        self.field = field
        self.points = points
    }

    /// The days that have the field.
    public init(field: String, days: [EstimateDay]) {
        var points: [ChartPoint] = []
        for day in days {
            guard let v = day.values[field] else { continue }
            points.append(ChartPoint(day: day.date, value: v.value, sd: v.sd,
                                     isScan: v.origin == "dexa" || v.scan != nil, origin: v.origin))
        }
        self.init(field: field, points: points.sorted { $0.day < $1.day })
    }

    /// The last part of the series, counted back from its newest day.
    public func limited(to range: ChartRange) -> ChartSeries {
        guard let count = range.days, let newest = points.last?.day else { return self }
        let first = newest.adding(days: 1 - count)
        return ChartSeries(field: field, points: points.filter { $0.day >= first })
    }

    /// At most `maxPoints` points, keeping the first, last, lowest, highest and scan days (which
    /// may make it longer when `maxPoints` is very small).
    public func downsampled(to maxPoints: Int) -> ChartSeries {
        if points.count <= maxPoints || points.count < 3 { return self }
        var lowest = 0
        var highest = 0
        var keep: Set<Int> = [0, points.count - 1]
        for (index, point) in points.enumerated() {
            if point.value < points[lowest].value { lowest = index }
            if point.value > points[highest].value { highest = index }
            if point.isScan && keep.count < maxPoints - 2 { keep.insert(index) }
        }
        keep.insert(lowest)
        keep.insert(highest)
        let free = maxPoints - keep.count
        if free > 0 {
            let others = points.indices.filter { !keep.contains($0) }
            let take = min(free, others.count)
            for i in 0..<take {
                keep.insert(others[(i * others.count + others.count / 2) / take])
            }
        }
        return ChartSeries(field: field, points: keep.sorted().map { points[$0] })
    }
}
