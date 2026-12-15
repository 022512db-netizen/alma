//go:build unix

package linuxnotify

import (
	"bufio"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
)

type fakeImageData struct {
	Width         int32
	Height        int32
	Rowstride     int32
	HasAlpha      bool
	BitsPerSample int32
	Channels      int32
	Data          []byte
}

func startFakeDBusServer(t *testing.T, rejectBecomeMonitor bool, sendMsgs []*dbus.Message) (addr string, methodsCh <-chan string, drop func()) {
	t.Helper()
	// Keep Unix socket path short for macOS's 104-byte sun_path limit.
	dir, err := os.MkdirTemp("/tmp", "ln-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	sock := filepath.Join(dir, "bus")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })

	methods := make(chan string, 16)
	dropCh := make(chan struct{})
	drop = func() {
		select {
		case <-dropCh:
		default:
			close(dropCh)
		}
	}

	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer c.Close()

		rd := bufio.NewReader(c)
		// 1. NUL byte + SASL handshake
		if _, err := rd.ReadByte(); err != nil {
			return
		}
		for {
			line, err := rd.ReadString('\n')
			if err != nil {
				return
			}
			line = strings.TrimRight(line, "\r\n")
			switch {
			case line == "AUTH":
				_, _ = c.Write([]byte("REJECTED EXTERNAL\r\n"))
			case strings.HasPrefix(line, "AUTH EXTERNAL"):
				_, _ = c.Write([]byte("OK 0123456789abcdef0123456789abcdef\r\n"))
			case line == "NEGOTIATE_UNIX_FD":
				_, _ = c.Write([]byte("ERROR\r\n"))
			case line == "BEGIN":
				goto binaryLoop
			default:
				_, _ = c.Write([]byte("ERROR\r\n"))
			}
		}

	binaryLoop:
		sendMsg := func(m *dbus.Message) error {
			if len(m.Body) > 0 {
				if _, ok := m.Headers[dbus.FieldSignature]; !ok {
					m.Headers[dbus.FieldSignature] = dbus.MakeVariant(dbus.SignatureOf(m.Body...))
				}
			}
			return m.EncodeTo(c, binary.LittleEndian)
		}
		replyOK := func(serial uint32, body ...any) error {
			return sendMsg(&dbus.Message{
				Type: dbus.TypeMethodReply,
				Headers: map[dbus.HeaderField]dbus.Variant{
					dbus.FieldReplySerial: dbus.MakeVariant(serial),
					dbus.FieldDestination: dbus.MakeVariant(":1.1"),
					dbus.FieldSender:      dbus.MakeVariant("org.freedesktop.DBus"),
				},
				Body: body,
			})
		}
		replyErr := func(serial uint32, errName, msg string) error {
			return sendMsg(&dbus.Message{
				Type: dbus.TypeError,
				Headers: map[dbus.HeaderField]dbus.Variant{
					dbus.FieldReplySerial: dbus.MakeVariant(serial),
					dbus.FieldErrorName:   dbus.MakeVariant(errName),
					dbus.FieldDestination: dbus.MakeVariant(":1.1"),
					dbus.FieldSender:      dbus.MakeVariant("org.freedesktop.DBus"),
				},
				Body: []any{msg},
			})
		}

		addMatches := 0
		monitoring := false
		for !monitoring {
			msg, err := dbus.DecodeMessage(rd)
			if err != nil {
				return
			}
			member, _ := msg.Headers[dbus.FieldMember].Value().(string)
			methods <- member
			switch member {
			case "Hello":
				if err := replyOK(msg.Serial(), ":1.1"); err != nil {
					return
				}
			case "BecomeMonitor":
				if rejectBecomeMonitor {
					if err := replyErr(msg.Serial(), "org.freedesktop.DBus.Error.UnknownInterface", "no monitoring"); err != nil {
						return
					}
				} else {
					if err := replyOK(msg.Serial()); err != nil {
						return
					}
					monitoring = true
				}
			case "AddMatch":
				if err := replyOK(msg.Serial()); err != nil {
					return
				}
				addMatches++
				if addMatches >= len(monitorRules) {
					monitoring = true
				}
			}
		}

		// Give the client a tiny moment to attach conn.Eavesdrop after the setup call returns.
		time.Sleep(25 * time.Millisecond)
		for _, m := range sendMsgs {
			if err := sendMsg(m); err != nil {
				return
			}
		}
		<-dropCh
	}()

	return "unix:path=" + dbus.EscapeBusAddressValue(sock), methods, drop
}

