//go:build windows && (amd64 || arm64)

package windows

import (
	"bytes"
	"errors"
	"fmt"
	"hash/fnv"
	"image"
	"image/color"
	"image/png"
	"unsafe"

	"github.com/egoist/mygo/internal/accelerator"
	"github.com/egoist/mygo/internal/platform"
)

// notifyIconData is NOTIFYICONDATAW.
type notifyIconData struct {
	Size            uint32
	Wnd             uintptr
	ID              uint32
	Flags           uint32
	CallbackMessage uint32
	Icon            uintptr
	Tip             [128]uint16
	State           uint32
	StateMask       uint32
	Info            [256]uint16
	Version         uint32 // union with uTimeout
	InfoTitle       [64]uint16
	InfoFlags       uint32
	GUIDItem        GUID
	BalloonIcon     uintptr
}

const (
	nimAdd    = 0
	nimModify = 1
	nimDelete = 2

	nifMessage = 0x01
	nifIcon    = 0x02
	nifTip     = 0x04
	nifInfo    = 0x10
	nifShowTip = 0x80

	niifNone      = 0x00
	niifUser      = 0x04
	niifNoSound   = 0x10
	niifLargeIcon = 0x20

	ninBalloonTimeout   = wmUser + 4
	ninBalloonUserClick = wmUser + 5
)

func copyUTF16(dst []uint16, s string) {
	src := utf16Units(s)
	n := copy(dst[:len(dst)-1], src)
	dst[n] = 0
}

type tray struct {
	b     *Backend
	h     platform.TrayHandler
	id    uint32
	icon  uintptr
	tip   string
	menu  *platform.Menu
	added bool
	// notification is the id of the notification the icon shows, if any.
	notification string
	temporary    bool // added only to show a notification
	// dark is the taskbar's appearance, as last told.
	dark bool
	// image is the PNG the icon shows, and template whether it is black
	// and transparent, which the icon shows white on a dark taskbar as
	// macOS tints a template image.
	image    []byte
	template bool
}

func (b *Backend) NewTray(h platform.TrayHandler) (platform.Tray, error) {
	trayImage = prepareTrayImage
	b.nextTray++
	t := &tray{b: b, h: h, id: b.nextTray}
	t.dark = t.Dark()
	b.trays[t.id] = t
	// Added once the call that made it gave it its number, image and
	// tooltip, or as soon as asked where it is: the notification area keeps
	// the choices of the user for an icon by its number and names it by
	// its first tooltip, and keeps none for an icon numbered by its ID
	// that came blank (see SetID).
	postMessage(b.appHwnd, wmAppTrayAdd, 0, 0)
	return t, nil
}

// addNewTrays adds the icons made since it last ran.
func (b *Backend) addNewTrays() {
	for _, t := range b.trays {
		if !t.added && !t.temporary {
			t.add()
		}
	}
}

func (t *tray) data(flags uint32) notifyIconData {
	d := notifyIconData{Wnd: t.b.appHwnd, ID: t.id, Flags: flags | nifMessage, CallbackMessage: wmAppTray, Icon: t.icon}
	d.Size = uint32(unsafe.Sizeof(d))
	if t.icon != 0 {
		d.Flags |= nifIcon
	}
	if t.tip != "" {
		d.Flags |= nifTip | nifShowTip
		copyUTF16(d.Tip[:], t.tip)
	}
	return d
}

func (t *tray) add() {
	d := t.data(0)
	procShellNotifyIconW.Call(nimAdd, uintptr(unsafe.Pointer(&d)))
	t.added = true
}

func (t *tray) update() {
	if !t.added {
		return // NewTray adds it as it is
	}
	d := t.data(0)
	procShellNotifyIconW.Call(nimModify, uintptr(unsafe.Pointer(&d)))
}

func (t *tray) SetImage(data []byte, template bool) error {
	img := data
	if trayImage != nil {
		var err error
		if img, err = trayImage(data, template && t.dark, trayIconSize()); err != nil {
			return err
		}
	}
	icon, err := iconFromPNG(img, 0)
	if err != nil {
		return err
	}
	if t.icon != 0 {
		procDestroyIcon.Call(t.icon)
	}
	t.icon, t.image, t.template = icon, data, template
	t.update()
	return nil
}

// trayImage is prepareTrayImage once NewTray links it: the taskbar's
// appearance changes reach SetImage from the window procedure of every
// app, and its PNG encoder would cost those without a tray 140 KB.
var trayImage func(data []byte, white bool, size int) ([]byte, error)

