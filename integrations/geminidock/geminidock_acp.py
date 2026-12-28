#!/usr/bin/env python3
"""GeminiDock stdio ACP 代理（兼容 Python 3.9 标准库）。"""

from __future__ import annotations

import json
import os
import re
import signal
import sys
import threading
import uuid
from dataclasses import dataclass, field
from typing import Any, Callable, Dict, List, Optional, Sequence, Tuple

PROTOCOL_VERSION = 1
DEFAULT_MODEL_ID = "gemini-app"
DEFAULT_MODEL_NAME = "Gemini App (Default)"
MODEL_NAME_PREFIX = "Gemini App · "
SELF_CHECK_TEXT = "GeminiDock 自检"
AGENT_NAME = "geminidock-acp"
AGENT_VERSION = "1.0.0"

PARSE_ERROR = -32700
INVALID_REQUEST = -32600
METHOD_NOT_FOUND = -32601
INVALID_PARAMS = -32602
INTERNAL_ERROR = -32603
RESOURCE_NOT_FOUND = -32002

BackendRunner = Callable[
    [str, str, str, Optional[str], threading.Event, Callable[[str], None]],
    Tuple[str, str],
]

_TAG_BLOCK_PATTERNS = [
    re.compile(r"<system-reminder\b[^>]*>.*?</system-reminder>", re.IGNORECASE | re.DOTALL),
    re.compile(r"<reminder\b[^>]*>.*?</reminder>", re.IGNORECASE | re.DOTALL),
    re.compile(r"<managed_agent_profile\b[^>]*>.*?</managed_agent_profile>", re.IGNORECASE | re.DOTALL),
    re.compile(r"<managed_agent_catalog\b[^>]*>.*?</managed_agent_catalog>", re.IGNORECASE | re.DOTALL),
    re.compile(r"<available_skills\b[^>]*>.*?</available_skills>", re.IGNORECASE | re.DOTALL),
    re.compile(r"<other_skills\b[^>]*>.*?</other_skills>", re.IGNORECASE | re.DOTALL),
    re.compile(r"<environment\b[^>]*>.*?</environment>", re.IGNORECASE | re.DOTALL),
    re.compile(r"<notification_protocol\b[^>]*>.*?</notification_protocol>", re.IGNORECASE | re.DOTALL),
    re.compile(r"<user_memory\b[^>]*>.*?</user_memory>", re.IGNORECASE | re.DOTALL),
    re.compile(r"<relevant_memories\b[^>]*>.*?</relevant_memories>", re.IGNORECASE | re.DOTALL),
    re.compile(r"<memories\b[^>]*>.*?</memories>", re.IGNORECASE | re.DOTALL),
    re.compile(r"<memory\b[^>]*>.*?</memory>", re.IGNORECASE | re.DOTALL),
]

_HISTORY_RESET_PREFIXES = ("Assistant: ", "Result: ", "[Tool Call: ")

_DROP_WHOLE_BLOCK_PREFIXES = (
    "System: ",
    "[Background update posted in this thread while idle",
    "[Thread notice — posted by an outside process",
    "[Thread notice - posted by an outside process",
    "FILE-BASED MEMORY —",
    "FILE-BASED MEMORY -",
    "USER PROFILE (",
    "SECURITY RULES (",
    "EMOTION SYSTEM —",
    "EMOTION SYSTEM -",
    "FATIGUE —",
    "FATIGUE -",
    "SELFIE ALBUM —",
    "SELFIE ALBUM -",
    "ACTIVE TASKS —",
    "ACTIVE TASKS -",
    "THREAD ID - Your current thread ID is:",
    "SYSTEM INFO - ",
    "WORKING DIRECTORY - ",
    "POWERED BY ALMA",
    "HEADLESS RUN —",
    "HEADLESS RUN -",
    "OUTPUTS CONVENTION",
)

_LEADING_HOST_NOTE_RE = re.compile(
    r"^(?:\[Message sent-at:[^\]\n]*\]|\[This message arrived while you were busy[^\]\n]*\])\s*",
    re.IGNORECASE,
)

