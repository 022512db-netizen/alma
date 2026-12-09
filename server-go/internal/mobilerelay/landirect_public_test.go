package mobilerelay

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// Tests never touch the real router.
func init() { portMappingEnabled = false }

func TestPublicHostsOf(t *testing.T) {
	eq := func(got []string, want ...string) {
		t.Helper()
		if strings.Join(got, ",") != strings.Join(want, ",") {
			t.Fatalf("got %q want %q", got, want)
		}
	}
	ifs := []lanAdapter{
		{Name: "en1", IPv4: []string{"10.0.0.5"}, IPv6: []string{"fe80::1", "fd00::5"}},
		{Name: "en0", IPv4: []string{"192.168.1.9", "203.0.114.7"}, IPv6: []string{
			"2408:8207:1:2::a", "fe80::2", "2001:db8::1", "2002:c000:204::1", "2001:0:53aa:64c::1", "2408:8207:1:2::a",
		}},
		{Name: "utun4", IPv4: []string{"100.101.7.3"}, IPv6: []string{"2409:8a00::9"}}, // a VPN: never
		{Name: "lo0", Internal: true, IPv6: []string{"2409:8a00::8"}},
		{Name: "en5", IPv4: []string{"198.18.0.1", "100.70.1.1", "8.8.4.4"}, IPv6: []string{"240e::1", "240e::2", "240e::3", "240e::4"}},
	}
	eq(publicHostsOf(ifs, ""), "203.0.114.7", "8.8.4.4", "2408:8207:1:2::a", "240e::1", "240e::2", "240e::3")
	eq(publicHostsOf(ifs, "1.2.3.4"), "203.0.114.7", "8.8.4.4", "1.2.3.4", "2408:8207:1:2::a", "240e::1", "240e::2", "240e::3")
	eq(publicHostsOf(ifs, "100.64.3.3")[:2], "203.0.114.7", "8.8.4.4") // a CGNAT "public" address is no road
	eq(publicHostsOf([]lanAdapter{ad("en0", "192.168.1.9")}, ""))
}

func TestIsPublicIPv4(t *testing.T) {
	for s, want := range map[string]bool{
		"1.2.3.4": true, "114.114.114.114": true, "192.168.1.1": false, "10.1.1.1": false, "172.20.1.1": false,
		"100.64.0.1": false, "100.127.255.1": false, "100.128.0.1": true, "198.18.0.1": false, "127.0.0.1": false,
		"169.254.1.1": false, "0.0.0.0": false, "": false, "::1": false, "240.0.0.1": false,
	} {
		if isPublicIPv4(s) != want {
			t.Errorf("%q: want %v", s, want)
		}
	}
}

func TestFromInternet(t *testing.T) {
	for s, want := range map[string]bool{
		"192.168.1.20": false, "10.0.0.2": false, "127.0.0.1": false, "::1": false, "fe80::1%en0": false,
		"fd7a:115c:a1e0::1": false, "100.101.7.3": false, "::ffff:192.168.1.20": false,
		"8.8.8.8": true, "2408:8207::1": true, "::ffff:8.8.8.8": true, "?": true,
	} {
		if fromInternet(s) != want {
			t.Errorf("%q: want %v", s, want)
		}
	}
}

// A router's description: services nested two devices down, a relative
// control URL, the PPP service listed before the IP one.
const igdDescription = `<?xml version="1.0"?>
<root xmlns="urn:schemas-upnp-org:device-1-0">
 <device>
  <deviceType>urn:schemas-upnp-org:device:InternetGatewayDevice:1</deviceType>
  <deviceList><device>
   <deviceType>urn:schemas-upnp-org:device:WANDevice:1</deviceType>
   <deviceList><device>
    <deviceType>urn:schemas-upnp-org:device:WANConnectionDevice:1</deviceType>
    <serviceList>
     <service><serviceType>urn:schemas-upnp-org:service:WANPPPConnection:1</serviceType><controlURL>/ctl/PPP</controlURL></service>
     <service><serviceType>urn:schemas-upnp-org:service:WANIPConnection:1</serviceType><controlURL>/ctl/IPConn</controlURL></service>
    </serviceList>
   </device></deviceList>
  </device></deviceList>
 </device>
</root>`

