"""Alma bridge to GeminiDock's native AX helper. No network listener or API key."""
import contextlib
import fcntl
import hashlib
import json
import os
from pathlib import Path
import stat
import subprocess
import threading
import time
import uuid

ROOT = Path(__file__).resolve().parent
HELPER = ROOT / 'GeminiDock' / 'gemini-ax-helper'
TIMEOUT = 900
MAX_RESULT = 4 * 1024 * 1024


class DockError(RuntimeError):
    pass


class _SlotLease:
    """持有单个 Gemini 槽位的跨进程非阻塞文件锁。"""

    def __init__(self, key, fd):
        self.key = key
        self._fd = fd
        self._lock = threading.Lock()
        self._closed = False

    def matches(self, root, account, cid):
        with self._lock:
            return not self._closed and self.key == _lease_key(root, account, cid)

    def release(self):
        with self._lock:
            if self._closed:
                return
            self._closed = True
            fd = self._fd
            self._fd = None
        if fd is not None:
            try:
                fcntl.flock(fd, fcntl.LOCK_UN)
            except OSError:
                pass
            try:
                os.close(fd)
            except OSError:
                pass

    def __del__(self):
        self.release()


class _LeasedConvID(str):
    """随 conv_id 字符串生命周期持有槽位租约，避免 ACP 并发撞车。"""

    def __new__(cls, value, lease=None):
        obj = super().__new__(cls, value)
        obj._lease = lease
        return obj

    def release(self):
        lease = getattr(self, '_lease', None)
        if lease is not None:
            lease.release()


def _ax(*args):
    try:
        proc = subprocess.run([str(HELPER), *args], stdin=subprocess.DEVNULL,
                              capture_output=True, timeout=50, check=False)
        data = json.loads(proc.stdout)
    except subprocess.TimeoutExpired as e:
        raise DockError('Gemini 界面响应超时，请检查原会话。为避免重复执行，未重发。') from e
    except (OSError, ValueError) as e:
        raise DockError('无法运行 GeminiDock 辅助程序，请检查安装和权限。') from e
    if proc.returncode or not data.get('ok'):
        if data.get('code') == 10:
            raise DockError(f'请在 macOS 隐私与安全性 → 辅助功能中授权 Alma 和 {HELPER}')
        raise DockError(data.get('error') or f'GeminiDock 操作失败，退出码 {proc.returncode}')
    return data


@contextlib.contextmanager
def _ui(cancel=None, timeout=90):
    # All ACP subprocesses share the same desktop. Only serialize UI operations.
    lock = ROOT / '.geminidock-ui.lock'
    with os.fdopen(os.open(lock, os.O_RDWR | os.O_CREAT | os.O_NOFOLLOW, 0o600), 'r+') as f:
        end = time.monotonic() + timeout
        while True:
            if cancel is not None and cancel.is_set():
                raise DockError('已取消，未派发。')
            try:
                fcntl.flock(f, fcntl.LOCK_EX | fcntl.LOCK_NB)
                break
            except BlockingIOError:
                if time.monotonic() > end:
                    raise DockError('Gemini 正忙，等待操作界面超时。')
                time.sleep(0.15)
        yield


def _lease_key(root, account, cid):
    return (str((root / '.geminidock-leases').resolve(strict=False)), account, cid)


def _try_acquire_lease(account, cid):
    """非阻塞获取单个槽位的跨进程文件锁；已被占用时返回 None。"""
    lease_dir = ROOT / '.geminidock-leases'
    if lease_dir.is_symlink():
        raise DockError('GeminiDock 会话锁目录不能是符号链接。')
    lease_dir.mkdir(mode=0o700, exist_ok=True)
    if not lease_dir.is_dir():
        raise DockError('GeminiDock 会话锁目录无效。')
    key = _lease_key(ROOT, account, cid)
    digest = hashlib.sha256(json.dumps([account, cid], ensure_ascii=False).encode('utf-8')).hexdigest()
    lock_path = lease_dir / f'{digest}.lock'
    try:
        fd = os.open(lock_path, os.O_RDWR | os.O_CREAT | os.O_NOFOLLOW, 0o600)
    except OSError as exc:
        raise DockError('无法安全打开 GeminiDock 会话锁文件，请确认它不是符号链接。') from exc
    try:
        fcntl.flock(fd, fcntl.LOCK_EX | fcntl.LOCK_NB)
    except BlockingIOError:
        os.close(fd)
        return None
    except Exception:
        os.close(fd)
        raise
    return _SlotLease(key, fd)


