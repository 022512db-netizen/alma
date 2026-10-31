# The screen and input of a GNOME or KDE Wayland desktop, for screen-linux.ts.
#
# Those desktops hand them out only through xdg-desktop-portal: one
# RemoteDesktop session with a monitor stream selected on it. The first
# time, someone at the computer allows it; the portal's restore token,
# kept in the file named by argv[1], lets later sessions start without
# asking. Frames come off the PipeWire stream through GStreamer as JPEGs.
#
# Lines of JSON both ways.
#   in : {"cmd":"config","max_width":W,"quality":Q}
#        {"cmd":"motion","x":fx,"y":fy}           0..1 of the stream
#        {"cmd":"button","button":evdev,"state":0|1}
#        {"cmd":"axis","dx":px,"dy":px}
#        {"cmd":"keysym","keysym":N,"state":0|1}
#   out: {"type":"status","state":"asking","restoring":bool}   Start is up
#        {"type":"status","state":"ready","width":W,"height":H}
#        {"type":"frame","data":base64,"width":W,"height":H}
#        {"type":"error","message":...}           the helper exits after it

import base64
import json
import os
import random
import sys
import time

import gi

gi.require_version("Gst", "1.0")
from gi.repository import Gio, GLib, Gst  # noqa: E402

PORTAL = "org.freedesktop.portal.Desktop"
PATH = "/org/freedesktop/portal/desktop"
RD = "org.freedesktop.portal.RemoteDesktop"
SC = "org.freedesktop.portal.ScreenCast"
FPS = 8

token_file = sys.argv[1] if len(sys.argv) > 1 else ""
loop = GLib.MainLoop()
bus = Gio.bus_get_sync(Gio.BusType.SESSION, None)
sender = bus.get_unique_name()[1:].replace(".", "_")
session = None
stream = None
stream_size = None
pipeline = None
last_frame = 0.0
held = None


def emit(msg):
    try:
        sys.stdout.write(json.dumps(msg) + "\n")
        sys.stdout.flush()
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


def start():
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


def started(results):
    global stream, stream_size
    write_token(results.get("restore_token", ""))
    streams = results.get("streams") or []
    if not streams:
        die("The desktop shared no screen")
        return
    stream, props = streams[0]
    stream_size = props.get("size")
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
    global pipeline
    Gst.init(None)
    if Gst.ElementFactory.find("pipewiresrc") is None:
        die("Install the GStreamer PipeWire plugin to stream this screen (e.g. gstreamer1.0-pipewire or pipewire-gstreamer)")
        return
    desc = ("pipewiresrc fd=%d path=%d always-copy=true do-timestamp=true ! videoconvert ! videoscale ! "
            "capsfilter name=size caps=video/x-raw,width=%d,pixel-aspect-ratio=1/1 ! "
            "jpegenc name=enc quality=%d ! appsink name=sink emit-signals=true max-buffers=1 drop=true sync=false"
            % (fd, stream, max_width, quality))
    try:
        pipeline = Gst.parse_launch(desc)
    except GLib.Error as e:
        die("Could not stream the screen: %s" % e.message)
        return
    pipeline.get_by_name("sink").connect("new-sample", on_sample)
    gbus = pipeline.get_bus()
    gbus.add_signal_watch()
    gbus.connect("message::error", lambda _b, m: die("Screen stream failed: %s" % m.parse_error()[0].message))
    pipeline.set_state(Gst.State.PLAYING)
    w, h = stream_size if stream_size else (0, 0)
    emit({"type": "status", "state": "ready", "width": w, "height": h})


def on_sample(sink):
    # Rate-limited here: videorate asserts on PipeWire buffers, which carry no duration.
    # A still screen sends nothing more, so a frame held back goes out when its turn comes.
    sample = sink.emit("pull-sample")
    s = sample.get_caps().get_structure(0)
    buf = sample.get_buffer()
    ok, info = buf.map(Gst.MapFlags.READ)
    if not ok:
        return Gst.FlowReturn.OK
    frame = {"type": "frame", "data": base64.b64encode(bytes(info.data)).decode(),
             "width": s.get_value("width"), "height": s.get_value("height")}
    buf.unmap(info)
    GLib.idle_add(offer, frame)
    return Gst.FlowReturn.OK


def offer(frame):
    global held, last_frame
    wait = last_frame + 1 / FPS - time.monotonic()
    if wait <= 0:
        last_frame = time.monotonic()
        emit(frame)
    else:
        if held is None:
            GLib.timeout_add(int(wait * 1000) + 1, flush)
        held = frame
    return False


def flush():
    global held
    frame, held = held, None
    if frame is not None:
        offer(frame)
    return False


def notify(method, sig, *args):
    if session is None or stream is None:
        return
    try:
        bus.call(PORTAL, PATH, RD, method, GLib.Variant(sig, (session, {}) + args),
                 None, Gio.DBusCallFlags.NONE, -1, None, None)
    except GLib.Error:
        pass


def configure(max_width, quality):
    if pipeline is None:
        return
    size = pipeline.get_by_name("size")
    size.set_property("caps", Gst.Caps.from_string("video/x-raw,width=%d,pixel-aspect-ratio=1/1" % max_width))
    pipeline.get_by_name("enc").set_property("quality", quality)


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
