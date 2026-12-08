# The screen and input of a GNOME or KDE Wayland desktop, for screen-linux.ts.
#
# Those desktops hand them out only through xdg-desktop-portal: one
# RemoteDesktop session with a monitor stream selected on it. The first
# time, someone at the computer allows it; the portal's restore token,
# kept in the file named by argv[1], lets later sessions start without
# asking. Frames come off the PipeWire stream through GStreamer, as JPEGs
# when the desktop has jpegenc and videoscale (gst-plugins-good and -base),
# raw BGRx/RGBx otherwise for screen-portal.ts to encode; only pipewiresrc
# is required.
#
# Lines of JSON both ways, each "frame" line followed by its size in bytes.
#   in : {"cmd":"config","max_width":W,"quality":Q}
#        {"cmd":"shot"}                            answered by "frame" or "same"
#        {"cmd":"motion","x":fx,"y":fy}           0..1 of the stream
#        {"cmd":"button","button":evdev,"state":0|1}
#        {"cmd":"axis","dx":px,"dy":px}
#        {"cmd":"keysym","keysym":N,"state":0|1}
#   out: {"type":"status","state":"asking","restoring":bool}   Start is up
#        {"type":"status","state":"ready","width":W,"height":H,"x":X|null,"y":Y|null,"spans":bool}
#            x/y: where the stream sits on the desktop, when the portal says;
#            spans: it covers several monitors (KDE's "Full Workspace"), so
#            frames come raw for screen-portal.ts to cut one monitor out of
#        {"type":"frame","format":"jpeg"|"BGRx"|...,"width":W,"height":H,"stride":S,"size":N}
#        {"type":"same"}                           no new picture since the last shot
#        {"type":"error","message":...}           the helper exits after it

import json
import os
import random
import sys

# The protocol gets its own copy of stdout; fd 1 itself goes to stderr.
# GLib, GStreamer and PipeWire write some log lines to stdout, and one
# landing inside a frame's bytes threw the reader off for good: the phone
# sat on a spinner with no error (KDE Plasma).
out = os.fdopen(os.dup(1), "wb")
os.dup2(2, 1)

import gi  # noqa: E402

gi.require_version("Gst", "1.0")
from gi.repository import Gio, GLib, Gst  # noqa: E402

PORTAL = "org.freedesktop.portal.Desktop"
PATH = "/org/freedesktop/portal/desktop"
RD = "org.freedesktop.portal.RemoteDesktop"
SC = "org.freedesktop.portal.ScreenCast"
RAW_FORMATS = "{BGRx,BGRA,RGBx,RGBA}"

token_file = sys.argv[1] if len(sys.argv) > 1 else ""
app_id = sys.argv[2] if len(sys.argv) > 2 else ""
# The monitors in the desktop's logical layout, [{x,y,width,height}], as
# screen-portal.ts knows them.
try:
    monitors = json.loads(sys.argv[3]) if len(sys.argv) > 3 and sys.argv[3] else []
except ValueError:
    monitors = []
loop = GLib.MainLoop()
bus = Gio.bus_get_sync(Gio.BusType.SESSION, None)
sender = bus.get_unique_name()[1:].replace(".", "_")
session = None
stream = None
stream_size = None
stream_pos = None
spans = False
pipeline = None
scaling = False
latest = None  # (header, bytes)
latest_seq = 0
sent_seq = 0


def emit(msg, payload=b""):
    try:
        out.write(json.dumps(msg).encode() + b"\n" + payload)
        out.flush()
    except BrokenPipeError:
        loop.quit()


def die(message):
    emit({"type": "error", "message": message})
    loop.quit()


def prop(iface, name):
    try:
        v = bus.call_sync(PORTAL, PATH, "org.freedesktop.DBus.Properties", "Get",
                          GLib.Variant("(ss)", (iface, name)), GLib.VariantType("(v)"),
                          Gio.DBusCallFlags.NONE, -1, None)
        return v.unpack()[0]
    except GLib.Error:
        return None


