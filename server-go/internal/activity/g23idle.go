package activity

// G23: the activity services ensureActivityServices() builds, for the
// server to stand in for while the lazy Node child is idle: the recorder a
// Node built now would hold (constructed, never started), and
// saveActivityRecorderConfig's settings write.

import (
	"bytes"
	"strconv"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// RecorderConfig is the config of new ActivityRecorderService(store,
// settings.activityRecorder ?? {}) for os.homedir() home: section is the
// stored settings' activityRecorder (nil when absent or null). ok is false
// for a section this port does not spread (not an object, or a key JS
// orders first) or a value normalizeConfig would coerce.
func RecorderConfig(home string, section any) (*jsonx.Object, bool) {
	c := DefaultConfig(home)
	switch sec := section.(type) {
	case nil:
	case *jsonx.Object:
		if HasIndexKey(sec) {
			return nil, false
		}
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

// FollowConfig is the recorder's updateConfig(section) on config cur:
// normalizeConfig({...cur, ...section}), so a key the section no longer
// has keeps cur's value. ok is false where RecorderConfig's is (an array
// section, which Node spreads too, included). idempotent reports that
// updateConfig(next) on a recorder holding next changes nothing.
func FollowConfig(cur *jsonx.Object, section any) (next *jsonx.Object, idempotent, ok bool) {
	sec, isObj := jsonx.AsObject(section)
	if !isObj || HasIndexKey(sec) {
		return nil, false, false
	}
	c := cur.Clone()
	for _, k := range sec.Keys() {
		c.Set(k, sec.Val(k))
	}
	n, err := normalizeConfig(c)
	if err != nil {
		return nil, false, false
	}
	again, err := normalizeConfig(n)
	return n, err == nil && bytes.Equal(jsonx.Marshal(again), jsonx.Marshal(n)), true
}

// HasIndexKey reports a key that is an array index ("0", "17"), which a
// JS object lists before its other keys whatever the insertion order.
func HasIndexKey(o *jsonx.Object) bool {
	for _, k := range o.Keys() {
		if k == "0" || (k != "" && k[0] >= '1' && k[0] <= '9') {
			if n, err := strconv.ParseUint(k, 10, 64); err == nil && n < 1<<32-1 && strconv.FormatUint(n, 10) == k {
				return true
			}
		}
	}
	return false
}
