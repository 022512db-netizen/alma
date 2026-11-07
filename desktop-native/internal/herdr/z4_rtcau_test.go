package herdr

import (
	"bytes"
	"testing"

	"github.com/pion/rtp"
	"github.com/pion/rtp/codecs"
)

// z4AUPackets packetizes one access unit (Annex-B) at timestamp ts.
func z4AUPackets(t *testing.T, pz rtp.Packetizer, nals ...[]byte) []*rtp.Packet {
	t.Helper()
	var au []byte
	for _, n := range nals {
		au = append(au, 0, 0, 0, 1)
		au = append(au, n...)
	}
	return pz.Packetize(au, 3000)
}

func z4AUNal(typ byte, n int) []byte {
	b := make([]byte, n)
	b[0] = 0x60 | typ
	for i := 1; i < n; i++ {
		b[i] = byte(i)
	}
	return b
}

func TestZ4AUMarkerReleases(t *testing.T) {
	pz := rtp.NewPacketizer(1200, 102, 1, &codecs.H264Payloader{}, rtp.NewRandomSequencer(), 90000)
	var a z4AU
	// SPS + PPS + a large IDR (STAP-A then FU-A fragments).
	key := z4AUPackets(t, pz, z4AUNal(7, 12), z4AUNal(8, 4), z4AUNal(5, 5000))
	if len(key) < 4 {
		t.Fatalf("want fragments, got %d packets", len(key))
	}
	for i, p := range key {
		aus, lost := a.push(p)
		if lost {
			t.Fatalf("lost at %d", i)
		}
		if i < len(key)-1 && len(aus) != 0 {
			t.Fatalf("frame released before its marker (packet %d)", i)
		}
		if i == len(key)-1 {
			if len(aus) != 1 {
				t.Fatalf("frame not released on its marker: %d", len(aus))
			}
			if !bytes.Contains(aus[0], z4AUNal(5, 5000)) || !bytes.Contains(aus[0], z4AUNal(7, 12)) {
				t.Fatal("access unit content")
			}
		}
	}

	// Reordered: released once the gap fills.
	p := z4AUPackets(t, pz, z4AUNal(1, 3000))
	order := []int{0, 2, 1}
	for k, i := range order {
		aus, _ := a.push(p[i])
		if (k < 2) != (len(aus) == 0) {
			t.Fatalf("reordered release at %d: %d", k, len(aus))
		}
	}

	// A lost packet: the frame waits, and a newer whole frame gives up on it.
	p = z4AUPackets(t, pz, z4AUNal(1, 3000))
	for i, q := range p {
		if i == 1 {
			continue
		}
		if aus, _ := a.push(q); len(aus) != 0 {
			t.Fatal("frame with a hole released")
		}
	}
	p = z4AUPackets(t, pz, z4AUNal(1, 100))
	aus, lost := a.push(p[0])
	if len(aus) != 1 || !lost {
		t.Fatalf("newer frame after a loss: %d lost=%v", len(aus), lost)
	}

	// Padding between frames doesn't break the run; late packets are ignored.
	pad := &rtp.Packet{Header: rtp.Header{SequenceNumber: p[0].SequenceNumber + 1, Timestamp: p[0].Timestamp, Padding: true}}
	a.push(pad)
	p2 := z4AUPackets(t, pz, z4AUNal(1, 100))
	p2[0].SequenceNumber++ // the packetizer didn't count the padding
	if aus, lost := a.push(p2[0]); len(aus) != 1 || lost {
		t.Fatalf("after padding: %d lost=%v", len(aus), lost)
	}
	if aus, _ := a.push(p[0]); len(aus) != 0 {
		t.Fatal("late duplicate released")
	}
}
