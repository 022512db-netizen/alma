package recovery

import "testing"

func TestAutomatedSourceAndEnvelope(t *testing.T) {
	for s, want := range map[string]bool{"cron": true, "recovery": true, "background-resume": true, "auto": true, "app": false, "telegram": false, "": false} {
		if AutomatedSource(s) != want {
			t.Errorf("AutomatedSource(%q) = %v", s, !want)
		}
	}
	if !EnvelopeText(`[System Event - CronJob "x"] go`) || EnvelopeText("hello") {
		t.Error("EnvelopeText")
	}
	for _, p := range recoveryPrefixes {
		if !EnvelopeText(p + " rest") {
			t.Errorf("EnvelopeText(%q)", p)
		}
	}
}
