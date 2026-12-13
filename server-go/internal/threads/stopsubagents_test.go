package threads

import "testing"

// A client's Stop ends the conversation's subagent runs; a cron's stop of
// its own generation and other frames leave them (Discord: 周一凡).
func TestStopSubagentsOf(t *testing.T) {
	var got []string
	s := &Service{ctl: &Controls{StopSubagents: func(tid string) []string {
		got = append(got, tid)
		return nil
	}}}
	for _, msg := range []string{
		`{"type":"stop_generation","data":{"threadId":"t1"}}`,
		`{"type":"stop_generation","data":{"threadId":"t2","expectedCronGeneration":{"jobId":"j"}}}`,
		`{"type":"generate_response","data":{"threadId":"t3"}}`,
		`{"type":"stop_generation","data":{"threadId":""}}`,
		`{"type":"stop_generation"}`,
		`not json`,
	} {
		s.stopSubagentsOf([]byte(msg))
	}
	if len(got) != 1 || got[0] != "t1" {
		t.Fatalf("stopped %v", got)
	}
	(&Service{}).stopSubagentsOf([]byte(`{"type":"stop_generation","data":{"threadId":"t1"}}`))
}