_LEADING_SYSTEM_BRACKET_RE = re.compile(r"^\[System:[^\]]*\]\s*", re.DOTALL)

_HOST_SECTION_HEAD_RE = re.compile(
    r"^(?:FILE-BASED MEMORY|USER PROFILE|SECURITY RULES|EMOTION SYSTEM|FATIGUE|SELFIE ALBUM|"
    r"ACTIVE TASKS|THREAD ID|SYSTEM INFO|WORKING DIRECTORY|POWERED BY ALMA|HEADLESS RUN|"
    r"OUTPUTS CONVENTION)\b",
    re.IGNORECASE,
)

_DELEGATION_TAG_RE = re.compile(
    r"<(?:managed_agent_profile|managed_agent_catalog)\b[^>]*>", re.IGNORECASE
)

_TASK_MARKER_RE = re.compile(r"(?:^|\n)[ \t]*Task to complete:[ \t]*(?:\n|$)")
_SELF_CHECK_HANDOFF_RE = re.compile(r"\r?\n[ \t]*<handoff\b", re.IGNORECASE)

_SECRET_PATTERNS: List[Tuple[re.Pattern, Any]] = [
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
            r"(?i)\b(api[_-]?key|access[_-]?token|refresh[_-]?token|secret[_-]?key|client[_-]?secret|password|auth[_-]?token)\b(\s*[:=]\s*[\"']?)([^\s\"'`,;]{8,})"
        ),
        r"\1\2[REDACTED]",
    ),
]


class AcpError(Exception):
    """可序列化为 JSON-RPC 错误对象的协议异常。"""

    def __init__(self, code: int, message: str, data: Optional[Any] = None) -> None:
        super().__init__(message)
        self.code = code
        self.message = message
        self.data = data


@dataclass
class SessionState:
    """单个 ACP 会话的隔离状态。"""

    session_id: str
    cwd: str
    model: str = DEFAULT_MODEL_ID
    available_models: Tuple[str, ...] = ()
    tool_servers: list = field(default_factory=list, repr=False)
    selection_failed: bool = False
    conv_id: Optional[str] = None
    busy: bool = False
    cancel_event: Optional[threading.Event] = None
    cancel_requested: bool = False
    generation: int = 0
    lock: threading.Lock = field(default_factory=threading.Lock)


def _has_control_chars(value: str) -> bool:
    return any(ord(ch) < 32 or ord(ch) == 127 for ch in value)


def _safe_model_detail(raw_model: str) -> str:
    return redact_secrets(raw_model[:120])


def format_model_name(model_id: str) -> str:
    """返回模型在 ACP 目录中的显示名称。"""
    if model_id == DEFAULT_MODEL_ID:
        return DEFAULT_MODEL_NAME
    return f"{MODEL_NAME_PREFIX}{model_id}"


def normalize_model_id(raw_model: str) -> str:
    """严格规范化模型标识，拒绝空值与非法字符。"""
    if not isinstance(raw_model, str):
        raise AcpError(INVALID_PARAMS, "Invalid params: modelId must be a string")
    if not raw_model or raw_model != raw_model.strip() or _has_control_chars(raw_model):
        detail = _safe_model_detail(raw_model)
        raise AcpError(INVALID_PARAMS, f"Invalid model ID: {detail!r}", {"modelId": detail})
    if raw_model == "default" or raw_model == DEFAULT_MODEL_ID:
        return DEFAULT_MODEL_ID
    return raw_model


def resolve_model_id(raw_model: str, available_models: Sequence[str]) -> str:
    """校验目标模型是否属于当前会话快照或默认值，禁止静默降级。"""
    model_id = normalize_model_id(raw_model)
    if model_id == DEFAULT_MODEL_ID or model_id in available_models:
        return model_id
    # Alma's Go chat host normalizes 'Helium' to 'helium', while Task retains
    # the advertised ID. Resolve a unique full name, never a prefix or substring.
    matches = [name for name in available_models if name.casefold() == model_id.casefold()]
    if len(matches) == 1:
        return matches[0]
    detail = _safe_model_detail(model_id)
    allowed = [DEFAULT_MODEL_ID, *available_models]
    raise AcpError(
        INVALID_PARAMS,
        f"Unknown or unavailable model: {detail}",
        {"modelId": detail, "availableModels": allowed},
    )


