"""为 GeminiDock 提供受限的本机 Alma 内置工具与当前会话 MCP 代理工具客户端。"""

from __future__ import annotations

import copy
import errno
import hashlib
import http.client
import json
import math
import os
from pathlib import Path
import re
import select
import shlex
import socket
import stat
import subprocess
import threading
import time
from typing import Any, Dict, List, Mapping, Optional, Sequence, Tuple, Union
from urllib.parse import urlsplit

_ALLOWED_ALMA_API_PORT = 23001
_MCP_PROXY_NAME = "acp-ai-sdk-tools"
_MCP_PROXY_PORT_ENV = "ACP_TOOL_PROXY_PORT"
_DIRECT_MCP_DEFAULT_ALLOWLIST = frozenset({"workpc"})
_DIRECT_MCP_ALLOWLIST_ENV = "GEMINIDOCK_DIRECT_MCP_SERVERS"
_MCP_PROTOCOL_VERSION = "2024-11-05"
_MYALMA_ROOT = Path(__file__).resolve().parent
_GEMINI_WORKSPACE_NAME = "Gemini工作区"
_NATIVE_TASK_SOURCE = "acp-native-task"
_BUILTIN_SOURCE = "geminidock-acp"

_BUILTIN_TOOL_NAMES = frozenset(
    {"Read", "Write", "Edit", "Glob", "Grep", "Bash", "Skill", "Task"}
)
_FILE_TOOL_NAMES = frozenset({"Read", "Write", "Edit", "Glob", "Grep"})
_NON_REAL_THREAD_IDS = frozenset(
    {"cli", "ptc", "ptc-cli", "claude-subscription", "acp", "unknown", "default", "none", "null"}
)
_TASK_SUBAGENT_TYPES = frozenset(
    {"general-purpose", "statusline-setup", "Explore", "Plan", "alma-guide", "alma-operator", "coder"}
)
_TASK_REASONING_EFFORTS = frozenset(
    {"off", "low", "medium", "high", "xhigh", "max", "ultra", "persistent"}
)
_TASK_WRITE_BACKS = frozenset({"summary", "artifact", "decision", "patch"})
_GREP_OUTPUT_MODES = frozenset({"content", "files_with_matches", "count"})

_BLOCKED_PATH_SEGMENTS = frozenset(
    {
        ".gemini-task",
        ".geminidock-leases",
        ".git",
        ".ssh",
        ".gnupg",
        ".aws",
        ".kube",
        ".alma",
        ".claude",
        ".codex",
        ".gemini",
        ".config",
    }
)
_BLOCKED_FILENAMES = frozenset(
    {
        ".env",
        ".envrc",
        ".npmrc",
        ".pypirc",
        ".netrc",
        "id_rsa",
        "id_ed25519",
        "id_ecdsa",
        "id_dsa",
        "authorized_keys",
        "known_hosts",
        "credentials",
        "credentials.json",
        "secrets.json",
        "secrets.yaml",
        "secrets.yml",
        "cookies",
        "cookies.sqlite",
        "keychain",
        "login data",
        "dock_backend.py",
        "dock_models.py",
        "geminidock_acp.py",
        "register_geminidock.py",
        "alma_tool_client.py",
        "test_alma_tool_client.py",
        "gemini-ax-helper",
        "ax_helper.swift",
        "mcp_server.py",
        "colab_mcp_bridge.py",
        "gemini-app-run",
        "run_status.py",
    }
)
_BLOCKED_SUFFIXES = frozenset({".pem", ".key", ".p12", ".pfx", ".jks", ".keystore", ".crt", ".env"})

_MAX_ARGS_BYTES = 1024 * 1024
_MAX_CONTENT_BYTES = 2 * 1024 * 1024
_MAX_RESPONSE_BYTES = 4 * 1024 * 1024
_MAX_TURN_FILE_BYTES = 64 * 1024
_MAX_ERROR_CHARS = 1000
_MAX_CALL_ID_CHARS = 200
_MAX_TIMEOUT_SEC = 600.0
_MIN_BASH_TIMEOUT_MS = 1000
_MAX_BASH_TIMEOUT_MS = 600_000
_DEFAULT_IO_SLICE_SEC = 0.2

_PORT_RE = re.compile(r"^[0-9]+$")
_SKILL_NAME_RE = re.compile(r"^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$")
_AGENT_ID_RE = re.compile(r"^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$")
_FLOAT_STR_RE = re.compile(r"^[0-9]+(?:\.[0-9]+)?$")
_SECRET_PATTERNS: Tuple[Tuple[re.Pattern, str], ...] = (
    (
        re.compile(r"-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----.*?-----END [A-Z0-9 ]*PRIVATE KEY-----", re.DOTALL),
        "[REDACTED_PRIVATE_KEY]",
    ),
    (re.compile(r"\bsk-[A-Za-z0-9_-]{20,}\b"), "[REDACTED]"),
    (re.compile(r"\bAIza[0-9A-Za-z_-]{20,}\b"), "[REDACTED]"),
    (re.compile(r"\bgh[pousr]_[A-Za-z0-9]{20,}\b"), "[REDACTED]"),
    (re.compile(r"\bxox[baprs]-[A-Za-z0-9-]{10,}\b"), "[REDACTED]"),
    (re.compile(r"(?i)\b(Bearer\s+)[A-Za-z0-9._\-~+/=]{20,}"), r"\1[REDACTED]"),
    (
        re.compile(
            r"(?i)\b(api[_-]?key|access[_-]?token|refresh[_-]?token|secret[_-]?key|client[_-]?secret|password|auth[_-]?token|x-alma-go-secret|set-cookie|cookie|authorization)\b(\s*[:=]\s*[\"']?)([^\s\"'`,;\r\n]{6,})"
        ),
        r"\1\2[REDACTED]",
    ),
    (
        re.compile(r"(?i)([?&](?:token|key|api_key|access_token|secret|auth)=)([^&#\s]+)"),
        r"\1[REDACTED]",
    ),
)


def _redact(text: Any) -> str:
    """脱敏文本中的常见凭据、私钥与令牌并截断过长内容。"""
    cleaned = str(text)
    for pattern, replacement in _SECRET_PATTERNS:
        cleaned = pattern.sub(replacement, cleaned)
    if len(cleaned) > _MAX_ERROR_CHARS:
        cleaned = cleaned[:_MAX_ERROR_CHARS] + "..."
    return cleaned


def _redact_output(text: str) -> str:
    """脱敏工具返回正文中的明显密钥片段，避免凭据回流。"""
    cleaned = text
    for pattern, replacement in _SECRET_PATTERNS:
        cleaned = pattern.sub(replacement, cleaned)
    return cleaned


class ToolError(RuntimeError):
    """工具发现、校验或传输失败异常，消息始终经过脱敏。"""

    def __init__(self, message: str) -> None:
        super().__init__(_redact(message))


def _has_control_chars(value: str, *, allow_newlines: bool = False) -> bool:
    for ch in value:
        code = ord(ch)
        if allow_newlines and ch in ("\n", "\r", "\t"):
            continue
        if code < 32 or code == 127:
            return True
    return False


def _is_strict_int(value: Any) -> bool:
    return isinstance(value, int) and not isinstance(value, bool)


def _is_strict_number(value: Any) -> bool:
    if isinstance(value, bool) or not isinstance(value, (int, float)):
        return False
    return math.isfinite(float(value))


def _is_valid_json_value(value: Any, seen: set) -> bool:
    if value is None or isinstance(value, (bool, str)):
        return True
    if isinstance(value, int):
        return True
    if isinstance(value, float):
        return math.isfinite(value)
    obj_id = id(value)
    if obj_id in seen:
        return False
    if isinstance(value, list):
        seen.add(obj_id)
        try:
            return all(_is_valid_json_value(item, seen) for item in value)
        finally:
            seen.remove(obj_id)
    if isinstance(value, dict):
        seen.add(obj_id)
        try:
            return all(
                isinstance(k, str) and _is_valid_json_value(v, seen)
                for k, v in value.items()
            )
        finally:
            seen.remove(obj_id)
    return False


def _clone_and_check_args(args: Any) -> Dict[str, Any]:
    """校验参数为可安全 JSON 序列化的字典并返回独立副本。"""
    if args is None:
        return {}
    if not isinstance(args, dict):
        raise ToolError("工具参数必须是对象")
    if not _is_valid_json_value(args, set()):
        raise ToolError("工具参数包含非法或循环 JSON 值")
    try:
        encoded = json.dumps(args, ensure_ascii=False, allow_nan=False).encode("utf-8")
    except (TypeError, ValueError):
        raise ToolError("工具参数无法序列化为 JSON") from None
    if len(encoded) > _MAX_ARGS_BYTES:
        raise ToolError("工具参数超过大小限制")
    return copy.deepcopy(args)


