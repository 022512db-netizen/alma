import EventKit
import Foundation

// MARK: - Argument Parsing

struct Args {
    var subcommand: String = "events"
    var fromDate: String?
    var toDate: String?
    var fromInstant: String?
    var toInstant: String?
    var json: Bool = false
    var calendarFilter: [String] = []
    // For 'add' subcommand
    var title: String?
    var startDateTime: String?
    var endDateTime: String?
    var location: String?
    var notes: String?
    var allDay: Bool = false
}

func parseArgs() -> Args {
    var args = Args()
    let argv = CommandLine.arguments.dropFirst() // skip binary name
    var iter = argv.makeIterator()

    // First non-flag argument is the subcommand
    if let first = argv.first, !first.hasPrefix("-") {
        args.subcommand = first
        _ = iter.next() // consume it
    }

    while let arg = iter.next() {
        switch arg {
        case "--from":
            args.fromDate = iter.next()
        case "--to":
            args.toDate = iter.next()
        case "--from-at":
            args.fromInstant = iter.next()
        case "--to-at":
            args.toInstant = iter.next()
        case "--json":
            args.json = true
        case "--calendar":
            if let cal = iter.next() { args.calendarFilter.append(cal) }
        case "--title":
            args.title = iter.next()
        case "--start":
            args.startDateTime = iter.next()
        case "--end":
            args.endDateTime = iter.next()
        case "--location":
            args.location = iter.next()
        case "--notes":
            args.notes = iter.next()
        case "--all-day":
            args.allDay = true
        case "help", "--help", "-h":
            printUsage()
            exit(0)
        default:
            // If it matches the subcommand we already parsed, skip
            if arg == args.subcommand { continue }
            break
        }
    }

    return args
}

func printUsage() {
    let usage = """
    CalTool - macOS Calendar Query Tool (powered by EventKit)

    Usage:
      CalTool [events] [options]       Query calendar events (default: today)
      CalTool add [options]            Create a new calendar event
      CalTool calendars [--json]       List available calendars
      CalTool help                     Show this help

    Query options:
      --from YYYY-MM-DD               Start date (default: today)
      --to YYYY-MM-DD                 Last day, included (default: same as --from)
      --from-at ISO8601               Exact start instant (requires --to-at)
      --to-at ISO8601                 Exact exclusive end instant
      --calendar "name"               Filter by calendar name (repeatable)
      --json                          Output as JSON. Times carry the local offset;
                                      startDay and endDay are the first and last
                                      local days of an event, both included

    Add options:
      --title "Meeting"               Event title (required)
      --start "YYYY-MM-DD HH:mm"     Start datetime (required)
      --end "YYYY-MM-DD HH:mm"       End datetime (required)
      --calendar "name"               Target calendar (optional, uses default)
      --location "place"              Location (optional)
      --notes "text"                  Notes (optional)
      --all-day                       Create as all-day event
      --json                          Output result as JSON

    Examples:
      CalTool                                            # Today's events
      CalTool events --from 2026-04-07 --to 2026-04-11 --json
      CalTool add --title "Lunch" --start "2026-04-08 12:00" --end "2026-04-08 13:00"
      CalTool calendars --json
    """
    print(usage)
}

// MARK: - Date Helpers

func parseDate(_ str: String) -> Date? {
    let fmts = [
        "yyyy-MM-dd HH:mm",
        "yyyy-MM-dd HH:mm:ss",
        "yyyy-MM-dd",
    ]
    let formatter = DateFormatter()
    formatter.locale = Locale(identifier: "en_US_POSIX")
    for fmt in fmts {
        formatter.dateFormat = fmt
        if let d = formatter.date(from: str) { return d }
    }
    return nil
}

func startOfDay(_ date: Date) -> Date {
    return Calendar.current.startOfDay(for: date)
}

func endOfDay(_ date: Date) -> Date {
    var comps = DateComponents()
    comps.day = 1
    comps.second = -1
    return Calendar.current.date(byAdding: comps, to: startOfDay(date))!
}

// MARK: - Output Helpers

func printError(_ message: String, json: Bool) {
    if json {
        printJSON(["status": "error", "error": message])
    } else {
        fputs("Error: \(message)\n", stderr)
    }
}

func printJSON(_ object: [String: Any]) {
    do {
        let data = try JSONSerialization.data(withJSONObject: object, options: [.sortedKeys])
        print(String(data: data, encoding: .utf8)!)
    } catch {
        fputs("Error: JSON serialization failed\n", stderr)
        exit(2)
    }
}

// MARK: - Event Querying