def request(iface, method, args, options, then):
    """Calls a portal method that answers with a Request's Response signal."""
    token = "alma%d" % random.randrange(1 << 30)
    options["handle_token"] = GLib.Variant("s", token)
    handle = "%s/request/%s/%s" % (PATH, sender, token)
    sub = None

    def on_response(_conn, _sender, _path, _iface, _signal, params):
        bus.signal_unsubscribe(sub)
        code, results = params.unpack()
        if code == 1:
            die("Screen sharing was declined on the computer")
        elif code != 0:
            die("The desktop refused screen sharing (%s %d)" % (method, code))
        else:
            then(results)

    sub = bus.signal_subscribe(PORTAL, "org.freedesktop.portal.Request", "Response", handle,
                               None, Gio.DBusSignalFlags.NO_MATCH_RULE, on_response)
    sig = "(" + "".join(a[0] for a in args) + "a{sv})"
    try:
        bus.call_sync(PORTAL, PATH, iface, method,
                      GLib.Variant(sig, tuple(a[1] for a in args) + (options,)),
                      None, Gio.DBusCallFlags.NONE, -1, None)
    except GLib.Error as e:
        bus.signal_unsubscribe(sub)
        die("The desktop has no screen sharing portal: %s" % e.message)


def read_token():
    try:
        with open(token_file) as f:
            return f.read().strip()
    except OSError:
        return ""


def write_token(token):
    if not token_file or not token:
        return
    try:
        with open(token_file, "w") as f:
            f.write(token)
        os.chmod(token_file, 0o600)
    except OSError:
        pass


def register():
    """Names the app to the portal, or KDE's notice says an unknown app took
    control. Only before any other portal call, and only on portals new
    enough to have the registry (1.19+); an app the portal already knows
    (Flatpak, a launcher's systemd scope) is refused, and keeps its name."""
    if not app_id:
        return
    try:
        bus.call_sync(PORTAL, PATH, "org.freedesktop.host.portal.Registry", "Register",
                      GLib.Variant("(sa{sv})", (app_id, {})), None, Gio.DBusCallFlags.NONE, 2000, None)
    except GLib.Error:
        pass


def start():
    register()
    if prop(RD, "version") is None:
        die("This desktop has no remote desktop portal (xdg-desktop-portal-gnome or -kde)")
        return
    request(RD, "CreateSession", [], {"session_handle_token": GLib.Variant("s", "almasession")}, created)


def created(results):
    global session
    session = results["session_handle"]
    opts = {"types": GLib.Variant("u", 3)}  # keyboard | pointer
    if (prop(RD, "version") or 1) >= 2:
        opts["persist_mode"] = GLib.Variant("u", 2)  # until revoked
        token = read_token()
        if token:
            opts["restore_token"] = GLib.Variant("s", token)
    request(RD, "SelectDevices", [("o", session)], opts, devices_selected)


def devices_selected(_results):
    cursor_modes = prop(SC, "AvailableCursorModes") or 0
    opts = {"types": GLib.Variant("u", 1), "multiple": GLib.Variant("b", False)}
    if cursor_modes & 2:
        opts["cursor_mode"] = GLib.Variant("u", 2)  # drawn into the picture
    request(SC, "SelectSources", [("o", session)], opts, sources_selected)


def sources_selected(_results):
    # With a restore token the portal starts without a dialog.
    restoring = bool(read_token()) and (prop(RD, "version") or 1) >= 2
    emit({"type": "status", "state": "asking", "restoring": restoring})
    request(RD, "Start", [("o", session), ("s", "")], {}, started)


