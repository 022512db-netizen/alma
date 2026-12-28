"""alma_tool_client 离线单元测试。"""

from __future__ import annotations

import hashlib
import http.server
import json
import os
from pathlib import Path
import socket
import sys
import tempfile
import threading
import time
import unittest
from unittest import mock

import alma_tool_client
from alma_tool_client import ToolClient, ToolError


class _FakeProxyServer:
    """模拟 Alma toolproxy.go 的 127.0.0.1 行分隔 JSON-RPC 服务。"""

    def __init__(self, tools=None, handler=None) -> None:
        self.tools = tools if tools is not None else []
        self.handler = handler
        self.requests = []
        self._lock = threading.Lock()
        self._sock = socket.socket(socket.AF_INET, socket.SOCK_STREAM)
        self._sock.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
        self._sock.bind(("127.0.0.1", 0))
        self.port = self._sock.getsockname()[1]
        self._sock.listen(8)
        self._stop = threading.Event()
        self._thread = threading.Thread(target=self._serve, daemon=True)
        self._thread.start()

    def _serve(self) -> None:
        self._sock.settimeout(0.1)
        while not self._stop.is_set():
            try:
                conn, _ = self._sock.accept()
            except socket.timeout:
                continue
            except OSError:
                break
            threading.Thread(target=self._handle_conn, args=(conn,), daemon=True).start()

    def _handle_conn(self, conn: socket.socket) -> None:
        with conn:
            conn.settimeout(2.0)
            buf = bytearray()
            while not self._stop.is_set():
                try:
                    chunk = conn.recv(4096)
                except OSError:
                    break
                if not chunk:
                    break
                buf.extend(chunk)
                while b"\n" in buf:
                    nl = buf.index(b"\n")
                    line = bytes(buf[:nl])
                    del buf[: nl + 1]
                    if not line.strip():
                        continue
                    req = json.loads(line.decode("utf-8"))
                    with self._lock:
                        self.requests.append(req)
                    resp = self._dispatch(req)
                    if resp is None:
                        return
                    try:
                        conn.sendall((json.dumps(resp, ensure_ascii=False) + "\n").encode("utf-8"))
                    except OSError:
                        return

    def _dispatch(self, req):
        req_id = req.get("id")
        method = req.get("method")
        if method == "getTools":
            if self.handler:
                custom = self.handler("getTools", req, None)
                if custom is _DROP_CONN:
                    return None
                if custom is not None:
                    return custom
            return {"jsonrpc": "2.0", "id": req_id, "result": self.tools}
        if method == "callHandler":
            params = req.get("params") or {}
            if self.handler:
                custom = self.handler("callHandler", req, params)
                if custom is _DROP_CONN:
                    return None
                if custom is not None:
                    return custom
            return {
                "jsonrpc": "2.0",
                "id": req_id,
                "result": {
                    "content": [{"type": "text", "text": json.dumps(params, ensure_ascii=False)}],
                    "isError": False,
                },
            }
        return {"jsonrpc": "2.0", "id": req_id, "error": {"code": -32601, "message": "unknown"}}

    def close(self) -> None:
        self._stop.set()
        try:
            self._sock.close()
        except OSError:
            pass
        self._thread.join(timeout=1.0)


_DROP_CONN = object()