def _load_pool_slots(account, mount, project):
    """只读加载会话池，返回账号、完整挂载目录和项目路径均精确匹配的槽位 ID。"""
    if not isinstance(account, str) or not account or ':' in account:
        raise DockError('无法确定当前 Gemini 账号。')
    pool_path = ROOT / '.geminidock-pool.json'
    try:
        fd = os.open(pool_path, os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK)
    except FileNotFoundError as exc:
        raise DockError(f'未找到 GeminiDock 会话池文件 {pool_path}，已静默拒绝，未弹窗。') from exc
    except OSError as exc:
        raise DockError('无法安全读取 GeminiDock 会话池文件，请确认它不是符号链接且权限正确。') from exc
    with os.fdopen(fd, 'rb') as f:
        info = os.fstat(fd)
        if not stat.S_ISREG(info.st_mode):
            raise DockError('GeminiDock 会话池文件必须是普通文件。')
        raw = f.read()
    try:
        data = json.loads(raw.decode('utf-8'))
    except (UnicodeDecodeError, ValueError) as exc:
        raise DockError('GeminiDock 会话池文件格式无效，请检查 .geminidock-pool.json。') from exc
    if not isinstance(data, dict) or not isinstance(data.get('slots'), list):
        raise DockError('GeminiDock 会话池文件格式无效，缺少 slots 列表。')
    matched = []
    seen = set()
    for item in data['slots']:
        if not isinstance(item, dict):
            continue
        s_account = item.get('account')
        s_mount = item.get('mount')
        s_project = item.get('project')
        cid = item.get('id')
        if not all(isinstance(v, str) and v for v in (s_account, s_mount, s_project, cid)):
            continue
        if s_account != account:
            continue
        if cid != cid.strip() or any(ch in cid for ch in ('\x00', '\r', '\n', ':')):
            continue
        if not os.path.isabs(s_mount) or not os.path.isabs(s_project):
            continue
        try:
            slot_mount = Path(s_mount).resolve(strict=True)
            slot_project = Path(s_project).resolve(strict=True)
        except OSError:
            continue
        if slot_mount == mount and slot_project == project and cid not in seen:
            seen.add(cid)
            matched.append(cid)
    return matched


def _probe_slot(cid, account, mount):
    """在 UI 锁内无发送探测候选会话是否空闲。"""
    return _ax(
        'continue-conv',
        '--conv-id', cid,
        '--alma-quiet',
        '--alma-probe',
        '--alma-account', account,
        '--mount-dir', str(mount),
    )


def _probe_ok(response, cid):
    return (
        isinstance(response, dict)
        and response.get('ok') is True
        and response.get('conv_id') == cid
        and response.get('continued') is False
        and response.get('in_progress') is False
        and response.get('needs_attention') is False
    )


def _write_task_brief(project, text):
    """创建独立任务目录并写入仅本机用户可读的 brief.md。"""
    task_root = project / '.gemini-task'
    task_root.mkdir(mode=0o700, exist_ok=True)
    if task_root.is_symlink():
        raise DockError('项目的 .gemini-task 不能是符号链接。')
    folder = task_root / ('alma-' + uuid.uuid4().hex)
    folder.mkdir(mode=0o700)
    brief = folder / 'brief.md'
    brief.write_text(text, encoding='utf-8')
    brief.chmod(0o600)
    return folder


