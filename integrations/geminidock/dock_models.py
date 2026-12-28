"""Discover Gemini's model names for a new ACP session, scoped to the current account."""
import json
import os
from pathlib import Path
import re
import tempfile
import time

from dock_backend import _ax, _ui, DockError, ROOT

CACHE = ROOT / '.geminidock-models.json'


def clean_names(names):
    if not isinstance(names, list):
        return []
    filtered = {}
    for name in names:
        # These values are also ACP IDs (provider:model), UI labels and argv values.
        if not isinstance(name, str) or not re.fullmatch(r'[\w][\w .()+-]{0,79}', name):
            continue
        if name.casefold() not in ('default', 'gemini-app'):
            filtered.setdefault(name.casefold(), name)
    return [filtered[key] for key in sorted(filtered)]


def cached(account):
    try:
        if CACHE.is_symlink():
            return [], 0
        data = json.loads(CACHE.read_text(encoding='utf-8'))
        if isinstance(data, dict) and account and data.get('account') == account:
            return clean_names(data.get('models')), CACHE.stat().st_mtime
    except (OSError, ValueError):
        pass
    return [], 0


def save(account, names):
    with tempfile.NamedTemporaryFile(dir=CACHE.parent, mode='w', encoding='utf-8', delete=False) as stream:
        json.dump({'account': account, 'models': names}, stream, ensure_ascii=False)
    try:
        os.replace(stream.name, CACHE)
    finally:
        Path(stream.name).unlink(missing_ok=True)


def available_models(force=False):
    """Coalesce simultaneous probes and use the last good list when the UI is busy."""
    previous = []
    try:
        status = _ax('check')
        account = status.get('active_user_alias')
        if not account:
            raise DockError('无法确定当前 Gemini 账号。')
        previous, _ = cached(account)
        if not status.get('gemini_running') or status.get('password_required') or status.get('display_asleep'):
            raise DockError('请打开 Gemini 并解锁屏幕后刷新。')
        with _ui(timeout=2):
            previous, stamp = cached(account)
            if not force and previous and 0 <= time.time() - stamp < 5:
                return previous
            reply = _ax('list-models')
            if reply.get('active_user_alias') != account:
                raise DockError('读取模型时账号已切换，请重新刷新。')
            names = clean_names(reply.get('available_models'))
            if not names or reply.get('model_tier') not in names or reply.get('model_changed') is not False:
                raise DockError('未确认完整轮换和模型恢复，保留原目录。')
            save(account, names)
            return names
    except (DockError, OSError):
        if force:
            raise
        return previous


if __name__ == '__main__':
    print(json.dumps(available_models(force=True), ensure_ascii=False))