def _matches_schema_type(value: Any, expected_type: str) -> bool:
    if expected_type == "null":
        return value is None
    if expected_type == "boolean":
        return isinstance(value, bool)
    if expected_type == "integer":
        return _is_strict_int(value)
    if expected_type == "number":
        return _is_strict_number(value)
    if expected_type == "string":
        return isinstance(value, str)
    if expected_type == "array":
        return isinstance(value, list)
    if expected_type == "object":
        return isinstance(value, dict)
    return True


def _validate_against_schema(value: Any, schema: Any, path: str = "args") -> None:
    """按 JSON Schema 子集校验 MCP 工具参数类型、必填项与未知键。"""
    if not isinstance(schema, dict):
        return
    if "enum" in schema and isinstance(schema["enum"], list):
        if not any(value == item and type(value) is type(item) for item in schema["enum"]):
            raise ToolError(f"参数 {path} 不在允许的枚举值内")
    schema_type = schema.get("type")
    if isinstance(schema_type, str):
        if not _matches_schema_type(value, schema_type):
            raise ToolError(f"参数 {path} 类型不符合 schema（期望 {schema_type}）")
    elif isinstance(schema_type, list) and all(isinstance(t, str) for t in schema_type):
        if not any(_matches_schema_type(value, t) for t in schema_type):
            raise ToolError(f"参数 {path} 类型不符合 schema")
    if isinstance(value, dict):
        required = schema.get("required")
        if isinstance(required, list):
            for key in required:
                if isinstance(key, str) and key not in value:
                    raise ToolError(f"缺少必填参数 {path}.{key}")
        properties = schema.get("properties")
        prop_map = properties if isinstance(properties, dict) else {}
        if schema.get("additionalProperties") is False:
            extras = [k for k in value if k not in prop_map]
            if extras:
                raise ToolError(f"不允许的额外参数: {path}.{extras[0]}")
        for key, item in value.items():
            if key in prop_map:
                _validate_against_schema(item, prop_map[key], f"{path}.{key}")
    elif isinstance(value, list):
        item_schema = schema.get("items")
        if isinstance(item_schema, dict):
            for idx, item in enumerate(value):
                _validate_against_schema(item, item_schema, f"{path}[{idx}]")


def _parse_proxy_port(mcp_servers: Optional[Sequence[Mapping[str, Any]]]) -> Optional[int]:
    """仅从宿主传入的 acp-ai-sdk-tools 条目 env 提取回环 TCP 端口，忽略命令与其他服务。"""
    if mcp_servers is None:
        return None
    if not isinstance(mcp_servers, (list, tuple)):
        raise ToolError("mcp_servers 必须是列表")
    matched = [
        item for item in mcp_servers
        if isinstance(item, Mapping) and item.get("name") == _MCP_PROXY_NAME
    ]
    if not matched:
        return None
    if len(matched) > 1:
        raise ToolError("检测到多个 acp-ai-sdk-tools 代理配置，已拒绝")
    raw_env = matched[0].get("env")
    if not isinstance(raw_env, (list, tuple)):
        raise ToolError("acp-ai-sdk-tools 的 env 必须是数组")
    ports: List[str] = []
    for entry in raw_env:
        if not isinstance(entry, Mapping):
            continue
        if entry.get("name") == _MCP_PROXY_PORT_ENV:
            val = entry.get("value")
            if not isinstance(val, str):
                raise ToolError("ACP_TOOL_PROXY_PORT 必须是数字字符串")
            ports.append(val)
    if len(ports) != 1:
        raise ToolError("acp-ai-sdk-tools 必须且仅能提供一个 ACP_TOOL_PROXY_PORT")
    raw_port = ports[0]
    if not _PORT_RE.fullmatch(raw_port):
        raise ToolError("ACP_TOOL_PROXY_PORT 格式非法")
    port = int(raw_port)
    if not (1 <= port <= 65535):
        raise ToolError("ACP_TOOL_PROXY_PORT 端口超出范围")
    return port


def _resolve_direct_mcp_allowlist(source: Mapping[str, str]) -> frozenset:
    """解析允许直连的 stdio MCP 服务白名单，默认仅允许 workpc。"""
    raw = source.get(_DIRECT_MCP_ALLOWLIST_ENV)
    if raw is None:
        return _DIRECT_MCP_DEFAULT_ALLOWLIST
    if not isinstance(raw, str):
        return _DIRECT_MCP_DEFAULT_ALLOWLIST
    items = [part.strip() for part in raw.split(",") if part.strip()]
    return frozenset(items)


def _parse_direct_stdio_servers(
    mcp_servers: Optional[Sequence[Mapping[str, Any]]],
    allowlist: frozenset,
) -> List[Dict[str, Any]]:
    """从宿主传入的 mcpServers 提取白名单内的直连 stdio MCP 服务配置。"""
    if mcp_servers is None or not allowlist:
        return []
    if not isinstance(mcp_servers, (list, tuple)):
        raise ToolError("mcp_servers 必须是列表")
    parsed: List[Dict[str, Any]] = []
    seen: set = set()
    for item in mcp_servers:
        if not isinstance(item, Mapping):
            continue
        name = item.get("name")
        if not isinstance(name, str) or name == _MCP_PROXY_NAME or name not in allowlist:
            continue
        if name in seen:
            raise ToolError(f"检测到重复的直连 MCP 配置: {name}")
        if item.get("type") not in (None, "", "stdio"):
            raise ToolError(f"直连 MCP {name} 仅支持 stdio 传输")
        command = item.get("command")
        if not isinstance(command, str) or not command.strip() or _has_control_chars(command):
            raise ToolError(f"直连 MCP {name} 缺少合法 command")
        raw_args = item.get("args", [])
        if not isinstance(raw_args, (list, tuple)) or not all(
            isinstance(arg, str) and not _has_control_chars(arg) for arg in raw_args
        ):
            raise ToolError(f"直连 MCP {name} 的 args 非法")
        raw_env = item.get("env", [])
        if raw_env is None:
            raw_env = []
        if not isinstance(raw_env, (list, tuple)):
            raise ToolError(f"直连 MCP {name} 的 env 必须是数组")
        env_map: Dict[str, str] = {}
        for entry in raw_env:
            if not isinstance(entry, Mapping):
                continue
            ekey = entry.get("name")
            eval_ = entry.get("value")
            if not isinstance(ekey, str) or not ekey or _has_control_chars(ekey):
                raise ToolError(f"直连 MCP {name} 包含非法环境变量名")
            if ekey == _MCP_PROXY_PORT_ENV:
                raise ToolError(f"直连 MCP {name} 不允许伪装代理端口环境变量")
            if not isinstance(eval_, str) or "\x00" in eval_:
                raise ToolError(f"直连 MCP {name} 包含非法环境变量值")
            env_map[ekey] = eval_
        seen.add(name)
        parsed.append({"name": name, "command": command, "args": list(raw_args), "env": env_map})
    return parsed