def _read_remote_target(project):
    """安全只读远程遥控标记文件 .agy-remote-target.json，非远程项目返回 None。"""
    marker = project / '.agy-remote-target.json'
    try:
        fd = os.open(marker, os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK)
    except OSError:
        return None
    with os.fdopen(fd, 'rb') as f:
        info = os.fstat(fd)
        if not stat.S_ISREG(info.st_mode):
            return None
        raw = f.read(16385)
    if not raw or len(raw) > 16384:
        return None
    try:
        data = json.loads(raw.decode('utf-8'))
    except (UnicodeDecodeError, ValueError):
        return None
    if not isinstance(data, dict):
        return None
    machine = data.get('target_machine')
    if not isinstance(machine, str) or not machine.strip():
        return None
    workspace_root = data.get('workspace_root')
    return {
        'target_machine': machine.strip(),
        'workspace_root': workspace_root.strip() if isinstance(workspace_root, str) else '',
    }


def _resolve_mount_and_project(project):
    """解析挂载目录与槽位项目；未关联的远程遥控工作区可回退复用 Gemini工作区。"""
    remote_target = _read_remote_target(project)
    try:
        mount, account = _mount(project)
        return project, mount, account, remote_target
    except DockError:
        if remote_target is None:
            raise
        fallback = ROOT / 'Gemini工作区'
        if fallback.is_symlink() or not fallback.is_dir():
            raise
        resolved_fallback = fallback.resolve(strict=True)
        mount, account = _mount(resolved_fallback)
        return resolved_fallback, mount, account, remote_target


def _build_prompt(mount, project, folder, is_followup, remote_target=None):
    """区分独立新任务与继续追问的投递指令，正文始终留在 brief.md。"""
    task_path = json.dumps(str(folder.relative_to(mount)), ensure_ascii=False)
    scope = json.dumps(str(project.relative_to(mount)), ensure_ascii=False)
    if is_followup:
        lead = '这是当前会话的继续追问，请结合本会话前文上下文处理。'
    else:
        lead = '这是一个独立的新任务，请完全忽略本会话以前的所有消息、上下文和历史任务文件，不要引用旧内容。'
    remote_hint = ''
    if remote_target:
        machine = remote_target.get('target_machine', '')
        ws_root = remote_target.get('workspace_root', '')
        remote_hint = (
            f'当前为远程遥控工作区（目标机器 {machine}'
            + (f'，远端根目录 {ws_root}' if ws_root else '')
            + '），读写远端项目文件或执行远端命令请直接通过本任务目录 alma-tools.json 中的 workpc_* 工具完成，'
            '不要把本地任务交换目录当作远端源码目录。'
        )
    return (
        f'{lead}仅在项目 {scope} 内处理。读取任务目录 {task_path} 中的 brief.md，它是用户本轮请求。'
        f'{remote_hint}'
        '需要产出代码、网页、文档或其他文件时，直接在项目目录内创建或修改对应文件（不要写进 .gemini-task），'
        '并在回答里列出相对路径；纯问答则只回答。把回答正文按顺序追加到同一任务目录的 result.md，'
        '全部结束后在最后单独写一行 DONE。不要修改其他任务的文件。'
    )


