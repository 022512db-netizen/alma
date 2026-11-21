package herdr

import (
	"sort"

	"github.com/pion/rtp"
	"github.com/pion/rtp/codecs"
)

// z4AU assembles H.264 RTP into access units and hands one over the moment
// its last packet (the marker bit) is in, as a browser's jitter buffer
// does. pion's samplebuilder holds each frame until the next frame's first
// packet arrives, so a page that stops painting showed one frame late.
//
// Packets may arrive out of order: a frame is complete when it runs
// without a gap from the packet after the previous frame's last one (or,
// with nothing to go on, from a partition head) to its marker. A newer
// complete frame gives up on older incomplete ones.
type z4AU struct {
	pend    []*z4AUFrame // by arrival of the first packet
	lastEnd uint16       // sequence number of the last frame's marker packet
	hasEnd  bool
	lastTS  uint32 // timestamp of the last frame handed over
	hasTS   bool
	// hevc: the payload is H.265 (RFC 7798), not H.264.
	hevc bool
}

type z4AUFrame struct {
	ts     uint32
	pkts   []*rtp.Packet
	marker bool
}

// z4AUMaxPending bounds the frames waiting for a missing packet.
const z4AUMaxPending = 8

// push takes one packet. It returns the access units now complete (Annex-B,
// oldest first) and whether frames were given up on (a picture was lost, so
// the caller should ask for a key frame).
func (a *z4AU) push(pkt *rtp.Packet) (aus [][]byte, lost bool) {
	if len(pkt.Payload) == 0 {
		// Padding (a bandwidth probe) between frames keeps the run going.
		if a.hasEnd && pkt.SequenceNumber == a.lastEnd+1 {
			a.lastEnd = pkt.SequenceNumber
		}
		return nil, false
	}
	if a.hasTS && !z4TSAfter(pkt.Timestamp, a.lastTS) {
		return nil, false // late packet of a frame already handed over or dropped
	}
	var f *z4AUFrame
	for _, p := range a.pend {
		if p.ts == pkt.Timestamp {
			f = p
			break
		}
	}
	if f == nil {
		f = &z4AUFrame{ts: pkt.Timestamp}
		a.pend = append(a.pend, f)
		sort.SliceStable(a.pend, func(i, j int) bool { return z4TSAfter(a.pend[j].ts, a.pend[i].ts) })
	}
	for _, p := range f.pkts {
		if p.SequenceNumber == pkt.SequenceNumber {
			return nil, false // duplicate
		}
	}
	f.pkts = append(f.pkts, pkt)
	if pkt.Marker {
		f.marker = true
	}
	for {
		i, au := a.complete()
		if i < 0 {
			break
		}
		if i > 0 {
			lost = true // older frames are past saving
		}
		done := a.pend[i]
		a.pend = a.pend[i+1:]
		a.lastTS, a.hasTS = done.ts, true
		a.lastEnd, a.hasEnd = done.pkts[len(done.pkts)-1].SequenceNumber, true
		if au != nil {
			aus = append(aus, au)
		} else {
			lost = true
		}
	}
	if len(a.pend) > z4AUMaxPending {
		drop := a.pend[:len(a.pend)-z4AUMaxPending]
		last := drop[len(drop)-1]
		a.lastTS, a.hasTS = last.ts, true
		a.hasEnd = false // the next frame starts from a partition head
		a.pend = a.pend[len(drop):]
		lost = true
	}
	return aus, lost
}

// complete finds the oldest pending frame that is whole, and its access
// unit (nil if its payload didn't depacketize). -1 when none is.
func (a *z4AU) complete() (int, []byte) {
	for i, f := range a.pend {
		if !f.marker {
			continue
		}
		sort.Slice(f.pkts, func(x, y int) bool {
			return int16(f.pkts[y].SequenceNumber-f.pkts[x].SequenceNumber) > 0
		})
		first, last := f.pkts[0], f.pkts[len(f.pkts)-1]
		if !last.Marker || last.SequenceNumber-first.SequenceNumber != uint16(len(f.pkts)-1) {
			continue
		}
		var dep rtp.Depacketizer = &codecs.H264Packet{}
		if a.hevc {
			dep = &codecs.H265Packet{}
		}
		if i == 0 && a.hasEnd {
			if first.SequenceNumber != a.lastEnd+1 {
				continue
			}
		} else if !dep.IsPartitionHead(first.Payload) {
			continue
		}
		var au []byte
		for _, p := range f.pkts {
			b, err := dep.Unmarshal(p.Payload)
			if err != nil {
				return i, nil
			}
			au = append(au, b...)
		}
		if len(au) == 0 {
			return i, nil
		}
		return i, au
	}
	return -1, nil
}

// z4TSAfter reports whether RTP timestamp a is later than b.
func z4TSAfter(a, b uint32) bool { return int32(a-b) > 0 }