class _StdioMcpClient:
    """管理单个直连 stdio MCP 子进程的握手、工具发现与单次调用。"""

    def __init__(
        self,
        spec: Mapping[str, Any],
        timeout: float,
        cancel: Optional[threading.Event] = None,
    ) -> None:
        self._name = str(spec["name"])
        self._command = str(spec["command"])
        self._args = list(spec.get("args") or [])
        self._env_overrides = dict(spec.get("env") or {})
        self._timeout = timeout
        self._cancel = cancel
        self._lock = threading.Lock()
        self._proc: Optional[subprocess.Popen] = None
        self._buf = bytearray()
        self._req_seq = 0
        self._initialized = False

    def _require_not_cancelled(self) -> None:
        if self._cancel is not None and self._cancel.is_set():
            raise ToolError("工具调用已取消")

    def _ensure_started(self) -> None:
        if self._proc is not None and self._proc.poll() is None and self._initialized:
            return
        self.close()
        self._require_not_cancelled()
        env = dict(os.environ)
        env.update(self._env_overrides)
        try:
            self._proc = subprocess.Popen(
                [self._command, *self._args],
                stdin=subprocess.PIPE,
                stdout=subprocess.PIPE,
                stderr=subprocess.DEVNULL,
                env=env,
                start_new_session=True,
            )
        except OSError as exc:
            raise ToolError(f"启动直连 MCP {self._name} 失败: {exc.__class__.__name__}") from None
        self._buf.clear()
        self._initialized = False
        try:
            self._rpc(
                "initialize",
                {
                    "protocolVersion": _MCP_PROTOCOL_VERSION,
                    "capabilities": {},
                    "clientInfo": {"name": "geminidock-acp", "version": "1.0.0"},
                },
            )
            self._notify("notifications/initialized", {})
            self._initialized = True
        except Exception:
            self.close()
            raise

    def _write_message(self, payload: Mapping[str, Any]) -> None:
        proc = self._proc
        if proc is None or proc.stdin is None or proc.poll() is not None:
            raise ToolError(f"直连 MCP {self._name} 进程已退出")
        raw = (json.dumps(payload, ensure_ascii=False, separators=(",", ":")) + "\n").encode("utf-8")
        try:
            proc.stdin.write(raw)
            proc.stdin.flush()
        except OSError as exc:
            raise ToolError(f"向直连 MCP {self._name} 发送请求失败: {exc.__class__.__name__}") from None

    def _notify(self, method: str, params: Optional[Dict[str, Any]] = None) -> None:
        payload: Dict[str, Any] = {"jsonrpc": "2.0", "method": method}
        if params is not None:
            payload["params"] = params
        self._write_message(payload)

    def _read_line(self, deadline: float) -> bytes:
        proc = self._proc
        if proc is None or proc.stdout is None:
            raise ToolError(f"直连 MCP {self._name} 未运行")
        fd = proc.stdout.fileno()
        while True:
            self._require_not_cancelled()
            nl = self._buf.find(b"\n")
            if nl >= 0:
                line = bytes(self._buf[:nl])
                del self._buf[: nl + 1]
                return line
            if len(self._buf) > _MAX_RESPONSE_BYTES:
                raise ToolError(f"直连 MCP {self._name} 响应超过大小限制")
            remaining = deadline - time.monotonic()
            if remaining <= 0:
                raise ToolError(f"等待直连 MCP {self._name} 响应超时，未自动重试")
            ready, _, _ = select.select([fd], [], [], min(remaining, _DEFAULT_IO_SLICE_SEC))
            if not ready:
                continue
            try:
                chunk = os.read(fd, 65536)
            except OSError as exc:
                raise ToolError(f"读取直连 MCP {self._name} 失败: {exc.__class__.__name__}") from None
            if not chunk:
                if self._buf:
                    line = bytes(self._buf)
                    self._buf.clear()
                    return line
                raise ToolError(f"直连 MCP {self._name} 返回空响应或已退出")
            self._buf.extend(chunk)

    def _rpc(self, method: str, params: Optional[Dict[str, Any]] = None) -> Any:
        self._require_not_cancelled()
        self._req_seq += 1
        req_id = f"mcp-{self._req_seq}"
        payload: Dict[str, Any] = {"jsonrpc": "2.0", "id": req_id, "method": method}
        if params is not None:
            payload["params"] = params
        self._write_message(payload)
        deadline = time.monotonic() + self._timeout
        while True:
            line = self._read_line(deadline)
            if not line.strip():
                continue
            try:
                resp = json.loads(line.decode("utf-8"))
            except (UnicodeDecodeError, ValueError):
                raise ToolError(f"直连 MCP {self._name} 返回非 JSON 内容") from None
            if not isinstance(resp, dict):
                continue
            if "id" not in resp or resp.get("id") != req_id:
                continue
            if resp.get("error") is not None:
                err_obj = resp.get("error")
                msg = err_obj.get("message") if isinstance(err_obj, dict) else err_obj
                raise ToolError(f"直连 MCP {self._name} 错误: {msg or '调用失败'}")
            if "result" not in resp:
                raise ToolError(f"直连 MCP {self._name} 响应缺少 result")
            return resp["result"]

    def list_tools(self) -> List[Dict[str, Any]]:
        """向直连 MCP 服务请求 tools/list 工具定义列表。"""
        with self._lock:
            self._ensure_started()
            result = self._rpc("tools/list", {})
            tools = result.get("tools") if isinstance(result, dict) else None
            if not isinstance(tools, list):
                raise ToolError(f"直连 MCP {self._name} tools/list 返回格式非法")
            return tools

    def call_tool(self, name: str, arguments: Dict[str, Any]) -> Any:
        """向直连 MCP 服务发起单次 tools/call 请求。"""
        with self._lock:
            self._ensure_started()
            return self._rpc("tools/call", {"name": name, "arguments": arguments})

    def close(self) -> None:
        """关闭并回收直连 MCP 子进程。"""
        proc = self._proc
        self._proc = None
        self._initialized = False
        self._buf.clear()
        if proc is None:
            return
        try:
            if proc.stdin is not None:
                proc.stdin.close()
        except OSError:
            pass
        try:
            proc.wait(timeout=0.5)
        except subprocess.TimeoutExpired:
            try:
                proc.terminate()
                proc.wait(timeout=0.5)
            except (OSError, subprocess.TimeoutExpired):
                try:
                    proc.kill()
                    proc.wait(timeout=0.5)
                except (OSError, subprocess.TimeoutExpired):
                    pass
        try:
            if proc.stdout is not None:
                proc.stdout.close()
        except OSError:
            pass


def _is_forbidden_thread_or_message(value: str) -> bool:
    if not value or value != value.strip() or _has_control_chars(value):
        return True
    if any(ch.isspace() for ch in value):
        return True
    lower = value.lower()
    if lower in _NON_REAL_THREAD_IDS:
        return True
    if value.startswith("#") or "#alma-summary-" in lower:
        return True
    if "subagent:" in lower or lower.startswith("agent:"):
        return True
    if "/" in value or "\\" in value or ".." in value:
        return True
    return False


def _validate_alma_api_url(raw_url: Optional[str]) -> Tuple[Optional[int], Optional[str]]:
    """校验 ALMA_API_URL 仅指向本机当前允许端口且不含重定向歧义字符。"""
    if not isinstance(raw_url, str) or not raw_url.strip():
        return None, "缺少 ALMA_API_URL"
    if raw_url != raw_url.strip() or _has_control_chars(raw_url) or "\\" in raw_url:
        return None, "ALMA_API_URL 格式非法"
    if any(ch.isspace() for ch in raw_url):
        return None, "ALMA_API_URL 格式非法"
    try:
        parsed = urlsplit(raw_url)
        port = parsed.port
    except ValueError:
        return None, "ALMA_API_URL 解析失败"
    if parsed.scheme.lower() != "http":
        return None, "ALMA_API_URL 仅允许 http 本机接口"
    if parsed.username is not None or parsed.password is not None:
        return None, "ALMA_API_URL 禁止包含凭据"
    if parsed.query or parsed.fragment:
        return None, "ALMA_API_URL 禁止包含查询参数或片段"
    if parsed.path not in ("", "/"):
        return None, "ALMA_API_URL 禁止包含额外路径"
    hostname = (parsed.hostname or "").lower()
    if hostname not in ("127.0.0.1", "localhost"):
        return None, "ALMA_API_URL 仅允许本机回环地址"
    if port != _ALLOWED_ALMA_API_PORT:
        return None, f"ALMA_API_URL 仅允许本机端口 {_ALLOWED_ALMA_API_PORT}"
    return port, None


def _read_turn_state(turn_file: str, expected_thread_id: str) -> Tuple[Optional[str], Optional[str]]:
    """安全只读 ALMA_TURN_FILE 并核验线程匹配与有效 messageId。"""
    if not turn_file or turn_file != turn_file.strip() or _has_control_chars(turn_file):
        return None, "ALMA_TURN_FILE 无效"
    if not os.path.isabs(turn_file):
        return None, "ALMA_TURN_FILE 必须是绝对路径"
    flags = os.O_RDONLY | os.O_NONBLOCK
    if hasattr(os, "O_NOFOLLOW"):
        flags |= os.O_NOFOLLOW
    try:
        fd = os.open(turn_file, flags)
    except OSError:
        return None, "无法安全读取 ALMA_TURN_FILE"
    try:
        info = os.fstat(fd)
        if not stat.S_ISREG(info.st_mode):
            return None, "ALMA_TURN_FILE 必须是普通文件"
        with os.fdopen(fd, "rb") as f:
            fd = -1
            raw = f.read(_MAX_TURN_FILE_BYTES + 1)
    except OSError:
        return None, "读取 ALMA_TURN_FILE 失败"
    finally:
        if fd >= 0:
            try:
                os.close(fd)
            except OSError:
                pass
    if not raw or len(raw) > _MAX_TURN_FILE_BYTES:
        return None, "ALMA_TURN_FILE 内容为空或过大"
    try:
        data = json.loads(raw.decode("utf-8"))
    except (UnicodeDecodeError, ValueError):
        return None, "ALMA_TURN_FILE 不是有效 JSON"
    if not isinstance(data, dict):
        return None, "ALMA_TURN_FILE 格式非法"
    thread_id = data.get("threadId")
    message_id = data.get("messageId")
    if not isinstance(thread_id, str) or thread_id != expected_thread_id:
        return None, "ALMA_TURN_FILE 线程与 ALMA_THREAD_ID 不匹配"
    if not isinstance(message_id, str) or _is_forbidden_thread_or_message(message_id):
        return None, "ALMA_TURN_FILE 缺少有效 messageId"
    return message_id, None


