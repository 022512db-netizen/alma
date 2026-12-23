import Foundation

// Compiled with src/days.swift by test.sh: no calendar and no permission needed.
var failed = 0
func check(_ got: String, _ want: String, _ what: String) {
    if got != want {
        failed += 1
        fputs("\(what): got \(got), want \(want)\n", stderr)
    }
}
func at(_ s: String) -> Date { ISO8601DateFormatter().date(from: s)! }
func span(_ w: DayWords, _ a: String, _ b: String) -> String {
    let s = w.span(start: at(a), end: at(b))
    return "\(s.first)..\(s.last)"
}

let shanghai = DayWords(timeZone: TimeZone(identifier: "Asia/Shanghai")!)
let newYork = DayWords(timeZone: TimeZone(identifier: "America/New_York")!)

// The winter solstice of 2026 in a UTC+8 calendar: all day on the 22nd. It was
// written 2026-12-21T16:00:00Z, and announced on the 21st (Discord: Been).
check(shanghai.instant(at("2026-12-21T16:00:00Z")), "2026-12-22T00:00:00+08:00", "all-day start, UTC+8")
check(span(shanghai, "2026-12-21T16:00:00Z", "2026-12-22T15:59:59Z"), "2026-12-22..2026-12-22", "all day, UTC+8")
check(span(shanghai, "2026-12-21T16:00:00Z", "2026-12-22T16:00:00Z"), "2026-12-22..2026-12-22", "all day ending at midnight, UTC+8")
check(span(shanghai, "2026-12-21T16:00:00Z", "2026-12-24T15:59:59Z"), "2026-12-22..2026-12-24", "three days, UTC+8")
// An early meeting is the day before in UTC as well.
check(span(shanghai, "2026-12-21T23:00:00Z", "2026-12-22T00:00:00Z"), "2026-12-22..2026-12-22", "07:00 to 08:00, UTC+8")
check(span(shanghai, "2026-12-22T15:00:00Z", "2026-12-22T17:00:00Z"), "2026-12-22..2026-12-23", "past midnight, UTC+8")
check(span(shanghai, "2026-12-21T16:00:00Z", "2026-12-21T16:00:00Z"), "2026-12-22..2026-12-22", "no length, at midnight")
// West of Greenwich the evening is the next day in UTC.
check(newYork.instant(at("2026-12-23T01:00:00Z")), "2026-12-22T20:00:00-05:00", "evening, New York")
check(span(newYork, "2026-12-22T05:00:00Z", "2026-12-23T04:59:59Z"), "2026-12-22..2026-12-22", "all day, New York")
// The day the clocks go forward has 23 hours.
check(span(newYork, "2026-03-08T05:00:00Z", "2026-03-09T03:59:59Z"), "2026-03-08..2026-03-08", "all day, spring forward")

if failed > 0 { exit(1) }
print("ok")