def _normalize_model_catalog(raw_models: Any) -> Tuple[str, ...]:
    """校验并保序去重模型发现结果，排除默认值。"""
    if not isinstance(raw_models, (list, tuple)):
        raise AcpError(
            INTERNAL_ERROR,
            "Invalid model catalog: dock_models.available_models() must return a list of strings",
        )
    result: List[str] = []
    seen = set()
    for item in raw_models:
        if not isinstance(item, str):
            raise AcpError(
                INTERNAL_ERROR,
                "Invalid model catalog: each model name must be a string",
            )
        if not item or item != item.strip() or _has_control_chars(item):
            detail = _safe_model_detail(item)
            raise AcpError(INTERNAL_ERROR, f"Invalid model catalog entry: {detail!r}")
        if item in (DEFAULT_MODEL_ID, "default") or item in seen:
            continue
        seen.add(item)
        result.append(item)
    return tuple(result)


def is_self_check_prompt(text: str) -> bool:
    """判断是否为 GeminiDock 本机自检指令（含带 <handoff> 的情形）。"""
    head = _SELF_CHECK_HANDOFF_RE.split(text, maxsplit=1)[0]
    return head.strip() == SELF_CHECK_TEXT


def backend_model_arg(session_model: str) -> str:
    """将 ACP 模型标识映射为 dock_backend.run_turn 的 model 参数。"""
    cleaned = session_model.strip()
    if not cleaned or cleaned == "default" or cleaned == DEFAULT_MODEL_ID:
        return ""
    return cleaned


def redact_secrets(text: str) -> str:
    """脱敏文本中的常见 API Key、Token、私钥与密码赋值。"""
    cleaned = text
    for pattern, replacement in _SECRET_PATTERNS:
        cleaned = pattern.sub(replacement, cleaned)
    return cleaned


def _strip_host_tags(text: str) -> str:
    cleaned = text
    for pattern in _TAG_BLOCK_PATTERNS:
        cleaned = pattern.sub("", cleaned)
    return cleaned


def _strip_leading_host_notes(text: str) -> str:
    cleaned = text.lstrip()
    while cleaned:
        m_note = _LEADING_HOST_NOTE_RE.match(cleaned)
        if m_note:
            cleaned = cleaned[m_note.end() :]
            continue
        m_sys = _LEADING_SYSTEM_BRACKET_RE.match(cleaned)
        if m_sys:
            cleaned = cleaned[m_sys.end() :]
            continue
        break
    return cleaned


def _drop_host_sections(text: str) -> str:
    paragraphs = re.split(r"\n{2,}", text)
    kept: List[str] = []
    for para in paragraphs:
        stripped = para.strip()
        if not stripped or _HOST_SECTION_HEAD_RE.match(stripped):
            continue
        kept.append(stripped)
    return "\n\n".join(kept)


def _is_history_reset_block(text: str) -> bool:
    return any(text.startswith(prefix) for prefix in _HISTORY_RESET_PREFIXES)


def _is_dropped_whole_block(text: str) -> bool:
    return any(text.startswith(prefix) for prefix in _DROP_WHOLE_BLOCK_PREFIXES) or text in (
        "System:",
        "Assistant:",
        "Result:",
    )