def _is_sensitive_segment(segment: str) -> bool:
    lower = segment.strip().lower()
    if lower in _BLOCKED_PATH_SEGMENTS or lower in _BLOCKED_FILENAMES:
        return True
    if lower.startswith(".env.") or lower.startswith(".env*") or lower.startswith(".geminidock-"):
        return True
    for suffix in _BLOCKED_SUFFIXES:
        if lower.endswith(suffix):
            return True
    return False


def _validate_pattern_text(pattern: str, field_name: str) -> str:
    if not isinstance(pattern, str) or not pattern or _has_control_chars(pattern):
        raise ToolError(f"参数 {field_name} 非法")
    if "\\" in pattern:
        raise ToolError(f"参数 {field_name} 禁止包含反斜杠")
    if pattern.startswith("/") or pattern.startswith("~"):
        raise ToolError(f"参数 {field_name} 禁止使用绝对或家目录路径")
    parts = [seg for seg in re.split(r"[/{},]", pattern) if seg]
    for seg in parts:
        if seg == ".." or _is_sensitive_segment(seg):
            raise ToolError(f"参数 {field_name} 包含越权或敏感路径片段")
    return pattern


def _resolve_project_root(cwd: Union[str, Path]) -> Path:
    """解析真实项目根目录；当 cwd 指向 /Applications/myalma 时强制收窄到 Gemini工作区。"""
    if isinstance(cwd, Path):
        raw_cwd = str(cwd)
    elif isinstance(cwd, str):
        raw_cwd = cwd
    else:
        raise ToolError("cwd 必须是有效路径")
    if not raw_cwd or not raw_cwd.strip() or _has_control_chars(raw_cwd):
        raise ToolError("cwd 不能为空或包含控制字符")
    try:
        resolved = Path(raw_cwd).resolve(strict=True)
    except OSError:
        raise ToolError("cwd 目录不存在或无法解析") from None
    if not resolved.is_dir():
        raise ToolError("cwd 必须是目录")
    home = Path.home().resolve(strict=False)
    if resolved == Path("/") or resolved == home:
        raise ToolError("cwd 不能是根目录或用户主目录")
    if resolved == _MYALMA_ROOT:
        workspace = _MYALMA_ROOT / _GEMINI_WORKSPACE_NAME
        if workspace.is_symlink() or not workspace.is_dir():
            raise ToolError("独立工作区目录 Gemini工作区 不存在或无效")
        resolved = workspace.resolve(strict=True)
    for part in resolved.parts:
        if part.lower() in (".gemini-task", ".geminidock-leases"):
            raise ToolError("cwd 不能指向内部任务或锁目录")
    return resolved


def _is_client_tool_payload(obj: Any) -> bool:
    if isinstance(obj, dict) and obj.get("isClientTool") is True:
        return True
    if isinstance(obj, dict) and isinstance(obj.get("content"), list):
        for block in obj["content"]:
            if not isinstance(block, dict) or block.get("type") != "text":
                continue
            text = block.get("text")
            if not isinstance(text, str):
                continue
            stripped = text.strip()
            if not stripped.startswith("{"):
                continue
            try:
                inner = json.loads(stripped)
            except ValueError:
                continue
            if isinstance(inner, dict) and inner.get("isClientTool") is True:
                return True
    return False


def _format_tool_result(result: Any) -> str:
    """将工具返回值规范化为文本，拦截 isClientTool 与工具错误标记并处理空返回。"""
    if _is_client_tool_payload(result):
        raise ToolError("该工具需要宿主客户端执行（isClientTool），当前传输层不支持")
    if result is None:
        return ""
    if isinstance(result, str):
        return _redact_output(result)
    if isinstance(result, dict):
        is_error = result.get("isError") is True
        if isinstance(result.get("content"), list):
            parts: List[str] = []
            for block in result["content"]:
                if not isinstance(block, dict):
                    continue
                btype = block.get("type")
                if btype == "text":
                    text = block.get("text")
                    if isinstance(text, str):
                        parts.append(text)
                elif isinstance(btype, str) and btype:
                    parts.append(f"[非文本内容: {btype}]")
            combined = "\n".join(parts)
            if is_error:
                raise ToolError(combined or "工具执行返回错误")
            return _redact_output(combined)
        if is_error:
            raise ToolError(result.get("error") or json.dumps(result, ensure_ascii=False))
        return _redact_output(json.dumps(result, ensure_ascii=False))
    return _redact_output(json.dumps(result, ensure_ascii=False))


def _normalize_tool_definition(item: Any) -> Dict[str, Any]:
    if not isinstance(item, dict):
        raise ToolError("工具定义必须是对象")
    name = item.get("name")
    if not isinstance(name, str) or not name or name != name.strip() or _has_control_chars(name):
        raise ToolError("工具定义包含非法名称")
    description = item.get("description")
    if description is None:
        desc_str = ""
    elif isinstance(description, str):
        desc_str = description
    else:
        desc_str = str(description)
    raw_schema = item.get("inputSchema")
    if isinstance(raw_schema, dict):
        schema = copy.deepcopy(raw_schema)
        if "type" not in schema:
            schema["type"] = "object"
    else:
        schema = {"type": "object", "properties": {}}
    return {"name": name, "description": desc_str, "inputSchema": schema}


def _close_socket_quietly(sock: Optional[socket.socket]) -> None:
    if sock is None:
        return
    try:
        sock.shutdown(socket.SHUT_RDWR)
    except OSError:
        pass
    try:
        sock.close()
    except OSError:
        pass