func TestParseIGD(t *testing.T) {
	base, _ := url.Parse("http://192.168.1.1:5000/rootDesc.xml")
	got, err := parseIGD([]byte(igdDescription), base)
	if err != nil || len(got) != 2 {
		t.Fatalf("%v %v", got, err)
	}
	if got[0].control != "http://192.168.1.1:5000/ctl/IPConn" || got[0].urn != "urn:schemas-upnp-org:service:WANIPConnection:1" || got[1].control != "http://192.168.1.1:5000/ctl/PPP" {
		t.Fatalf("%+v %+v", got[0], got[1])
	}
	if _, err := parseIGD([]byte(`<root><device></device></root>`), base); err == nil {
		t.Fatal("no service: no error")
	}
	loc := ssdpLocation([]byte("HTTP/1.1 200 OK\r\nCACHE-CONTROL: max-age=120\r\nLocation: http://192.168.1.1:5000/rootDesc.xml\r\nST: x\r\n\r\n"))
	if loc != "http://192.168.1.1:5000/rootDesc.xml" {
		t.Fatalf("location %q", loc)
	}
}

// fakeIGD answers SOAP like miniupnpd.
type fakeIGD struct {
	mu       sync.Mutex
	external string
	mapped   map[string]string // external port → internal client
	calls    []string
	addFault int // the next AddPortMapping fails with this code
	leases   []string
}

func (f *fakeIGD) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	leaves := soapLeaves(body)
	action := strings.TrimSuffix(r.Header.Get("SOAPAction")[strings.Index(r.Header.Get("SOAPAction"), "#")+1:], `"`)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, action)
	fault := func(code string) {
		w.WriteHeader(500)
		_, _ = io.WriteString(w, `<s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/"><s:Body><s:Fault><detail><UPnPError xmlns="urn:schemas-upnp-org:control-1-0"><errorCode>`+code+`</errorCode><errorDescription>x</errorDescription></UPnPError></detail></s:Fault></s:Body></s:Envelope>`)
	}
	ok := func(inner string) {
		_, _ = io.WriteString(w, `<s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/"><s:Body><u:R xmlns:u="x">`+inner+`</u:R></s:Body></s:Envelope>`)
	}
	switch action {
	case "GetExternalIPAddress":
		ok("<NewExternalIPAddress>" + f.external + "</NewExternalIPAddress>")
	case "AddPortMapping":
		f.leases = append(f.leases, leaves["NewLeaseDuration"])
		if f.addFault != 0 {
			code := f.addFault
			f.addFault = 0
			fault(strconv.Itoa(code))
			return
		}
		if c, taken := f.mapped[leaves["NewExternalPort"]]; taken && c != leaves["NewInternalClient"] {
			fault("718")
			return
		}
		f.mapped[leaves["NewExternalPort"]] = leaves["NewInternalClient"]
		ok("")
	case "GetSpecificPortMappingEntry":
		c, taken := f.mapped[leaves["NewExternalPort"]]
		if !taken {
			fault("714")
			return
		}
		ok("<NewInternalPort>" + leaves["NewExternalPort"] + "</NewInternalPort><NewInternalClient>" + c + "</NewInternalClient>")
	case "DeletePortMapping":
		delete(f.mapped, leaves["NewExternalPort"])
		ok("")
	default:
		fault("401")
	}
}

func testIGD(t *testing.T, f *fakeIGD) *igdService {
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	u, _ := url.Parse(srv.URL)
	return &igdService{control: srv.URL + "/ctl/IPConn", urn: "urn:schemas-upnp-org:service:WANIPConnection:1", host: u.Host}
}

func TestPortMapperMapsAndRemoves(t *testing.T) {
	f := &fakeIGD{external: "203.0.114.9", mapped: map[string]string{}, addFault: 725}
	m := newPortMapper(23019, &Logger{})
	m.gw = testIGD(t, f)
	if !m.refresh(context.Background()) || m.External() != "203.0.114.9" {
		t.Fatalf("not mapped: %q %v", m.External(), f.calls)
	}
	// Permanent leases only: retried with 0.
	if strings.Join(f.leases, ",") != "3600,0" || f.mapped["23019"] != "127.0.0.1" {
		t.Fatalf("leases %v mapped %v", f.leases, f.mapped)
	}
	m.Close()
	if len(f.mapped) != 0 || m.External() != "" {
		t.Fatalf("not removed: %v", f.mapped)
	}
}