def extract_user_task_text(prompt_param: Any) -> str:
    """从 Alma ACP session/prompt 参数中提取本轮用户正文或明确委派任务，剔除宿主上下文与密钥。"""
    if isinstance(prompt_param, str):
        raw_blocks: List[str] = [prompt_param]
    elif isinstance(prompt_param, list):
        raw_blocks = [
            item["text"]
            for item in prompt_param
            if isinstance(item, dict) and item.get("type") == "text" and isinstance(item.get("text"), str)
        ]
    else:
        raise AcpError(INVALID_PARAMS, "Invalid params: prompt must be a content block list or string")

    # The host may reuse the selected ACP provider for transcript compaction.
    # Never treat a serialized conversation (including its timestamps) as a turn.
    for block in raw_blocks:
        if block.lstrip().startswith(('Here is the full conversation to compact.',
                                     'Merge the previous summary with the new conversation.')):
            raise AcpError(INVALID_PARAMS, 'GeminiDock 仅接收本轮请求，未转发自动摘要中的聊天记录。')

    # Alma can combine the entire memory preamble and current input in one block.
    # Never send any of the preamble if its end marker is absent or split.
    for index in range(len(raw_blocks) - 1, -1, -1):
        block = raw_blocks[index].lstrip()
        if block.startswith(('[Context:', '## Relevant Memories', '<context_summary>')):
            wrapped = '\n'.join(raw_blocks[index:])
            marks = list(re.finditer(r'(?m)^\[Message sent-at:[^\]\n]*\]', wrapped))
            if not marks:
                return ''
            raw_blocks = [wrapped[marks[-1].end():].lstrip()]
            break
        if _is_history_reset_block(block):
            raw_blocks = raw_blocks[index + 1:]
            break
    has_delegation_tags = any(bool(_DELEGATION_TAG_RE.search(b)) for b in raw_blocks)
    candidate_parts: List[str] = []
    for raw in raw_blocks:
        if _is_history_reset_block(raw):
            candidate_parts.clear()
            continue
        if _is_dropped_whole_block(raw):
            continue
        cleaned = _drop_host_sections(_strip_leading_host_notes(_strip_host_tags(raw)))
        if cleaned:
            candidate_parts.append(cleaned)

    joined = "\n\n".join(candidate_parts).strip()
    if not joined:
        return ""

    if has_delegation_tags or re.match(r"^[ \t]*Task to complete:[ \t]*(?:\n|$)", joined):
        matches = list(_TASK_MARKER_RE.finditer(joined))
        if matches:
            joined = joined[matches[-1].end() :].strip()

    joined = _strip_leading_host_notes(joined).strip()
    return redact_secrets(joined)


def load_backend() -> Tuple[BackendRunner, type]:
    """延迟加载用户提供的 dock_backend 模块。"""
    try:
        from dock_backend import DockError, run_turn  # type: ignore
    except Exception as exc:
        detail = redact_secrets(f"Failed to import dock_backend (run_turn, DockError): {exc}")
        raise AcpError(INTERNAL_ERROR, detail, {"details": detail, "errorType": exc.__class__.__name__}) from exc
    return run_turn, DockError


def load_available_models() -> Tuple[str, ...]:
    """运行时调用 dock_models.available_models 获取当前账号可用模型列表。"""
    try:
        from dock_models import available_models  # type: ignore
    except Exception as exc:
        detail = redact_secrets(f"Failed to import dock_models (available_models): {exc}")
        raise AcpError(INTERNAL_ERROR, detail, {"details": detail, "errorType": exc.__class__.__name__}) from exc
    try:
        raw_models = available_models()
    except AcpError:
        raise
    except Exception as exc:
        detail = redact_secrets(f"Failed to discover available models: {exc}")
        raise AcpError(INTERNAL_ERROR, detail, {"details": detail, "errorType": exc.__class__.__name__}) from exc
    return _normalize_model_catalog(raw_models)


def build_model_config_options(
    current_model: str,
    available_models: Sequence[str] = (),
) -> List[Dict[str, Any]]:
    """构造 Alma 识别的模型配置选项列表。"""
    options: List[Dict[str, Any]] = [
        {"value": DEFAULT_MODEL_ID, "name": DEFAULT_MODEL_NAME},
        *({"value": model_id, "name": format_model_name(model_id)} for model_id in available_models),
    ]
    return [
        {
            "id": "model",
            "name": "Model",
            "category": "model",
            "type": "select",
            "currentValue": current_model,
            "options": options,
        }
    ]


def build_models_block(
    current_model: str,
    available_models: Sequence[str] = (),
) -> Dict[str, Any]:
    """构造兼容旧版 ACP 客户端的 models 响应块。"""
    available: List[Dict[str, Any]] = [
        {"modelId": DEFAULT_MODEL_ID, "name": DEFAULT_MODEL_NAME},
        *({"modelId": model_id, "name": format_model_name(model_id)} for model_id in available_models),
    ]
    return {
        "currentModelId": current_model,
        "availableModels": available,
    }