def spanned(pos, size):
    """Whether a stream at pos (None: unsaid) of size covers several monitors.
    Mirrors streamMonitors in screen-portal.ts."""
    if not size or not monitors:
        return False
    if pos is None:
        # KDE's workspace stream has no position: it is the whole layout.
        x0 = min(m["x"] for m in monitors)
        y0 = min(m["y"] for m in monitors)
        uw = max(m["x"] + m["width"] for m in monitors) - x0
        uh = max(m["y"] + m["height"] for m in monitors) - y0
        if abs(size[0] - uw) > uw * 0.02 or abs(size[1] - uh) > uh * 0.02:
            return False
        pos = (x0, y0)
    n = 0
    for m in monitors:
        ix = min(pos[0] + size[0], m["x"] + m["width"]) - max(pos[0], m["x"])
        iy = min(pos[1] + size[1], m["y"] + m["height"]) - max(pos[1], m["y"])
        if ix > 0 and iy > 0 and ix * iy * 2 > m["width"] * m["height"]:
            n += 1
    return n >= 2


def started(results):
    global stream, stream_size, stream_pos, spans
    write_token(results.get("restore_token", ""))
    streams = results.get("streams") or []
    if not streams:
        die("The desktop shared no screen")
        return
    stream, props = streams[0]
    stream_size = props.get("size")
    stream_pos = props.get("position")
    spans = spanned(stream_pos, stream_size)
    try:
        ret, fds = bus.call_with_unix_fd_list_sync(
            PORTAL, PATH, SC, "OpenPipeWireRemote",
            GLib.Variant("(oa{sv})", (session, {})), GLib.VariantType("(h)"),
            Gio.DBusCallFlags.NONE, -1, None, None)
    except GLib.Error as e:
        die("Could not open the screen stream: %s" % e.message)
        return
    fd = fds.get(ret.unpack()[0])
    play(fd)


def play(fd, max_width=1280, quality=55):
    global pipeline, scaling
    Gst.init(None)
    if Gst.ElementFactory.find("pipewiresrc") is None:
        die("Install the GStreamer PipeWire plugin to stream this screen (e.g. gstreamer1.0-pipewire or gst-plugin-pipewire)")
        return
    has = lambda name: Gst.ElementFactory.find(name) is not None  # noqa: E731
    scaling = has("videoconvert") and has("videoscale")
    # KWin's stream carries no pixel-aspect-ratio, GStreamer fixates the open
    # range to 1/2147483647 and videoscale overflows sizing the output: no
    # caps, no frames. Screens have square pixels, so say so at the source.
    desc = ("pipewiresrc fd=%d path=%d always-copy=true ! "
            "capsfilter caps=video/x-raw,pixel-aspect-ratio=1/1 ! " % (fd, stream))
    if scaling:
        desc += ("videoconvert ! videoscale ! "
                 "capsfilter name=size caps=video/x-raw,format=BGRx,width=%d,pixel-aspect-ratio=1/1 ! " % max_width)
        if has("jpegenc") and not spans:
            desc += "jpegenc name=enc quality=%d ! " % quality
    else:
        desc += "capsfilter caps=video/x-raw,format=%s ! " % RAW_FORMATS
    desc += "appsink name=sink emit-signals=true max-buffers=1 drop=true sync=false"
    try:
        pipeline = Gst.parse_launch(desc)
    except GLib.Error as e:
        die("Could not stream the screen: %s" % e.message)
        return
    pipeline.get_by_name("sink").connect("new-sample", on_sample)
    gbus = pipeline.get_bus()
    gbus.add_signal_watch()
    gbus.connect("message::error", on_error)
    pipeline.set_state(Gst.State.PLAYING)
    w, h = stream_size if stream_size else (0, 0)
    x, y = stream_pos if stream_pos else (None, None)
    emit({"type": "status", "state": "ready", "width": w, "height": h, "x": x, "y": y, "spans": spans})


def on_error(_bus, message):
    err = message.parse_error()[0].message
    if not scaling and "negotiat" in err:
        err += "; install the GStreamer base plugins (gstreamer1.0-plugins-base or gst-plugins-base)"
    die("Screen stream failed: %s" % err)