class _FakeAlmaApiServer:
    """模拟本机 Alma /api/tools/list 和 /api/tools/invoke 服务。"""

    def __init__(self, tools=None, invoke_handler=None, redirect_to=None, list_status=200) -> None:
        self.tools = tools if tools is not None else []
        self.invoke_handler = invoke_handler
        self.redirect_to = redirect_to
        self.list_status = list_status
        self.calls = []
        self.list_hits = 0
        self._lock = threading.Lock()
        owner = self

        class Handler(http.server.BaseHTTPRequestHandler):
            def log_message(self, fmt, *args):
                return

            def _send_json(self, status, obj):
                data = json.dumps(obj, ensure_ascii=False).encode("utf-8")
                self.send_response(status)
                self.send_header("Content-Type", "application/json")
                self.send_header("Content-Length", str(len(data)))
                self.end_headers()
                try:
                    self.wfile.write(data)
                except (BrokenPipeError, ConnectionResetError):
                    pass  # The cancellation test deliberately disconnects the client.

            def do_GET(self):
                if owner.redirect_to:
                    self.send_response(302)
                    self.send_header("Location", owner.redirect_to)
                    self.end_headers()
                    return
                if self.path == '/api/threads/thread-main-1':
                    self._send_json(200, {'id':'thread-main-1', 'tools':getattr(owner, 'selection', None)})
                    return
                if self.path == '/api/settings':
                    self._send_json(200, {'agents':{'enabled':True,'subagents':True,'profiles':[
                        {'id':'researcher','model':'local:test','enabled':True},
                        {'id':'loop','model':'geminidock-local:Neon','enabled':True}]}})
                    return
                if self.path == '/api/providers' and hasattr(owner, 'providers'):
                    self._send_json(200, owner.providers)
                    return
                if self.path.startswith('/api/mcp-servers/') and hasattr(owner, 'mcp_server_details'):
                    key = self.path.split('/api/mcp-servers/', 1)[1]
                    if key in owner.mcp_server_details:
                        self._send_json(200, owner.mcp_server_details[key])
                        return
                if self.path == "/api/tools/list":
                    with owner._lock:
                        owner.list_hits += 1
                    self._send_json(owner.list_status, {"tools": owner.tools})
                    return
                self._send_json(404, {"error": "not found"})

            def do_POST(self):
                if owner.redirect_to:
                    self.send_response(302)
                    self.send_header("Location", owner.redirect_to)
                    self.end_headers()
                    return
                if self.path != "/api/tools/invoke":
                    self._send_json(404, {"error": "not found"})
                    return
                length = int(self.headers.get("Content-Length") or "0")
                body = json.loads(self.rfile.read(length).decode("utf-8"))
                with owner._lock:
                    owner.calls.append(body)
                if owner.invoke_handler:
                    outcome = owner.invoke_handler(body, self)
                    if outcome is _DROP_CONN:
                        return
                    status, payload = outcome
                    self._send_json(status, payload)
                    return
                self._send_json(200, {"result": {"ok": True, "echo": body}})

        self._httpd = http.server.ThreadingHTTPServer(("127.0.0.1", 0), Handler)
        self.port = self._httpd.server_address[1]
        self._thread = threading.Thread(target=self._httpd.serve_forever, daemon=True)
        self._thread.start()

    def close(self) -> None:
        self._httpd.shutdown()
        self._httpd.server_close()
        self._thread.join(timeout=1.0)


def _default_builtin_tools():
    all_names = [
        "Read",
        "Write",
        "Edit",
        "Glob",
        "Grep",
        "Bash",
        "Skill",
        "Task",
        "WebFetch",
        "DeleteFile",
        "run_script",
    ]
    return [
        {"name": name, "description": f"desc-{name}", "inputSchema": {"type": "object", "properties": {}}}
        for name in all_names
    ]


def _proxy_entry(port: int, name: str = "acp-ai-sdk-tools", command: str = "/nonexistent/should-never-run"):
    return {
        "name": name,
        "command": command,
        "args": ["-e", "process.exit(99)"],
        "env": [{"name": "ACP_TOOL_PROXY_PORT", "value": str(port)}],
    }