class ToolClient:
    """绑定单个会话代理与可信 Alma 主线程上下文的工具调用客户端。"""

    def __init__(
        self,
        mcp_servers: Optional[Sequence[Mapping[str, Any]]],
        cwd: Union[str, Path],
        cancel: Optional[threading.Event] = None,
        *,
        env: Optional[Mapping[str, str]] = None,
        timeout: float = 60.0,
    ) -> None:
        if not _is_strict_number(timeout) or float(timeout) <= 0:
            raise ToolError("timeout 必须是正数")
        self._timeout = min(float(timeout), _MAX_TIMEOUT_SEC)
        self._cancel = cancel
        source = os.environ if env is None else env
        self._env = {k: source.get(k, '') for k in ('ALMA_API_URL', 'ALMA_SESSION_ID', 'ALMA_THREAD_ID', 'ALMA_TURN_FILE')}
        self._message_id = None
        self._project_root = _resolve_project_root(cwd)
        self._proxy_port = _parse_proxy_port(mcp_servers)
        self._direct_allowlist = _resolve_direct_mcp_allowlist(source)
        self._direct_server_specs = _parse_direct_stdio_servers(mcp_servers, self._direct_allowlist)
        self._alma_api_port, _ = _validate_alma_api_url(self._env.get("ALMA_API_URL"))
        self._lock = threading.Lock()
        self._catalog_loaded = False
        self._mcp_tools: Dict[str, Dict[str, Any]] = {}
        self._direct_clients: Dict[str, _StdioMcpClient] = {}
        self._direct_tool_routes: Dict[str, str] = {}
        self._builtin_tools: Dict[str, Dict[str, Any]] = {}
        self._used_call_ids: set = set()
        self._req_seq = 0
        self._api_port, self._thread_id, self._turn_file, self._builtin_disabled_reason = (
            self._init_builtin_binding()
        )

    def _get_direct_client(self, server_name: str) -> _StdioMcpClient:
        with self._lock:
            existing = self._direct_clients.get(server_name)
            if existing is not None:
                return existing
            spec = next((item for item in self._direct_server_specs if item["name"] == server_name), None)
            if spec is None:
                raise ToolError(f"未配置直连 MCP 服务: {server_name}")
            client = _StdioMcpClient(spec, self._timeout, self._cancel)
            self._direct_clients[server_name] = client
            return client

    def close(self) -> None:
        """关闭所有直连 stdio MCP 子进程并释放资源。"""
        with self._lock:
            clients = list(self._direct_clients.values())
            self._direct_clients.clear()
        for client in clients:
            client.close()

    def __del__(self) -> None:
        try:
            self.close()
        except Exception:
            pass

    @property
    def project_root(self) -> Path:
        """返回收窄后的真实项目根目录。"""
        return self._project_root

    @property
    def builtin_disabled_reason(self) -> Optional[str]:
        """当内置工具被禁用时返回脱敏原因。"""
        return self._builtin_disabled_reason

    def _init_builtin_binding(self) -> Tuple[Optional[int], Optional[str], Optional[str], Optional[str]]:
        session_id = self._env.get("ALMA_SESSION_ID", "")
        if isinstance(session_id, str) and ("subagent:" in session_id.lower() or session_id.lower().startswith("agent:")):
            return None, None, None, "子代理会话禁用内置工具"
        api_port, api_err = _validate_alma_api_url(self._env.get("ALMA_API_URL"))
        if api_err:
            return None, None, None, api_err
        thread_id = self._env.get("ALMA_THREAD_ID")
        if not isinstance(thread_id, str) or _is_forbidden_thread_or_message(thread_id):
            return None, None, None, "非真实主线程，已禁用内置工具"
        turn_file = self._env.get("ALMA_TURN_FILE")
        if not isinstance(turn_file, str) or not turn_file.strip():
            return None, None, None, "缺少 ALMA_TURN_FILE，已禁用内置工具"
        self._message_id, turn_err = _read_turn_state(turn_file, thread_id)
        if turn_err:
            return None, None, None, turn_err
        return api_port, thread_id, turn_file, None

    def _require_not_cancelled(self) -> None:
        if self._cancel is not None and self._cancel.is_set():
            raise ToolError("工具调用已取消")

    def _next_req_id(self) -> str:
        with self._lock:
            self._req_seq += 1
            return f"r-{self._req_seq}"

    def _require_builtin_context(self) -> Tuple[int, str, str]:
        if self._builtin_disabled_reason is not None or self._api_port is None or not self._thread_id or not self._turn_file:
            raise ToolError(self._builtin_disabled_reason or "当前会话不允许调用 Alma 内置工具")
        message_id, turn_err = _read_turn_state(self._turn_file, self._thread_id)
        if turn_err or not message_id:
            raise ToolError(turn_err or "无法核验当前轮次 messageId")
        if self._message_id != message_id:
            raise ToolError('聊天已换轮，请求已失效')
        return self._api_port, self._thread_id, message_id

    def _chosen(self):
        port, tid, _ = self._require_builtin_context()
        if not re.fullmatch(r'[a-zA-Z0-9_-]+', tid):
            raise ToolError('无法核对聊天工具配置')
        thread = self._alma_http_json(port, 'GET', '/api/threads/' + tid)
        if thread.get('id') != tid or 'tools' not in thread:
            raise ToolError('无法核对聊天工具配置')
        tools = thread['tools']
        if tools is None or tools == '__auto__' or (isinstance(tools, list) and '__auto__' in tools):
            return _BUILTIN_TOOL_NAMES
        return _BUILTIN_TOOL_NAMES.intersection(v for v in tools if isinstance(v, str)) if isinstance(tools, list) else set()

    def _expert_ids(self):
        port, thread_id, _ = self._require_builtin_context()
        # Task workers inherit the parent thread ID, but use their own ACP session key.
        # Only the main session may delegate, even when the worker is a custom alias.
        key = f'{thread_id}:geminidock-local'.encode()
        expected = hashlib.sha256(key).hexdigest()[:32] + '.json'
        if Path(self._turn_file).name != expected:
            return []
        cfg = self._alma_http_json(port,'GET','/api/settings').get('agents', {})
        if not cfg.get('enabled') or not cfg.get('subagents'):
            return []
        return [p['id'] for p in cfg.get('profiles', []) if p.get('enabled') and p.get('model')
                and not p['model'].startswith('geminidock-local:') and 'gemini' not in p['id'].lower()]

    def _proxy_rpc(self, method: str, params: Optional[Dict[str, Any]] = None) -> Any:
        if self._proxy_port is None:
            raise ToolError("当前会话未提供 MCP 代理")
        self._require_not_cancelled()
        req_id = self._next_req_id()
        payload: Dict[str, Any] = {"jsonrpc": "2.0", "id": req_id, "method": method}
        if params is not None:
            payload["params"] = params
        raw_req = (json.dumps(payload, ensure_ascii=False, separators=(",", ":")) + "\n").encode("utf-8")
        deadline = time.monotonic() + self._timeout
        sock = socket.socket(socket.AF_INET, socket.SOCK_STREAM)
        try:
            remaining = deadline - time.monotonic()
            if remaining <= 0:
                raise ToolError("连接 MCP 代理超时，未自动重试")
            sock.setblocking(False)
            err = sock.connect_ex(("127.0.0.1", self._proxy_port))
            if err in (errno.EINPROGRESS, errno.EWOULDBLOCK, errno.EALREADY):
                while True:
                    self._require_not_cancelled()
                    remaining = deadline - time.monotonic()
                    if remaining <= 0:
                        raise ToolError("连接 MCP 代理超时，未自动重试")
                    _, writable, _ = select.select([], [sock], [], min(remaining, _DEFAULT_IO_SLICE_SEC))
                    if writable:
                        so_err = sock.getsockopt(socket.SOL_SOCKET, socket.SO_ERROR)
                        if so_err != 0:
                            raise OSError(so_err, os.strerror(so_err))
                        break
            elif err != 0:
                raise OSError(err, os.strerror(err))
            sock.setblocking(True)
            view = memoryview(raw_req)
            sent = 0
            while sent < len(raw_req):
                self._require_not_cancelled()
                remaining = deadline - time.monotonic()
                if remaining <= 0:
                    raise ToolError("发送 MCP 代理请求超时，未自动重试")
                sock.settimeout(min(remaining, _DEFAULT_IO_SLICE_SEC))
                try:
                    written = sock.send(view[sent:])
                except socket.timeout:
                    continue
                if written <= 0:
                    raise ToolError("MCP 代理连接意外中断")
                sent += written
            buf = bytearray()
            while True:
                self._require_not_cancelled()
                nl = buf.find(b"\n")
                if nl >= 0:
                    line = bytes(buf[:nl])
                    break
                if len(buf) > _MAX_RESPONSE_BYTES:
                    raise ToolError("MCP 代理响应超过大小限制")
                remaining = deadline - time.monotonic()
                if remaining <= 0:
                    raise ToolError("等待 MCP 代理响应超时，未自动重试")
                sock.settimeout(min(remaining, _DEFAULT_IO_SLICE_SEC))
                try:
                    chunk = sock.recv(65536)
                except socket.timeout:
                    continue
                if not chunk:
                    if not buf:
                        raise ToolError("MCP 代理返回空响应")
                    line = bytes(buf)
                    break
                buf.extend(chunk)
        except ToolError:
            raise
        except OSError as exc:
            self._require_not_cancelled()
            raise ToolError(f"MCP 代理通信失败: {exc.__class__.__name__}") from None
        finally:
            _close_socket_quietly(sock)
        if not line.strip():
            raise ToolError("MCP 代理返回空响应")
        try:
            resp = json.loads(line.decode("utf-8"))
        except (UnicodeDecodeError, ValueError):
            raise ToolError("MCP 代理响应不是有效 JSON") from None
        if not isinstance(resp, dict) or resp.get("jsonrpc") != "2.0" or resp.get("id") != req_id:
            raise ToolError("MCP 代理响应协议或 ID 不匹配")
        if resp.get("error") is not None:
            err_obj = resp.get("error")
            msg = err_obj.get("message") if isinstance(err_obj, dict) else err_obj
            raise ToolError(f"MCP 代理错误: {msg or '调用失败'}")
        if "result" not in resp:
            raise ToolError("MCP 代理响应缺少 result")
        return resp["result"]

    def _alma_http_json(
        self,
        port: int,
        method: str,
        path: str,
        body: Optional[Dict[str, Any]] = None,
    ) -> Dict[str, Any]:
        self._require_not_cancelled()
        conn = http.client.HTTPConnection("127.0.0.1", port, timeout=self._timeout)
        done = threading.Event()
        headers = {
            "Accept": "application/json",
            "Host": f"127.0.0.1:{port}",
            "Connection": "close",
        }
        payload_bytes: Optional[bytes] = None
        if body is not None:
            payload_bytes = json.dumps(body, ensure_ascii=False, separators=(",", ":")).encode("utf-8")
            headers["Content-Type"] = "application/json"

        def _watch_cancel() -> None:
            while not done.wait(0.05):
                if self._cancel is not None and self._cancel.is_set():
                    current_sock = conn.sock
                    if current_sock is not None:
                        _close_socket_quietly(current_sock)
                    return

        watcher: Optional[threading.Thread] = None
        if self._cancel is not None:
            watcher = threading.Thread(target=_watch_cancel, daemon=True)
            watcher.start()
        try:
            self._require_not_cancelled()
            conn.request(method, path, body=payload_bytes, headers=headers)
            self._require_not_cancelled()
            resp = conn.getresponse()
            if 300 <= resp.status < 400:
                raise ToolError(f"拒绝本机 Alma 接口重定向（HTTP {resp.status}）")
            raw = resp.read(_MAX_RESPONSE_BYTES + 1)
            if len(raw) > _MAX_RESPONSE_BYTES:
                raise ToolError("本机 Alma 接口响应超过大小限制")
            status = resp.status
        except ToolError:
            raise
        except socket.timeout:
            self._require_not_cancelled()
            raise ToolError("请求本机 Alma 工具接口超时，未自动重试") from None
        except OSError as exc:
            self._require_not_cancelled()
            raise ToolError(f"请求本机 Alma 工具接口失败: {exc.__class__.__name__}") from None
        except http.client.HTTPException as exc:
            self._require_not_cancelled()
            raise ToolError(f"本机 Alma HTTP 协议异常: {exc.__class__.__name__}") from None
        finally:
            done.set()
            _close_socket_quietly(conn.sock)
            try:
                conn.close()
            except OSError:
                pass
            if watcher is not None:
                watcher.join(timeout=0.5)
        self._require_not_cancelled()
        if not raw or not raw.strip():
            raise ToolError("本机 Alma 工具接口返回空响应")
        try:
            data = json.loads(raw.decode("utf-8"))
        except (UnicodeDecodeError, ValueError):
            raise ToolError("本机 Alma 工具接口返回非 JSON 内容") from None
        if not isinstance(data, dict):
            raise ToolError("本机 Alma 工具接口响应格式非法")
        if status != 200 or data.get("isError") is True or data.get("error"):
            err_msg = data.get("error") or f"HTTP {status}"
            raise ToolError(f"Alma 工具接口返回错误: {err_msg}")
        return data

    def _alma_http_get_any(self, port: int, path: str) -> Any:
        """只读请求本机 Alma 接口，允许返回 JSON 对象或数组。"""
        self._require_not_cancelled()
        conn = http.client.HTTPConnection("127.0.0.1", port, timeout=min(self._timeout, 10.0))
        try:
            conn.request("GET", path, headers={"Accept": "application/json", "Host": f"127.0.0.1:{port}", "Connection": "close"})
            resp = conn.getresponse()
            if resp.status != 200:
                return None
            raw = resp.read(_MAX_RESPONSE_BYTES + 1)
            if not raw or len(raw) > _MAX_RESPONSE_BYTES:
                return None
            return json.loads(raw.decode("utf-8"))
        except (OSError, http.client.HTTPException, UnicodeDecodeError, ValueError):
            return None
        finally:
            _close_socket_quietly(conn.sock)
            try:
                conn.close()
            except OSError:
                pass

    def _load_provider_direct_servers(self) -> List[Dict[str, Any]]:
        """从本机 Alma 读取 geminidock-local 已勾选的 acpMcpServerIds，补齐未下发的白名单 stdio MCP。"""
        if self._alma_api_port is None or not self._direct_allowlist:
            return []
        providers = self._alma_http_get_any(self._alma_api_port, "/api/providers")
        if not isinstance(providers, list):
            return []
        provider = next(
            (item for item in providers if isinstance(item, dict) and item.get("id") == "geminidock-local"),
            None,
        )
        if not isinstance(provider, dict):
            return []
        raw_ids = provider.get("acpMcpServerIds")
        if not isinstance(raw_ids, list) or not raw_ids:
            return []
        existing_names = {spec["name"] for spec in self._direct_server_specs}
        candidates: List[Dict[str, Any]] = []
        for mcp_id in raw_ids:
            if not isinstance(mcp_id, str) or mcp_id not in self._direct_allowlist or mcp_id in existing_names:
                continue
            if not _AGENT_ID_RE.fullmatch(mcp_id):
                continue
            detail = self._alma_http_get_any(self._alma_api_port, f"/api/mcp-servers/{mcp_id}")
            if not isinstance(detail, dict) or detail.get("enabled") is False:
                continue
            cfg = detail.get("config")
            if not isinstance(cfg, dict) or cfg.get("enabled") is False or cfg.get("disabled") is True:
                continue
            command = cfg.get("command")
            if not isinstance(command, str) or not command.strip():
                continue
            raw_env = cfg.get("env")
            env_list: List[Dict[str, str]] = []
            if isinstance(raw_env, dict):
                env_list = [{"name": str(k), "value": str(v)} for k, v in raw_env.items()]
            elif isinstance(raw_env, list):
                env_list = raw_env
            candidates.append(
                {
                    "name": mcp_id,
                    "command": command,
                    "args": cfg.get("args") if isinstance(cfg.get("args"), list) else [],
                    "env": env_list,
                }
            )
            existing_names.add(mcp_id)
        if not candidates:
            return []
        return _parse_direct_stdio_servers(candidates, self._direct_allowlist)

    def _ensure_catalog(self) -> None:
        with self._lock:
            if self._catalog_loaded:
                return
        self._require_not_cancelled()
        mcp_tools: Dict[str, Dict[str, Any]] = {}
        direct_routes: Dict[str, str] = {}
        if self._proxy_port is not None:
            raw_tools = self._proxy_rpc("getTools")
            if not isinstance(raw_tools, list):
                raise ToolError("MCP 代理 getTools 返回格式非法")
            for item in raw_tools:
                entry = _normalize_tool_definition(item)
                name = entry["name"]
                if name in _BUILTIN_TOOL_NAMES:
                    raise ToolError(f"MCP 工具名与内置工具冲突: {name}")
                if name in mcp_tools:
                    raise ToolError(f"MCP 代理返回重复工具名: {name}")
                mcp_tools[name] = entry
        extra_direct_specs = self._load_provider_direct_servers()
        if extra_direct_specs:
            with self._lock:
                existing = {spec["name"] for spec in self._direct_server_specs}
                for spec in extra_direct_specs:
                    if spec["name"] not in existing:
                        self._direct_server_specs.append(spec)
                        existing.add(spec["name"])
        for spec in list(self._direct_server_specs):
            server_name = spec["name"]
            raw_tools = self._get_direct_client(server_name).list_tools()
            for item in raw_tools:
                entry = _normalize_tool_definition(item)
                name = entry["name"]
                if name in _BUILTIN_TOOL_NAMES:
                    raise ToolError(f"直连 MCP 工具名与内置工具冲突: {name}")
                if name in mcp_tools:
                    raise ToolError(f"直连 MCP {server_name} 返回重复工具名: {name}")
                mcp_tools[name] = entry
                direct_routes[name] = server_name
        builtin_tools: Dict[str, Dict[str, Any]] = {}
        if self._builtin_disabled_reason is None and self._api_port is not None:
            data = self._alma_http_json(self._api_port, "GET", "/api/tools/list")
            raw_list = data.get("tools")
            if not isinstance(raw_list, list):
                raise ToolError("Alma /api/tools/list 缺少 tools 列表")
            chosen = self._chosen()
            for item in raw_list:
                if not isinstance(item, dict):
                    continue
                name = item.get('name')
                if not isinstance(name, str) or name not in chosen:
                    continue
                entry = _normalize_tool_definition(item)
                if name == 'Task':
                    experts = self._expert_ids()
                    if not experts:
                        continue
                    entry['description'] = '委派给已绑定其他模型的 Alma 专家，执行前需确认，可能消耗额度。'
                    entry['inputSchema'] = {'type':'object','required':['agent_id','description','prompt'],
                        'properties':{'agent_id':{'type':'string','enum':experts}, 'description':{'type':'string'}, 'prompt':{'type':'string'}}}
                builtin_tools[name] = entry
        with self._lock:
            if not self._catalog_loaded:
                self._mcp_tools = mcp_tools
                self._direct_tool_routes = direct_routes
                self._builtin_tools = builtin_tools
                self._catalog_loaded = True

    def catalog(self) -> Dict[str, Dict[str, Any]]:
        """返回当前会话允许开放的工具目录副本，值为 {name, description, inputSchema}。"""
        self._ensure_catalog()
        with self._lock:
            combined: Dict[str, Dict[str, Any]] = {}
            for name, entry in self._mcp_tools.items():
                combined[name] = copy.deepcopy(entry)
            for name, entry in self._builtin_tools.items():
                if name not in combined:
                    combined[name] = copy.deepcopy(entry)
            return combined

    def _resolve_safe_path(self, raw_path: str, *, allow_root: bool) -> Path:
        if not isinstance(raw_path, str) or not raw_path or _has_control_chars(raw_path):
            raise ToolError("文件路径不能为空或包含控制字符")
        if "\\" in raw_path:
            raise ToolError("文件路径禁止包含反斜杠")
        if raw_path.startswith("~"):
            raise ToolError("文件路径禁止使用家目录展开")
        lexical_parts = [seg for seg in raw_path.split("/") if seg and seg != "."]
        for seg in lexical_parts:
            if seg == "..":
                raise ToolError("文件路径禁止包含穿越段 ..")
            if _is_sensitive_segment(seg):
                raise ToolError("禁止访问敏感文件、.gemini-task 或桥接文件")
        candidate = Path(raw_path)
        if candidate.is_absolute():
            raw_abs = Path(os.path.normpath(str(candidate)))
            try:
                raw_rel = raw_abs.relative_to(self._project_root)
            except ValueError:
                raise ToolError("文件路径超出当前项目工作区") from None
        else:
            raw_rel = Path(*lexical_parts) if lexical_parts else Path(".")
        pre_cursor = self._project_root
        for part in raw_rel.parts:
            if part in ("", "."):
                continue
            if _is_sensitive_segment(part):
                raise ToolError("禁止访问敏感文件、.gemini-task 或桥接文件")
            pre_cursor = pre_cursor / part
            if pre_cursor.is_symlink():
                raise ToolError("禁止通过符号链接访问文件")
        full = pre_cursor
        try:
            resolved = full.resolve(strict=False)
        except OSError:
            raise ToolError("无法解析文件路径") from None
        if not resolved.is_relative_to(self._project_root):
            raise ToolError("文件路径超出当前项目工作区")
        if resolved == self._project_root and not allow_root:
            raise ToolError("目标路径必须指向项目内的具体文件")
        rel_parts = resolved.relative_to(self._project_root).parts
        cursor = self._project_root
        for part in rel_parts:
            if _is_sensitive_segment(part):
                raise ToolError("禁止访问敏感文件、.gemini-task 或桥接文件")
            cursor = cursor / part
            if cursor.is_symlink():
                raise ToolError("禁止通过符号链接访问文件")
        return resolved

    def _reject_unknown_keys(self, args: Dict[str, Any], allowed: frozenset, tool_name: str) -> None:
        extras = sorted(k for k in args if k not in allowed)
        if extras:
            raise ToolError(f"{tool_name} 不允许参数: {extras[0]}")

    def _prepare_read(self, args: Dict[str, Any]) -> Dict[str, Any]:
        self._reject_unknown_keys(args, frozenset({"file_path", "offset", "limit"}), "Read")
        if "file_path" not in args:
            raise ToolError("Read 缺少 file_path")
        target = self._resolve_safe_path(args["file_path"], allow_root=False)
        if target.exists() and target.is_dir():
            raise ToolError("Read 目标不能是目录")
        out: Dict[str, Any] = {"file_path": str(target)}
        if "offset" in args and args["offset"] is not None:
            offset = args["offset"]
            if not _is_strict_int(offset) or offset < 0:
                raise ToolError("Read offset 必须是非负整数")
            out["offset"] = offset
        else:
            out["offset"] = 1
        if "limit" in args and args["limit"] is not None:
            limit = args["limit"]
            if not _is_strict_int(limit) or not (1 <= limit <= 10000):
                raise ToolError("Read limit 必须是 1 到 10000 的整数")
            out["limit"] = limit
        return out

    def _prepare_write(self, args: Dict[str, Any]) -> Dict[str, Any]:
        self._reject_unknown_keys(args, frozenset({"file_path", "content", "create_directories"}), "Write")
        if "file_path" not in args or "content" not in args:
            raise ToolError("Write 缺少 file_path 或 content")
        target = self._resolve_safe_path(args["file_path"], allow_root=False)
        if target.exists() and target.is_dir():
            raise ToolError("Write 目标不能是目录")
        content = args["content"]
        if not isinstance(content, str):
            raise ToolError("Write content 必须是字符串")
        if len(content.encode("utf-8")) > _MAX_CONTENT_BYTES:
            raise ToolError("Write content 超过大小限制")
        create_dirs = args.get("create_directories", True)
        if not isinstance(create_dirs, bool):
            raise ToolError("Write create_directories 必须是布尔值")
        return {"file_path": str(target), "content": content, "create_directories": create_dirs}

    def _prepare_edit(self, args: Dict[str, Any]) -> Dict[str, Any]:
        self._reject_unknown_keys(
            args, frozenset({"file_path", "old_string", "new_string", "replace_all"}), "Edit"
        )
        if "file_path" not in args or "old_string" not in args:
            raise ToolError("Edit 缺少 file_path 或 old_string")
        target = self._resolve_safe_path(args["file_path"], allow_root=False)
        if target.exists() and target.is_dir():
            raise ToolError("Edit 目标不能是目录")
        old_string = args["old_string"]
        if not isinstance(old_string, str) or not old_string:
            raise ToolError("Edit old_string 必须是非空字符串")
        new_string = args.get("new_string", "")
        if not isinstance(new_string, str):
            raise ToolError("Edit new_string 必须是字符串")
        if len(old_string.encode("utf-8")) > _MAX_CONTENT_BYTES or len(new_string.encode("utf-8")) > _MAX_CONTENT_BYTES:
            raise ToolError("Edit 文本超过大小限制")
        replace_all = args.get("replace_all", False)
        if not isinstance(replace_all, bool):
            raise ToolError("Edit replace_all 必须是布尔值")
        return {
            "file_path": str(target),
            "old_string": old_string,
            "new_string": new_string,
            "replace_all": replace_all,
        }

    def _prepare_glob(self, args: Dict[str, Any]) -> Dict[str, Any]:
        self._reject_unknown_keys(args, frozenset({"pattern", "path", "limit", "includeStats"}), "Glob")
        if "pattern" not in args:
            raise ToolError("Glob 缺少 pattern")
        pattern = _validate_pattern_text(args["pattern"], "pattern")
        raw_path = args.get("path", ".")
        target = self._resolve_safe_path(raw_path, allow_root=True)
        limit = args.get("limit", 200)
        if not _is_strict_int(limit) or not (1 <= limit <= 2000):
            raise ToolError("Glob limit 必须是 1 到 2000 的整数")
        include_stats = args.get("includeStats", True)
        if not isinstance(include_stats, bool):
            raise ToolError("Glob includeStats 必须是布尔值")
        return {
            "pattern": pattern,
            "path": str(target),
            "limit": limit,
            "includeStats": include_stats,
        }

    def _prepare_grep(self, args: Dict[str, Any]) -> Dict[str, Any]:
        allowed = frozenset(
            {
                "pattern",
                "path",
                "glob",
                "type",
                "output_mode",
                "-i",
                "-n",
                "-A",
                "-B",
                "-C",
                "multiline",
                "head_limit",
                "offset",
            }
        )
        self._reject_unknown_keys(args, allowed, "Grep")
        if "pattern" not in args:
            raise ToolError("Grep 缺少 pattern")
        pattern = args["pattern"]
        if not isinstance(pattern, str) or not pattern or _has_control_chars(pattern, allow_newlines=True):
            raise ToolError("Grep pattern 必须是非空字符串")
        raw_path = args.get("path", ".")
        target = self._resolve_safe_path(raw_path, allow_root=True)
        out: Dict[str, Any] = {"pattern": pattern, "path": str(target)}
        if "glob" in args and args["glob"] is not None:
            out["glob"] = _validate_pattern_text(args["glob"], "glob")
        if "type" in args and args["type"] is not None:
            file_type = args["type"]
            if not isinstance(file_type, str) or not _SKILL_NAME_RE.fullmatch(file_type):
                raise ToolError("Grep type 非法")
            out["type"] = file_type
        output_mode = args.get("output_mode", "files_with_matches")
        if not isinstance(output_mode, str) or output_mode not in _GREP_OUTPUT_MODES:
            raise ToolError("Grep output_mode 非法")
        out["output_mode"] = output_mode
        for flag in ("-i", "-n", "multiline"):
            if flag in args and args[flag] is not None:
                if not isinstance(args[flag], bool):
                    raise ToolError(f"Grep {flag} 必须是布尔值")
                out[flag] = args[flag]
        for key in ("-A", "-B", "-C", "offset"):
            if key in args and args[key] is not None:
                val = args[key]
                if not _is_strict_int(val) or val < 0:
                    raise ToolError(f"Grep {key} 必须是非负整数")
                out[key] = val
        if "head_limit" in args and args["head_limit"] is not None:
            val = args["head_limit"]
            if not _is_strict_int(val) or val < 1:
                raise ToolError("Grep head_limit 必须是正整数")
            out["head_limit"] = val
        return out

    def _prepare_bash(self, args: Dict[str, Any]) -> Dict[str, Any]:
        if self._project_root == _MYALMA_ROOT:
            raise ToolError("Bash 必须运行在独立工作区目录")
        self._reject_unknown_keys(
            args, frozenset({"command", "description", "timeout_ms", "timeout", "run_in_background"}), "Bash"
        )
        command = args.get("command")
        if not isinstance(command, str) or not command.strip() or "\x00" in command:
            raise ToolError("Bash command 必须是非空且不含空字节的字符串")
        description = args.get("description")
        if not isinstance(description, str) or not description.strip() or _has_control_chars(description):
            raise ToolError("Bash description 必须是非空字符串")
        run_bg = args.get("run_in_background", False)
        if run_bg is not False:
            raise ToolError("禁止后台运行 Bash")
        prefix = f"cd -- {shlex.quote(str(self._project_root))} && (\n"
        suffix = "\n)"
        normalized_cmd = command if (command.startswith(prefix) and command.endswith(suffix)) else f"{prefix}{command}{suffix}"
        out: Dict[str, Any] = {
            "command": normalized_cmd,
            "description": description.strip(),
            "run_in_background": False,
        }
        timeout_ms = args.get("timeout_ms")
        if timeout_ms is None and args.get("timeout") is not None:
            raw_t = args["timeout"]
            if isinstance(raw_t, str) and _FLOAT_STR_RE.fullmatch(raw_t.strip()):
                raw_t = float(raw_t.strip())
            if not _is_strict_number(raw_t) or float(raw_t) <= 0:
                raise ToolError("Bash timeout 非法")
            timeout_ms = int(round(float(raw_t) * 1000)) if float(raw_t) < 1000 else int(round(float(raw_t)))
            timeout_ms = min(timeout_ms, _MAX_BASH_TIMEOUT_MS)
        if timeout_ms is not None:
            if not _is_strict_int(timeout_ms) or not (_MIN_BASH_TIMEOUT_MS <= timeout_ms <= _MAX_BASH_TIMEOUT_MS):
                raise ToolError(f"Bash timeout_ms 必须是 {_MIN_BASH_TIMEOUT_MS} 到 {_MAX_BASH_TIMEOUT_MS} 的整数")
            out["timeout_ms"] = timeout_ms
        return out

    def _prepare_skill(self, args: Dict[str, Any]) -> Dict[str, Any]:
        self._reject_unknown_keys(args, frozenset({"skill"}), "Skill")
        skill = args.get("skill")
        if not isinstance(skill, str) or not _SKILL_NAME_RE.fullmatch(skill):
            raise ToolError("Skill 名称非法")
        return {"skill": skill}

    def _prepare_task_handoff(self, raw_handoff: Any) -> Dict[str, Any]:
        if not isinstance(raw_handoff, dict):
            raise ToolError("Task handoff 必须是对象")
        allowed = frozenset(
            {"goal", "context", "constraints", "deliverable", "acceptanceCriteria", "artifactRefs", "writeBack"}
        )
        self._reject_unknown_keys(raw_handoff, allowed, "Task.handoff")
        out: Dict[str, Any] = {}
        for key in ("goal", "deliverable"):
            if key in raw_handoff and raw_handoff[key] is not None:
                val = raw_handoff[key]
                if not isinstance(val, str) or not val.strip():
                    raise ToolError(f"Task handoff.{key} 必须是非空字符串")
                out[key] = val.strip()
        for key in ("context", "constraints", "acceptanceCriteria", "artifactRefs"):
            if key in raw_handoff and raw_handoff[key] is not None:
                val = raw_handoff[key]
                if not isinstance(val, list) or not all(isinstance(x, str) and x.strip() for x in val):
                    raise ToolError(f"Task handoff.{key} 必须是非空字符串数组")
                out[key] = [x.strip() for x in val]
        if "writeBack" in raw_handoff and raw_handoff["writeBack"] is not None:
            wb = raw_handoff["writeBack"]
            if not isinstance(wb, str) or wb not in _TASK_WRITE_BACKS:
                raise ToolError("Task handoff.writeBack 非法")
            out["writeBack"] = wb
        return out

    def _prepare_task(self, args: Dict[str, Any]) -> Dict[str, Any]:
        if "model" in args:
            raise ToolError("Task 禁止指定模型")
        if "resume" in args:
            raise ToolError("Task 禁止 resume")
        if "toolCallId" in args:
            raise ToolError("Task 禁止由模型指定 toolCallId")
        if args.get("run_in_background", False) is not False:
            raise ToolError("Task 禁止后台执行")
        allowed = frozenset(
            {"description", "prompt", "subagent_type", "agent_id", "reasoning_effort", "max_steps", "run_in_background", "handoff"}
        )
        self._reject_unknown_keys(args, allowed, "Task")
        description = args.get("description")
        if not isinstance(description, str) or _has_control_chars(description):
            raise ToolError("Task description 必须是字符串")
        desc = description.strip()
        if not (3 <= len(desc) <= 80):
            raise ToolError("Task description 长度必须是 3 到 80")
        prompt = args.get("prompt")
        if not isinstance(prompt, str) or not prompt.strip() or "\x00" in prompt:
            raise ToolError("Task prompt 必须是非空字符串")
        out: Dict[str, Any] = {
            "description": desc,
            "prompt": prompt.strip(),
            "run_in_background": False,
        }
        subagent_type = args.get("subagent_type")
        agent_id = args.get("agent_id")
        if subagent_type is not None:
            if not isinstance(subagent_type, str) or subagent_type not in _TASK_SUBAGENT_TYPES:
                raise ToolError("Task subagent_type 非法")
            out["subagent_type"] = subagent_type
        if agent_id is not None:
            if not isinstance(agent_id, str) or not _AGENT_ID_RE.fullmatch(agent_id):
                raise ToolError("Task agent_id 非法")
            lower_agent = agent_id.lower()
            if "gemini" in lower_agent:
                raise ToolError("禁止将任务再次委派给 Gemini")
            out["agent_id"] = agent_id
        if 'subagent_type' in out or agent_id not in self._expert_ids():
            raise ToolError('只允许选择本机已启用且独立绑定其他模型的专家')
        if "reasoning_effort" in args and args["reasoning_effort"] is not None:
            effort = args["reasoning_effort"]
            if not isinstance(effort, str) or effort not in _TASK_REASONING_EFFORTS:
                raise ToolError("Task reasoning_effort 非法")
            out["reasoning_effort"] = effort
        if "max_steps" in args and args["max_steps"] is not None:
            max_steps = args["max_steps"]
            if not _is_strict_int(max_steps) or not (10 <= max_steps <= 500):
                raise ToolError("Task max_steps 必须是 10 到 500 的整数")
            out["max_steps"] = max_steps
        if "handoff" in args and args["handoff"] is not None:
            out["handoff"] = self._prepare_task_handoff(args["handoff"])
        return out

    def _prepare_internal(self, name: Any, args: Any) -> Tuple[str, Dict[str, Any]]:
        self._require_not_cancelled()
        if not isinstance(name, str) or not name or name != name.strip() or _has_control_chars(name):
            raise ToolError("工具名称非法")
        self._ensure_catalog()
        cloned_args = _clone_and_check_args(args)
        with self._lock:
            mcp_entry = self._mcp_tools.get(name)
            builtin_entry = self._builtin_tools.get(name)
        if mcp_entry is not None:
            _validate_against_schema(cloned_args, mcp_entry.get("inputSchema"))
            return "mcp", cloned_args
        if name in _BUILTIN_TOOL_NAMES:
            self._require_builtin_context()
            if builtin_entry is None:
                raise ToolError(f"当前 Alma 会话未开放内置工具: {name}")
            handlers = {
                "Read": self._prepare_read,
                "Write": self._prepare_write,
                "Edit": self._prepare_edit,
                "Glob": self._prepare_glob,
                "Grep": self._prepare_grep,
                "Bash": self._prepare_bash,
                "Skill": self._prepare_skill,
                "Task": self._prepare_task,
            }
            return "builtin", handlers[name](cloned_args)
        raise ToolError(f"工具未在当前会话开放: {name}")

    def prepare(self, name: str, args: Any) -> Dict[str, Any]:
        """校验并规范化工具参数，返回可安全用于审批展示的独立字典。"""
        _, normalized = self._prepare_internal(name, args)
        return normalized

    def invoke(self, name: str, args: Any, call_id: str) -> str:
        """在调用方完成审批后复核边界并单次执行工具，禁止重放。"""
        if not isinstance(call_id, str) or not call_id or call_id != call_id.strip():
            raise ToolError("call_id 必须是非空且无首尾空白的字符串")
        if _has_control_chars(call_id) or len(call_id) > _MAX_CALL_ID_CHARS:
            raise ToolError("call_id 格式或长度非法")
        route, normalized = self._prepare_internal(name, args)
        self._require_not_cancelled()
        if self._thread_id:
            self._require_builtin_context()
        if route == 'builtin' and name not in self._chosen():
            raise ToolError('本轮已取消该工具')
        if route == "mcp":
            with self._lock:
                if call_id in self._used_call_ids:
                    raise ToolError("检测到重复 call_id，已拒绝重放")
                self._used_call_ids.add(call_id)
                direct_server = self._direct_tool_routes.get(name)
            if direct_server is not None:
                result = self._get_direct_client(direct_server).call_tool(name, normalized)
            else:
                result = self._proxy_rpc("callHandler", {"name": name, "args": normalized})
            return _format_tool_result(result)
        api_port, thread_id, message_id = self._require_builtin_context()
        if name == "Task":
            context: Dict[str, Any] = {
                "threadId": thread_id,
                "messageId": message_id,
                "source": _NATIVE_TASK_SOURCE,
                "toolCallId": call_id,
            }
        else:
            context = {
                "threadId": thread_id,
                "messageId": message_id,
                "source": _BUILTIN_SOURCE,
            }
        with self._lock:
            if call_id in self._used_call_ids:
                raise ToolError("检测到重复 call_id，已拒绝重放")
            self._used_call_ids.add(call_id)
        data = self._alma_http_json(
            api_port,
            "POST",
            "/api/tools/invoke",
            {"name": name, "args": normalized, "context": context},
        )
        return _format_tool_result(data.get("result"))
