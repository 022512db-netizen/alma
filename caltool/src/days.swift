import Foundation

/// How an event's times are written for a reader who thinks in the user's
/// own days. An all-day event starts at local midnight, which east of
/// Greenwich is the day before in UTC: written as an instant in UTC, an
/// event of the 22nd reads as one of the 21st.
struct DayWords {
    let timeZone: TimeZone
    private let calendar: Calendar
    private let dayFormat: DateFormatter
    private let instantFormat: ISO8601DateFormatter

    init(timeZone: TimeZone) {
        self.timeZone = timeZone
        var cal = Calendar(identifier: .gregorian)
        cal.timeZone = timeZone
        calendar = cal
        dayFormat = DateFormatter()
        dayFormat.locale = Locale(identifier: "en_US_POSIX")
        dayFormat.calendar = cal
        dayFormat.timeZone = timeZone
        dayFormat.dateFormat = "yyyy-MM-dd"
        instantFormat = ISO8601DateFormatter()
        instantFormat.formatOptions = [.withInternetDateTime]
        instantFormat.timeZone = timeZone
    }

    /// The local calendar day of an instant: "2026-12-22".
    func day(_ date: Date) -> String { dayFormat.string(from: date) }

    /// The instant with the local offset: "2026-12-22T00:00:00+08:00".
    func instant(_ date: Date) -> String { instantFormat.string(from: date) }

    /// The first and last local days an event covers. An end at midnight
    /// belongs to the day before it, unless the event has no length.
    func span(start: Date, end: Date) -> (first: String, last: String) {
        let last = end > start ? end.addingTimeInterval(-1) : start
        return (day(start), day(max(start, last)))
    }
}
