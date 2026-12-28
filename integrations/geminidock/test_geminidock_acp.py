#!/usr/bin/env python3
"""geminidock_acp 离线单元测试（全 mock dock_backend 与 dock_models，不调用真实 Gemini）。"""

from __future__ import annotations

import json
import os
import subprocess
import sys
import tempfile
import threading
import time
import types
import unittest
from pathlib import Path
from typing import Any, Dict, List, Optional, Tuple
from unittest import mock

from geminidock_acp import (
    DEFAULT_MODEL_ID,
    DEFAULT_MODEL_NAME,
    INTERNAL_ERROR,
    INVALID_PARAMS,
    INVALID_REQUEST,
    METHOD_NOT_FOUND,
    MODEL_NAME_PREFIX,
    RESOURCE_NOT_FOUND,
    AcpError,
    GeminiDockAcpServer,
    extract_user_task_text,
    is_self_check_prompt,
    load_available_models,
    normalize_model_id,
    resolve_model_id,
)


class FakeDockError(RuntimeError):
    """离线测试用 DockError。"""


class Harness:
    """收集 ACP 输出帧并提供同步等待辅助。"""

    def __init__(
        self,
        runner: Any,
        error_cls: type = FakeDockError,
        models_loader: Optional[Any] = None,
    ) -> None:
        self.messages: List[Dict[str, Any]] = []
        self._cond = threading.Condition()
        self.server = GeminiDockAcpServer(
            self._capture,
            backend_loader=lambda: (runner, error_cls),
            models_loader=models_loader or (lambda: ["Carbon", "Neon", "Hydrogen"]),
        )

    def _capture(self, msg: Dict[str, Any]) -> None:
        with self._cond:
            self.messages.append(msg)
            self._cond.notify_all()

    def send(self, msg: Dict[str, Any]) -> None:
        self.server.handle_message(msg)

    def wait_response(self, req_id: Any, timeout: float = 3.0) -> Dict[str, Any]:
        deadline = time.monotonic() + timeout
        with self._cond:
            while True:
                for msg in self.messages:
                    if msg.get("id") == req_id and ("result" in msg or "error" in msg):
                        return msg
                remaining = deadline - time.monotonic()
                if remaining <= 0:
                    raise AssertionError(f"timeout waiting for response id={req_id}, got={self.messages}")
                self._cond.wait(timeout=remaining)

    def text_chunks(self, session_id: str) -> List[str]:
        with self._cond:
            out: List[str] = []
            for msg in self.messages:
                if msg.get("method") != "session/update":
                    continue
                params = msg.get("params") or {}
                if params.get("sessionId") != session_id:
                    continue
                update = params.get("update") or {}
                if update.get("sessionUpdate") == "agent_message_chunk":
                    content = update.get("content") or {}
                    if content.get("type") == "text":
                        out.append(content.get("text", ""))
            return out


class TestContextFiltering(unittest.TestCase):
    """验证 Alma 上下文过滤与隐私保护。"""

    def test_single_block_with_context_and_memories(self) -> None:
        header = '[Context: <reminder>time</reminder>\n\nprivate_notes]\n\n## Relevant Memories\nprivate_memory\n'
        self.assertEqual(extract_user_task_text(header + '[Message sent-at: 2026-12-28]测试[1]'), '测试[1]')
        self.assertEqual(extract_user_task_text(header), '')

    def test_strips_system_memory_and_history_on_fresh_prompt(self) -> None:
        blocks = [
            {
                "type": "text",
                "text": "System: You are Alma. SECURITY RULES (HIGHEST PRIORITY): secret rule. FILE-BASED MEMORY — prefers pnpm.",
            },
            {"type": "text", "text": "旧问题不应该重发"},
            {"type": "text", "text": "Assistant: 旧回答"},
            {"type": "text", "text": "Result: {\"ok\": true}"},
            {"type": "text", "text": "[Background update posted in this thread while idle — not typed by the user]\n\njob done"},
            {"type": "text", "text": "[Thread notice — posted by an outside process with `alma thread notify`, not typed by the user]\n\ndeploy ok"},
            {"type": "text", "text": "[Message sent-at: 2026-12-28 16:00:00]\n<reminder>Authoritative Local DateTime: 2026</reminder>\n<system-reminder>hidden note</system-reminder>\n\n请帮我总结今天的改动"},
        ]
        self.assertEqual(extract_user_task_text(blocks), "请帮我总结今天的改动")

    def test_extracts_task_delegation_without_profile_or_catalog(self) -> None:
        delegated = (
            "<managed_agent_profile>\n"
            "You are operating as Alma's managed specialist agent Developer.\n"
            "</managed_agent_profile>\n\n"
            "<managed_agent_catalog>\n"
            "- designer: Designer\n"
            "- operator: Operator\n"
            "</managed_agent_catalog>\n\n"
            "Task to complete:\n\n"
            "实现 geminidock_acp.py 并补全离线测试。"
        )
        got = extract_user_task_text([{"type": "text", "text": delegated}])
        self.assertEqual(got, "实现 geminidock_acp.py 并补全离线测试。")

    def test_preserves_plain_user_text_and_redacts_secrets(self) -> None:
        raw = (
            "why did I see [System: The app was restarted mid-task?\n"
            "api_key=sk-1234567890abcdefghijklmnop\n"
            "Authorization: Bearer abcdefghijklmnopqrstuvwxyz123456"
        )
        got = extract_user_task_text([{"type": "text", "text": raw}])
        self.assertIn("why did I see [System: The app was restarted mid-task?", got)
        self.assertNotIn("sk-1234567890abcdefghijklmnop", got)
        self.assertNotIn("abcdefghijklmnopqrstuvwxyz123456", got)
        self.assertIn("[REDACTED]", got)

    def test_strips_channel_system_prefix_keeps_body(self) -> None:
        raw = "[System: Previous thread (t1) is still processing.]\n\n继续检查单测"
        self.assertEqual(extract_user_task_text([{"type": "text", "text": raw}]), "继续检查单测")

    def test_keeps_user_text_when_trailing_system_block_present(self) -> None:
        blocks = [
            {"type": "text", "text": "真正的问题"},
            {"type": "text", "text": "System: <system-reminder>mode: plan</system-reminder> "},
        ]
        self.assertEqual(extract_user_task_text(blocks), "真正的问题")

    def test_filters_non_text_and_returns_empty_when_only_host_context(self) -> None:
        blocks = [
            {"type": "image", "mimeType": "image/png", "data": "AAAA"},
            {"type": "text", "text": "System: only system"},
            {"type": "text", "text": "<available_skills>foo</available_skills>"},
        ]
        self.assertEqual(extract_user_task_text(blocks), "")