func TestConnectAddressWireBecomeMonitorAndFallback(t *testing.T) {
	wireNotify := &dbus.Message{
		Type: dbus.TypeMethodCall,
		Headers: map[dbus.HeaderField]dbus.Variant{
			dbus.FieldPath:        dbus.MakeVariant(dbus.ObjectPath("/org/freedesktop/Notifications")),
			dbus.FieldInterface:   dbus.MakeVariant("org.freedesktop.Notifications"),
			dbus.FieldMember:      dbus.MakeVariant("Notify"),
			dbus.FieldDestination: dbus.MakeVariant("org.freedesktop.Notifications"),
			dbus.FieldSender:      dbus.MakeVariant(":1.77"),
		},
		Body: []any{
			"Discord",
			uint32(12),
			"discord",
			"Alice",
			"<b>Check PR #99</b>",
			[]string{"default", "Open"},
			map[string]dbus.Variant{
				"desktop-entry": dbus.MakeVariant("com.discordapp.Discord.desktop"),
				"urgency":       dbus.MakeVariant(byte(1)),
				"image-data": dbus.MakeVariant(fakeImageData{
					Width: 1, Height: 1, Rowstride: 4, HasAlpha: true, BitsPerSample: 8, Channels: 4, Data: []byte{1, 2, 3, 4},
				}),
			},
			int32(-1),
		},
	}

	wireGTK := &dbus.Message{
		Type: dbus.TypeMethodCall,
		Headers: map[dbus.HeaderField]dbus.Variant{
			dbus.FieldPath:        dbus.MakeVariant(dbus.ObjectPath("/org/gtk/Notifications")),
			dbus.FieldInterface:   dbus.MakeVariant("org.gtk.Notifications"),
			dbus.FieldMember:      dbus.MakeVariant("AddNotification"),
			dbus.FieldDestination: dbus.MakeVariant("org.gtk.Notifications"),
			dbus.FieldSender:      dbus.MakeVariant(":1.88"),
		},
		Body: []any{
			"org.telegram.desktop.desktop",
			"msg-42",
			map[string]dbus.Variant{
				"title": dbus.MakeVariant("Mom"),
				"body":  dbus.MakeVariant("Dinner at 7"),
			},
		},
	}

	for _, tc := range []struct {
		name           string
		rejectBecome   bool
		wantMethodUsed string
	}{
		{name: "BecomeMonitor", rejectBecome: false, wantMethodUsed: "BecomeMonitor"},
		{name: "AddMatchFallback", rejectBecome: true, wantMethodUsed: "AddMatch"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			addr, methodsCh, drop := startFakeDBusServer(t, tc.rejectBecome, []*dbus.Message{wireNotify, wireGTK})
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()

			mc, err := connectAddress(ctx, addr)
			if err != nil {
				t.Fatalf("connectAddress: %v", err)
			}
			defer mc.Close()

			// Read the two wire-encoded notifications.
			got := make([]RawNotification, 0, 2)
			for len(got) < 2 {
				select {
				case r, ok := <-mc.Messages():
					if !ok {
						t.Fatalf("channel closed early, err=%v got=%+v", mc.Err(), got)
					}
					got = append(got, r)
				case <-ctx.Done():
					t.Fatalf("timed out waiting for wire notifications, got=%+v", got)
				}
			}

			if got[0].AppName != "Discord" || got[0].DesktopEntry != "com.discordapp.Discord" ||
				got[0].ReplacesID != 12 || got[0].Summary != "Alice" || got[0].Body != "<b>Check PR #99</b>" {
				t.Fatalf("unexpected wire Notify: %+v", got[0])
			}
			if got[1].DesktopEntry != "org.telegram.desktop" || got[1].NotifID != "msg-42" ||
				got[1].Summary != "Mom" || got[1].Body != "Dinner at 7" {
				t.Fatalf("unexpected wire GTK AddNotification: %+v", got[1])
			}

			// Verify expected setup method was invoked.
			seenMethod := false
			for len(methodsCh) > 0 {
				if <-methodsCh == tc.wantMethodUsed {
					seenMethod = true
				}
			}
			if !seenMethod {
				t.Fatalf("expected %s to be called", tc.wantMethodUsed)
			}

			// Drop the server side -> Messages() closes and Err() reports io.EOF.
			drop()
			select {
			case _, ok := <-mc.Messages():
				if ok {
					t.Fatal("expected channel close after drop")
				}
			case <-ctx.Done():
				t.Fatal("timed out waiting for disconnect")
			}
			if !errors.Is(mc.Err(), io.EOF) {
				t.Fatalf("expected io.EOF on server drop, got %v", mc.Err())
			}
		})
	}
}