func queryEvents(store: EKEventStore, args: Args) {
    let today = Date()
    let start: Date
    let end: Date

    func instant(_ value: String) -> Date? {
        let fmt = ISO8601DateFormatter()
        fmt.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        if let date = fmt.date(from: value) { return date }
        fmt.formatOptions = [.withInternetDateTime]
        return fmt.date(from: value)
    }
    if args.fromInstant != nil || args.toInstant != nil {
        guard args.fromDate == nil, args.toDate == nil,
              let from = args.fromInstant, let to = args.toInstant,
              let first = instant(from), let last = instant(to), first < last else {
            printError("Use both --from-at and --to-at with valid ISO8601 instants, start < exclusive end; do not mix date options.", json: args.json)
            exit(2)
        }
        start = first
        end = last
    } else {
    if let fromStr = args.fromDate {
        guard let d = parseDate(fromStr) else {
            printError("Invalid --from date: \(fromStr). Use YYYY-MM-DD format.", json: args.json)
            exit(2)
        }
        start = startOfDay(d)
    } else {
        start = startOfDay(today)
    }

    if let toStr = args.toDate {
        guard let d = parseDate(toStr) else {
            printError("Invalid --to date: \(toStr). Use YYYY-MM-DD format.", json: args.json)
            exit(2)
        }
        end = endOfDay(d)
    } else {
        end = endOfDay(start)
    }
    }

    // Filter calendars if requested
    var calendars: [EKCalendar]? = nil
    if !args.calendarFilter.isEmpty {
        let allCals = store.calendars(for: .event)
        calendars = allCals.filter { cal in
            args.calendarFilter.contains { filter in
                cal.title.localizedCaseInsensitiveCompare(filter) == .orderedSame
            }
        }
        if calendars?.isEmpty == true {
            printError("No calendars found matching: \(args.calendarFilter.joined(separator: ", "))", json: args.json)
            exit(2)
        }
    }

    let predicate = store.predicateForEvents(withStart: start, end: end, calendars: calendars)
    let events = store.events(matching: predicate)
        .filter { $0.startDate < end && $0.endDate > start }
        .sorted { $0.startDate < $1.startDate }

    if args.json {
        printEventsJSON(events, from: start, to: end)
    } else {
        printEventsHuman(events)
    }
}

func printEventsJSON(_ events: [EKEvent], from: Date, to: Date) {
    let words = DayWords(timeZone: .current)
    let items: [[String: Any]] = events.prefix(2000).map { event in
        let span = words.span(start: event.startDate, end: event.endDate)
        var item: [String: Any] = ["title": event.title ?? "Untitled", "startDate": words.instant(event.startDate),
            "endDate": words.instant(event.endDate), "startDay": span.first, "endDay": span.last, "isAllDay": event.isAllDay,
            "recurrent": event.hasRecurrenceRules || event.occurrenceDate != event.startDate]
        if let value = event.eventIdentifier { item["identifier"] = value }
        if let value = event.location { item["location"] = value }
        if let value = event.calendar?.title { item["calendar"] = value }
        if let value = event.notes { item["notes"] = value }
        return item
    }
    let asked = words.span(start: from, end: to)
    printJSON(["status": "ok", "count": items.count, "hasMore": events.count > items.count, "events": items,
        "today": words.day(Date()), "fromDay": asked.first, "toDay": asked.last, "timeZone": words.timeZone.identifier])
}

func printEventsHuman(_ events: [EKEvent]) {
    if events.isEmpty {
        print("No events found.")
        return
    }

    let timeFmt = DateFormatter()
    timeFmt.dateFormat = "HH:mm"
    let words = DayWords(timeZone: .current)

    var currentDay = ""
    for event in events {
        let span = words.span(start: event.startDate, end: event.endDate)
        let day = span.first == span.last ? span.first : "\(span.first) to \(span.last)"
        if day != currentDay {
            if !currentDay.isEmpty { print("") }
            print("=== \(day) ===")
            currentDay = day
        }
        let timeStr = event.isAllDay ? "All day" : "\(timeFmt.string(from: event.startDate)) - \(timeFmt.string(from: event.endDate))"
        print("\u{1F4C5} \(event.title ?? "Untitled")")
        print("   Time: \(timeStr)")
        if let loc = event.location, !loc.isEmpty {
            print("   Location: \(loc)")
        }
        if let cal = event.calendar?.title {
            print("   Calendar: \(cal)")
        }
    }
    print("\nTotal: \(events.count) event\(events.count == 1 ? "" : "s")")
}

// MARK: - Event Creation

