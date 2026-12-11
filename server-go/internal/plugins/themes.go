package plugins

// G361: the themes of dormant plugins. pluginManager.activatePlugin
// registers each manifest's contributes.themes after activate() returns
// (transformManifestColors, then context.ui.theme.register), and those
// registrations no longer make a plugin live (context.ts
// setPluginManifestThemes): Go builds the same themes from the manifest,
// so a plugin whose only live call was its manifest's themes stays
// dormant and Node is not started at launch for it. G372: a theme a
// plugin's code registers while it activates is reported as data and
// served the same way; one registered later still makes it live.

import (
	"github.com/yetone/alma/server-go/internal/jsonx"
)

// DormantThemes is themeManager.getAllThemes() of a Node that activated
// every enabled plugin of set while every one is dormant: each plugin's
// themes, in activation (scan) order: those its code registered (G372),
// then its manifest's. ok=false when Go cannot tell.
func DormantThemes(set Set) ([]*jsonx.Object, bool) {
	if !set.Known || set.Hooks || len(set.disks) != len(set.Enabled) || len(set.dormant) != len(set.Enabled) {
		return nil, false
	}
	out := []*jsonx.Object{}
	seen := map[string]bool{}
	for i, d := range set.disks {
		if set.dormant[i] == nil {
			return nil, false
		}
		for _, raw := range set.dormant[i].Themes {
			th, ok := codeTheme(d, raw)
			if !ok {
				return nil, false
			}
			id, _ := th.Val("id").(string)
			if seen[id] {
				return nil, false
			}
			seen[id] = true
			out = append(out, th)
		}
		c, _ := jsonx.AsObject(d.m.Val("contributes"))
		if c == nil {
			continue
		}
		list, isArr := c.Val("themes").([]any)
		if !isArr {
			continue
		}
		for _, t := range list {
			th, ok := manifestTheme(d, t)
			if !ok {
				return nil, false
			}
			id, _ := th.Val("id").(string)
			if seen[id] { // the Map keeps the first's place and the last's value
				return nil, false
			}
			seen[id] = true
			out = append(out, th)
		}
	}
	return out, true
}

// ThemeInfo is getThemeInfoList's entry for a full theme.
func ThemeInfo(t *jsonx.Object) *jsonx.Object {
	o := jsonx.NewRecord(8)
	for _, k := range []string{"id", "pluginId", "name", "displayName", "type", "description", "author", "previewColors"} {
		if t.Has(k) {
			o.Set(k, t.Val(k))
		}
	}
	return o
}

// manifestTheme is the PluginTheme the auto-register builds of entry t
// (the manifest schema made every field a string; anything else is
// Node's).
func manifestTheme(d *disk, t any) (*jsonx.Object, bool) {
	o, isObj := jsonx.AsObject(t)
	if !isObj {
		return nil, false
	}
	name, ok1 := o.Val("id").(string)
	label, ok2 := o.Val("label").(string)
	typ, ok3 := o.Val("type").(string)
	if !ok1 || !ok2 || !ok3 {
		return nil, false
	}
	if typ == "" {
		typ = "dark" // themeConfig.type || 'dark'
	}
	colors, ok := manifestColors(o.Val("colors"), typ)
	if !ok {
		return nil, false
	}
	pluginID := d.id()
	desc, isStr := d.m.Val("description").(string)
	if !isStr {
		return nil, false
	}
	th := jsonx.NewRecord(9)
	th.Set("id", pluginID+":"+name)
	th.Set("pluginId", pluginID)
	th.Set("name", name)
	th.Set("displayName", label)
	th.Set("type", typ)
	th.Set("colors", colors)
	th.Set("description", desc)
	if !setAuthor(d, th) {
		return nil, false
	}
	setPreview(th, colors)
	return th, true
}

// codeTheme is the PluginTheme context.ts's ui.theme.register builds of
// the options a plugin's code passed (G372; Node reports only strings).
func codeTheme(d *disk, raw []byte) (*jsonx.Object, bool) {
	v, err := jsonx.Parse(raw)
	if err != nil {
		return nil, false
	}
	o, isObj := jsonx.AsObject(v)
	if !isObj || o == nil {
		return nil, false
	}
	name, ok1 := o.Val("name").(string)
	label, ok2 := o.Val("displayName").(string)
	typ, ok3 := o.Val("type").(string)
	colors, ok4 := jsonx.AsObject(o.Val("colors"))
	if !ok1 || !ok2 || !ok3 || !ok4 || colors == nil {
		return nil, false
	}
	for _, k := range colors.Keys() {
		if _, isStr := colors.Val(k).(string); !isStr {
			return nil, false
		}
	}
	pluginID := d.id()
	th := jsonx.NewRecord(9)
	th.Set("id", pluginID+":"+name)
	th.Set("pluginId", pluginID)
	th.Set("name", name)
	th.Set("displayName", label)
	th.Set("type", typ)
	th.Set("colors", colors)
	if o.Has("description") {
		desc, isStr := o.Val("description").(string)
		if !isStr {
			return nil, false
		}
		th.Set("description", desc)
	}
	if !setAuthor(d, th) {
		return nil, false
	}
	setPreview(th, colors)
	return th, true
}