def on_sample(sink):
    sample = sink.emit("pull-sample")
    s = sample.get_caps().get_structure(0)
    buf = sample.get_buffer()
    ok, info = buf.map(Gst.MapFlags.READ)
    if not ok:
        return Gst.FlowReturn.OK
    data = bytes(info.data)
    buf.unmap(info)
    w, h = s.get_value("width"), s.get_value("height")
    fmt = "jpeg" if s.get_name() == "image/jpeg" else s.get_value("format")
    stride = len(data) // h if h and fmt != "jpeg" else 0
    header = {"type": "frame", "format": fmt, "width": w, "height": h, "stride": stride, "size": len(data)}
    GLib.idle_add(keep, header, data)
    return Gst.FlowReturn.OK


def keep(header, data):
    global latest, latest_seq
    latest = (header, data)
    latest_seq += 1
    return False


def shot():
    global sent_seq
    if latest is None or latest_seq == sent_seq:
        emit({"type": "same"})
    else:
        sent_seq = latest_seq
        emit(*latest)


def notify(method, sig, *args):
    if session is None or stream is None:
        return
    try:
        bus.call(PORTAL, PATH, RD, method, GLib.Variant(sig, (session, {}) + args),
                 None, Gio.DBusCallFlags.NONE, -1, None, None)
    except GLib.Error:
        pass


def configure(max_width, quality):
    if pipeline is None or not scaling:
        return
    size = pipeline.get_by_name("size")
    size.set_property("caps", Gst.Caps.from_string("video/x-raw,format=BGRx,width=%d,pixel-aspect-ratio=1/1" % max_width))
    enc = pipeline.get_by_name("enc")
    if enc is not None:
        enc.set_property("quality", quality)


def on_line(line):
    try:
        msg = json.loads(line)
    except ValueError:
        return
    cmd = msg.get("cmd")
    if cmd == "motion":
        w, h = stream_size if stream_size else (1, 1)
        x = min(max(float(msg.get("x", 0)), 0), 1) * w
        y = min(max(float(msg.get("y", 0)), 0), 1) * h
        notify("NotifyPointerMotionAbsolute", "(oa{sv}udd)", stream, x, y)
    elif cmd == "button":
        notify("NotifyPointerButton", "(oa{sv}iu)", int(msg["button"]), int(msg["state"]))
    elif cmd == "axis":
        notify("NotifyPointerAxis", "(oa{sv}dd)", float(msg.get("dx", 0)), float(msg.get("dy", 0)))
    elif cmd == "keysym":
        notify("NotifyKeyboardKeysym", "(oa{sv}iu)", int(msg["keysym"]), int(msg["state"]))
    elif cmd == "shot":
        shot()
    elif cmd == "config":
        configure(int(msg.get("max_width", 1280)), int(msg.get("quality", 55)))


pending = b""


def on_stdin(fd, condition):
    global pending
    if condition & (GLib.IO_HUP | GLib.IO_ERR):
        loop.quit()
        return False
    chunk = os.read(fd, 65536)
    if not chunk:
        loop.quit()
        return False
    pending += chunk
    *lines, pending = pending.split(b"\n")
    for line in lines:
        if line.strip():
            on_line(line.decode("utf-8", "replace"))
    return True


GLib.io_add_watch(sys.stdin.fileno(), GLib.PRIORITY_DEFAULT, GLib.IO_IN | GLib.IO_HUP | GLib.IO_ERR, on_stdin)
GLib.idle_add(start)
try:
    loop.run()
finally:
    if pipeline is not None:
        pipeline.set_state(Gst.State.NULL)
    if session is not None:
        try:
            bus.call_sync(PORTAL, session, "org.freedesktop.portal.Session", "Close", None, None,
                          Gio.DBusCallFlags.NONE, 1000, None)
        except GLib.Error:
            pass