func addEvent(store: EKEventStore, args: Args) {
    guard let title = args.title else {
        printError("--title is required for add", json: args.json)
        exit(2)
    }
    guard let startStr = args.startDateTime else {
        printError("--start is required for add", json: args.json)
        exit(2)
    }
    guard let endStr = args.endDateTime else {
        printError("--end is required for add", json: args.json)
        exit(2)
    }
    guard let startDate = parseDate(startStr) else {
        printError("Invalid --start date: \(startStr). Use 'YYYY-MM-DD HH:mm' format.", json: args.json)
        exit(2)
    }
    guard let endDate = parseDate(endStr) else {
        printError("Invalid --end date: \(endStr). Use 'YYYY-MM-DD HH:mm' format.", json: args.json)
        exit(2)
    }

    let event = EKEvent(eventStore: store)
    event.title = title
    event.startDate = startDate
    event.endDate = endDate
    event.isAllDay = args.allDay

    if let loc = args.location {
        event.location = loc
    }
    if let notes = args.notes {
        event.notes = notes
    }

    // Set calendar
    if let calName = args.calendarFilter.first {
        let allCals = store.calendars(for: .event)
        if let cal = allCals.first(where: { $0.title.localizedCaseInsensitiveCompare(calName) == .orderedSame }) {
            event.calendar = cal
        } else {
            printError("Calendar not found: \(calName)", json: args.json)
            exit(2)
        }
    } else {
        event.calendar = store.defaultCalendarForNewEvents
    }

    do {
        try store.save(event, span: .thisEvent)
        if args.json {
            let escaped = title.replacingOccurrences(of: "\\", with: "\\\\").replacingOccurrences(of: "\"", with: "\\\"")
            print("{\"status\":\"ok\",\"eventId\":\"\(event.eventIdentifier ?? "")\",\"title\":\"\(escaped)\"}")
        } else {
            print("Event created: \(title)")
            print("  Start: \(startStr)")
            print("  End: \(endStr)")
            if let cal = event.calendar?.title {
                print("  Calendar: \(cal)")
            }
        }
    } catch {
        printError("Failed to save event: \(error.localizedDescription)", json: args.json)
        exit(1)
    }
}

// MARK: - List Calendars

func listCalendars(store: EKEventStore, json: Bool) {
    let calendars = store.calendars(for: .event)
    if json {
        var items: [String] = []
        for cal in calendars {
            let title = cal.title.replacingOccurrences(of: "\\", with: "\\\\").replacingOccurrences(of: "\"", with: "\\\"")
            let source = (cal.source?.title ?? "Unknown").replacingOccurrences(of: "\\", with: "\\\\").replacingOccurrences(of: "\"", with: "\\\"")
            let typeStr: String
            switch cal.type {
            case .local: typeStr = "local"
            case .calDAV: typeStr = "calDAV"
            case .exchange: typeStr = "exchange"
            case .subscription: typeStr = "subscription"
            case .birthday: typeStr = "birthday"
            @unknown default: typeStr = "unknown"
            }
            items.append("{\"title\":\"\(title)\",\"source\":\"\(source)\",\"type\":\"\(typeStr)\",\"allowsModify\":\(cal.allowsContentModifications)}")
        }
        print("{\"status\":\"ok\",\"count\":\(calendars.count),\"calendars\":[\(items.joined(separator: ","))]}")
    } else {
        if calendars.isEmpty {
            print("No calendars found.")
            return
        }
        for cal in calendars {
            let modifiable = cal.allowsContentModifications ? "writable" : "read-only"
            print("\u{1F4C6} \(cal.title) [\(cal.source?.title ?? "Unknown")] (\(modifiable))")
        }
        print("\nTotal: \(calendars.count) calendar\(calendars.count == 1 ? "" : "s")")
    }
}

// MARK: - Main

let store = EKEventStore()
let semaphore = DispatchSemaphore(value: 0)
let args = parseArgs()

func runWithAccess() {
    switch args.subcommand {
    case "events":
        queryEvents(store: store, args: args)
    case "add":
        addEvent(store: store, args: args)
    case "calendars":
        listCalendars(store: store, json: args.json)
    default:
        printError("Unknown subcommand: \(args.subcommand). Use 'events', 'add', or 'calendars'.", json: args.json)
        exit(2)
    }
    semaphore.signal()
}

func handleDenied() {
    printError("ACCESS_DENIED: Calendar access was denied. Please grant permission in System Settings > Privacy & Security > Calendars.", json: args.json)
    semaphore.signal()
}

if #available(macOS 14.0, *) {
    store.requestFullAccessToEvents { granted, _ in
        if granted { runWithAccess() } else { handleDenied(); exit(1) }
    }
} else {
    store.requestAccess(to: .event) { granted, _ in
        if granted { runWithAccess() } else { handleDenied(); exit(1) }
    }
}

// A permission/calendar service that never invokes its callback must not leave
// an invisible helper alive forever after the caller stops waiting.
if semaphore.wait(timeout: .now() + 18) == .timedOut {
    printError("ACCESS_TIMEOUT: Calendar service or permission request did not respond. Check Calendar permissions and retry; no calendar results were read.", json: args.json)
    exit(1)
}
