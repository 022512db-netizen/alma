package herdr

import (
	"sync"
	"testing"
	"time"

	"github.com/pion/interceptor"
	"github.com/pion/rtcp"
	"github.com/pion/rtp"
)

func TestZ4TWCCArrivals(t *testing.T) {
	fb := &rtcp.TransportLayerCC{
		MediaSSRC: 1, BaseSequenceNumber: 65534, PacketStatusCount: 4, ReferenceTime: 1,
		PacketChunks: []rtcp.PacketStatusChunk{
			&rtcp.RunLengthChunk{Type: rtcp.TypeTCCRunLengthChunk, PacketStatusSymbol: rtcp.TypeTCCPacketReceivedSmallDelta, RunLength: 2},
			&rtcp.StatusVectorChunk{Type: rtcp.TypeTCCStatusVectorChunk, SymbolSize: rtcp.TypeTCCSymbolSizeTwoBit, SymbolList: []uint16{
				rtcp.TypeTCCPacketNotReceived, rtcp.TypeTCCPacketReceivedLargeDelta, 0, 0, 0, 0, 0,
			}},
		},
		RecvDeltas: []*rtcp.RecvDelta{
			{Type: rtcp.TypeTCCPacketReceivedSmallDelta, Delta: 1000},
			{Type: rtcp.TypeTCCPacketReceivedSmallDelta, Delta: 2000},
			{Type: rtcp.TypeTCCPacketReceivedLargeDelta, Delta: 10000},
		},
	}
	got := z4TWCCArrivals(fb)
	want := map[uint16]int64{65534: 65000, 65535: 67000, 1: 77000}
	if len(got) != len(want) {
		t.Fatalf("arrivals %v", got)
	}
	for k, v := range want {
		if got[k] != v {
			t.Fatalf("seq %d: %d, want %d (%v)", k, got[k], v, got)
		}
	}
}

func TestZ4ProbeResult(t *testing.T) {
	pr := &z4Probe{sent: map[uint16]z4ProbePkt{}, got: map[uint16]int64{}}
	t0 := time.Now()
	for i := range 10 {
		s := uint16(100 + i)
		pr.sent[s] = z4ProbePkt{at: t0.Add(time.Duration(i) * time.Millisecond), size: 1200}
		pr.order = append(pr.order, s)
		pr.got[s] = int64(i) * 2000
	}
	// Sent at 9.6 Mbit/s, arrived at 4.8: the link's rate, with headroom.
	if r := z4ProbeResult(pr); r < 4_500_000 || r > 4_600_000 {
		t.Fatalf("saturated: %d", r)
	}
	for i := range 10 {
		pr.got[uint16(100+i)] = int64(i) * 1000
	}
	if r := z4ProbeResult(pr); r < 9_500_000 || r > 9_700_000 {
		t.Fatalf("unsaturated: %d", r)
	}
	for i := range 3 {
		delete(pr.got, uint16(100+i))
	}
	if r := z4ProbeResult(pr); r != 0 {
		t.Fatalf("too few received: %d", r)
	}
}

func TestZ4PacerPacesAndProbes(t *testing.T) {
	p := newZ4Pacer(1_000_000) // paced at 2.5 Mbit/s
	defer p.Close()
	p.mu.Lock()
	p.twccID = 3
	p.mu.Unlock()
	var mu sync.Mutex
	var times []time.Time
	p.AddStream(1, interceptor.RTPWriterFunc(func(*rtp.Header, []byte, interceptor.Attributes) (int, error) {
		mu.Lock()
		times = append(times, time.Now())
		mu.Unlock()
		return 0, nil
	}))
	send := func(n int, seq0 uint16) time.Duration {
		mu.Lock()
		times = nil
		mu.Unlock()
		for i := range n {
			h := &rtp.Header{Version: 2, SSRC: 1, SequenceNumber: seq0 + uint16(i), Marker: i == n-1}
			_ = h.SetExtension(3, []byte{byte((seq0 + uint16(i)) >> 8), byte(seq0 + uint16(i))})
			_, _ = p.Write(h, make([]byte, 1000), nil)
		}
		deadline := time.Now().Add(3 * time.Second)
		for {
			mu.Lock()
			k := len(times)
			var span time.Duration
			if k == n {
				span = times[k-1].Sub(times[0])
			}
			mu.Unlock()
			if k == n {
				return span
			}
			if time.Now().After(deadline) {
				t.Fatalf("sent %d of %d", k, n)
			}
			time.Sleep(time.Millisecond)
		}
	}
	// 20 kB at 2.5 Mbit/s: about 60 ms.
	if d := send(20, 0); d < 45*time.Millisecond {
		t.Fatalf("not paced: %v", d)
	}
	time.Sleep(100 * time.Millisecond)
	p.arm(50_000_000)
	if d := send(20, 100); d > 30*time.Millisecond {
		t.Fatalf("probe cluster paced at the estimate: %v", d)
	}
	p.mu.Lock()
	pr := p.probe
	p.mu.Unlock()
	if pr == nil || pr.open || len(pr.order) != 20 {
		t.Fatal("cluster not recorded up to its marker")
	}
}

// A big frame under a low estimate (the 300 kbit/s start, or after a Wi-Fi
// blip) goes out within the queue limit, not at the pacing rate: 150 kB at
// 750 kbit/s would take 1.6 s.
func TestZ4PacerDrainsBigFrameFast(t *testing.T) {
	p := newZ4Pacer(300_000)
	defer p.Close()
	var mu sync.Mutex
	n := 0
	p.AddStream(1, interceptor.RTPWriterFunc(func(*rtp.Header, []byte, interceptor.Attributes) (int, error) {
		mu.Lock()
		n++
		mu.Unlock()
		return 0, nil
	}))
	const pkts = 150
	start := time.Now()
	for i := range pkts {
		_, _ = p.Write(&rtp.Header{Version: 2, SSRC: 1, SequenceNumber: uint16(i), Marker: i == pkts-1}, make([]byte, 1000), nil)
	}
	if d := p.backlog(); d > z4PaceQueueLimit+50*time.Millisecond || d < 100*time.Millisecond {
		t.Fatalf("backlog %v", d)
	}
	for {
		mu.Lock()
		k := n
		mu.Unlock()
		if k == pkts {
			break
		}
		if time.Since(start) > 2*z4PaceQueueLimit {
			t.Fatalf("sent %d of %d in %v", k, pkts, time.Since(start))
		}
		time.Sleep(time.Millisecond)
	}
	if d := p.backlog(); d > 20*time.Millisecond {
		t.Fatalf("drained, backlog %v", d)
	}
}
