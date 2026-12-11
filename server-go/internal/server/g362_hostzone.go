package server

// G362: the context gauge and the turn builders read the host zone with
// threadshttp.HostZone, which knows only TZ and the /etc/localtime link:
// on Windows it named no zone, so every gauge poll of an idle Windows
// install woke Node ("gauge: no host zone") and a Go-built history with a
// user row of no zone of its own went to Node. They read hostTimeZone
// now, which also names the zone Windows' ICU detects (G345) and spells it
// as Node does (G351).

// hostZone is hostTimeZone, "" when Go cannot name the zone.
func (s *Server) hostZone() string {
	z, _ := s.hostTimeZone()
	return z
}
