#!/usr/bin/env python3
# A drag source of another application, for e2e_z3_drop_linux_test.go:
# a GTK 3 window at (x, y) whose drag offers, by mode,
#   save     XdndDirectSave0: writes the file where the target asks, says S
#   archive  XdndDirectSave0: extracts two entries into that folder, says S
#   fallback XdndDirectSave0 + application/octet-stream: says F (Chrome)
#   link     text/uri-list of an http URL (a browser's link)
#   linkxds  an http text/uri-list + fallback (Chrome's image)
#   file     text/uri-list of a file
# usage: z3_xds_source.py mode x y [file]
import ctypes
import sys
from urllib.parse import unquote, urlparse

import gi

gi.require_version("Gtk", "3.0")
gi.require_version("Gdk", "3.0")
from gi.repository import Gdk, Gtk  # noqa: E402

mode, X, Y = sys.argv[1], int(sys.argv[2]), int(sys.argv[3])
FILE = sys.argv[4] if len(sys.argv) > 4 else ""
NAME = "shot.png"
DATA = b"z3-xds-data"

gdk = ctypes.CDLL("libgdk-3.so.0")
gdk.gdk_atom_intern.restype = ctypes.c_void_p
gdk.gdk_atom_intern.argtypes = [ctypes.c_char_p, ctypes.c_int]
gdk.gdk_property_change.argtypes = [ctypes.c_void_p, ctypes.c_void_p, ctypes.c_void_p, ctypes.c_int, ctypes.c_int, ctypes.c_char_p, ctypes.c_int]
gdk.gdk_property_get.restype = ctypes.c_int
gdk.gdk_property_get.argtypes = [ctypes.c_void_p, ctypes.c_void_p, ctypes.c_void_p, ctypes.c_ulong, ctypes.c_ulong, ctypes.c_int,
                                 ctypes.POINTER(ctypes.c_void_p), ctypes.POINTER(ctypes.c_int), ctypes.POINTER(ctypes.c_int), ctypes.POINTER(ctypes.c_void_p)]
ctypes.pythonapi.PyCapsule_GetPointer.restype = ctypes.c_void_p
ctypes.pythonapi.PyCapsule_GetPointer.argtypes = [ctypes.py_object, ctypes.c_char_p]


def ptr(obj):
    return ctypes.pythonapi.PyCapsule_GetPointer(obj.__gpointer__, None)


def atom(name):
    return gdk.gdk_atom_intern(name.encode(), 0)


XDS = "XdndDirectSave0"
targets = {
    "save": [XDS],
    "archive": [XDS],
    "fallback": [XDS, "application/octet-stream"],
    "link": ["text/uri-list"],
    "linkxds": ["text/uri-list", XDS, "application/octet-stream"],
    "file": ["text/uri-list"],
}[mode]

win = Gtk.Window(title="z3-source")
win.set_default_size(200, 200)
win.move(X, Y)
box = Gtk.EventBox()
box.add(Gtk.Label(label=mode))
win.add(box)
box.drag_source_set(Gdk.ModifierType.BUTTON1_MASK, [Gtk.TargetEntry.new(t, 0, i) for i, t in enumerate(targets)], Gdk.DragAction.COPY)


def begin(widget, context):
    if XDS in targets:
        name = NAME.encode()
        gdk.gdk_property_change(ptr(context.get_source_window()), atom(XDS), atom("text/plain"), 8, 0, name, len(name))
    print("begin", flush=True)


def target_uri(context):
    typ, fmt, n, data = ctypes.c_void_p(), ctypes.c_int(), ctypes.c_int(), ctypes.c_void_p()
    if not gdk.gdk_property_get(ptr(context.get_source_window()), atom(XDS), None, 0, 4096, 0,
                                ctypes.byref(typ), ctypes.byref(fmt), ctypes.byref(n), ctypes.byref(data)) or not data:
        return ""
    return ctypes.string_at(data, n.value).decode()


def get(widget, context, sel, info, time):
    t = targets[info]
    print("get", t, flush=True)
    if t == XDS:
        uri = target_uri(context)
        print("uri", uri, flush=True)
        if mode in ("fallback", "linkxds"):
            sel.set(sel.get_target(), 8, b"F")
            return
        path = unquote(urlparse(uri).path)
        try:
            if mode == "archive":
                import os
                d = os.path.dirname(path)
                for n in ("a.txt", "b.txt"):
                    with open(os.path.join(d, n), "wb") as f:
                        f.write(DATA)
            else:
                with open(path, "wb") as f:
                    f.write(DATA)
            sel.set(sel.get_target(), 8, b"S")
        except OSError as e:
            print("error", e, flush=True)
            sel.set(sel.get_target(), 8, b"E")
    elif t == "application/octet-stream":
        sel.set(sel.get_target(), 8, DATA)
    elif t == "text/uri-list":
        uri = "https://example.com/page" if mode != "file" else "file://" + FILE
        sel.set(sel.get_target(), 8, (uri + "\r\n").encode())


box.connect("drag-begin", begin)
box.connect("drag-data-get", get)
box.connect("drag-end", lambda *a: print("end", flush=True))
win.connect("map-event", lambda *a: print("ready", flush=True))
win.connect("destroy", Gtk.main_quit)
win.show_all()
Gtk.main()
