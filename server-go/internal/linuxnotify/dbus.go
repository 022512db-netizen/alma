package linuxnotify

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/godbus/dbus/v5"
)

// ErrBusUnavailable indicates there is no reachable D-Bus session bus
// (for example, a headless SSH session without a desktop bus).
var ErrBusUnavailable = errors.New("dbus session bus unavailable")

// monitorRules match freedesktop.org and GTK notification method calls on the
// session bus without claiming org.freedesktop.Notifications.
var monitorRules = []string{
	"type='method_call',interface='org.freedesktop.Notifications',member='Notify'",
	"type='method_call',path='/org/freedesktop/Notifications',member='Notify'",
	"type='method_call',interface='org.gtk.Notifications',member='AddNotification'",
}

const connectHandshakeTimeout = 10 * time.Second

// MonitorConn is an established passive D-Bus notification monitor stream.
type MonitorConn interface {
	Messages() <-chan RawNotification
	Err() error
	Close() error
}

// SessionBusAddress locates an already-running D-Bus session bus address
// without ever launching a new dbus-daemon (so headless servers don't spawn
// orphan processes).
func SessionBusAddress() (string, error) {
	if addr := strings.TrimSpace(os.Getenv("DBUS_SESSION_BUS_ADDRESS")); addr != "" && addr != "autolaunch:" {
		return addr, nil
	}
	var dirs []string
	if xdg := strings.TrimSpace(os.Getenv("XDG_RUNTIME_DIR")); xdg != "" {
		dirs = append(dirs, xdg)
	}
	if uid := os.Geteuid(); uid >= 0 {
		d := filepath.Join("/run/user", strconv.Itoa(uid))
		if len(dirs) == 0 || dirs[0] != d {
			dirs = append(dirs, d)
		}
	}
	for _, dir := range dirs {
		sock := filepath.Join(dir, "bus")
		if _, err := os.Stat(sock); err == nil {
			return "unix:path=" + dbus.EscapeBusAddressValue(sock), nil
		}
		sess := filepath.Join(dir, "dbus-session")
		if b, err := os.ReadFile(sess); err == nil {
			for _, line := range strings.Split(string(b), "\n") {
				line = strings.TrimSpace(line)
				if addr, ok := strings.CutPrefix(line, "DBUS_SESSION_BUS_ADDRESS="); ok {
					addr = strings.Trim(strings.TrimSpace(addr), `"'`)
					if addr != "" && addr != "autolaunch:" {
						return addr, nil
					}
				}
			}
		}
	}
	return "", ErrBusUnavailable
}

// IsBusUnavailable reports whether err indicates the session bus is absent or
// unreachable rather than an active monitoring error.
func IsBusUnavailable(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, ErrBusUnavailable) || errors.Is(err, fs.ErrNotExist) || isBusUnavailableOS(err) {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "no such file or directory") ||
		strings.Contains(msg, "connection refused") ||
		strings.Contains(msg, "couldn't determine address of session bus")
}

// setupMonitor registers passive monitoring on an already-authenticated
// dedicated D-Bus connection. It prefers BecomeMonitor (required by
// dbus-broker on Arch/Omarchy and modern dbus-daemon) and falls back to
// AddMatch with eavesdrop='true' on older daemons.
func setupMonitor(call func(method string, args ...any) error) error {
	bmErr := call("org.freedesktop.DBus.Monitoring.BecomeMonitor", monitorRules, uint32(0))
	if bmErr == nil {
		return nil
	}
	for _, rule := range monitorRules {
		if err := call("org.freedesktop.DBus.AddMatch", "eavesdrop='true',"+rule); err != nil {
			return fmt.Errorf("BecomeMonitor failed (%v); AddMatch fallback failed: %w", bmErr, err)
		}
	}
	return nil
}

type dbusMonitorConn struct {
	conn   *dbus.Conn
	cancel context.CancelFunc
	out    chan RawNotification

	mu        sync.Mutex
	err       error
	closeOnce sync.Once
}

func (c *dbusMonitorConn) Messages() <-chan RawNotification { return c.out }

func (c *dbusMonitorConn) Err() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.err
}

func (c *dbusMonitorConn) setErr(err error) {
	c.mu.Lock()
	if c.err == nil {
		c.err = err
	}
	c.mu.Unlock()
}

func (c *dbusMonitorConn) Close() error {
	var err error
	c.closeOnce.Do(func() {
		c.cancel()
		err = c.conn.Close()
	})
	return err
}

// Connect opens a dedicated private connection to the session D-Bus and turns
// it into a passive notification monitor.
func Connect(ctx context.Context) (MonitorConn, error) {
	addr, err := SessionBusAddress()
	if err != nil {
		return nil, err
	}
	return connectAddress(ctx, addr)
}

func connectAddress(ctx context.Context, addr string) (MonitorConn, error) {
	connCtx, connCancel := context.WithCancel(ctx)
	var hsMu sync.Mutex
	hsDone := false
	hsTimer := time.AfterFunc(connectHandshakeTimeout, func() {
		hsMu.Lock()
		if !hsDone {
			connCancel()
		}
		hsMu.Unlock()
	})
	finishHandshake := func() {
		hsMu.Lock()
		hsDone = true
		hsMu.Unlock()
		hsTimer.Stop()
	}

	conn, err := dbus.Connect(addr, dbus.WithContext(connCtx))
	if err != nil {
		finishHandshake()
		connCancel()
		return nil, err
	}

	setupCtx, setupCancel := context.WithTimeout(connCtx, connectHandshakeTimeout)
	err = setupMonitor(func(method string, args ...any) error {
		return conn.BusObject().CallWithContext(setupCtx, method, 0, args...).Err
	})
	setupCancel()
	finishHandshake()
	if err != nil {
		connCancel()
		_ = conn.Close()
		return nil, err
	}

	rawCh := make(chan *dbus.Message, 128)
	conn.Eavesdrop(rawCh)
	// Close the race where conn closed right before Eavesdrop registered rawCh
	// (in which case godbus's closeOnce already ran and won't close rawCh).
	if connCtx.Err() != nil {
		connCancel()
		_ = conn.Close()
		return nil, connCtx.Err()
	}
	if !conn.Connected() {
		connCancel()
		_ = conn.Close()
		return nil, io.EOF
	}

	mc := &dbusMonitorConn{
		conn:   conn,
		cancel: connCancel,
		out:    make(chan RawNotification, 128),
	}
	go func() {
		defer close(mc.out)
		defer mc.Close()
		for {
			select {
			case <-connCtx.Done():
				return
			case <-conn.Context().Done():
				if connCtx.Err() == nil {
					mc.setErr(io.EOF)
				}
				return
			case msg, ok := <-rawCh:
				if !ok {
					if connCtx.Err() == nil {
						mc.setErr(io.EOF)
					}
					return
				}
				raw, ok := DecodeMessage(msg)
				if !ok {
					continue
				}
				raw.ReceivedAt = time.Now()
				select {
				case mc.out <- raw:
				case <-connCtx.Done():
					return
				}
			}
		}
	}()
	return mc, nil
}