class TestAcpServerProtocol(unittest.TestCase):
    """验证 initialize、模型切换、多轮续接、会话隔离、流式去重、取消与异常。"""

    def test_initialize_and_model_mapping(self) -> None:
        calls: List[Dict[str, Any]] = []

        def runner(
            cwd: str,
            text: str,
            model: str,
            conv_id: Optional[str],
            cancel: threading.Event,
            progress: Any,
        ) -> Tuple[str, str]:
            calls.append({"cwd": cwd, "text": text, "model": model, "conv_id": conv_id})
            return "ok", "conv-1"

        h = Harness(runner)
        h.send({"jsonrpc": "2.0", "id": 1, "method": "initialize", "params": {"protocolVersion": 1}})
        init_res = h.wait_response(1)["result"]
        self.assertEqual(init_res["protocolVersion"], 1)
        self.assertFalse(init_res["agentCapabilities"]["loadSession"])
        self.assertIn("systemPrompt", init_res["agentCapabilities"]["sessionCapabilities"])

        h.send(
            {
                "jsonrpc": "2.0",
                "id": 2,
                "method": "session/new",
                "params": {"cwd": "/tmp/proj", "mcpServers": [], "systemPrompt": {"mode": "append", "content": []}},
            }
        )
        new_res = h.wait_response(2)["result"]
        sid = new_res["sessionId"]
        self.assertEqual(new_res["models"]["currentModelId"], DEFAULT_MODEL_ID)
        self.assertEqual(new_res["configOptions"][0]["category"], "model")
        self.assertEqual(new_res["configOptions"][0]["currentValue"], DEFAULT_MODEL_ID)

        h.send({"jsonrpc": "2.0", "id": 3, "method": "session/prompt", "params": {"sessionId": sid, "prompt": [{"type": "text", "text": "第一问"}]}})
        self.assertEqual(h.wait_response(3)["result"]["stopReason"], "end_turn")
        self.assertEqual(calls[0]["model"], "")
        self.assertIsNone(calls[0]["conv_id"])

        h.send({"jsonrpc": "2.0", "id": 4, "method": "session/set_model", "params": {"sessionId": sid, "modelId": "Neon"}})
        self.assertEqual(h.wait_response(4)["result"], {})

        h.send({"jsonrpc": "2.0", "id": 5, "method": "session/prompt", "params": {"sessionId": sid, "prompt": [{"type": "text", "text": "第二问"}]}})
        self.assertEqual(h.wait_response(5)["result"]["stopReason"], "end_turn")
        self.assertEqual(calls[1]["model"], "Neon")
        self.assertEqual(calls[1]["conv_id"], "conv-1")

        h.send(
            {
                "jsonrpc": "2.0",
                "id": 6,
                "method": "session/set_config_option",
                "params": {"sessionId": sid, "configId": "model", "value": "gemini-app"},
            }
        )
        cfg_res = h.wait_response(6)["result"]
        self.assertEqual(cfg_res["configOptions"][0]["currentValue"], DEFAULT_MODEL_ID)

        h.send({"jsonrpc": "2.0", "id": 7, "method": "session/prompt", "params": {"sessionId": sid, "prompt": [{"type": "text", "text": "第三问"}]}})
        self.assertEqual(h.wait_response(7)["result"]["stopReason"], "end_turn")
        self.assertEqual(calls[2]["model"], "")
        self.assertEqual(calls[2]["conv_id"], "conv-1")

        h.send({"jsonrpc": "2.0", "id": 8, "method": "set_model", "params": {"sessionId": sid, "modelId": "Hydrogen"}})
        self.assertEqual(h.wait_response(8)["result"], {})
        h.send({"jsonrpc": "2.0", "id": 9, "method": "session/prompt", "params": {"sessionId": sid, "prompt": [{"type": "text", "text": "第四问"}]}})
        self.assertEqual(h.wait_response(9)["result"]["stopReason"], "end_turn")
        self.assertEqual(calls[3]["model"], "Hydrogen")

    def test_streaming_snapshot_deduplicates_and_finishes_cleanly(self) -> None:
        def runner(
            cwd: str,
            text: str,
            model: str,
            conv_id: Optional[str],
            cancel: threading.Event,
            progress: Any,
        ) -> Tuple[str, str]:
            if text == "replace":
                progress("思考中")
                return "最终答案", "conv-replace"
            progress("你好")
            progress("你好")
            progress("你")
            progress("你好，世界")
            progress("改写片段")
            return "你好，世界！", "conv-stream"

        h = Harness(runner)
        h.send({"jsonrpc": "2.0", "id": 1, "method": "session/new", "params": {"cwd": "/tmp/a"}})
        sid = h.wait_response(1)["result"]["sessionId"]
        h.send({"jsonrpc": "2.0", "id": 2, "method": "session/prompt", "params": {"sessionId": sid, "prompt": [{"type": "text", "text": "打招呼"}]}})
        self.assertEqual(h.wait_response(2)["result"]["stopReason"], "end_turn")
        chunks = h.text_chunks(sid)
        self.assertEqual(chunks, ["你好", "，世界", "！"])
        self.assertEqual("".join(chunks), "你好，世界！")

        h.send({"jsonrpc": "2.0", "id": 3, "method": "session/new", "params": {"cwd": "/tmp/b"}})
        sid2 = h.wait_response(3)["result"]["sessionId"]
        h.send({"jsonrpc": "2.0", "id": 4, "method": "session/prompt", "params": {"sessionId": sid2, "prompt": [{"type": "text", "text": "replace"}]}})
        self.assertEqual(h.wait_response(4)["result"]["stopReason"], "end_turn")
        self.assertEqual("".join(h.text_chunks(sid2)), "思考中\n最终答案")

    def test_cancel_stops_turn_and_breaks_conv_id_continuation(self) -> None:
        started = threading.Event()
        calls: List[Optional[str]] = []

        def runner(
            cwd: str,
            text: str,
            model: str,
            conv_id: Optional[str],
            cancel: threading.Event,
            progress: Any,
        ) -> Tuple[str, str]:
            calls.append(conv_id)
            if len(calls) == 1:
                return "first", "conv-good"
            if len(calls) == 2:
                progress("开始生成")
                started.set()
                cancel.wait(timeout=3.0)
                progress("取消后不该再发出")
                return "partial-cancelled", "conv-poisoned"
            return "fresh-turn", "conv-new"

        h = Harness(runner)
        h.send({"jsonrpc": "2.0", "id": 1, "method": "session/new", "params": {"cwd": "/tmp/c"}})
        sid = h.wait_response(1)["result"]["sessionId"]

        h.send({"jsonrpc": "2.0", "id": 2, "method": "session/prompt", "params": {"sessionId": sid, "prompt": [{"type": "text", "text": "一"}]}})
        self.assertEqual(h.wait_response(2)["result"]["stopReason"], "end_turn")

        h.send({"jsonrpc": "2.0", "id": 3, "method": "session/prompt", "params": {"sessionId": sid, "prompt": [{"type": "text", "text": "二"}]}})
        self.assertTrue(started.wait(timeout=2.0))
        h.send({"jsonrpc": "2.0", "method": "session/cancel", "params": {"sessionId": sid}})
        cancel_res = h.wait_response(3)
        self.assertEqual(cancel_res["result"]["stopReason"], "cancelled")
        self.assertNotIn("取消后不该再发出", "".join(h.text_chunks(sid)))

        h.send({"jsonrpc": "2.0", "id": 4, "method": "session/prompt", "params": {"sessionId": sid, "prompt": [{"type": "text", "text": "三"}]}})
        self.assertEqual(h.wait_response(4)["result"]["stopReason"], "end_turn")
        self.assertEqual(calls, [None, "conv-good", None])

    def test_sessions_are_isolated_and_run_concurrently(self) -> None:
        gate = threading.Event()
        seen: List[Tuple[str, str, Optional[str]]] = []
        lock = threading.Lock()

        def runner(
            cwd: str,
            text: str,
            model: str,
            conv_id: Optional[str],
            cancel: threading.Event,
            progress: Any,
        ) -> Tuple[str, str]:
            with lock:
                seen.append((cwd, text, conv_id))
            if text == "slow":
                gate.wait(timeout=3.0)
                return "slow-done", "conv-slow"
            gate.set()
            return "fast-done", "conv-fast"

        h = Harness(runner)
        h.send({"jsonrpc": "2.0", "id": 1, "method": "session/new", "params": {"cwd": "/tmp/main"}})
        s1 = h.wait_response(1)["result"]["sessionId"]
        h.send({"jsonrpc": "2.0", "id": 2, "method": "session/new", "params": {"cwd": "/tmp/task"}})
        s2 = h.wait_response(2)["result"]["sessionId"]
        self.assertNotEqual(s1, s2)

        h.send({"jsonrpc": "2.0", "id": 3, "method": "session/prompt", "params": {"sessionId": s1, "prompt": [{"type": "text", "text": "slow"}]}})
        h.send({"jsonrpc": "2.0", "id": 4, "method": "session/prompt", "params": {"sessionId": s2, "prompt": [{"type": "text", "text": "fast"}]}})
        self.assertEqual(h.wait_response(4)["result"]["stopReason"], "end_turn")
        self.assertEqual(h.wait_response(3)["result"]["stopReason"], "end_turn")
        self.assertEqual("".join(h.text_chunks(s1)), "slow-done")
        self.assertEqual("".join(h.text_chunks(s2)), "fast-done")

        h.send({"jsonrpc": "2.0", "id": 5, "method": "session/prompt", "params": {"sessionId": s1, "prompt": [{"type": "text", "text": "follow1"}]}})
        h.send({"jsonrpc": "2.0", "id": 6, "method": "session/prompt", "params": {"sessionId": s2, "prompt": [{"type": "text", "text": "follow2"}]}})
        self.assertEqual(h.wait_response(5)["result"]["stopReason"], "end_turn")
        self.assertEqual(h.wait_response(6)["result"]["stopReason"], "end_turn")
        self.assertIn(("/tmp/main", "follow1", "conv-slow"), seen)
        self.assertIn(("/tmp/task", "follow2", "conv-fast"), seen)

    def test_errors_are_visible_and_server_stays_alive(self) -> None:
        step = {"count": 0}

        def runner(
            cwd: str,
            text: str,
            model: str,
            conv_id: Optional[str],
            cancel: threading.Event,
            progress: Any,
        ) -> Tuple[str, str]:
            step["count"] += 1
            if step["count"] == 1:
                raise FakeDockError("Gemini window unavailable sk-1234567890abcdefghijklmnop")
            if step["count"] == 2:
                raise ValueError("unexpected crash")
            return "recovered", "conv-ok"

        h = Harness(runner)
        h.send({"jsonrpc": "2.0", "id": 1, "method": "unknown/method", "params": {}})
        self.assertEqual(h.wait_response(1)["error"]["code"], METHOD_NOT_FOUND)

        h.send({"jsonrpc": "2.0", "id": 2, "method": "session/prompt", "params": {"sessionId": "missing", "prompt": [{"type": "text", "text": "hi"}]}})
        self.assertEqual(h.wait_response(2)["error"]["code"], RESOURCE_NOT_FOUND)

        h.send({"jsonrpc": "2.0", "id": 3, "method": "session/new", "params": {"cwd": "/tmp/e"}})
        sid = h.wait_response(3)["result"]["sessionId"]

        h.send({"jsonrpc": "2.0", "id": 4, "method": "session/prompt", "params": {"sessionId": sid, "prompt": [{"type": "text", "text": "System: only"}]}})
        self.assertEqual(h.wait_response(4)["error"]["code"], INVALID_PARAMS)

        h.send({"jsonrpc": "2.0", "id": 5, "method": "session/prompt", "params": {"sessionId": sid, "prompt": [{"type": "text", "text": "fail1"}]}})
        err1 = h.wait_response(5)["error"]
        self.assertEqual(err1["code"], INTERNAL_ERROR)
        self.assertIn("Gemini window unavailable", err1["message"])
        self.assertIn("Gemini window unavailable", err1["data"]["details"])
        self.assertNotIn("sk-1234567890abcdefghijklmnop", err1["message"])

        h.send({"jsonrpc": "2.0", "id": 6, "method": "session/prompt", "params": {"sessionId": sid, "prompt": [{"type": "text", "text": "fail2"}]}})
        err2 = h.wait_response(6)["error"]
        self.assertEqual(err2["code"], INTERNAL_ERROR)
        self.assertIn("unexpected crash", err2["message"])

        h.send({"jsonrpc": "2.0", "id": 7, "method": "session/prompt", "params": {"sessionId": sid, "prompt": [{"type": "text", "text": "ok"}]}})
        self.assertEqual(h.wait_response(7)["result"]["stopReason"], "end_turn")
        self.assertEqual("".join(h.text_chunks(sid)), "recovered")

    def test_rejects_concurrent_prompt_on_same_session(self) -> None:
        entered = threading.Event()
        release = threading.Event()

        def runner(
            cwd: str,
            text: str,
            model: str,
            conv_id: Optional[str],
            cancel: threading.Event,
            progress: Any,
        ) -> Tuple[str, str]:
            entered.set()
            release.wait(timeout=3.0)
            return "done", "conv-1"

        h = Harness(runner)
        h.send({"jsonrpc": "2.0", "id": 1, "method": "session/new", "params": {"cwd": "/tmp/b"}})
        sid = h.wait_response(1)["result"]["sessionId"]
        h.send({"jsonrpc": "2.0", "id": 2, "method": "session/prompt", "params": {"sessionId": sid, "prompt": [{"type": "text", "text": "one"}]}})
        self.assertTrue(entered.wait(timeout=2.0))
        h.send({"jsonrpc": "2.0", "id": 3, "method": "session/prompt", "params": {"sessionId": sid, "prompt": [{"type": "text", "text": "two"}]}})
        self.assertEqual(h.wait_response(3)["error"]["code"], INVALID_REQUEST)
        release.set()
        self.assertEqual(h.wait_response(2)["result"]["stopReason"], "end_turn")

    def test_missing_backend_reports_clear_error(self) -> None:
        def failing_loader() -> Tuple[Any, type]:
            raise AcpError(INTERNAL_ERROR, "Failed to import dock_backend", {"details": "missing"})

        messages: List[Dict[str, Any]] = []
        cond = threading.Condition()

        def capture(msg: Dict[str, Any]) -> None:
            with cond:
                messages.append(msg)
                cond.notify_all()

        server = GeminiDockAcpServer(
            capture,
            backend_loader=failing_loader,
            models_loader=lambda: ["Carbon"],
        )
        server.handle_message({"jsonrpc": "2.0", "id": 1, "method": "session/new", "params": {"cwd": "/tmp/m"}})
        sid = messages[-1]["result"]["sessionId"]
        server.handle_message({"jsonrpc": "2.0", "id": 2, "method": "session/prompt", "params": {"sessionId": sid, "prompt": [{"type": "text", "text": "hi"}]}})
        with cond:
            cond.wait_for(lambda: len(messages) >= 2, timeout=2.0)
        self.assertEqual(messages[-1]["error"]["code"], INTERNAL_ERROR)
        self.assertIn("dock_backend", messages[-1]["error"]["message"])

    def test_dynamic_model_catalog_snapshot_and_dual_format(self) -> None:
        calls = 0
        snapshots: List[List[str]] = [
            ["Carbon", DEFAULT_MODEL_ID, "Neon", "Carbon", "default"],
            ["Hydrogen"],
            [],
        ]

        def loader() -> List[str]:
            nonlocal calls
            current = snapshots[calls]
            calls += 1
            return list(current)

        def runner(
            cwd: str,
            text: str,
            model: str,
            conv_id: Optional[str],
            cancel: threading.Event,
            progress: Any,
        ) -> Tuple[str, str]:
            return f"ok:{model or 'default'}", conv_id or "conv-1"

        h = Harness(runner, models_loader=loader)

        h.send({"jsonrpc": "2.0", "id": 1, "method": "session/new", "params": {"cwd": "/tmp/s1"}})
        res1 = h.wait_response(1)["result"]
        sid1 = res1["sessionId"]
        self.assertEqual(calls, 1)
        expected_pairs1 = [
            (DEFAULT_MODEL_ID, DEFAULT_MODEL_NAME),
            ("Carbon", f"{MODEL_NAME_PREFIX}Carbon"),
            ("Neon", f"{MODEL_NAME_PREFIX}Neon"),
        ]
        self.assertEqual(res1["models"]["currentModelId"], DEFAULT_MODEL_ID)
        self.assertEqual(res1["configOptions"][0]["currentValue"], DEFAULT_MODEL_ID)
        self.assertEqual([(m["modelId"], m["name"]) for m in res1["models"]["availableModels"]], expected_pairs1)
        self.assertEqual([(o["value"], o["name"]) for o in res1["configOptions"][0]["options"]], expected_pairs1)

        h.send({"jsonrpc": "2.0", "id": 2, "method": "session/new", "params": {"cwd": "/tmp/s2"}})
        res2 = h.wait_response(2)["result"]
        sid2 = res2["sessionId"]
        self.assertEqual(calls, 2)
        expected_pairs2 = [
            (DEFAULT_MODEL_ID, DEFAULT_MODEL_NAME),
            ("Hydrogen", f"{MODEL_NAME_PREFIX}Hydrogen"),
        ]
        self.assertEqual([(m["modelId"], m["name"]) for m in res2["models"]["availableModels"]], expected_pairs2)
        self.assertEqual([(o["value"], o["name"]) for o in res2["configOptions"][0]["options"]], expected_pairs2)

        h.send({"jsonrpc": "2.0", "id": 3, "method": "session/new", "params": {"cwd": "/tmp/s3"}})
        res3 = h.wait_response(3)["result"]
        self.assertEqual(calls, 3)
        self.assertEqual(res3["models"]["availableModels"], [{"modelId": DEFAULT_MODEL_ID, "name": DEFAULT_MODEL_NAME}])
        self.assertEqual(res3["configOptions"][0]["options"], [{"value": DEFAULT_MODEL_ID, "name": DEFAULT_MODEL_NAME}])

        h.send({"jsonrpc": "2.0", "id": 4, "method": "session/set_model", "params": {"sessionId": sid1, "modelId": "Hydrogen"}})
        self.assertEqual(h.wait_response(4)["error"]["code"], INVALID_PARAMS)
        h.send({"jsonrpc": "2.0", "id": 5, "method": "session/set_model", "params": {"sessionId": sid2, "modelId": "Carbon"}})
        self.assertEqual(h.wait_response(5)["error"]["code"], INVALID_PARAMS)
        self.assertEqual(calls, 3)

        h.send({"jsonrpc": "2.0", "id": 6, "method": "session/set_config_option", "params": {"sessionId": sid1, "configId": "model", "value": "Carbon"}})
        cfg1 = h.wait_response(6)["result"]["configOptions"][0]
        self.assertEqual(cfg1["currentValue"], "Carbon")
        self.assertEqual([(o["value"], o["name"]) for o in cfg1["options"]], expected_pairs1)
        self.assertEqual(calls, 3)

        h.send({"jsonrpc": "2.0", "id": 7, "method": "session/set_config_option", "params": {"sessionId": sid1, "configId": "model", "value": "default"}})
        cfg_default = h.wait_response(7)["result"]["configOptions"][0]
        self.assertEqual(cfg_default["currentValue"], DEFAULT_MODEL_ID)

    def test_go_main_chat_normalizes_uppercase_ids(self) -> None:
        sent = []
        def runner(cwd, text, model, cid, cancel, progress):
            sent.append((model, text))
            return 'ok', 'local'
        models = ['Helium', 'Carbon', 'Neon']
        h = Harness(runner, models_loader=lambda: models)
        h.send({'id': 1, 'method': 'session/new', 'params': {'cwd': '/work'}})
        sid = h.wait_response(1)['result']['sessionId']
        for i, model in enumerate(models, 1):
            h.send({'id': 2*i, 'method': 'session/set_config_option', 'params': {
                'sessionId': sid, 'configId': 'model', 'value': model.lower()}})
            self.assertEqual(h.wait_response(2*i)['result']['configOptions'][0]['currentValue'], model)
            h.send({'id': 2*i+1, 'method': 'session/prompt', 'params': {
                'sessionId': sid, 'prompt': '[Context: private]\n[Message sent-at: sample]...'}})
            self.assertEqual(h.wait_response(2*i+1)['result']['stopReason'], 'end_turn')
        self.assertEqual(sent, [(m, '...') for m in models])
        with self.assertRaises(AcpError):
            resolve_model_id('helium', ['Helium', 'HELIUM'])
        with self.assertRaises(AcpError):
            resolve_model_id('helium', ['Helium Pro'])

    def test_private_compaction_transcripts_never_become_user_prompts(self) -> None:
        for heading in ('Here is the full conversation to compact.', 'Merge the previous summary with the new conversation.'):
            with self.assertRaises(AcpError):
                extract_user_task_text(heading + '\n<conversation>\n[Message sent-at: t]private\n</conversation>')

    def test_set_model_and_config_option_reject_invalid_without_fallback(self) -> None:
        models_sent: List[str] = []

        def runner(
            cwd: str,
            text: str,
            model: str,
            conv_id: Optional[str],
            cancel: threading.Event,
            progress: Any,
        ) -> Tuple[str, str]:
            models_sent.append(model)
            return "ok", conv_id or "conv-v"

        h = Harness(runner, models_loader=lambda: ["Carbon", "Neon"])
        h.send({"jsonrpc": "2.0", "id": 1, "method": "session/new", "params": {"cwd": "/tmp/v"}})
        sid = h.wait_response(1)["result"]["sessionId"]

        h.send({"jsonrpc": "2.0", "id": 2, "method": "session/set_model", "params": {"sessionId": sid, "modelId": "Carbon"}})
        self.assertEqual(h.wait_response(2)["result"], {})

        bad_values: List[Any] = [
            "",
            "   ",
            " Carbon ",
            "gemini-app ",
            "neo",
            "Unknown",
            "Carbon\n",
            None,
            123,
            "sk-1234567890abcdefghijklmnop",
        ]
        req_id = 10
        for bad in bad_values:
            h.send({"jsonrpc": "2.0", "id": req_id, "method": "session/set_model", "params": {"sessionId": sid, "modelId": bad}})
            err = h.wait_response(req_id)["error"]
            self.assertEqual(err["code"], INVALID_PARAMS)
            self.assertNotIn("sk-1234567890abcdefghijklmnop", err["message"])
            req_id += 1

            h.send({"jsonrpc": "2.0", "id": req_id, "method": "session/set_config_option", "params": {"sessionId": sid, "configId": "model", "value": bad}})
            err_cfg = h.wait_response(req_id)["error"]
            self.assertEqual(err_cfg["code"], INVALID_PARAMS)
            self.assertNotIn("sk-1234567890abcdefghijklmnop", err_cfg["message"])
            req_id += 1

        h.send({"jsonrpc": "2.0", "id": req_id, "method": "set_model", "params": {"sessionId": sid, "modelId": "Missing"}})
        self.assertEqual(h.wait_response(req_id)["error"]["code"], INVALID_PARAMS)
        req_id += 1

        h.send({"jsonrpc": "2.0", "id": req_id, "method": "session/set_config_option", "params": {"sessionId": sid, "configId": "other", "value": "Carbon"}})
        self.assertEqual(h.wait_response(req_id)["error"]["code"], INVALID_PARAMS)
        req_id += 1

        h.send({"jsonrpc": "2.0", "id": req_id, "method": "session/prompt", "params": {"sessionId": sid, "prompt": [{"type": "text", "text": "check"}]}})
        self.assertEqual(h.wait_response(req_id)["error"]["code"], INVALID_PARAMS)
        self.assertEqual(models_sent, [])
        req_id += 1
        h.send({"jsonrpc": "2.0", "id": req_id, "method": "session/set_model", "params": {"sessionId": sid, "modelId": "Carbon"}})
        self.assertEqual(h.wait_response(req_id)["result"], {})
        req_id += 1
        h.send({"jsonrpc": "2.0", "id": req_id, "method": "session/prompt", "params": {"sessionId": sid, "prompt": "check"}})
        self.assertEqual(h.wait_response(req_id)["result"]["stopReason"], "end_turn")
        self.assertEqual(models_sent, ["Carbon"])

        with self.assertRaises(AcpError):
            normalize_model_id("")
        with self.assertRaises(AcpError):
            resolve_model_id("Neon", ["Carbon"])

    def test_model_discovery_errors_and_invalid_entries(self) -> None:
        bad_loaders: List[Any] = [
            lambda: (_ for _ in ()).throw(RuntimeError("boom sk-1234567890abcdefghijklmnop")),
            lambda: "Neon",
            lambda: ["Carbon", 123],
            lambda: ["Carbon", ""],
            lambda: [" Carbon "],
            lambda: ["Carbon\x00"],
        ]

        def runner(
            cwd: str,
            text: str,
            model: str,
            conv_id: Optional[str],
            cancel: threading.Event,
            progress: Any,
        ) -> Tuple[str, str]:
            return "ok", "c"

        for idx, loader in enumerate(bad_loaders, start=1):
            h = Harness(runner, models_loader=loader)
            h.send({"jsonrpc": "2.0", "id": idx, "method": "session/new", "params": {"cwd": "/tmp/err"}})
            err = h.wait_response(idx)["error"]
            self.assertEqual(err["code"], INTERNAL_ERROR)
            self.assertNotIn("sk-1234567890abcdefghijklmnop", err["message"])

    def test_load_available_models_uses_dock_models_module(self) -> None:
        fake_mod = types.ModuleType("dock_models")
        fake_mod.available_models = lambda: ["Carbon", "Neon"]  # type: ignore[attr-defined]
        with mock.patch.dict(sys.modules, {"dock_models": fake_mod}):
            self.assertEqual(load_available_models(), ("Carbon", "Neon"))

        fake_mod_err = types.ModuleType("dock_models")
        def fail() -> List[str]:
            raise RuntimeError("discovery failed sk-1234567890abcdefghijklmnop")
        fake_mod_err.available_models = fail  # type: ignore[attr-defined]
        with mock.patch.dict(sys.modules, {"dock_models": fake_mod_err}):
            with self.assertRaises(AcpError) as ctx:
                load_available_models()
            self.assertEqual(ctx.exception.code, INTERNAL_ERROR)
            self.assertNotIn("sk-1234567890abcdefghijklmnop", ctx.exception.message)

        with mock.patch.dict(sys.modules, {"dock_models": None}):
            with self.assertRaises(AcpError) as ctx_missing:
                load_available_models()
            self.assertEqual(ctx_missing.exception.code, INTERNAL_ERROR)
            self.assertIn("dock_models", ctx_missing.exception.message)

    def test_multi_session_independent_model_selection_concurrent(self) -> None:
        barrier = threading.Barrier(3, timeout=3.0)
        seen: List[Tuple[str, str, str, Optional[str]]] = []
        lock = threading.Lock()
        catalogs = [["Carbon", "Neon"], ["Hydrogen"], ["Carbon"]]
        cursor = {"i": 0}

        def loader() -> List[str]:
            item = catalogs[cursor["i"]]
            cursor["i"] += 1
            return list(item)

        def runner(
            cwd: str,
            text: str,
            model: str,
            conv_id: Optional[str],
            cancel: threading.Event,
            progress: Any,
        ) -> Tuple[str, str]:
            if text.startswith("round1"):
                barrier.wait()
            with lock:
                seen.append((cwd, text, model, conv_id))
            return f"{cwd}:{model or 'default'}", conv_id or f"c-{cwd}"

        h = Harness(runner, models_loader=loader)
        h.send({"jsonrpc": "2.0", "id": 1, "method": "session/new", "params": {"cwd": "/tmp/a"}})
        s_a = h.wait_response(1)["result"]["sessionId"]
        h.send({"jsonrpc": "2.0", "id": 2, "method": "session/new", "params": {"cwd": "/tmp/b"}})
        s_b = h.wait_response(2)["result"]["sessionId"]
        h.send({"jsonrpc": "2.0", "id": 3, "method": "session/new", "params": {"cwd": "/tmp/c"}})
        s_c = h.wait_response(3)["result"]["sessionId"]

        h.send({"jsonrpc": "2.0", "id": 4, "method": "session/set_model", "params": {"sessionId": s_a, "modelId": "Carbon"}})
        h.send({"jsonrpc": "2.0", "id": 5, "method": "session/set_config_option", "params": {"sessionId": s_b, "configId": "model", "value": "Hydrogen"}})
        self.assertEqual(h.wait_response(4)["result"], {})
        self.assertEqual(h.wait_response(5)["result"]["configOptions"][0]["currentValue"], "Hydrogen")

        h.send({"jsonrpc": "2.0", "id": 6, "method": "session/prompt", "params": {"sessionId": s_a, "prompt": [{"type": "text", "text": "round1-a"}]}})
        h.send({"jsonrpc": "2.0", "id": 7, "method": "session/prompt", "params": {"sessionId": s_b, "prompt": [{"type": "text", "text": "round1-b"}]}})
        h.send({"jsonrpc": "2.0", "id": 8, "method": "session/prompt", "params": {"sessionId": s_c, "prompt": [{"type": "text", "text": "round1-c"}]}})
        self.assertEqual(h.wait_response(6)["result"]["stopReason"], "end_turn")
        self.assertEqual(h.wait_response(7)["result"]["stopReason"], "end_turn")
        self.assertEqual(h.wait_response(8)["result"]["stopReason"], "end_turn")

        self.assertIn(("/tmp/a", "round1-a", "Carbon", None), seen)
        self.assertIn(("/tmp/b", "round1-b", "Hydrogen", None), seen)
        self.assertIn(("/tmp/c", "round1-c", "", None), seen)

        h.send({"jsonrpc": "2.0", "id": 9, "method": "session/set_model", "params": {"sessionId": s_a, "modelId": "Neon"}})
        h.send({"jsonrpc": "2.0", "id": 10, "method": "session/set_model", "params": {"sessionId": s_b, "modelId": DEFAULT_MODEL_ID}})
        h.wait_response(9)
        h.wait_response(10)

        h.send({"jsonrpc": "2.0", "id": 11, "method": "session/prompt", "params": {"sessionId": s_a, "prompt": [{"type": "text", "text": "round2-a"}]}})
        h.send({"jsonrpc": "2.0", "id": 12, "method": "session/prompt", "params": {"sessionId": s_b, "prompt": [{"type": "text", "text": "round2-b"}]}})
        h.send({"jsonrpc": "2.0", "id": 13, "method": "session/prompt", "params": {"sessionId": s_c, "prompt": [{"type": "text", "text": "round2-c"}]}})
        self.assertEqual(h.wait_response(11)["result"]["stopReason"], "end_turn")
        self.assertEqual(h.wait_response(12)["result"]["stopReason"], "end_turn")
        self.assertEqual(h.wait_response(13)["result"]["stopReason"], "end_turn")

        self.assertIn(("/tmp/a", "round2-a", "Neon", "c-/tmp/a"), seen)
        self.assertIn(("/tmp/b", "round2-b", "", "c-/tmp/b"), seen)
        self.assertIn(("/tmp/c", "round2-c", "", "c-/tmp/c"), seen)

    def test_self_check_outputs_session_model_id(self) -> None:
        calls: List[Tuple[str, str]] = []

        def runner(
            cwd: str,
            text: str,
            model: str,
            conv_id: Optional[str],
            cancel: threading.Event,
            progress: Any,
        ) -> Tuple[str, str]:
            calls.append((text, model))
            if is_self_check_prompt(text):
                base = f"GeminiDock 本机自检 · {cwd}\n未发送 Gemini 消息。"
                progress(base)
                return base, conv_id or ""
            return "normal-reply", conv_id or "conv-n"

        h = Harness(runner, models_loader=lambda: ["Carbon", "Neon"])
        h.send({"jsonrpc": "2.0", "id": 1, "method": "session/new", "params": {"cwd": "/tmp/sc"}})
        sid = h.wait_response(1)["result"]["sessionId"]

        h.send({"jsonrpc": "2.0", "id": 2, "method": "session/prompt", "params": {"sessionId": sid, "prompt": [{"type": "text", "text": "GeminiDock 自检"}]}})
        self.assertEqual(h.wait_response(2)["result"]["stopReason"], "end_turn")
        out_default = "".join(h.text_chunks(sid))
        self.assertIn("未发送 Gemini 消息。", out_default)
        self.assertIn("当前会话模型 ID：gemini-app", out_default)
        self.assertEqual(calls[0], ("GeminiDock 自检", ""))

        h.send({"jsonrpc": "2.0", "id": 3, "method": "session/new", "params": {"cwd": "/tmp/sc2"}})
        sid2 = h.wait_response(3)["result"]["sessionId"]
        h.send({"jsonrpc": "2.0", "id": 4, "method": "session/set_model", "params": {"sessionId": sid2, "modelId": "Neon"}})
        self.assertEqual(h.wait_response(4)["result"], {})

        handoff_prompt = (
            "<managed_agent_profile>\nsecret profile\n</managed_agent_profile>\n\n"
            "Task to complete:\n\n"
            "GeminiDock 自检\n\n"
            "<handoff>\nContext:\n- offline check\n</handoff>"
        )
        h.send({"jsonrpc": "2.0", "id": 5, "method": "session/prompt", "params": {"sessionId": sid2, "prompt": [{"type": "text", "text": handoff_prompt}]}})
        self.assertEqual(h.wait_response(5)["result"]["stopReason"], "end_turn")
        out_neon = "".join(h.text_chunks(sid2))
        self.assertIn("当前会话模型 ID：Neon", out_neon)
        self.assertNotIn("secret profile", out_neon)
        self.assertEqual(calls[1][1], "Neon")

        before_chunks = len(h.text_chunks(sid2))
        h.send({"jsonrpc": "2.0", "id": 6, "method": "session/prompt", "params": {"sessionId": sid2, "prompt": [{"type": "text", "text": "请解释 GeminiDock 自检"}]}})
        self.assertEqual(h.wait_response(6)["result"]["stopReason"], "end_turn")
        self.assertEqual(h.text_chunks(sid2)[before_chunks:], ["normal-reply"])
        self.assertFalse(is_self_check_prompt("GeminiDock 自检\n顺便修改文件"))
        self.assertTrue(is_self_check_prompt("GeminiDock 自检\n<handoff>\nContext:\n- a\n</handoff>"))


