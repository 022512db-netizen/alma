package activity

// G23: the activity services ensureActivityServices() builds, for the
// server to stand in for while the lazy Node child is idle: the recorder a
// Node built now would hold (constructed, never started), and
// saveActivityRecorderConfig's settings write.

import (
	"bytes"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// RecorderConfig is the config of new ActivityRecorderService(store,
// settings.activityRecorder ?? {}) for os.homedir() home: section is the
// stored settings' activityRecorder (nil when absent or null). ok is false
// for a section this port does not spread (not an object) or a value
// normalizeConfig would coerce.
func RecorderConfig(home string, section any) (*jsonx.Object, bool) {
	c := DefaultConfig(home)
	switch sec := section.(type) {
	case nil:
	case *jsonx.Object:
		for _, k := range sec.Keys() {
			c.Set(k, sec.Val(k))
		}
	default:
		return nil, false
	}
	n, err := normalizeConfig(c)
	if err != nil {
		return nil, false
	}
	return n, true
}

// FreshRecorderStatus is getStatus() of a recorder that was constructed
// with config cfg and never started, without totalBytes and sessionCount
// (the bridge's recorderStatus).
func FreshRecorderStatus(cfg *jsonx.Object) *jsonx.Object {
	front := jsonx.NewObject()
	front.Set("bundleId", nil)
	front.Set("appName", nil)
	o := jsonx.NewObject()
	o.Set("running", false)
	o.Set("currentSessionId", nil)
	o.Set("screenLocked", false)
	o.Set("frontmost", front)
	o.Set("config", cfg.Clone())
	o.Set("outputDir", cfg.Val("outputDir"))
	return o
}

// MergeRecorderSettings is mergeActivityRecorderSettings over settings in
// place: partial spread over the stored section, the sensitive-apps list
// (its strings) upgraded. It reports false, leaving settings as they were,
// when that changes nothing.
func MergeRecorderSettings(settings, partial *jsonx.Object) bool {
	stored, has := settings.Get("activityRecorder")
	current, ok := jsonx.AsObject(stored)
	if !ok {
		current = jsonx.NewObject()
	}
	next := current.Clone()
	for _, k := range partial.Keys() {
		next.Set(k, partial.Val(k))
	}
	if list, ok := next.Val("sensitiveApps").([]any); ok {
		strs := []any{}
		for _, x := range list {
			if _, ok := x.(string); ok {
				strs = append(strs, x)
			}
		}
		next.Set("sensitiveApps", upgradeSensitiveApps(strs))
	}
	if has && bytes.Equal(jsonx.Marshal(next), jsonx.Marshal(current)) {
		return false
	}
	if !has && partial.Len() == 0 {
		return false
	}
	settings.Set("activityRecorder", next)
	return true
}
