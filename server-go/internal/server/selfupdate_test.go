package server

import "testing"

// A server the package's launcher started (ALMA_SERVER_VERSIONS) has Node's
// self-updater: a lazy Node wakes for it unless ALMA_AUTO_UPDATE is off, and
// the update status is always Node's to answer, never the idle headless one.
func TestSelfUpdatingFromLauncherEnv(t *testing.T) {
	for _, c := range []struct {
		env  []string
		want bool
	}{
		{nil, false},
		{[]string{"ALMA_SERVER_VERSIONS=/d/server/versions"}, true},
		{[]string{"ALMA_SERVER_VERSIONS=/d/server/versions", "ALMA_AUTO_UPDATE=download"}, true},
		{[]string{"ALMA_SERVER_VERSIONS=/d/server/versions", "ALMA_AUTO_UPDATE=0"}, false},
		{[]string{"ALMA_SERVER_VERSIONS=/d/server/versions", "ALMA_AUTO_UPDATE= Off "}, false},
		{[]string{"ALMA_AUTO_UPDATE=1"}, false},
	} {
		s := &Server{nodeEnv: c.env}
		if got := s.selfUpdating(); got != c.want {
			t.Errorf("selfUpdating(%v) = %v, want %v", c.env, got, c.want)
		}
	}
	s := &Server{nodeEnv: []string{"ALMA_SERVER_VERSIONS=/d/server/versions", "ALMA_AUTO_UPDATE=0"}}
	if _, ok := s.idleUpdateInfo(); ok {
		t.Fatal("idleUpdateInfo answered for a launcher-started server")
	}
}