func TestPortMapperRefusesPrivateWAN(t *testing.T) {
	f := &fakeIGD{external: "100.72.10.4", mapped: map[string]string{}}
	m := newPortMapper(23019, &Logger{})
	m.gw = testIGD(t, f)
	if m.refresh(context.Background()) || m.External() != "" {
		t.Fatal("mapped behind carrier NAT")
	}
	for _, c := range f.calls {
		if c == "AddPortMapping" {
			t.Fatal("asked for a useless mapping")
		}
	}
}

func TestPortMapperConflict(t *testing.T) {
	// Another machine holds the port: no road, and nothing of theirs removed.
	f := &fakeIGD{external: "203.0.114.9", mapped: map[string]string{"23019": "192.168.1.77"}}
	m := newPortMapper(23019, &Logger{})
	m.gw = testIGD(t, f)
	if m.refresh(context.Background()) || m.External() != "" {
		t.Fatal("took another machine's mapping")
	}
	m.Close()
	if f.mapped["23019"] != "192.168.1.77" {
		t.Fatal("removed another machine's mapping")
	}
	// Our own mapping left by an earlier run is kept.
	f2 := &fakeIGD{external: "203.0.114.9", mapped: map[string]string{"23019": "127.0.0.1"}, addFault: 718}
	m2 := newPortMapper(23019, &Logger{})
	m2.gw = testIGD(t, f2)
	if !m2.refresh(context.Background()) || m2.External() != "203.0.114.9" {
		t.Fatalf("our own mapping: %v", f2.calls)
	}
}

func TestLanDirectOffersPublicHosts(t *testing.T) {
	lanFixture(t)
	lanAdapters = func() []lanAdapter {
		return []lanAdapter{{Name: "en0", IPv4: []string{"192.168.1.9"}, IPv6: []string{"fe80::1", "2408:8207::5"}}}
	}
	l := NewLanDirect(LanDirectConfig{Code: "c", Log: &Logger{}})
	if err := l.Start(); err != nil {
		t.Fatal(err)
	}
	defer l.Stop()
	want := `{"port":` + strconv.Itoa(l.Port()) + `,"hosts":["mac.local","192.168.1.9"],"public":["2408:8207::5"]}`
	if got := l.CandidatesJSON(); got != want {
		t.Fatalf("got %s want %s", got, want)
	}
	m := newPortMapper(l.Port(), nil)
	m.external = "203.0.114.9"
	l.mu.Lock()
	l.mapper = m
	l.mu.Unlock()
	if got := l.CandidatesJSON(); !strings.Contains(got, `"public":["203.0.114.9","2408:8207::5"]`) {
		t.Fatalf("mapped address missing: %s", got)
	}
}

func TestLanDirectDropsSocketsThatNeverHandshake(t *testing.T) {
	lanFixture(t)
	old := lanHandshakeDeadline
	lanHandshakeDeadline = 200 * time.Millisecond
	t.Cleanup(func() { lanHandshakeDeadline = old })
	l := NewLanDirect(LanDirectConfig{Code: "c", Log: &Logger{}})
	if err := l.Start(); err != nil {
		t.Fatal(err)
	}
	defer l.Stop()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	ws, _, err := websocket.Dial(ctx, "ws://127.0.0.1:"+strconv.Itoa(l.Port())+"/__alma_e2e__", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := ws.Read(ctx); err == nil || ctx.Err() != nil {
		t.Fatalf("still open after the deadline: %v", err)
	}
	// A phone that does handshake is kept past it.
	p := dialLanPhone(t, l.Port(), "c")
	select {
	case <-p.ready:
	case <-time.After(5 * time.Second):
		t.Fatal("no handshake")
	}
	time.Sleep(400 * time.Millisecond)
	l.mu.Lock()
	n := len(l.conns)
	l.mu.Unlock()
	if n != 1 {
		t.Fatalf("conns %d", n)
	}
}

func TestPendingInternetCap(t *testing.T) {
	l := NewLanDirect(LanDirectConfig{Code: "c"})
	for i := 0; i < 3; i++ {
		l.conns[&lanConn{internet: true}] = struct{}{}
	}
	l.conns[&lanConn{}] = struct{}{}
	done := &lanConn{internet: true}
	r := NewResponder(ResponderConfig{Code: "c", Send: func([]byte, bool) {}})
	r.ready = true
	done.resp.Store(r)
	l.conns[done] = struct{}{}
	if n := l.pendingInternetLocked(); n != 3 {
		t.Fatalf("pending %d", n)
	}
}