def _select_slot_and_send(project, mount, account, text, model, conv_id, cancel, tools=None, remote_target=None):
    """在 UI 锁内完成租约锁定、空闲探测与单次定向投递，不弹窗不重试。"""
    reused_lease = False
    lease = None
    target_cid = None
    if conv_id:
        owner, sep, original = conv_id.partition(':')
        if not sep or owner != account or not original:
            raise DockError('Gemini 账号已切换或会话无效，请新建聊天。')
        slots = _load_pool_slots(account, mount, project)
        if original not in slots:
            raise DockError('原会话未在当前项目和账号的会话池中登记，已拒绝发送。')
        candidate_lease = conv_id._lease if isinstance(conv_id, _LeasedConvID) else None
        if candidate_lease is not None and candidate_lease.matches(ROOT, account, original):
            lease = candidate_lease
            reused_lease = True
        else:
            lease = _try_acquire_lease(account, original)
            if lease is None:
                raise DockError('原 Gemini 会话正被其他任务占用，未发送。')
        try:
            response = _probe_slot(original, account, mount)
        except DockError as exc:
            if not reused_lease:
                lease.release()
            raise DockError(f'原会话当前不可用，未发送：{exc}') from exc
        if not _probe_ok(response, original):
            if not reused_lease:
                lease.release()
            raise DockError('原会话正忙或等待确认，未发送。')
        target_cid = original
    else:
        slots = _load_pool_slots(account, mount, project)
        if not slots:
            raise DockError(f'当前项目 {project} 与账号 {account} 无已登记的 GeminiDock 槽位，已静默拒绝，未弹窗。')
        busy_count = 0
        probe_errors = []
        for candidate in slots:
            if cancel.is_set():
                raise DockError('已取消，未派发。')
            candidate_lease = _try_acquire_lease(account, candidate)
            if candidate_lease is None:
                busy_count += 1
                continue
            try:
                response = _probe_slot(candidate, account, mount)
            except DockError as exc:
                candidate_lease.release()
                probe_errors.append(str(exc))
                continue
            if not _probe_ok(response, candidate):
                candidate_lease.release()
                busy_count += 1
                continue
            lease = candidate_lease
            target_cid = candidate
            break
        if target_cid is None:
            detail = f'占用或忙碌 {busy_count} 个'
            if probe_errors:
                detail += f'，探测失败 {len(probe_errors)} 个：{probe_errors[-1]}'
            raise DockError(f'当前项目与账号无可用空闲槽位（{detail}），已静默拒绝，未弹窗。')

    handed_off = False
    try:
        folder = _write_task_brief(project, text)
        prompt = _build_prompt(mount, project, folder, is_followup=bool(conv_id), remote_target=remote_target)
        if tools is not None:
            prompt += tools.install(folder)
        args = [
            'continue-conv',
            '--conv-id', target_cid,
            '--alma-quiet',
            '--alma-account', account,
            '--mount-dir', str(mount),
            '--prompt', prompt,
        ]
        if model and model != 'gemini-app':
            args.extend(['--model', model])
        if cancel.is_set():
            raise DockError('已取消，未派发。')
        response = _ax(*args)
        if not isinstance(response, dict) or response.get('continued') is not True or response.get('conv_id') != target_cid:
            raise DockError('未确认会话投递成功，不自动重发。')
        handed_off = True
        return folder, target_cid, lease, reused_lease
    finally:
        if not handed_off and not reused_lease and lease is not None:
            lease.release()


def _mount(project):
    current = _ax('check')
    if current.get('password_required'):
        raise DockError('请先解锁 Mac。')
    resolved = _ax('resolve-mount', '--dir', str(project))
    folder = resolved.get('mount_dir')
    if not folder or resolved.get('folder_mode') not in ('exact', 'parent'):
        raise DockError(f'请在 Gemini → 设置 → 任务 → 关联的文件夹中添加 {project}。')
    mount = Path(folder).resolve(strict=True)
    if not project.is_relative_to(mount):
        raise DockError('Gemini 关联目录与当前项目不匹配。')
    account = resolved.get('active_user_alias', '')
    return mount, account if isinstance(account, str) else ''


def _snapshot(folder):
    try:
        fd = os.open('result.md', os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK, dir_fd=folder)
    except FileNotFoundError:
        return '', False
    with os.fdopen(fd, 'rb') as f:
        info = os.fstat(fd)
        if not stat.S_ISREG(info.st_mode) or info.st_nlink != 1:
            raise DockError('拒绝读取链接或非普通结果文件。')
        raw = f.read(MAX_RESULT + 1)
    if len(raw) > MAX_RESULT:
        raise DockError('结果超过 4 MiB，请在项目中查看 result.md。')
    try:
        text = raw.decode('utf-8').rstrip()
    except UnicodeDecodeError:
        return '', False  # partial UTF-8 write
    body, _, marker = text.rpartition('\n')
    if marker.strip() == 'DONE':
        return body.rstrip(), True
    return text, False