// setAuthor sets the theme's author as context.ts does: the manifest's
// author string, or its name; false when that read throws in Node.
func setAuthor(d *disk, th *jsonx.Object) bool {
	switch a := d.m.Val("author").(type) {
	case string:
		th.Set("author", a)
	case *jsonx.Object:
		if a != nil && a.Has("name") {
			n, isStr := a.Val("name").(string)
			if !isStr {
				return false
			}
			th.Set("author", n)
		}
	default:
		return false // author.name of a non-object throws: no theme
	}
	return true
}

// setPreview is themeManager.registerTheme's previewColors.
func setPreview(th, colors *jsonx.Object) {
	pick := func(k string) any { return colors.Val(k) }
	th.Set("previewColors", []any{pick("background"), pick("primary"), pick("accent"), pick("secondary"), pick("muted"), pick("foreground")})
}

// manifestColors is transformManifestColors(colors || {}, typ).
func manifestColors(v any, typ string) (*jsonx.Object, bool) {
	in, _ := jsonx.AsObject(v)
	if v != nil && in == nil {
		return nil, false
	}
	colorOf := func(k string) (string, bool) {
		if in == nil || !in.Has(k) {
			return "", true
		}
		switch x := in.Val(k).(type) {
		case string:
			return x, true
		case nil:
			return "", true
		}
		return "", false
	}
	bad := false
	get := func(k string) string {
		s, ok := colorOf(k)
		if !ok {
			bad = true
		}
		return s
	}
	or := func(k, def string) string {
		if s := get(k); s != "" {
			return s
		}
		return def
	}
	dark := typ == "dark"
	either := func(d, l string) string {
		if dark {
			return d
		}
		return l
	}
	bg := or("background", either("#1e1e2e", "#ffffff"))
	fg := or("foreground", either("#cdd6f4", "#1e1e2e"))
	primary := or("primary", either("#89b4fa", "#1e66f5"))
	secondary := or("secondary", either("#a6e3a1", "#40a02b"))
	accent := or("accent", primary)
	muted := or("muted", either("#6c7086", "#9ca0b0"))
	border := or("border", either("#313244", "#ccd0da"))
	destructive := or("error", either("#f38ba8", "#d20f39"))
	primaryFg := either(bg, "#ffffff")

	out := jsonx.NewRecord(48)
	set := func(k, v string) { out.Set(k, v) }
	set("background", bg)
	set("foreground", fg)
	set("card", or("card", bg))
	set("cardForeground", or("cardForeground", fg))
	set("popover", or("popover", bg))
	set("popoverForeground", or("popoverForeground", fg))
	set("primary", primary)
	set("primaryForeground", or("primaryForeground", primaryFg))
	set("secondary", secondary)
	set("secondaryForeground", or("secondaryForeground", fg))
	set("muted", muted)
	set("mutedForeground", or("mutedForeground", fg))
	set("accent", accent)
	set("accentForeground", or("accentForeground", fg))
	set("destructive", destructive)
	set("destructiveForeground", or("destructiveForeground", "#ffffff"))
	set("border", border)
	set("input", or("input", border))
	set("ring", or("ring", primary))
	set("sidebar", or("sidebar", bg))
	set("sidebarForeground", or("sidebarForeground", fg))
	set("sidebarPrimary", or("sidebarPrimary", primary))
	set("sidebarPrimaryForeground", or("sidebarPrimaryForeground", primaryFg))
	set("sidebarAccent", or("sidebarAccent", accent))
	set("sidebarAccentForeground", or("sidebarAccentForeground", fg))
	set("sidebarBorder", or("sidebarBorder", border))
	set("sidebarRing", or("sidebarRing", primary))
	for _, k := range []string{
		"chart1", "chart2", "chart3", "chart4", "chart5",
		"chatUserBg", "chatUserForeground",
		"syntaxBg", "syntaxFg", "syntaxComment", "syntaxVariable", "syntaxConstant", "syntaxString", "syntaxRegex",
		"syntaxFunction", "syntaxKeyword", "syntaxClass", "syntaxTag", "syntaxAttribute", "syntaxSelection",
	} {
		if s := get(k); s != "" {
			set(k, s)
		}
	}
	if bad {
		return nil, false
	}
	return out, true
}