// trayIconSize is the notification area's icon size at the system's DPI
// (SM_CXSMICON): 16 pixels at 100%, 20 at 125%, 24 at 150%.
func trayIconSize() int {
	const smCxSmIcon = 49
	if n := int(systemMetric(smCxSmIcon, 0)); n > 0 {
		return n
	}
	return 16
}

// prepareTrayImage draws a template image white when white, and shrinks
// an image larger than size to it, averaging the pixels each one covers.
// Windows shrinks an icon by dropping pixels, so a 32-pixel portrait in a
// 16-pixel slot came out jagged and blotchy, and the notification, which
// enlarges the same icon, showed the blotches magnified.
func prepareTrayImage(data []byte, white bool, size int) ([]byte, error) {
	src, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	r := src.Bounds()
	if !white && (size <= 0 || r.Dx() <= size && r.Dy() <= size) {
		return data, nil
	}
	img := image.NewRGBA(image.Rect(0, 0, r.Dx(), r.Dy()))
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			c := color.RGBAModel.Convert(src.At(x, y)).(color.RGBA)
			if white {
				c = color.RGBA{c.A, c.A, c.A, c.A}
			}
			img.SetRGBA(x-r.Min.X, y-r.Min.Y, c)
		}
	}
	if size > 0 && (img.Rect.Dx() > size || img.Rect.Dy() > size) {
		img = shrink(img, size)
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// shrink scales a premultiplied image down to size×size by area: each
// pixel is the average of the source area it covers, fractions weighted.
func shrink(src *image.RGBA, size int) *image.RGBA {
	sw, sh := src.Rect.Dx(), src.Rect.Dy()
	dst := image.NewRGBA(image.Rect(0, 0, size, size))
	fx, fy := float64(sw)/float64(size), float64(sh)/float64(size)
	for dy := 0; dy < size; dy++ {
		y0, y1 := float64(dy)*fy, float64(dy+1)*fy
		for dx := 0; dx < size; dx++ {
			x0, x1 := float64(dx)*fx, float64(dx+1)*fx
			var acc [4]float64
			var area float64
			for sy := int(y0); sy < sh && float64(sy) < y1; sy++ {
				wy := min(y1, float64(sy+1)) - max(y0, float64(sy))
				for sx := int(x0); sx < sw && float64(sx) < x1; sx++ {
					w := wy * (min(x1, float64(sx+1)) - max(x0, float64(sx)))
					i := src.PixOffset(sx, sy)
					for k := 0; k < 4; k++ {
						acc[k] += w * float64(src.Pix[i+k])
					}
					area += w
				}
			}
			if area == 0 {
				continue
			}
			i := dst.PixOffset(dx, dy)
			for k := 0; k < 4; k++ {
				dst.Pix[i+k] = uint8(min(255, acc[k]/area+0.5))
			}
		}
	}
	return dst
}

func (t *tray) SetTitle(string) {}

// Dark reports whether the taskbar is dark: Windows draws it in the
// system's mode, which may differ from the apps'. A Windows without the
// value (10 before 1903, Server 2019) has no light taskbar: its taskbar
// is always dark, and a template drawn black there was a dark smudge.
func (t *tray) Dark() bool {
	light, ok := regDWORD(hkeyCurrentUser, personalizeKey, "SystemUsesLightTheme")
	return !ok || light == 0
}

// SetID numbers the icon by its ID. The notification area keeps whether
// the user shows an icon on the taskbar by the executable's path and the
// icon's number, which NewTray otherwise gives as icons come: an icon
// made again, or after others in another order, would lose the user's
// choice, or take another icon's. It keeps none for an icon of such a
// number added blank, so NewTray adds icons once they show something. An
// icon already added is added again under its new number; a number
// another icon has keeps the old one.
func (t *tray) SetID(id string) {
	n := trayNumber(id)
	if id == "" || n == t.id || t.b.trays[n] != nil {
		return
	}
	if t.added {
		d := t.data(0)
		procShellNotifyIconW.Call(nimDelete, uintptr(unsafe.Pointer(&d)))
	}
	delete(t.b.trays, t.id)
	t.id = n
	t.b.trays[n] = t
	if t.added {
		t.add()
	}
}

// trayNumber is the number of an icon of an ID: its FNV-1a hash, from
// 1<<30 up, which the numbers NewTray counts never reach. It stays below
// 1<<31: a number with the high bit, negative to a host that reads it as
// a signed int, left Alma's icon blank in MyDockFinder's top bar, whose
// record of the icon never got its image (Discord: ShizukuRin).
func trayNumber(id string) uint32 {
	h := fnv.New32a()
	h.Write([]byte(id))
	return h.Sum32()&(1<<30-1) | 1<<30
}

func (t *tray) SetToolTip(tip string) {
	t.tip = tip
	t.update()
}

func (t *tray) SetMenu(m *platform.Menu) { t.menu = m }

// SetActivatable does nothing: the notification area reports its clicks
// itself.
func (t *tray) SetActivatable(bool) {}

func (t *tray) PopUpMenu(m *platform.Menu) {
	if m == nil {
		m = t.menu
	}
	if m == nil {
		return
	}
	id := t.b.menus.newOwner()
	defer t.b.menus.drop(id)
	var pt point
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	menu := t.b.buildMenu(m, false, id, nil, monitorDPI(monitorAt(int(pt.X), int(pt.Y))))
	defer procDestroyMenu.Call(menu)
	if cmd := t.b.trackPopup(menu, t.b.appHwnd, pt, 0); cmd != 0 {
		t.b.menuCommand(cmd, nil)
	}
}

func (t *tray) Bounds() platform.Rect {
	r, ok := t.rect()
	if !ok {
		return platform.Rect{}
	}
	dpi := monitorDPI(monitorAt(int(r.Left), int(r.Top)))
	return platform.Rect{X: toDIP(r.Left, dpi), Y: toDIP(r.Top, dpi), Width: toDIP(r.Right-r.Left, dpi), Height: toDIP(r.Bottom-r.Top, dpi)}
}

// rect returns where the icon is on the screen, in physical pixels.
func (t *tray) rect() (rect, bool) {
	if !t.added && !t.temporary {
		t.add() // it is somewhere once added
	}
	type identifier struct {
		Size uint32
		Wnd  uintptr
		ID   uint32
		GUID GUID
	}
	ident := identifier{Wnd: t.b.appHwnd, ID: t.id}
	ident.Size = uint32(unsafe.Sizeof(ident))
	var r rect
	if !has(procShellNotifyIconGetRect) {
		return r, false
	}
	if hr, _, _ := procShellNotifyIconGetRect.Call(uintptr(unsafe.Pointer(&ident)), uintptr(unsafe.Pointer(&r))); failed(hr) {
		return r, false
	}
	return r, r.Right > r.Left && r.Bottom > r.Top
}

func (t *tray) Destroy() {
	if t.added {
		d := t.data(0)
		procShellNotifyIconW.Call(nimDelete, uintptr(unsafe.Pointer(&d)))
		t.added = false
	}
	if t.icon != 0 && !t.temporary {
		procDestroyIcon.Call(t.icon)
		t.icon = 0
	}
	delete(t.b.trays, t.id)
}

// removeTrays takes the app's icons out of the notification area. Windows
// does not when the process ends: an icon is left behind until the mouse
// passes over it, dead to clicks. After an update's restart it sat next
// to the new one, and after Quit Alma it stayed as if Alma still ran
// (Discord: nicanya).
func (b *Backend) removeTrays() {
	for _, t := range b.trays {
		if t.added {
			d := t.data(0)
			procShellNotifyIconW.Call(nimDelete, uintptr(unsafe.Pointer(&d)))
			t.added = false
		}
	}
}

// trayMessage handles the callback message of the notification area.
func (b *Backend) trayMessage(id uint32, event uint32) {
	t := b.trays[id]
	if t == nil {
		return
	}
	switch event {
	case wmLButtonUp:
		if t.h != nil {
			t.h.Clicked()
		}
	case wmRButtonUp:
		if t.h != nil {
			t.h.RightClicked()
		}
		if t.menu != nil {
			t.PopUpMenu(t.menu)
		}
	case ninBalloonUserClick:
		if n := t.notification; n != "" {
			b.finishNotification(t)
			b.h.NotificationClicked(n)
		}
	case ninBalloonTimeout:
		b.finishNotification(t)
	}
}

// iconFromPNG makes an icon of a PNG image (size 0: the image's size).
func iconFromPNG(data []byte, size int) (uintptr, error) {
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return 0, err
	}
	if size == 0 {
		size = cfg.Width
	}
	icon, _, _ := procCreateIconFromResourceEx.Call(uintptr(unsafe.Pointer(&data[0])), uintptr(len(data)), 1, 0x00030000, uintptr(size), uintptr(size), 0)
	if icon == 0 {
		return 0, errors.New("mygo: cannot create an icon from the image")
	}
	return icon, nil
}