def _wait(folder, cid, cancel, progress, tools=None):
    deadline = time.monotonic() + TIMEOUT
    next_status = time.monotonic() + 12
    idle = 0
    last = ''
    while not cancel.is_set() and time.monotonic() < deadline:
        text, done = _snapshot(folder)
        if done:
            if not text:
                raise DockError('Gemini 已结束，但没有返回正文。')
            return text, cid
        if tools is not None and tools.poll(folder):
            idle = 0
            next_status = time.monotonic() + 12
        if text and text != last:
            last = text
            progress(text)
        if time.monotonic() >= next_status:
            with _ui():
                state = _ax('conv-status', '--conv-id', cid)
            if state.get('needs_attention'):
                raise DockError('Gemini 正在等待你确认工具操作。请检查原会话，本次没有自动批准或重发。')
            idle = idle + 1 if state.get('conv_found') and state.get('in_progress') is False else 0
            if idle >= 3:
                raise DockError('Gemini 会话已停止，未收到完整结果。请检查原会话和项目中的 .gemini-task。')
            next_status = time.monotonic() + 10
        cancel.wait(0.4)
    try:
        with _ui():
            stopped = _ax('stop-conv', '--conv-id', cid, '--wait-sec', '5')
        if not stopped.get('stopped'):
            raise DockError('未收到停止确认。')
    except DockError as exc:
        error = DockError('未能确认 Gemini 已停止，请检查原会话。')
        error.stop_unconfirmed = True
        raise error from exc
    raise DockError('任务已取消。' if cancel.is_set() else 'Gemini 任务超过 15 分钟，已请求停止。')


def _self_check(project, conv_id):
    """只读执行环境与池登记检查，不发送消息也不加租约锁。"""
    try:
        effective_project, mount, account, remote_target = _resolve_mount_and_project(project)
        slots = _load_pool_slots(account, mount, effective_project)
        reuse_note = ''
        if remote_target and effective_project != project:
            machine = remote_target.get('target_machine', '')
            reuse_note = f'（远程遥控目标 {machine}，已复用 {effective_project.name}）'
        if slots:
            state = f'权限、项目关联和会话池检查已通过{reuse_note}。本项目已登记槽位：{len(slots)} 个。'
        else:
            state = f'权限和项目关联已通过{reuse_note}，但本项目已登记槽位：0 个。正式任务将静默拒绝，不会弹窗兜底。'
    except DockError as exc:
        state = f'{exc}\n本项目已登记槽位：0 个。'
    return f'GeminiDock 本机自检 · {project}\n{state}\n未发送 Gemini 消息。', conv_id or ''


def run_turn(cwd, text, model, conv_id, cancel, progress, *, tools=None):
    """执行单轮 GeminiDock 请求，通过独立池与跨进程租约静默投递。"""
    project = Path(cwd).resolve(strict=True)
    if project == Path(__file__).resolve().parent:
        project = project / 'Gemini工作区'
        if project.is_symlink() or not project.is_dir():
            raise DockError('请恢复 myalma 目录下的独立文件夹 Gemini工作区。')
    if text.partition('\n\n<handoff>')[0].strip() == 'GeminiDock 自检':
        return _self_check(project, conv_id)
    if not project.is_dir() or project in (Path('/'), Path.home()):
        raise DockError('请在 Alma 选择一个具体的本地项目目录。')
    if not text.strip() or cancel.is_set():
        raise DockError('没有待发送的任务。')
    with _ui(cancel):
        effective_project, mount, account, remote_target = _resolve_mount_and_project(project)
        folder, cid, lease, reused_lease = _select_slot_and_send(
            effective_project, mount, account, text, model, conv_id, cancel, tools, remote_target=remote_target
        )
    returned_lease = False
    fd = None
    try:
        fd = os.open(folder, os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW)
        result, _ = _wait(fd, cid, cancel, progress, tools)
        returned_lease = True
        if reused_lease:
            return result, conv_id
        return result, _LeasedConvID(account + ':' + cid, lease)
    finally:
        if fd is not None:
            os.close(fd)
        if not returned_lease and not reused_lease and lease is not None:
            lease.release()
