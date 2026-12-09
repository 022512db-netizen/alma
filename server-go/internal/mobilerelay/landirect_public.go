package mobilerelay

// The public road: away from home (cellular, another Wi-Fi) the phone can
// dial the Mac straight over the internet when the Mac has an address the
// internet reaches. Two kinds are offered, as the candidates' `public` list
// on the LAN server's own port:
//
//   - its global IPv6 addresses (most Chinese home broadband and every
//     mobile carrier hands them out; the home router's IPv6 firewall may
//     still refuse them, and then the phone's dial simply fails);
//   - a public IPv4 the home router maps to the Mac's port over UPnP IGD,
//     when the router's own WAN address is public (not CGNAT, not a router
//     behind another router).
//
// Nothing is weakened by listening there: the handshake authenticates with
// the 256-bit pairing code, so a stranger gets no further than `hi`, and
// sockets from the internet that don't finish it are capped and dropped.
// The phone takes this road only when it answers and is no slower than the
// relay, the rule it already keeps for the tailnet.

import (
	"bufio"
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// portMappingEnabled turns the UPnP mapping on (ALMA_NO_UPNP=1 turns it
// off; tests turn it off).
var portMappingEnabled = os.Getenv("ALMA_NO_UPNP") != "1"

var nonPublicV4 = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"), // CGNAT, the tailnet
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"), // benchmarking, proxy apps' fake IPs
	netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("240.0.0.0/4"),
}

var (
	globalV6    = netip.MustParsePrefix("2000::/3")
	nonPublicV6 = []netip.Prefix{
		netip.MustParsePrefix("2001::/32"),     // Teredo
		netip.MustParsePrefix("2001:db8::/32"), // documentation
		netip.MustParsePrefix("2002::/16"),     // 6to4
	}
	tailnetV4 = netip.MustParsePrefix("100.64.0.0/10")
)

// isPublicIPv4 reports whether s is an IPv4 address the internet routes.
func isPublicIPv4(s string) bool {
	a, err := netip.ParseAddr(s)
	if err != nil || !a.Is4() {
		return false
	}
	if a.IsPrivate() || a.IsLoopback() || a.IsLinkLocalUnicast() || a.IsMulticast() || a.IsUnspecified() {
		return false
	}
	for _, p := range nonPublicV4 {
		if p.Contains(a) {
			return false
		}
	}
	return true
}

// isPublicIPv6 reports whether s is a global unicast IPv6 address.
func isPublicIPv6(s string) bool {
	a, err := netip.ParseAddr(s)
	if err != nil || !a.Is6() || a.Is4In6() || a.Zone() != "" || !globalV6.Contains(a) {
		return false
	}
	for _, p := range nonPublicV6 {
		if p.Contains(a) {
			return false
		}
	}
	return true
}

// maxPublicV6 caps the IPv6 addresses offered (macOS keeps a stable one
// and a few temporary ones per prefix).
const maxPublicV6 = 4

// publicHostsOf is the candidates' `public` list: the public IPv4 and IPv6
// addresses of the real adapters (en0 first), and `mapped`, the router's
// public IPv4 forwarding the port here ("" none).
func publicHostsOf(adapters []lanAdapter, mapped string) []string {
	sorted := append([]lanAdapter(nil), adapters...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].Name == "en0" && sorted[j].Name != "en0" })
	var v4, v6 []string
	for _, a := range sorted {
		if a.Internal || virtualAdapter.MatchString(a.Name) {
			continue
		}
		for _, addr := range a.IPv4 {
			if isPublicIPv4(addr) && !containsStr(v4, addr) {
				v4 = append(v4, addr)
			}
		}
		for _, addr := range a.IPv6 {
			if len(v6) < maxPublicV6 && isPublicIPv6(addr) && !containsStr(v6, addr) {
				v6 = append(v6, addr)
			}
		}
	}
	if mapped != "" && isPublicIPv4(mapped) && !containsStr(v4, mapped) {
		v4 = append(v4, mapped)
	}
	return append(v4, v6...)
}

// fromInternet reports whether a peer address is outside the LAN and the
// tailnet.
func fromInternet(from string) bool {
	a, err := netip.ParseAddr(from)
	if err != nil {
		return true
	}
	a = a.Unmap()
	return !(a.IsLoopback() || a.IsPrivate() || a.IsLinkLocalUnicast() || a.IsUnspecified() || (a.Is4() && tailnetV4.Contains(a)))
}

// pendingInternetLocked counts the sockets from the internet still in
// their handshake. l.mu is held.
func (l *LanDirect) pendingInternetLocked() int {
	n := 0
	for c := range l.conns {
		if !c.internet {
			continue
		}
		if r := c.resp.Load(); r == nil || !r.Ready() {
			n++
		}
	}
	return n
}