// Notifications are notification area balloons, which Windows 10 and later
// show as toasts. They need an icon: the first tray icon, else a temporary
// one with the application's icon.

type notification struct{ tray *tray }

func (b *Backend) NotificationsSupported() bool { return true }

func (b *Backend) ShowNotification(n *platform.Notification, done func(error)) {
	done(b.showNotification(n))
}

func (b *Backend) showNotification(n *platform.Notification) error {
	var t *tray
	for _, x := range b.trays {
		if !x.temporary && x.notification == "" && x.added {
			t = x
			break
		}
	}
	if t == nil {
		b.nextTray++
		t = &tray{b: b, id: b.nextTray, temporary: true}
		t.icon, _, _ = procLoadIconW.Call(instance(), 1)
		if t.icon == 0 {
			t.icon, _, _ = procLoadIconW.Call(0, 32512) // IDI_APPLICATION
		}
		b.trays[t.id] = t
		t.add()
	}
	t.notification = n.ID
	b.notifications[n.ID] = &notification{tray: t}
	d := t.data(nifInfo)
	title := n.Title
	body := n.Body
	if n.Subtitle != "" {
		body = n.Subtitle + "\n" + body
	}
	copyUTF16(d.InfoTitle[:], title)
	copyUTF16(d.Info[:], body)
	d.InfoFlags = niifUser
	// The application's own icon, large: Windows 10 and later show a
	// balloon as a toast, which enlarged the small tray icon to its
	// picture's size, a blur.
	if big := b.balloonIcon(); big != 0 {
		d.BalloonIcon = big
		d.InfoFlags |= niifLargeIcon
	}
	if n.Silent {
		d.InfoFlags |= niifNoSound
	}
	if r, _, _ := procShellNotifyIconW.Call(nimModify, uintptr(unsafe.Pointer(&d))); r == 0 {
		b.finishNotification(t)
		return fmt.Errorf("mygo: cannot show the notification")
	}
	return nil
}

