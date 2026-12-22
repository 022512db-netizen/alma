package app

import (
	"strconv"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// Shift+F10 on a row F6 focused opens its menu at the first item; ↓
// moves on, Escape gives the row its focus back; Enter chooses an item
// and does too; a menu the pointer opened takes ↓ to its first item.
func TestUx20MenuKeys(t *testing.T) {
	a, _ := liveApp()
	a.defaultModel = "p:m"
	a.sidebarShown = true
	tt := ui.NewTester(a.View, 1300, 800)
	frames := func() {
		for i := 0; i < 3; i++ {
			tt.Advance(100 * time.Millisecond)
			tt.Frame()
		}
	}
	frames()
	title := sbTitle(a.threadByID(a.current))
	for i := 0; i < 3 && !a.f6.inSide; i++ {
		tt.Key(0, ui.KeyF6)
		frames()
	}
	if !tt.Focused(title) {
		t.Fatal("F6 didn't reach the row")
	}
	tt.Key(ui.Shift, ui.KeyF10)
	frames()
	if a.sb.menu == nil || !a.sb.menu.key || a.sb.menu.threadID != a.current {
		t.Fatalf("Shift+F10: menu %+v", a.sb.menu)
	}
	if !tt.Focused("Find in thread") { // ux43: Find leads, as in T3Code
		t.Fatal("the first item hasn't the focus")
	}
	tt.Key(0, ui.KeyDown)
	frames()
	if !tt.Focused("Rename") {
		t.Fatal("↓ didn't move to the second item")
	}
	tt.Key(0, ui.KeyEscape)
	frames()
	if a.sb.menu != nil || !tt.Focused(title) {
		t.Fatalf("Escape: menu %v, row focused %v", a.sb.menu != nil, tt.Focused(title))
	}

	tt.Key(ui.Shift, ui.KeyF10)
	frames()
	for range 4 {
		tt.Key(0, ui.KeyDown)
		frames()
	}
	tt.Key(0, ui.KeyEnter) // Mark as Unread
	frames()
	if a.sb.menu != nil || !tt.Focused(title) {
		t.Fatalf("Enter: menu %v, row focused %v", a.sb.menu != nil, tt.Focused(title))
	}

	a.sbOpenMenu(a.current, 100, 100)
	frames()
	if tt.Focused("Find in thread") {
		t.Fatal("a pointer menu focused an item by itself")
	}
	tt.Key(0, ui.KeyDown)
	frames()
	if !tt.Focused("Find in thread") {
		t.Fatal("↓ in a pointer menu didn't focus the first item")
	}
	tt.Key(0, ui.KeyEscape)
	frames()
	if a.sb.menu != nil {
		t.Fatal("Escape didn't close the pointer menu")
	}
}

// Opening a thread far down the list, as search or ⌘⇧] does, scrolls the
// sidebar to its row.
func TestUx20RevealCurrent(t *testing.T) {
	a, _ := liveApp()
	a.sidebarShown = true
	now := time.Now().UTC()
	for i := 2; i <= 60; i++ {
		id := "t" + strconv.Itoa(i)
		a.threads = append(a.threads, api.Thread{ID: id, Title: "Thread " + strconv.Itoa(i),
			UpdatedAt: now.Add(-time.Duration(i) * time.Minute).Format(time.RFC3339)})
	}
	tt := ui.NewTester(a.View, 1300, 800)
	frames := func() {
		for i := 0; i < 4; i++ {
			tt.Advance(100 * time.Millisecond)
			tt.Frame()
		}
	}
	frames()
	if _, last := a.threadList.Visible(); last >= 59 {
		t.Skipf("the list shows every row (%d)", last)
	}
	a.navigate("t60")
	frames()
	at := -1
	for j, ti := range a.sbRows() {
		if th := a.sbThread(ti); th != nil && th.ID == "t60" {
			at = j
		}
	}
	first, last := a.threadList.Visible()
	if at < 0 || at < first || at > last {
		t.Fatalf("t60 at %d, the list shows %d–%d", at, first, last)
	}
}

// A click on a thread in view leaves the Simple list where it is, with a
// folded group above: its hidden members were counted as rows, and the
// list went that many rows down (Discord: ɴᴇᴋᴏ).
func TestUx20RevealPastFoldedGroup(t *testing.T) {
	a, _ := liveApp()
	a.sidebarShown = true
	grp := &sbThreadGroup{ID: "grp_b", Name: "Branches"}
	a.sb.collapsedGroups = map[string]bool{"grp_b": true}
	now := time.Now().UTC()
	for i := 2; i <= 120; i++ {
		th := makeGroupedThread("t"+strconv.Itoa(i), "Thread "+strconv.Itoa(i), nil)
		if i <= 50 {
			th = makeGroupedThread(th.ID, th.Title, grp)
		}
		th.UpdatedAt = now.Add(-time.Duration(i) * time.Minute).Format(time.RFC3339)
		a.threads = append(a.threads, th)
	}
	tt := ui.NewTester(a.View, 1300, 800)
	frames := func() {
		for i := 0; i < 6; i++ {
			tt.Advance(100 * time.Millisecond)
			tt.Frame()
		}
	}
	frames()
	first, last := a.threadList.Visible()
	at := a.sbSimpleAt("t53")
	if at < first || at >= last {
		t.Fatalf("t53 at %d, the list shows %d–%d", at, first, last)
	}
	was, _, _ := a.threadList.Metrics()
	tt.Click("Thread 53")
	frames()
	if a.current != "t53" {
		t.Fatalf("the click opened %q", a.current)
	}
	if off, _, _ := a.threadList.Metrics(); off != was {
		t.Fatalf("the list went from %v to %v under a click on a row in view", was, off)
	}

	// A thread out of view is still brought into it.
	a.navigate("t110")
	frames()
	first, last = a.threadList.Visible()
	if at := a.sbSimpleAt("t110"); at < first || at > last {
		t.Fatalf("t110 at %d, the list shows %d–%d", at, first, last)
	}
	if at := a.sbSimpleAt("t20"); at != -1 {
		t.Fatalf("a folded group's member has row %d", at)
	}
}