// ---- UPnP IGD ------------------------------------------------------------------

// portMapper keeps the router forwarding the LAN server's port to this Mac.
type portMapper struct {
	port int
	log  *Logger

	mu       sync.Mutex
	external string // the router's public IPv4 while the mapping holds
	gw       *igdService
	client   string // this Mac's address on the router's LAN
	note     string // the last outcome logged, so a retry logs only changes
	cancel   context.CancelFunc
	done     chan struct{}
	closed   bool
	started  bool
	mappedBy bool // this mapper added the mapping (and removes it)
}

const (
	upnpLease        = 3600
	upnpRenewEvery   = 20 * time.Minute
	upnpRetryEvery   = 10 * time.Minute
	upnpDiscoverWait = 3 * time.Second
	upnpCallTimeout  = 5 * time.Second
)

func newPortMapper(port int, log *Logger) *portMapper {
	return &portMapper{port: port, log: log, done: make(chan struct{})}
}

// External is the router's public IPv4 forwarding the port ("" none).
func (m *portMapper) External() string {
	if m == nil {
		return ""
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.external
}

func (m *portMapper) run(parent context.Context) {
	ctx, cancel := context.WithCancel(parent)
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		cancel()
		close(m.done)
		return
	}
	m.cancel, m.started = cancel, true
	m.mu.Unlock()
	defer close(m.done)
	defer cancel()
	for {
		wait := upnpRetryEvery
		if m.refresh(ctx) {
			wait = upnpRenewEvery
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

// Close stops renewing and takes the mapping off the router.
func (m *portMapper) Close() {
	if m == nil {
		return
	}
	m.mu.Lock()
	m.closed = true
	cancel, started := m.cancel, m.started
	m.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if started {
		select {
		case <-m.done:
		case <-time.After(2 * upnpCallTimeout):
		}
	}
	m.mu.Lock()
	gw, ours := m.gw, m.mappedBy
	m.external, m.gw, m.mappedBy = "", nil, false
	m.mu.Unlock()
	if gw != nil && ours {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = gw.deleteMapping(ctx, m.port)
	}
}

func (m *portMapper) logOnce(note string) {
	m.mu.Lock()
	same := m.note == note
	m.note = note
	m.mu.Unlock()
	if !same && m.log != nil {
		m.log.Log("log", note)
	}
}

func (m *portMapper) set(external string, gw *igdService, client string, ours bool) {
	m.mu.Lock()
	m.external, m.gw, m.client = external, gw, client
	if ours {
		m.mappedBy = true
	}
	m.mu.Unlock()
}

// refresh finds the router, checks its WAN address and (re)adds the
// mapping. It reports whether the mapping holds.
func (m *portMapper) refresh(ctx context.Context) bool {
	m.mu.Lock()
	gw := m.gw
	m.mu.Unlock()
	if gw == nil {
		var err error
		if gw, err = discoverIGD(ctx); err != nil {
			m.set("", nil, "", false)
			m.logOnce("Public direct: no UPnP router found (" + err.Error() + ")")
			return false
		}
	}
	external, err := gw.externalIP(ctx)
	if err != nil {
		m.set("", nil, "", false)
		m.logOnce("Public direct: the UPnP router did not tell its WAN address (" + err.Error() + ")")
		return false
	}
	if !isPublicIPv4(external) {
		m.set("", gw, "", false)
		m.logOnce("Public direct: the router's WAN address " + external + " is not public (carrier NAT or a router behind a router); no IPv4 mapping")
		return false
	}
	client, err := gw.localAddr()
	if err != nil {
		m.set("", nil, "", false)
		m.logOnce("Public direct: " + err.Error())
		return false
	}
	err = gw.addMapping(ctx, m.port, client, upnpLease)
	if code := upnpErrorCode(err); code == 725 { // OnlyPermanentLeasesSupported
		err = gw.addMapping(ctx, m.port, client, 0)
	}
	if err != nil {
		// A mapping left by this Mac (an earlier run) is ours to keep.
		if upnpErrorCode(err) == 718 {
			if host, port, e := gw.specificMapping(ctx, m.port); e == nil && host == client && port == m.port {
				err = nil
			}
		}
	}
	if err != nil {
		m.set("", gw, client, false)
		m.logOnce(fmt.Sprintf("Public direct: the router would not forward tcp/%d (%s)", m.port, err.Error()))
		return false
	}
	m.set(external, gw, client, true)
	m.logOnce(fmt.Sprintf("Public direct: the router forwards %s:%d to %s:%d (UPnP)", external, m.port, client, m.port))
	return true
}

// igdService is a router's WANIPConnection (or WANPPPConnection) service.
type igdService struct {
	control string // the SOAP control URL
	urn     string // its service type
	host    string // the router's host:port, to find our address facing it
}

type upnpErr struct {
	code int
	desc string
}

func (e *upnpErr) Error() string {
	if e.desc != "" {
		return fmt.Sprintf("UPnP error %d %s", e.code, e.desc)
	}
	return fmt.Sprintf("UPnP error %d", e.code)
}

func upnpErrorCode(err error) int {
	var u *upnpErr
	if errors.As(err, &u) {
		return u.code
	}
	return 0
}

var upnpSearchTargets = []string{
	"urn:schemas-upnp-org:device:InternetGatewayDevice:2",
	"urn:schemas-upnp-org:device:InternetGatewayDevice:1",
	"urn:schemas-upnp-org:service:WANIPConnection:1",
	"urn:schemas-upnp-org:service:WANPPPConnection:1",
}

// discoverIGD asks the LAN for an Internet Gateway Device over SSDP and
// returns the first one whose connection service tells a WAN address.
func discoverIGD(ctx context.Context) (*igdService, error) {
	conn, err := net.ListenPacket("udp4", ":0")
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	dst := &net.UDPAddr{IP: net.IPv4(239, 255, 255, 250), Port: 1900}
	for _, st := range upnpSearchTargets {
		msg := "M-SEARCH * HTTP/1.1\r\nHOST: 239.255.255.250:1900\r\nST: " + st + "\r\nMAN: \"ssdp:discover\"\r\nMX: 2\r\n\r\n"
		if _, err := conn.WriteTo([]byte(msg), dst); err != nil {
			return nil, err
		}
	}
	deadline := time.Now().Add(upnpDiscoverWait)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	_ = conn.SetReadDeadline(deadline)
	var locations []string
	buf := make([]byte, 4096)
	for {
		n, _, err := conn.ReadFrom(buf)
		if err != nil {
			break
		}
		if loc := ssdpLocation(buf[:n]); loc != "" && !containsStr(locations, loc) {
			locations = append(locations, loc)
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
	}
	if len(locations) == 0 {
		return nil, errors.New("no answer to SSDP")
	}
	var last error
	for _, loc := range locations {
		services, err := igdServices(ctx, loc)
		if err != nil {
			last = err
			continue
		}
		for _, s := range services {
			if ip, err := s.externalIP(ctx); err == nil && ip != "" && ip != "0.0.0.0" {
				return s, nil
			} else if err != nil {
				last = err
			}
		}
	}
	if last == nil {
		last = errors.New("no WAN connection service")
	}
	return nil, last
}

// ssdpLocation is the LOCATION header of an SSDP answer.
func ssdpLocation(b []byte) string {
	sc := bufio.NewScanner(bytes.NewReader(b))
	for sc.Scan() {
		k, v, ok := strings.Cut(sc.Text(), ":")
		if ok && strings.EqualFold(strings.TrimSpace(k), "location") {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

type upnpService struct {
	ServiceType string `xml:"serviceType"`
	ControlURL  string `xml:"controlURL"`
}

type upnpDevice struct {
	Services []upnpService `xml:"serviceList>service"`
	Devices  []upnpDevice  `xml:"deviceList>device"`
}

type upnpRoot struct {
	URLBase string     `xml:"URLBase"`
	Device  upnpDevice `xml:"device"`
}

var upnpHTTP = &http.Client{Timeout: upnpCallTimeout}

// igdServices reads a device description and lists its WAN connection
// services, WANIPConnection first.
func igdServices(ctx context.Context, location string) ([]*igdService, error) {
	base, err := url.Parse(location)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, location, nil)
	if err != nil {
		return nil, err
	}
	res, err := upnpHTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	return parseIGD(body, base)
}

func parseIGD(body []byte, base *url.URL) ([]*igdService, error) {
	var root upnpRoot
	if err := xml.Unmarshal(body, &root); err != nil {
		return nil, err
	}
	if root.URLBase != "" {
		if u, err := url.Parse(strings.TrimSpace(root.URLBase)); err == nil && u.Host != "" {
			base = u
		}
	}
	var ip, ppp []*igdService
	var walk func(d upnpDevice)
	walk = func(d upnpDevice) {
		for _, s := range d.Services {
			t := strings.TrimSpace(s.ServiceType)
			isIP := strings.HasPrefix(t, "urn:schemas-upnp-org:service:WANIPConnection:")
			isPPP := strings.HasPrefix(t, "urn:schemas-upnp-org:service:WANPPPConnection:")
			if !isIP && !isPPP {
				continue
			}
			ref, err := url.Parse(strings.TrimSpace(s.ControlURL))
			if err != nil {
				continue
			}
			svc := &igdService{control: base.ResolveReference(ref).String(), urn: t, host: base.Host}
			if isIP {
				ip = append(ip, svc)
			} else {
				ppp = append(ppp, svc)
			}
		}
		for _, c := range d.Devices {
			walk(c)
		}
	}
	walk(root.Device)
	out := append(ip, ppp...)
	if len(out) == 0 {
		return nil, errors.New("no WAN connection service")
	}
	return out, nil
}

// localAddr is this Mac's address facing the router.
func (s *igdService) localAddr() (string, error) {
	host := s.host
	if _, _, err := net.SplitHostPort(host); err != nil {
		host = net.JoinHostPort(host, "80")
	}
	c, err := net.Dial("udp4", host)
	if err != nil {
		return "", err
	}
	defer c.Close()
	return c.LocalAddr().(*net.UDPAddr).IP.String(), nil
}

type soapArg struct{ k, v string }

// call makes one SOAP request and returns the response's leaf elements.
func (s *igdService) call(ctx context.Context, action string, args ...soapArg) (map[string]string, error) {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0"?><s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/" s:encodingStyle="http://schemas.xmlsoap.org/soap/encoding/"><s:Body><u:`)
	b.WriteString(action + ` xmlns:u="` + s.urn + `">`)
	for _, a := range args {
		b.WriteString("<" + a.k + ">")
		_ = xml.EscapeText(&b, []byte(a.v))
		b.WriteString("</" + a.k + ">")
	}
	b.WriteString(`</u:` + action + `></s:Body></s:Envelope>`)
	ctx, cancel := context.WithTimeout(ctx, upnpCallTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.control, strings.NewReader(b.String()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", `text/xml; charset="utf-8"`)
	req.Header.Set("SOAPAction", `"`+s.urn+"#"+action+`"`)
	res, err := upnpHTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, 256<<10))
	if err != nil {
		return nil, err
	}
	leaves := soapLeaves(body)
	if res.StatusCode != http.StatusOK {
		if code, err := strconv.Atoi(leaves["errorCode"]); err == nil {
			return nil, &upnpErr{code: code, desc: leaves["errorDescription"]}
		}
		return nil, fmt.Errorf("%s: HTTP %d", action, res.StatusCode)
	}
	return leaves, nil
}

// soapLeaves maps each text-only element's local name to its text.
func soapLeaves(body []byte) map[string]string {
	out := map[string]string{}
	d := xml.NewDecoder(bytes.NewReader(body))
	var name string
	var text strings.Builder
	for {
		tok, err := d.Token()
		if err != nil {
			return out
		}
		switch t := tok.(type) {
		case xml.StartElement:
			name = t.Name.Local
			text.Reset()
		case xml.CharData:
			text.Write(t)
		case xml.EndElement:
			if name == t.Name.Local {
				out[name] = strings.TrimSpace(text.String())
			}
			name = ""
		}
	}
}

func (s *igdService) externalIP(ctx context.Context) (string, error) {
	r, err := s.call(ctx, "GetExternalIPAddress")
	if err != nil {
		return "", err
	}
	return r["NewExternalIPAddress"], nil
}

func (s *igdService) addMapping(ctx context.Context, port int, client string, lease int) error {
	p := strconv.Itoa(port)
	_, err := s.call(ctx, "AddPortMapping",
		soapArg{"NewRemoteHost", ""},
		soapArg{"NewExternalPort", p},
		soapArg{"NewProtocol", "TCP"},
		soapArg{"NewInternalPort", p},
		soapArg{"NewInternalClient", client},
		soapArg{"NewEnabled", "1"},
		soapArg{"NewPortMappingDescription", "Alma"},
		soapArg{"NewLeaseDuration", strconv.Itoa(lease)},
	)
	return err
}

func (s *igdService) specificMapping(ctx context.Context, port int) (client string, internalPort int, err error) {
	r, err := s.call(ctx, "GetSpecificPortMappingEntry",
		soapArg{"NewRemoteHost", ""},
		soapArg{"NewExternalPort", strconv.Itoa(port)},
		soapArg{"NewProtocol", "TCP"},
	)
	if err != nil {
		return "", 0, err
	}
	internalPort, _ = strconv.Atoi(r["NewInternalPort"])
	return r["NewInternalClient"], internalPort, nil
}

func (s *igdService) deleteMapping(ctx context.Context, port int) error {
	_, err := s.call(ctx, "DeletePortMapping",
		soapArg{"NewRemoteHost", ""},
		soapArg{"NewExternalPort", strconv.Itoa(port)},
		soapArg{"NewProtocol", "TCP"},
	)
	return err
}