def _extract_error_detail(exc: BaseException) -> str:
    text = str(exc).strip()
    return redact_secrets(text if text else exc.__class__.__name__)


class GeminiDockAcpServer:
    """管理多会话状态、并发 prompt 执行、取消与 JSON-RPC stdio 通信。"""

    def __init__(
        self,
        write_line: Callable[[Dict[str, Any]], None],
        backend_loader: Optional[Callable[[], Tuple[BackendRunner, type]]] = None,
        models_loader: Optional[Callable[[], Sequence[str]]] = None,
    ) -> None:
        self._write_line = write_line
        self.permissions = None
        if os.environ.get('GEMINIDOCK_ALMA_TOOLS') == '1':
            from dock_tools import Permissions
            self.permissions = Permissions(write_line)
        self._backend_loader = backend_loader or load_backend
        self._models_loader = models_loader or load_available_models
        self._sessions_lock = threading.Lock()
        self._sessions: Dict[str, SessionState] = {}
        self._workers_lock = threading.Lock()
        self._workers: List[threading.Thread] = []

    def _load_model_catalog(self) -> Tuple[str, ...]:
        try:
            raw_models = self._models_loader()
        except AcpError:
            raise
        except Exception as exc:
            detail = redact_secrets(f"Failed to discover available models: {exc}")
            raise AcpError(INTERNAL_ERROR, detail, {"details": detail, "errorType": exc.__class__.__name__}) from exc
        return _normalize_model_catalog(raw_models)

    def handle_message(self, msg: Any) -> None:
        """分发单条 JSON-RPC 消息（请求或通知）。"""
        if not isinstance(msg, dict):
            self._send_error(None, INVALID_REQUEST, "Invalid request: message must be a JSON object")
            return

        has_id = "id" in msg
        req_id = msg.get("id")
        method = msg.get("method")
        if has_id and 'method' not in msg and ('result' in msg or 'error' in msg):
            if self.permissions is not None:
                self.permissions.receive(msg)
            return
        if not isinstance(method, str) or not method:
            if has_id:
                self._send_error(req_id, INVALID_REQUEST, "Invalid request: missing method")
            return

        params = msg.get("params")
        if params is None:
            params = {}
        elif not isinstance(params, dict):
            if has_id:
                self._send_error(req_id, INVALID_PARAMS, "Invalid params: params must be an object")
            return

        if not has_id:
            self._handle_notification(method, params)
            return

        if method == "session/prompt":
            worker = threading.Thread(
                target=self._handle_prompt_request,
                args=(req_id, params),
                name=f"acp-prompt-{req_id}",
                daemon=True,
            )
            with self._workers_lock:
                self._workers = [t for t in self._workers if t.is_alive()]
                self._workers.append(worker)
            worker.start()
            return

        try:
            result = self._handle_sync_request(method, params)
            self._send_result(req_id, result)
        except AcpError as exc:
            self._send_error(req_id, exc.code, exc.message, exc.data)
        except Exception as exc:
            detail = _extract_error_detail(exc)
            self._send_error(
                req_id,
                INTERNAL_ERROR,
                f"Internal error: {detail}",
                {"details": detail, "errorType": exc.__class__.__name__},
            )

    def cancel_all(self) -> None:
        """向所有活跃会话发出取消信号。"""
        with self._sessions_lock:
            sessions = list(self._sessions.values())
        for session in sessions:
            with session.lock:
                if session.busy and session.cancel_event is not None:
                    session.cancel_requested = True
                    session.cancel_event.set()
                    session.conv_id = None

    def wait_workers(self, timeout: float = 1.0) -> None:
        """等待仍在收尾的工作线程短暂退出。"""
        with self._workers_lock:
            workers = list(self._workers)
        for worker in workers:
            if worker.is_alive():
                worker.join(timeout=timeout)

    def _send_result(self, req_id: Any, result: Any) -> None:
        self._write_line({"jsonrpc": "2.0", "id": req_id, "result": result})

    def _send_error(self, req_id: Any, code: int, message: str, data: Optional[Any] = None) -> None:
        err: Dict[str, Any] = {"code": code, "message": message}
        if data is not None:
            err["data"] = data
        self._write_line({"jsonrpc": "2.0", "id": req_id, "error": err})

    def _send_text_chunk(self, session_id: str, delta: str) -> None:
        if not delta:
            return
        self._write_line(
            {
                "jsonrpc": "2.0",
                "method": "session/update",
                "params": {
                    "sessionId": session_id,
                    "update": {
                        "sessionUpdate": "agent_message_chunk",
                        "content": {"type": "text", "text": delta},
                    },
                },
            }
        )

    def _get_session(self, params: Dict[str, Any]) -> SessionState:
        session_id = params.get("sessionId")
        if not isinstance(session_id, str) or not session_id:
            raise AcpError(INVALID_PARAMS, "Invalid params: sessionId is required")
        with self._sessions_lock:
            session = self._sessions.get(session_id)
        if session is None:
            raise AcpError(RESOURCE_NOT_FOUND, f"Session not found: {session_id}", {"sessionId": session_id})
        return session

    def _handle_notification(self, method: str, params: Dict[str, Any]) -> None:
        if method == "session/cancel":
            session_id = params.get("sessionId")
            if not isinstance(session_id, str) or not session_id:
                return
            with self._sessions_lock:
                session = self._sessions.get(session_id)
            if session is None:
                return
            with session.lock:
                session.cancel_requested = True
                session.conv_id = None
                if session.cancel_event is not None:
                    session.cancel_event.set()

    def _handle_sync_request(self, method: str, params: Dict[str, Any]) -> Dict[str, Any]:
        if method == "initialize":
            return {
                "protocolVersion": PROTOCOL_VERSION,
                "agentInfo": {"name": AGENT_NAME, "version": AGENT_VERSION},
                "agentCapabilities": {
                    "loadSession": False,
                    "promptCapabilities": {"image": False, "audio": False, "embeddedContext": False},
                    "sessionCapabilities": {"systemPrompt": {}},
                },
                "authMethods": [],
            }

        if method == "authenticate":
            return {}

        if method == "session/new":
            raw_cwd = params.get("cwd")
            if raw_cwd is None:
                cwd = os.getcwd()
            elif isinstance(raw_cwd, str) and raw_cwd.strip():
                cwd = raw_cwd
            else:
                raise AcpError(INVALID_PARAMS, "Invalid params: cwd must be a non-empty string")
            available_models = self._load_model_catalog()
            session_id = f"gd-{uuid.uuid4().hex}"
            session = SessionState(
                session_id=session_id,
                cwd=cwd,
                model=DEFAULT_MODEL_ID,
                available_models=available_models,
                tool_servers=[server for server in (params.get('mcpServers') or []) if isinstance(server, dict)],
            )
            with self._sessions_lock:
                self._sessions[session_id] = session
            return {
                "sessionId": session_id,
                "models": build_models_block(session.model, session.available_models),
                "configOptions": build_model_config_options(session.model, session.available_models),
            }

        if method in ("session/set_model", "set_model", "session/set_config_option"):
            session = self._get_session(params)
            config = method == "session/set_config_option"
            if config and params.get("configId") != "model":
                raise AcpError(INVALID_PARAMS, "Unsupported config option")
            value = params.get("value" if config else "modelId")
            with session.lock:
                # Some clients log the switch error but still send a prompt.
                session.selection_failed = True
                session.model = resolve_model_id(value, session.available_models)
                session.selection_failed = False
                if config:
                    return {"configOptions": build_model_config_options(session.model, session.available_models)}
            return {}

        if method == "session/set_mode":
            self._get_session(params)
            return {}

        raise AcpError(METHOD_NOT_FOUND, f'"Method not found": {method}', {"method": method})

    def _handle_prompt_request(self, req_id: Any, params: Dict[str, Any]) -> None:
        try:
            session = self._get_session(params)
            prompt_text = extract_user_task_text(params.get("prompt"))
            if not prompt_text:
                raise AcpError(
                    INVALID_PARAMS,
                    "No user prompt or delegated task found after filtering host context",
                )
            run_turn, dock_error_cls = self._backend_loader()
        except AcpError as exc:
            self._send_error(req_id, exc.code, exc.message, exc.data)
            return
        except Exception as exc:
            detail = _extract_error_detail(exc)
            self._send_error(
                req_id,
                INTERNAL_ERROR,
                f"Internal error: {detail}",
                {"details": detail, "errorType": exc.__class__.__name__},
            )
            return

        cancel_event = threading.Event()
        with session.lock:
            if session.selection_failed:
                self._send_error(req_id, INVALID_PARAMS, '选模失败，本轮未发送。请重新选择当前可用的模型。')
                return
            if session.busy:
                self._send_error(
                    req_id,
                    INVALID_REQUEST,
                    f"Session already has an active prompt: {session.session_id}",
                )
                return
            session.busy = True
            session.cancel_requested = False
            session.cancel_event = cancel_event
            session.generation += 1
            turn_gen = session.generation
            turn_cwd = session.cwd
            turn_model_id = session.model
            turn_model = backend_model_arg(turn_model_id)
            turn_conv_id = session.conv_id

        emit_lock = threading.Lock()
        emitted_text = ""

        def emit_snapshot(snapshot: str, final: bool = False) -> None:
            nonlocal emitted_text
            if not isinstance(snapshot, str) or not snapshot:
                return
            with emit_lock:
                if cancel_event.is_set():
                    return
                if snapshot == emitted_text or emitted_text.startswith(snapshot):
                    return
                if not emitted_text:
                    delta = snapshot
                    emitted_text = snapshot
                elif snapshot.startswith(emitted_text):
                    delta = snapshot[len(emitted_text) :]
                    emitted_text = snapshot
                elif final and emitted_text not in snapshot and emitted_text[0] != snapshot[0]:
                    delta = "\n" + snapshot
                    emitted_text += delta
                else:
                    return
                if delta:
                    self._send_text_chunk(session.session_id, delta)

        def progress(snapshot: str) -> None:
            emit_snapshot(snapshot, final=False)

        cancelled = False
        error_payload: Optional[Tuple[int, str, Dict[str, Any]]] = None
        final_text = ""
        next_conv_id: Optional[str] = None

        client = None
        try:
            backend_text = SELF_CHECK_TEXT if is_self_check_prompt(prompt_text) else prompt_text
            options = {}
            tool_note = ''
            if self.permissions is not None:
                from alma_tool_client import ToolClient, ToolError
                from dock_tools import TurnTools
                try:
                    client = ToolClient(session.tool_servers, turn_cwd, cancel_event)
                    bridge = TurnTools(client, session.session_id, self.permissions, cancel_event, redact_secrets)
                    if backend_text == SELF_CHECK_TEXT:
                        tool_note = '\n本轮可申请的 Alma 工具：' + ('、'.join(sorted(bridge.catalog)) or '无')
                        if client.builtin_disabled_reason:
                            tool_note += '\n' + client.builtin_disabled_reason
                    elif bridge.catalog:
                        options['tools'] = bridge
                except ToolError as exc:
                    if client is not None:
                        client.close()
                        client = None
                    if backend_text != SELF_CHECK_TEXT:
                        raise dock_error_cls(f'无法核对本轮 Alma 工具，未执行工具或发送消息：{exc}')
                    tool_note = f'\n未能取得本轮 Alma 工具，未开放调用（{exc}）。'
            result = run_turn(turn_cwd, backend_text, turn_model, turn_conv_id, cancel_event, progress, **options)
            if not isinstance(result, tuple) or len(result) != 2:
                raise RuntimeError("dock_backend.run_turn must return a (text, conv_id) tuple")
            raw_text, raw_conv_id = result
            final_text = raw_text if isinstance(raw_text, str) else ""
            next_conv_id = raw_conv_id if isinstance(raw_conv_id, str) and raw_conv_id.strip() else None
        except Exception as exc:
            if cancel_event.is_set() and not getattr(exc, 'stop_unconfirmed', False):
                cancelled = True
            else:
                detail = _extract_error_detail(exc)
                is_dock = (
                    isinstance(dock_error_cls, type)
                    and issubclass(dock_error_cls, BaseException)
                    and isinstance(exc, dock_error_cls)
                )
                prefix = "GeminiDock error" if is_dock else "Internal error"
                error_payload = (
                    INTERNAL_ERROR,
                    f"{prefix}: {detail}",
                    {"details": detail, "errorType": exc.__class__.__name__},
                )
        finally:
            if client is not None:
                client.close()

        with session.lock:
            is_cancelled = cancelled or cancel_event.is_set() or (
                session.generation == turn_gen and session.cancel_requested
            )
            if is_cancelled:
                session.conv_id = None
            elif error_payload is None:
                session.conv_id = next_conv_id
            if session.generation == turn_gen:
                session.busy = False
                session.cancel_event = None
                session.cancel_requested = False

        if is_cancelled and error_payload is None:
            self._send_result(req_id, {"stopReason": "cancelled"})
            return

        if error_payload is not None:
            code, message, data = error_payload
            self._send_error(req_id, code, message, data)
            return

        if is_self_check_prompt(prompt_text):
            model_line = f"当前会话模型 ID：{turn_model_id}" + tool_note
            if final_text:
                sep = "" if final_text.endswith("\n") else "\n"
                final_text = f"{final_text}{sep}{model_line}"
            else:
                final_text = model_line

        if final_text:
            emit_snapshot(final_text, final=True)
        self._send_result(req_id, {"stopReason": "end_turn"})