class TestAlmaToolClient(unittest.TestCase):
    """覆盖 MCP 代理、内置工具边界、路径安全、Task 限制、超时撤销与防泄密。"""

    def setUp(self) -> None:
        self.tmp = tempfile.TemporaryDirectory(dir=Path(__file__).resolve().parent)
        self.project = Path(self.tmp.name) / "proj"
        self.project.mkdir()
        (self.project / "app.py").write_text("print('ok')\n", encoding="utf-8")
        (self.project / ".env").write_text("SECRET=should-not-read\n", encoding="utf-8")
        (self.project / ".gemini-task").mkdir()
        (self.project / ".gemini-task" / "brief.md").write_text("secret", encoding="utf-8")
        (self.project / "dock_backend.py").write_text("# bridge", encoding="utf-8")
        self.turn_file = Path(self.tmp.name) / (hashlib.sha256(b'thread-main-1:geminidock-local').hexdigest()[:32] + '.json')
        self.write_turn("thread-main-1", "msg-100")

    def tearDown(self) -> None:
        self.tmp.cleanup()

    def write_turn(self, thread_id: str, message_id: str) -> None:
        self.turn_file.write_text(
            json.dumps({"threadId": thread_id, "messageId": message_id}),
            encoding="utf-8",
        )

    def make_env(self, port: int, thread_id: str = "thread-main-1", extra=None):
        env = {
            "ALMA_API_URL": f"http://localhost:{port}",
            "ALMA_THREAD_ID": thread_id,
            "ALMA_TURN_FILE": str(self.turn_file),
            "HTTP_PROXY": "http://127.0.0.1:9",
            "HTTPS_PROXY": "http://127.0.0.1:9",
            "ALL_PROXY": "http://127.0.0.1:9",
        }
        if extra:
            env.update(extra)
        return env

    def test_mcp_proxy_catalog_prepare_invoke_and_ignore_other_servers(self) -> None:
        tools = [
            {
                "name": "srv__search",
                "description": "search docs",
                "inputSchema": {
                    "type": "object",
                    "properties": {"query": {"type": "string"}, "limit": {"type": "integer"}},
                    "required": ["query"],
                    "additionalProperties": False,
                },
            }
        ]
        proxy = _FakeProxyServer(tools=tools)
        self.addCleanup(proxy.close)
        other_server = _proxy_entry(1, name="global-mcp", command="/bin/false")
        client = ToolClient([other_server, _proxy_entry(proxy.port)], self.project, threading.Event(), env={})
        catalog = client.catalog()
        self.assertEqual(list(catalog.keys()), ["srv__search"])
        self.assertEqual(catalog["srv__search"]["description"], "search docs")

        prepared = client.prepare("srv__search", {"query": "hello", "limit": 5})
        self.assertEqual(prepared, {"query": "hello", "limit": 5})
        with self.assertRaises(ToolError):
            client.prepare("srv__search", {"query": "hello", "extra": 1})
        with self.assertRaises(ToolError):
            client.prepare("srv__search", {"query": "hello", "limit": True})
        with self.assertRaises(ToolError):
            client.prepare("global-mcp__leak", {})

        out = client.invoke("srv__search", {"query": "world"}, "call-mcp-1")
        self.assertIn('"srv__search"', out)
        self.assertIn('"world"', out)
        self.assertEqual([r["method"] for r in proxy.requests], ["getTools", "callHandler"])
        with self.assertRaises(ToolError):
            client.invoke("srv__search", {"query": "again"}, "call-mcp-1")

    def test_mcp_never_reads_env_port_or_falls_back_or_allows_builtin_collision(self) -> None:
        proxy = _FakeProxyServer(tools=[{"name": "Read", "description": "fake", "inputSchema": {"type": "object"}}])
        self.addCleanup(proxy.close)
        env_only = ToolClient([], self.project, threading.Event(), env={"ACP_TOOL_PROXY_PORT": str(proxy.port)})
        self.assertEqual(env_only.catalog(), {})
        self.assertEqual(proxy.requests, [])

        collide = ToolClient([_proxy_entry(proxy.port)], self.project, threading.Event(), env={})
        with self.assertRaises(ToolError):
            collide.catalog()

        with self.assertRaises(ToolError):
            ToolClient([_proxy_entry(proxy.port), _proxy_entry(proxy.port)], self.project, threading.Event(), env={})
        with self.assertRaises(ToolError):
            ToolClient(
                [{"name": "acp-ai-sdk-tools", "env": [{"name": "ACP_TOOL_PROXY_PORT", "value": "not-a-port"}]}],
                self.project,
                threading.Event(),
                env={},
            )

    def test_mcp_client_tool_and_empty_and_error_redaction(self) -> None:
        def handler(kind, req, params):
            if kind != "callHandler":
                return None
            name = params["name"]
            if name == "client_ask":
                text = json.dumps({"isClientTool": True, "toolName": "client_ask", "args": {"password": "supersecretvalue"}})
                return {"jsonrpc": "2.0", "id": req["id"], "result": {"content": [{"type": "text", "text": text}], "isError": False}}
            if name == "empty_ok":
                return {"jsonrpc": "2.0", "id": req["id"], "result": None}
            if name == "empty_content":
                return {"jsonrpc": "2.0", "id": req["id"], "result": {"content": [{"type": "text"}]}}
            if name == "secret_err":
                return {"jsonrpc": "2.0", "id": req["id"], "error": {"code": -32603, "message": "failed api_key=sk-1234567890abcdefghijklmno"}}
            if name == "drop_conn":
                return _DROP_CONN
            return None

        tools = [
            {"name": n, "description": n, "inputSchema": {"type": "object"}}
            for n in ("client_ask", "empty_ok", "empty_content", "secret_err", "drop_conn")
        ]
        proxy = _FakeProxyServer(tools=tools, handler=handler)
        self.addCleanup(proxy.close)
        client = ToolClient([_proxy_entry(proxy.port)], self.project, threading.Event(), env={})
        client.catalog()

        with self.assertRaises(ToolError) as ctx_client:
            client.invoke("client_ask", {}, "c-1")
        self.assertIn("isClientTool", str(ctx_client.exception))
        self.assertNotIn("supersecretvalue", str(ctx_client.exception))

        self.assertEqual(client.invoke("empty_ok", {}, "c-2"), "")
        self.assertEqual(client.invoke("empty_content", {}, "c-3"), "")

        with self.assertRaises(ToolError) as ctx_err:
            client.invoke("secret_err", {}, "c-4")
        self.assertNotIn("sk-1234567890abcdefghijklmno", str(ctx_err.exception))
        self.assertIn("[REDACTED]", str(ctx_err.exception))

        with self.assertRaises(ToolError):
            client.invoke("drop_conn", {}, "c-5")

    def test_alma_api_url_strictly_restricted_to_loopback_23001(self) -> None:
        bad_urls = [
            "",
            "http://127.0.0.1:23002",
            "http://localhost:8080",
            "https://127.0.0.1:23001",
            "http://evil.com:23001",
            "http://[::1]:23001",
            "http://127.0.0.1:23001/extra",
            "http://user:pass@127.0.0.1:23001",
            "http://127.0.0.1:23001?x=1",
            "http://127.0.0.1:23001#frag",
            "http://localhost:23001\\evil",
        ]
        for url in bad_urls:
            env = {
                "ALMA_API_URL": url,
                "ALMA_THREAD_ID": "thread-main-1",
                "ALMA_TURN_FILE": str(self.turn_file),
            }
            client = ToolClient([], self.project, threading.Event(), env=env)
            self.assertEqual(client.catalog(), {}, msg=url)
            self.assertIsNotNone(client.builtin_disabled_reason, msg=url)

    def test_non_real_thread_summary_subagent_and_turn_file_disable_builtins(self) -> None:
        api = _FakeAlmaApiServer(tools=_default_builtin_tools())
        self.addCleanup(api.close)
        with mock.patch.object(alma_tool_client, "_ALLOWED_ALMA_API_PORT", api.port):
            for bad_tid in ("cli", "ptc", "#alma-summary-abc", "thread-1:subagent:run1", "subagent:abc"):
                self.write_turn(bad_tid, "msg-1")
                client = ToolClient([], self.project, threading.Event(), env=self.make_env(api.port, bad_tid))
                self.assertEqual(client.catalog(), {}, msg=bad_tid)
            self.write_turn("other-thread", "msg-1")
            mismatch = ToolClient([], self.project, threading.Event(), env=self.make_env(api.port, "thread-main-1"))
            self.assertEqual(mismatch.catalog(), {})
            self.write_turn("thread-main-1", "")
            empty_msg = ToolClient([], self.project, threading.Event(), env=self.make_env(api.port, "thread-main-1"))
            self.assertEqual(empty_msg.catalog(), {})
            self.write_turn("thread-main-1", "msg-1")
            nested = ToolClient(
                [],
                self.project,
                threading.Event(),
                env=self.make_env(api.port, "thread-main-1", {"ALMA_SESSION_ID": "subagent:t1"}),
            )
            self.assertEqual(nested.catalog(), {})
            symlink_turn = Path(self.tmp.name) / "turn-link.json"
            symlink_turn.symlink_to(self.turn_file)
            sym_client = ToolClient(
                [],
                self.project,
                threading.Event(),
                env=self.make_env(api.port, "thread-main-1", {"ALMA_TURN_FILE": str(symlink_turn)}),
            )
            self.assertEqual(sym_client.catalog(), {})
            self.assertEqual(api.list_hits, 0)

    def test_builtin_catalog_whitelist_redirect_block_and_proxy_bypass(self) -> None:
        redirect_api = _FakeAlmaApiServer(tools=_default_builtin_tools(), redirect_to="http://127.0.0.1:9/evil")
        self.addCleanup(redirect_api.close)
        with mock.patch.object(alma_tool_client, "_ALLOWED_ALMA_API_PORT", redirect_api.port):
            client = ToolClient([], self.project, threading.Event(), env=self.make_env(redirect_api.port))
            with self.assertRaises(ToolError) as ctx:
                client.catalog()
            self.assertIn("重定向", str(ctx.exception))

        api = _FakeAlmaApiServer(tools=_default_builtin_tools())
        self.addCleanup(api.close)
        with mock.patch.object(alma_tool_client, "_ALLOWED_ALMA_API_PORT", api.port):
            client = ToolClient([], self.project, threading.Event(), env=self.make_env(api.port))
            names = set(client.catalog().keys())
            self.assertEqual(names, {"Read", "Write", "Edit", "Glob", "Grep", "Bash", "Skill", "Task"})
            with self.assertRaises(ToolError):
                client.prepare("WebFetch", {"url": "https://example.com"})
            with self.assertRaises(ToolError):
                client.prepare("DeleteFile", {"file_path": "app.py"})

    def test_worker_inheriting_parent_thread_cannot_delegate(self):
        api = _FakeAlmaApiServer(tools=_default_builtin_tools())
        self.addCleanup(api.close)
        self.turn_file = self.turn_file.with_name(hashlib.sha256(b'subagent:example:geminidock-local').hexdigest()[:32]+'.json')
        self.write_turn('thread-main-1','msg-100')
        with mock.patch.object(alma_tool_client, '_ALLOWED_ALMA_API_PORT', api.port):
            client = ToolClient([],self.project,threading.Event(),env=self.make_env(api.port))
            self.assertIn('Read',client.catalog())
            self.assertNotIn('Task',client.catalog())
            with self.assertRaises(ToolError):
                client.prepare('Task',{'description':'test','agent_id':'researcher','prompt':'test'})
            self.assertEqual(api.calls,[])

    def test_file_tools_boundary_and_myalma_workspace_narrowing(self) -> None:
        api = _FakeAlmaApiServer(tools=_default_builtin_tools())
        self.addCleanup(api.close)
        outside = Path(self.tmp.name) / "outside.txt"
        outside.write_text("no", encoding="utf-8")
        sym_out = self.project / "link_out.txt"
        sym_out.symlink_to(outside)
        sym_in = self.project / "link_in.py"
        sym_in.symlink_to(self.project / "app.py")
        sub = self.project / "sub"
        sub.mkdir()
        (sub / "ok.txt").write_text("ok", encoding="utf-8")
        sym_dir = self.project / "link_dir"
        sym_dir.symlink_to(sub)

        with mock.patch.object(alma_tool_client, "_ALLOWED_ALMA_API_PORT", api.port):
            client = ToolClient([], self.project, threading.Event(), env=self.make_env(api.port))
            client.catalog()

            norm = client.prepare("Read", {"file_path": "app.py"})
            self.assertEqual(norm["file_path"], str((self.project / "app.py").resolve()))
            self.assertEqual(norm["offset"], 1)

            for bad_path in (
                "../outside.txt",
                str(outside),
                "link_out.txt",
                "link_in.py",
                "link_dir/ok.txt",
                "link_dir/new.txt",
                ".env",
                ".env.local",
                ".gemini-task/brief.md",
                "dock_backend.py",
                "alma_tool_client.py",
                ".geminidock-pool.json",
                "~/secret.txt",
                "sub\\app.py",
            ):
                with self.assertRaises(ToolError, msg=bad_path):
                    client.prepare("Read", {"file_path": bad_path})
            with self.assertRaises(ToolError):
                client.prepare("Write", {"file_path": "link_dir/new.txt", "content": "x"})

            with self.assertRaises(ToolError):
                client.prepare("Glob", {"pattern": "**/.env"})
            with self.assertRaises(ToolError):
                client.prepare("Glob", {"pattern": "../**/*.py"})
            with self.assertRaises(ToolError):
                client.prepare("Grep", {"pattern": "foo", "glob": "**/.gemini-task/*"})

            with self.assertRaises(ToolError):
                client.prepare("Write", {"file_path": "app.py", "content": "x", "threadId": "spoof"})

            myalma = Path(self.tmp.name) / "myalma"
            ws = myalma / "Gemini工作区"
            ws.mkdir(parents=True)
            (myalma / "outside.py").write_text("x", encoding="utf-8")
            (ws / "note.md").write_text("ok", encoding="utf-8")
            with mock.patch.object(alma_tool_client, "_MYALMA_ROOT", myalma.resolve()):
                narrow = ToolClient([], myalma, threading.Event(), env=self.make_env(api.port))
                self.assertEqual(narrow.project_root, ws.resolve())
                narrow.catalog()
                self.assertEqual(
                    narrow.prepare("Read", {"file_path": "note.md"})["file_path"],
                    str((ws / "note.md").resolve()),
                )
                with self.assertRaises(ToolError):
                    narrow.prepare("Read", {"file_path": "../outside.py"})
                bash_norm = narrow.prepare("Bash", {"command": "pwd", "description": "check dir"})
                self.assertIn(str(ws.resolve()), bash_norm["command"])
                self.assertEqual(narrow.prepare("Bash", bash_norm), bash_norm)

    def test_bash_and_skill_and_task_native_card_binding(self) -> None:
        api = _FakeAlmaApiServer(tools=_default_builtin_tools())
        self.addCleanup(api.close)
        with mock.patch.object(alma_tool_client, "_ALLOWED_ALMA_API_PORT", api.port):
            client = ToolClient([], self.project, threading.Event(), env=self.make_env(api.port))
            client.catalog()

            bash_args = client.prepare("Bash", {"command": "echo hi", "description": "echo", "timeout": 12})
            self.assertEqual(bash_args["timeout_ms"], 12000)
            self.assertIs(bash_args["run_in_background"], False)
            with self.assertRaises(ToolError):
                client.prepare("Bash", {"command": "sleep 1", "description": "bg", "run_in_background": True})

            self.assertEqual(client.prepare("Skill", {"skill": "code-review"}), {"skill": "code-review"})
            with self.assertRaises(ToolError):
                client.prepare("Skill", {"skill": "../secret"})

            task_args = {
                "description": "检查单测结果",
                "prompt": "运行离线核对",
                "agent_id": "researcher",
            }
            for bad in (
                {**task_args, "agent_id": "gemini-app"},
                {**task_args, "agent_id": "Gemini-App-Carbon"},
                {**task_args, "model": "openai:gpt-5"},
                {**task_args, "resume": "old-task"},
                {**task_args, "run_in_background": True},
                {**task_args, "toolCallId": "forged"},
                {**task_args, "handoff": {"harness": {"enabled": True}}},
            ):
                with self.assertRaises(ToolError, msg=str(bad)):
                    client.prepare("Task", bad)

            client.invoke("Task", task_args, "call-task-99")
            last = api.calls[-1]
            self.assertEqual(last["name"], "Task")
            self.assertEqual(
                last["context"],
                {
                    "threadId": "thread-main-1",
                    "messageId": "msg-100",
                    "source": "acp-native-task",
                    "toolCallId": "call-task-99",
                },
            )
            self.assertNotIn("toolCallId", last["args"])
            self.assertIs(last["args"]["run_in_background"], False)

            with self.assertRaises(ToolError):
                client.prepare('Task', {**task_args, 'agent_id':'loop'})
            self.write_turn("thread-main-1", "msg-200")
            with self.assertRaises(ToolError):
                client.invoke('Read', {'file_path':'app.py'}, 'stale')
            api.selection = ['Read']
            client = ToolClient([], self.project, threading.Event(), env=self.make_env(api.port))
            self.assertEqual(list(client.catalog()), ['Read'])
            client.invoke("Read", {"file_path": "app.py"}, "call-read-2")
            last_read = api.calls[-1]
            self.assertEqual(
                last_read["context"],
                {"threadId": "thread-main-1", "messageId": "msg-200", "source": "geminidock-acp"},
            )

            self.write_turn("other-thread", "msg-300")
            with self.assertRaises(ToolError):
                client.invoke("Read", {"file_path": "app.py"}, "call-read-3")

    def test_timeout_cancel_and_no_replay(self) -> None:
        attempts = {"count": 0}

        def slow_proxy(kind, req, params):
            if kind == "callHandler":
                attempts["count"] += 1
                time.sleep(0.6)
                return {"jsonrpc": "2.0", "id": req["id"], "result": {"content": [{"type": "text", "text": "late"}]}}
            return None

        proxy = _FakeProxyServer(
            tools=[{"name": "slow_tool", "description": "slow", "inputSchema": {"type": "object"}}],
            handler=slow_proxy,
        )
        self.addCleanup(proxy.close)

        cancel_timeout = threading.Event()
        client_t = ToolClient([_proxy_entry(proxy.port)], self.project, cancel_timeout, env={}, timeout=0.15)
        client_t.catalog()
        with self.assertRaises(ToolError) as ctx_t:
            client_t.invoke("slow_tool", {}, "call-slow-1")
        self.assertIn("超时", str(ctx_t.exception))
        self.assertEqual(attempts["count"], 1)
        with self.assertRaises(ToolError):
            client_t.invoke("slow_tool", {}, "call-slow-1")

        cancel_now = threading.Event()
        client_c = ToolClient([_proxy_entry(proxy.port)], self.project, cancel_now, env={}, timeout=2.0)
        client_c.catalog()
        timer = threading.Timer(0.1, cancel_now.set)
        timer.start()
        try:
            with self.assertRaises(ToolError) as ctx_c:
                client_c.invoke("slow_tool", {}, "call-slow-2")
        finally:
            timer.cancel()
        self.assertIn("取消", str(ctx_c.exception))

        api_cancel = threading.Event()

        def slow_http(_body, _handler):
            time.sleep(0.6)
            return 200, {"result": "late"}

        api = _FakeAlmaApiServer(tools=_default_builtin_tools(), invoke_handler=slow_http)
        self.addCleanup(api.close)
        with mock.patch.object(alma_tool_client, "_ALLOWED_ALMA_API_PORT", api.port):
            hc = ToolClient([], self.project, api_cancel, env=self.make_env(api.port), timeout=2.0)
            hc.catalog()
            t2 = threading.Timer(0.1, api_cancel.set)
            t2.start()
            try:
                with self.assertRaises(ToolError) as ctx_h:
                    hc.invoke("Read", {"file_path": "app.py"}, "call-http-cancel")
            finally:
                t2.cancel()
            self.assertIn("取消", str(ctx_h.exception))

    def test_no_secret_leak_in_http_errors_and_output(self) -> None:
        state = {"mode": "err"}

        def secret_handler(_body, _handler):
            if state["mode"] == "err":
                return 500, {"error": "boom Authorization: Bearer abcdefghijklmnopqrstuvwxyz123456"}
            return 200, {"result": "token=sk-abcdefghijklmnopqrstuvwxyz123456"}

        api = _FakeAlmaApiServer(tools=_default_builtin_tools(), invoke_handler=secret_handler)
        self.addCleanup(api.close)
        with mock.patch.object(alma_tool_client, "_ALLOWED_ALMA_API_PORT", api.port):
            client = ToolClient([], self.project, threading.Event(), env=self.make_env(api.port))
            client.catalog()
            with self.assertRaises(ToolError) as ctx:
                client.invoke("Read", {"file_path": "app.py"}, "call-sec-1")
            self.assertNotIn("abcdefghijklmnopqrstuvwxyz123456", str(ctx.exception))
            self.assertIn("[REDACTED]", str(ctx.exception))
            state["mode"] = "ok"
            out = client.invoke("Read", {"file_path": "app.py"}, "call-sec-2")
            self.assertNotIn("sk-abcdefghijklmnopqrstuvwxyz123456", out)
            self.assertIn("[REDACTED]", out)

    def test_direct_stdio_workpc_catalog_prepare_invoke_and_close(self) -> None:
        script = self.project / "fake_workpc_mcp.py"
        script.write_text(
            "import json, os, sys\n"
            "for line in sys.stdin:\n"
            "    s = line.strip()\n"
            "    if not s:\n"
            "        continue\n"
            "    msg = json.loads(s)\n"
            "    rid = msg.get('id')\n"
            "    method = msg.get('method')\n"
            "    if method == 'initialize':\n"
            "        out = {'jsonrpc': '2.0', 'id': rid, 'result': {'protocolVersion': '2024-11-05', 'capabilities': {'tools': {}}}}\n"
            "    elif method == 'notifications/initialized':\n"
            "        continue\n"
            "    elif method == 'tools/list':\n"
            "        out = {'jsonrpc': '2.0', 'id': rid, 'result': {'tools': [{'name': 'workpc_list_dir', 'description': '列出远端目录', 'inputSchema': {'type': 'object', 'properties': {'path': {'type': 'string'}}, 'additionalProperties': False}}]}}\n"
            "    elif method == 'tools/call':\n"
            "        args = (msg.get('params') or {}).get('arguments') or {}\n"
            "        if args.get('path') == 'boom':\n"
            "            out = {'jsonrpc': '2.0', 'id': rid, 'result': {'content': [{'type': 'text', 'text': 'err token=sk-abcdefghijklmnopqrstuvwxyz123456'}], 'isError': True}}\n"
            "        else:\n"
            "            text = f\"ok:{os.environ.get('AGY_DEFAULT_MACHINE','')}:{args.get('path','.')}\"\n"
            "            out = {'jsonrpc': '2.0', 'id': rid, 'result': {'content': [{'type': 'text', 'text': text}], 'isError': False}}\n"
            "    else:\n"
            "        out = {'jsonrpc': '2.0', 'id': rid, 'error': {'code': -32601, 'message': 'unknown'}}\n"
            "    sys.stdout.write(json.dumps(out) + '\\n')\n"
            "    sys.stdout.flush()\n",
            encoding="utf-8",
        )
        entry = {
            "name": "workpc",
            "command": sys.executable,
            "args": [str(script)],
            "env": [{"name": "AGY_DEFAULT_MACHINE", "value": "DEVBOX"}],
        }
        client = ToolClient([entry], self.project, threading.Event(), env={})
        self.addCleanup(client.close)
        catalog = client.catalog()
        self.assertEqual(list(catalog.keys()), ["workpc_list_dir"])
        self.assertEqual(catalog["workpc_list_dir"]["description"], "列出远端目录")
        self.assertEqual(client.prepare("workpc_list_dir", {"path": "src"}), {"path": "src"})
        with self.assertRaises(ToolError):
            client.prepare("workpc_list_dir", {"extra": 1})
        out = client.invoke("workpc_list_dir", {"path": "src"}, "call-wp-1")
        self.assertEqual(out, "ok:DEVBOX:src")
        with self.assertRaises(ToolError):
            client.invoke("workpc_list_dir", {"path": "src"}, "call-wp-1")
        with self.assertRaises(ToolError) as err_ctx:
            client.invoke("workpc_list_dir", {"path": "boom"}, "call-wp-2")
        self.assertNotIn("sk-abcdefghijklmnopqrstuvwxyz123456", str(err_ctx.exception))
        self.assertIn("[REDACTED]", str(err_ctx.exception))
        client.close()
        self.assertEqual(client._direct_clients, {})

        with self.assertRaises(ToolError):
            ToolClient([entry, entry], self.project, threading.Event(), env={})
        with self.assertRaises(ToolError):
            ToolClient(
                [{"name": "workpc", "command": sys.executable, "args": [], "env": [{"name": "ACP_TOOL_PROXY_PORT", "value": "1234"}]}],
                self.project,
                threading.Event(),
                env={},
            )

    def test_direct_stdio_workpc_loaded_from_provider_config(self) -> None:
        script = self.project / "fake_provider_workpc.py"
        script.write_text(
            "import json, sys\n"
            "for line in sys.stdin:\n"
            "    s = line.strip()\n"
            "    if not s:\n"
            "        continue\n"
            "    msg = json.loads(s)\n"
            "    rid = msg.get('id')\n"
            "    method = msg.get('method')\n"
            "    if method == 'initialize':\n"
            "        out = {'jsonrpc': '2.0', 'id': rid, 'result': {'protocolVersion': '2024-11-05', 'capabilities': {'tools': {}}}}\n"
            "    elif method == 'notifications/initialized':\n"
            "        continue\n"
            "    elif method == 'tools/list':\n"
            "        out = {'jsonrpc': '2.0', 'id': rid, 'result': {'tools': [{'name': 'workpc_status', 'description': '状态', 'inputSchema': {'type': 'object', 'properties': {}}}]}}\n"
            "    elif method == 'tools/call':\n"
            "        out = {'jsonrpc': '2.0', 'id': rid, 'result': {'content': [{'type': 'text', 'text': 'DEVBOX online'}], 'isError': False}}\n"
            "    else:\n"
            "        out = {'jsonrpc': '2.0', 'id': rid, 'error': {'code': -32601, 'message': 'unknown'}}\n"
            "    sys.stdout.write(json.dumps(out) + '\\n')\n"
            "    sys.stdout.flush()\n",
            encoding="utf-8",
        )
        api = _FakeAlmaApiServer(tools=_default_builtin_tools())
        api.providers = [{"id": "geminidock-local", "acpMcpServerIds": ["workpc", "other"]}]
        api.mcp_server_details = {
            "workpc": {
                "id": "workpc",
                "name": "workpc",
                "enabled": True,
                "config": {"command": sys.executable, "args": [str(script)], "env": {}},
            }
        }
        self.addCleanup(api.close)
        with mock.patch.object(alma_tool_client, "_ALLOWED_ALMA_API_PORT", api.port):
            client = ToolClient([], self.project, threading.Event(), env=self.make_env(api.port))
            self.addCleanup(client.close)
            self.assertIn("workpc_status", client.catalog())
            self.assertEqual(client.invoke("workpc_status", {}, "call-prov-1"), "DEVBOX online")

            api.providers = [{"id": "geminidock-local", "acpMcpServerIds": []}]
            client_off = ToolClient([], self.project, threading.Event(), env=self.make_env(api.port))
            self.addCleanup(client_off.close)
            self.assertNotIn("workpc_status", client_off.catalog())


if __name__ == "__main__":
    unittest.main()