class TestStdioSubprocessEndToEnd(unittest.TestCase):
    """通过临时隔离 fake dock_backend.py 和 dock_models.py 验证真实 stdio 子进程交互。"""

    def test_stdio_main_chat_and_task_expert_flow(self) -> None:
        source_script = Path(__file__).resolve().parent / "geminidock_acp.py"
        with tempfile.TemporaryDirectory(dir=source_script.parent) as tmpdir:
            tmp_path = Path(tmpdir)
            script_path = tmp_path / "geminidock_acp.py"
            script_path.write_text(source_script.read_text(encoding="utf-8"), encoding="utf-8")
            models_file = tmp_path / "models.json"
            models_file.write_text(json.dumps(["Carbon", "Neon"]), encoding="utf-8")
            fake_models = tmp_path / "dock_models.py"
            fake_models.write_text(
                "import json\n"
                "from pathlib import Path\n"
                "def available_models():\n"
                "    return json.loads((Path(__file__).resolve().parent / 'models.json').read_text(encoding='utf-8'))\n",
                encoding="utf-8",
            )
            fake_backend = tmp_path / "dock_backend.py"
            fake_backend.write_text(
                "class DockError(Exception):\n"
                "    pass\n"
                "def run_turn(cwd, text, model, conv_id, cancel, progress):\n"
                "    if text == 'boom':\n"
                "        raise DockError('backend failed')\n"
                "    if text == 'wait':\n"
                "        progress('等待中')\n"
                "        cancel.wait(timeout=5)\n"
                "        return ('stopped', 'conv-cancelled')\n"
                "    if text.partition('\\n\\n<handoff>')[0].strip() == 'GeminiDock 自检':\n"
                "        return (f'GeminiDock 本机自检 · {cwd}\\n未发送 Gemini 消息。', conv_id or '')\n"
                "    reply = f'[{model or \"default\"}|{conv_id or \"new\"}] {text}'\n"
                "    progress(reply[:5])\n"
                "    progress(reply)\n"
                "    return (reply, conv_id or f'c-{len(text)}')\n",
                encoding="utf-8",
            )
            env = os.environ.copy()
            env["PYTHONPATH"] = tmpdir
            proc = subprocess.Popen(
                [sys.executable, "-B", str(script_path)],
                cwd=tmpdir,
                stdin=subprocess.PIPE,
                stdout=subprocess.PIPE,
                stderr=subprocess.PIPE,
                env=env,
                text=True,
                encoding="utf-8",
            )
            assert proc.stdin is not None and proc.stdout is not None
            try:
                def write_msg(payload: Dict[str, Any]) -> None:
                    proc.stdin.write(json.dumps(payload, ensure_ascii=False) + "\n")
                    proc.stdin.flush()

                def read_until_id(req_id: Any) -> Tuple[Dict[str, Any], List[Dict[str, Any]]]:
                    notes: List[Dict[str, Any]] = []
                    while True:
                        line = proc.stdout.readline()
                        self.assertTrue(line, "ACP process exited unexpectedly")
                        obj = json.loads(line)
                        if obj.get("id") == req_id:
                            return obj, notes
                        notes.append(obj)

                proc.stdin.write("{bad json\n")
                proc.stdin.flush()
                bad_res = json.loads(proc.stdout.readline())
                self.assertEqual(bad_res["error"]["code"], -32700)

                write_msg({"jsonrpc": "2.0", "id": 1, "method": "initialize", "params": {"protocolVersion": 1}})
                init_res, _ = read_until_id(1)
                self.assertEqual(init_res["result"]["agentInfo"]["name"], "geminidock-acp")

                write_msg({"jsonrpc": "2.0", "id": 2, "method": "session/new", "params": {"cwd": tmpdir}})
                new_res, _ = read_until_id(2)
                sid = new_res["result"]["sessionId"]
                expected_catalog = [
                    (DEFAULT_MODEL_ID, DEFAULT_MODEL_NAME),
                    ("Carbon", f"{MODEL_NAME_PREFIX}Carbon"),
                    ("Neon", f"{MODEL_NAME_PREFIX}Neon"),
                ]
                self.assertEqual(
                    [(m["modelId"], m["name"]) for m in new_res["result"]["models"]["availableModels"]],
                    expected_catalog,
                )
                self.assertEqual(
                    [(o["value"], o["name"]) for o in new_res["result"]["configOptions"][0]["options"]],
                    expected_catalog,
                )

                models_file.write_text(json.dumps(["Hydrogen"]), encoding="utf-8")
                write_msg({"jsonrpc": "2.0", "id": 20, "method": "session/new", "params": {"cwd": tmpdir}})
                new_res2, _ = read_until_id(20)
                sid2 = new_res2["result"]["sessionId"]
                self.assertEqual(
                    [(m["modelId"], m["name"]) for m in new_res2["result"]["models"]["availableModels"]],
                    [(DEFAULT_MODEL_ID, DEFAULT_MODEL_NAME), ("Hydrogen", f"{MODEL_NAME_PREFIX}Hydrogen")],
                )

                task_prompt = (
                    "<managed_agent_profile>\nsecret role\n</managed_agent_profile>\n\n"
                    "Task to complete:\n\n你好"
                )
                write_msg({"jsonrpc": "2.0", "id": 3, "method": "session/prompt", "params": {"sessionId": sid, "prompt": [{"type": "text", "text": task_prompt}]}})
                res3, notes3 = read_until_id(3)
                self.assertEqual(res3["result"]["stopReason"], "end_turn")
                text3 = "".join(n["params"]["update"]["content"]["text"] for n in notes3)
                self.assertEqual(text3, "[default|new] 你好")
                self.assertNotIn("secret role", text3)

                write_msg({"jsonrpc": "2.0", "id": 4, "method": "session/set_model", "params": {"sessionId": sid, "modelId": "Neon"}})
                read_until_id(4)

                write_msg({"jsonrpc": "2.0", "id": 21, "method": "session/set_model", "params": {"sessionId": sid, "modelId": "Hydrogen"}})
                err_cross, _ = read_until_id(21)
                self.assertEqual(err_cross["error"]["code"], INVALID_PARAMS)
                write_msg({"jsonrpc": "2.0", "id": 30, "method": "session/set_model", "params": {"sessionId": sid, "modelId": "Neon"}})
                restored, _ = read_until_id(30)
                self.assertEqual(restored['result'], {})

                write_msg({"jsonrpc": "2.0", "id": 22, "method": "session/set_config_option", "params": {"sessionId": sid2, "configId": "model", "value": "Hydrogen"}})
                cfg2, _ = read_until_id(22)
                self.assertEqual(cfg2["result"]["configOptions"][0]["currentValue"], "Hydrogen")

                self_check_prompt = (
                    "<managed_agent_profile>\nsecret role\n</managed_agent_profile>\n\n"
                    "Task to complete:\n\nGeminiDock 自检\n\n<handoff>\nContext:\n- sdk check\n</handoff>"
                )
                write_msg({"jsonrpc": "2.0", "id": 23, "method": "session/prompt", "params": {"sessionId": sid2, "prompt": [{"type": "text", "text": self_check_prompt}]}})
                res23, notes23 = read_until_id(23)
                self.assertEqual(res23["result"]["stopReason"], "end_turn")
                text23 = "".join(n["params"]["update"]["content"]["text"] for n in notes23)
                self.assertIn("未发送 Gemini 消息。", text23)
                self.assertIn("当前会话模型 ID：Hydrogen", text23)
                self.assertNotIn("secret role", text23)

                write_msg({"jsonrpc": "2.0", "id": 5, "method": "session/prompt", "params": {"sessionId": sid, "prompt": [{"type": "text", "text": "追问"}]}})
                res5, notes5 = read_until_id(5)
                self.assertEqual(res5["result"]["stopReason"], "end_turn")
                text5 = "".join(n["params"]["update"]["content"]["text"] for n in notes5)
                self.assertEqual(text5, "[Neon|c-2] 追问")

                write_msg({"jsonrpc": "2.0", "id": 6, "method": "session/prompt", "params": {"sessionId": sid, "prompt": [{"type": "text", "text": "boom"}]}})
                res6, _ = read_until_id(6)
                self.assertIn("backend failed", res6["error"]["message"])

                write_msg({"jsonrpc": "2.0", "id": 7, "method": "session/prompt", "params": {"sessionId": sid, "prompt": [{"type": "text", "text": "wait"}]}})
                first_note = json.loads(proc.stdout.readline())
                self.assertEqual(first_note["params"]["update"]["content"]["text"], "等待中")
                write_msg({"jsonrpc": "2.0", "method": "session/cancel", "params": {"sessionId": sid}})
                res7, _ = read_until_id(7)
                self.assertEqual(res7["result"]["stopReason"], "cancelled")

                write_msg({"jsonrpc": "2.0", "id": 8, "method": "session/prompt", "params": {"sessionId": sid, "prompt": [{"type": "text", "text": "新"}]}})
                res8, notes8 = read_until_id(8)
                self.assertEqual(res8["result"]["stopReason"], "end_turn")
                text8 = "".join(n["params"]["update"]["content"]["text"] for n in notes8)
                self.assertEqual(text8, "[Neon|new] 新")

                write_msg({"jsonrpc": "2.0", "id": 24, "method": "session/set_config_option", "params": {"sessionId": sid2, "configId": "model", "value": DEFAULT_MODEL_ID}})
                cfg_back, _ = read_until_id(24)
                self.assertEqual(cfg_back["result"]["configOptions"][0]["currentValue"], DEFAULT_MODEL_ID)

                write_msg({"jsonrpc": "2.0", "id": 25, "method": "session/prompt", "params": {"sessionId": sid2, "prompt": [{"type": "text", "text": "GeminiDock 自检"}]}})
                res25, notes25 = read_until_id(25)
                self.assertEqual(res25["result"]["stopReason"], "end_turn")
                text25 = "".join(n["params"]["update"]["content"]["text"] for n in notes25)
                self.assertIn("当前会话模型 ID：gemini-app", text25)
            finally:
                if proc.stdin:
                    proc.stdin.close()
                proc.wait(timeout=5)
                stderr_out = proc.stderr.read() if proc.stderr else ""
                if proc.stdout:
                    proc.stdout.close()
                if proc.stderr:
                    proc.stderr.close()
            self.assertEqual(stderr_out, "")
            self.assertEqual(proc.returncode, 0)


if __name__ == "__main__":
    unittest.main()