class StdioWriter:
    """线程安全的 NDJSON stdout 写入器（固定 UTF-8）。"""

    def __init__(self, stream: Any) -> None:
        self._stream = stream
        self._lock = threading.Lock()

    def write(self, payload: Dict[str, Any]) -> None:
        encoded = (json.dumps(payload, ensure_ascii=False, separators=(",", ":")) + "\n").encode("utf-8")
        with self._lock:
            if hasattr(self._stream, "buffer"):
                self._stream.buffer.write(encoded)
                self._stream.buffer.flush()
            else:
                self._stream.write(encoded.decode("utf-8"))
                self._stream.flush()


def run_stdio_server(
    in_stream: Optional[Any] = None,
    out_stream: Optional[Any] = None,
    backend_loader: Optional[Callable[[], Tuple[BackendRunner, type]]] = None,
    models_loader: Optional[Callable[[], Sequence[str]]] = None,
) -> int:
    """运行换行分隔 JSON-RPC 2.0 stdio ACP 服务主循环。"""
    reader = in_stream if in_stream is not None else sys.stdin
    writer = StdioWriter(out_stream if out_stream is not None else sys.stdout)
    server = GeminiDockAcpServer(
        writer.write,
        backend_loader=backend_loader,
        models_loader=models_loader,
    )

    def _on_signal(_signum: int, _frame: Any) -> None:
        server.cancel_all()

    prev_handlers: Dict[int, Any] = {}
    if threading.current_thread() is threading.main_thread():
        for sig in (signal.SIGINT, signal.SIGTERM):
            try:
                prev_handlers[sig] = signal.getsignal(sig)
                signal.signal(sig, _on_signal)
            except (ValueError, OSError):
                pass

    try:
        while True:
            raw_line = reader.buffer.readline() if hasattr(reader, "buffer") else reader.readline()
            if not raw_line:
                break
            line = raw_line.decode("utf-8", errors="replace").strip() if isinstance(raw_line, bytes) else raw_line.strip()
            if not line:
                continue
            try:
                msg = json.loads(line)
            except ValueError as exc:
                server._send_error(None, PARSE_ERROR, f"Parse error: {exc}")
                continue
            server.handle_message(msg)
    finally:
        server.cancel_all()
        server.wait_workers(timeout=1.0)
        for sig, handler in prev_handlers.items():
            try:
                signal.signal(sig, handler)
            except (ValueError, OSError):
                pass
    return 0


def main() -> int:
    """CLI 入口。"""
    return run_stdio_server()


if __name__ == "__main__":
    raise SystemExit(main())