// balloonIcon is the icon resource `mygo build` embeds, at the large icon
// size of the system's DPI (SM_CXICON), loaded once; 0 without one.
func (b *Backend) balloonIcon() uintptr {
	if b.balloon == 0 {
		const imageIcon, smCxIcon = 1, 11
		size := systemMetric(smCxIcon, 0)
		if size == 0 {
			size = 32
		}
		b.balloon, _, _ = procLoadImageW.Call(instance(), 1, imageIcon, size, size, 0)
	}
	return b.balloon
}

func (b *Backend) RemoveNotification(id string) {
	if n := b.notifications[id]; n != nil {
		b.finishNotification(n.tray)
	}
}

func (b *Backend) RemoveAllNotifications() {
	for _, n := range b.notifications {
		b.finishNotification(n.tray)
	}
}

func (b *Backend) finishNotification(t *tray) {
	delete(b.notifications, t.notification)
	t.notification = ""
	if t.temporary {
		t.Destroy()
		return
	}
	d := t.data(nifInfo) // an empty balloon hides the current one
	procShellNotifyIconW.Call(nimModify, uintptr(unsafe.Pointer(&d)))
}

// Global shortcuts.

func (b *Backend) RegisterHotkey(id int, acc string) error {
	a, err := accelerator.Parse(acc, "windows")
	if err != nil {
		return err
	}
	vk, ok := virtualKey(a.Key)
	if !ok {
		return fmt.Errorf("mygo: unsupported key in %q", acc)
	}
	const (
		modAlt, modControl, modShift, modWin, modNoRepeat = 0x1, 0x2, 0x4, 0x8, 0x4000
	)
	mods := uintptr(modNoRepeat)
	if a.Has(accelerator.Alt) {
		mods |= modAlt
	}
	if a.Has(accelerator.Ctrl) {
		mods |= modControl
	}
	if a.Has(accelerator.Shift) {
		mods |= modShift
	}
	if a.Has(accelerator.Super) {
		mods |= modWin
	}
	if r, _, err := procRegisterHotKey.Call(b.appHwnd, uintptr(id), mods, uintptr(vk)); r == 0 {
		return fmt.Errorf("mygo: cannot register %q: %v", acc, err)
	}
	return nil
}

func (b *Backend) UnregisterHotkey(id int) { procUnregisterHotKey.Call(b.appHwnd, uintptr(id)) }

// traysAppearance tells the icons whose taskbar turned dark or light. A
// temporary icon, shown only for a notification, has no handler to tell.
func (b *Backend) traysAppearance() {
	for _, t := range b.trays {
		if t.temporary || t.h == nil {
			continue
		}
		if dark := t.Dark(); dark != t.dark {
			t.dark = dark
			if t.template {
				t.SetImage(t.image, true)
			}
			t.h.AppearanceChanged()
		}
	}
}
