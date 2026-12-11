package server

// G345: a Windows launch with a cron job started Node at once, because
// hostTimeZone could not name the zone there (getLocalTimezone() is ICU's
// detected zone). ICU's uprv_detectWindowsTimeZone (wintz.cpp) takes the
// TimeZoneKeyName of GetDynamicTimeZoneInformation and looks it up in
// windowsZones for the region of the user's GEOCLASS_NATION, else "001",
// the first zone listed; Go does the same now, and Node keeps a clock with
// daylight time turned off by hand (ICU's Etc/GMT zones) or no key name.

// winZoneInfo is what ICU reads on Windows.
type winZoneInfo struct {
	key    string // TimeZoneKeyName
	dstOff bool   // DynamicDaylightTimeDisabled
	region string // GEO_ISO2 of GetUserGeoID(GEOCLASS_NATION), "" none
}

// winZoneProbe reads it (set on Windows; false: unreadable).
var winZoneProbe func() (winZoneInfo, bool)

// windowsZoneID is the zone ICU picks for z ("", false: Node's).
func windowsZoneID(z winZoneInfo) (string, bool) {
	if z.dstOff || z.key == "" {
		return "", false
	}
	m, ok := windowsZones[z.key]
	if !ok {
		return "", false
	}
	id, ok := m[z.region]
	if !ok {
		id = m["001"]
	}
	return id, id != ""
}

// windowsHostZone is the zone the child's ICU detects on this Windows host.
func windowsHostZone() (string, bool) {
	if winZoneProbe == nil {
		return "", false
	}
	z, ok := winZoneProbe()
	if !ok {
		return "", false
	}
	return windowsZoneID(z)
}
