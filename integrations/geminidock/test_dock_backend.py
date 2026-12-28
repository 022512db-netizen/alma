import gc
import json
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory
import threading
import unittest
from unittest.mock import patch

import dock_backend as dock


class DockTests(unittest.TestCase):
    """GeminiDock 后台池派发、probe、租约与隔离的离线单元测试。"""

    def setUp(self):
        tmp = TemporaryDirectory(dir=dock.ROOT)
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name).resolve()
        self.mount_dir = self.root / 'mount-a'
        self.project = self.mount_dir / 'proj-a'
        self.project.mkdir(parents=True)
        self.cancel = threading.Event()
        self.user = 'user1'
        self.mounted = True
        self.folder_mode = 'exact'
        self.stopped = []
        self.interrupt = False
        self.symlink = False
        self.done = True
        self.calls = []
        self.probes = []
        self.sent = []
        self.probe_map = {}
        self.send_behavior = None
        self.on_send = None
        self.lock = threading.Lock()
        self.slot1 = 'sidebar.conversation.c_1'
        self.slot2 = 'sidebar.conversation.c_2'
        self.write_pool([
            {'account': 'user1', 'mount': str(self.mount_dir), 'project': str(self.project), 'id': self.slot1},
            {'account': 'user1', 'mount': str(self.mount_dir), 'project': str(self.project), 'id': self.slot2},
        ])
        root = patch.object(dock, 'ROOT', self.root)
        root.start()
        self.addCleanup(root.stop)
        mock = patch.object(dock, '_ax', self.fake_ax)
        mock.start()
        self.addCleanup(mock.stop)

    def write_pool(self, slots):
        pool_path = self.root / '.geminidock-pool.json'
        if pool_path.is_symlink() or pool_path.exists():
            pool_path.unlink()
        pool_path.write_text(json.dumps({'slots': slots}, ensure_ascii=False), encoding='utf-8')

    def _arg_value(self, args, flag):
        return args[args.index(flag) + 1]

    def fake_ax(self, cmd, *args):
        self.assertNotEqual(cmd, 'dispatch')
        self.assertNotIn('--allow-folder-menu', args)
        self.assertNotIn('--alma-new-session', args)
        self.assertNotIn('--allow-tool-confirmation', args)
        with self.lock:
            self.calls.append((cmd, args))
        if cmd == 'check':
            return {'trusted': True}
        if cmd == 'resolve-mount':
            mount = str(self.mount_dir) if self.mounted else ''
            return {'active_user_alias': self.user, 'mount_dir': mount, 'folder_mode': self.folder_mode}
        if cmd == 'stop-conv':
            cid = self._arg_value(args, '--conv-id')
            with self.lock:
                self.stopped.append(cid)
            return {'stopped': True}
        self.assertEqual(cmd, 'continue-conv')
        self.assertIn('--alma-quiet', args)
        self.assertEqual(self._arg_value(args, '--alma-account'), self.user)
        self.assertEqual(self._arg_value(args, '--mount-dir'), str(self.mount_dir))
        cid = self._arg_value(args, '--conv-id')
        if '--alma-probe' in args:
            self.assertNotIn('--prompt', args)
            self.assertNotIn('--model', args)
            with self.lock:
                self.probes.append(cid)
                override = self.probe_map.get(cid)
            if callable(override):
                return override(cid)
            if isinstance(override, Exception):
                raise override
            if override is not None:
                return override
            return {
                'ok': True,
                'conv_id': cid,
                'continued': False,
                'in_progress': False,
                'needs_attention': False,
            }
        prompt = self._arg_value(args, '--prompt')
        self.assertNotIn('only in brief', prompt)
        folder = next(p for p in (self.project / '.gemini-task').iterdir() if p.name in prompt)
        brief = folder / 'brief.md'
        self.assertEqual(brief.read_text(encoding='utf-8'), 'only in brief')
        self.assertEqual(brief.stat().st_mode & 0o777, 0o600)
        with self.lock:
            self.sent.append((cid, args, prompt))
            behavior = self.send_behavior
            on_send = self.on_send
        if callable(on_send):
            on_send(cid, folder)
        if callable(behavior):
            return behavior(cid)
        if isinstance(behavior, Exception):
            raise behavior
        if behavior is not None:
            return behavior
        if self.symlink:
            (folder / 'result.md').symlink_to(brief)
        else:
            (folder / 'result.md').write_text('成功\nDONE\n' if self.done else '部分', encoding='utf-8')
        if self.interrupt:
            self.cancel.set()
        return {'ok': True, 'conv_id': cid, 'continued': True}

    def turn(self, cid=None, project=None, text='only in brief', model='gemini-app'):
        target = self.project if project is None else project
        return dock.run_turn(str(target), text, model, cid, self.cancel, self.fail)

    def test_chat_and_followup_and_prompts(self):
        reply, cid = self.turn()
        self.assertEqual(reply, '成功')
        self.assertIsInstance(cid, str)
        self.assertEqual(cid, f'user1:{self.slot1}')
        self.assertEqual(self.probes, [self.slot1])
        self.assertEqual(len(self.sent), 1)
        new_prompt = self.sent[0][2]
        self.assertIn('忽略', new_prompt)
        self.assertIn('以前', new_prompt)
        self.assertNotIn('继续追问', new_prompt)

        reply2, cid2 = self.turn(cid)
        self.assertEqual(reply2, '成功')
        self.assertIs(cid2, cid)
        self.assertEqual(self.probes, [self.slot1, self.slot1])
        self.assertEqual(len(self.sent), 2)
        self.assertEqual(self.sent[1][0], self.slot1)
        followup_prompt = self.sent[1][2]
        self.assertIn('继续追问', followup_prompt)
        self.assertIn('前文', followup_prompt)
        self.assertNotIn('忽略', followup_prompt)
        self.assertEqual(len(list((self.project / '.gemini-task').iterdir())), 2)
        cid.release()

    def test_probe_skips_busy_and_invalid_states(self):
        cases = [
            {'ok': True, 'conv_id': self.slot1, 'continued': False, 'in_progress': True, 'needs_attention': False},
            {'ok': True, 'conv_id': self.slot1, 'continued': False, 'in_progress': False, 'needs_attention': True},
            {'ok': True, 'conv_id': self.slot1, 'continued': True, 'in_progress': False, 'needs_attention': False},
            {'ok': False, 'conv_id': self.slot1, 'continued': False, 'in_progress': False, 'needs_attention': False},
            {'ok': True, 'conv_id': 'other', 'continued': False, 'in_progress': False, 'needs_attention': False},
            {'ok': True, 'conv_id': self.slot1, 'continued': False, 'in_progress': False},
            dock.DockError('probe 失败'),
        ]
        for state in cases:
            with self.subTest(state=state):
                self.probes.clear()
                self.sent.clear()
                self.probe_map = {self.slot1: state}
                _, cid = self.turn()
                self.assertEqual(cid, f'user1:{self.slot2}')
                self.assertEqual(self.probes, [self.slot1, self.slot2])
                self.assertEqual(len(self.sent), 1)
                self.assertEqual(self.sent[0][0], self.slot2)
                cid.release()

    def test_all_slots_busy_fails_quietly(self):
        self.probe_map = {
            self.slot1: {'ok': True, 'conv_id': self.slot1, 'continued': False, 'in_progress': True, 'needs_attention': False},
            self.slot2: dock.DockError('忙碌'),
        }
        with self.assertRaises(dock.DockError):
            self.turn()
        self.assertEqual(self.sent, [])
        self.assertFalse((self.project / '.gemini-task').exists())

    def test_send_failure_does_not_retry_or_switch_slot(self):
        behaviors = [
            dock.DockError('超时未确认'),
            {'ok': True, 'conv_id': self.slot1, 'continued': False},
            {'ok': True, 'conv_id': self.slot2, 'continued': True},
        ]
        for behavior in behaviors:
            with self.subTest(behavior=behavior):
                self.probes.clear()
                self.sent.clear()
                self.send_behavior = behavior
                with self.assertRaises(dock.DockError):
                    self.turn()
                self.assertEqual(self.probes, [self.slot1])
                self.assertEqual(len(self.sent), 1)
                self.assertEqual(self.sent[0][0], self.slot1)
        self.send_behavior = None
        _, cid = self.turn()
        self.assertEqual(cid, f'user1:{self.slot1}')
        cid.release()

    def test_same_slot_contention_and_gc_release(self):
        _, cid1 = self.turn()
        self.assertEqual(cid1, f'user1:{self.slot1}')
        self.probes.clear()
        _, cid2 = self.turn()
        self.assertEqual(cid2, f'user1:{self.slot2}')
        self.assertEqual(self.probes, [self.slot2])

        self.sent.clear()
        with self.assertRaises(dock.DockError):
            self.turn()
        self.assertEqual(self.sent, [])

        with self.assertRaises(dock.DockError):
            self.turn(str(cid1))
        self.assertEqual(self.sent, [])

        del cid1
        gc.collect()
        _, cid3 = self.turn()
        self.assertEqual(cid3, f'user1:{self.slot1}')
        cid2.release()
        cid3.release()

    def test_followup_busy_keeps_original_slot_and_lease(self):
        _, cid1 = self.turn()
        self.probes.clear()
        self.sent.clear()
        self.probe_map = {
            self.slot1: {'ok': True, 'conv_id': self.slot1, 'continued': False, 'in_progress': True, 'needs_attention': False},
        }
        with self.assertRaises(dock.DockError):
            self.turn(cid1)
        self.assertEqual(self.probes, [self.slot1])
        self.assertEqual(self.sent, [])

        self.probe_map = {}
        self.probes.clear()
        _, cid2 = self.turn()
        self.assertEqual(cid2, f'user1:{self.slot2}')
        self.assertEqual(self.probes, [self.slot2])

        cid1.release()
        cid2.release()
        _, cid3 = self.turn()
        self.assertEqual(cid3, f'user1:{self.slot1}')
        cid3.release()

    def test_cross_process_lease_lock(self):
        _, cid1 = self.turn()
        script = (
            'from pathlib import Path; import sys; '
            'import dock_backend as dock; '
            'dock.ROOT = Path(sys.argv[1]); '
            'lease = dock._try_acquire_lease(sys.argv[2], sys.argv[3]); '
            'print("FREE" if lease is None else "ACQUIRED"); '
            'lease.release() if lease is not None else None'
        )
        repo_dir = str(Path(dock.__file__).resolve().parent)
        env = {'PYTHONPATH': repo_dir}
        busy = subprocess.run(
            [sys.executable, '-c', script, str(self.root), 'user1', self.slot1],
            env=env, capture_output=True, text=True, check=True,
        )
        self.assertEqual(busy.stdout.strip(), 'FREE')
        cid1.release()
        free = subprocess.run(
            [sys.executable, '-c', script, str(self.root), 'user1', self.slot1],
            env=env, capture_output=True, text=True, check=True,
        )
        self.assertEqual(free.stdout.strip(), 'ACQUIRED')

    def test_concurrent_threads_get_distinct_slots(self):
        self.done = False
        barrier = threading.Barrier(2)
        folders = {}
        results = {}
        errors = []

        def on_send(_cid, folder):
            with self.lock:
                folders[threading.get_ident()] = folder

        self.on_send = on_send

        def worker(name):
            def receive(_text):
                barrier.wait(timeout=5)
                with self.lock:
                    folder = folders[threading.get_ident()]
                (folder / 'result.md').write_text(f'{name}\nDONE\n', encoding='utf-8')

            try:
                results[name] = dock.run_turn(str(self.project), 'only in brief', 'gemini-app', None, self.cancel, receive)
            except Exception as exc:
                errors.append(exc)

        t1 = threading.Thread(target=worker, args=('a',))
        t2 = threading.Thread(target=worker, args=('b',))
        t1.start()
        t2.start()
        t1.join(timeout=10)
        t2.join(timeout=10)
        self.assertEqual(errors, [])
        self.assertEqual({results['a'][1], results['b'][1]}, {f'user1:{self.slot1}', f'user1:{self.slot2}'})
        results['a'][1].release()
        results['b'][1].release()

    def test_pool_missing_corrupt_and_symlink(self):
        pool_path = self.root / '.geminidock-pool.json'
        pool_path.unlink()
        with self.assertRaises(dock.DockError):
            self.turn()
        self.assertEqual(self.sent, [])
        self.assertFalse((self.project / '.gemini-task').exists())

        pool_path.write_text('{bad json', encoding='utf-8')
        with self.assertRaises(dock.DockError):
            self.turn()
        self.assertEqual(self.sent, [])

        other = self.root / 'other.json'
        other.write_text(json.dumps({'slots': []}), encoding='utf-8')
        pool_path.unlink()
        pool_path.symlink_to(other)
        with self.assertRaises(dock.DockError):
            self.turn()
        self.assertEqual(self.sent, [])

    def test_account_mount_and_project_isolation(self):
        other_mount = self.root / 'mount-b'
        other_proj = self.mount_dir / 'proj-b'
        sub_proj = self.project / 'sub'
        other_mount.mkdir()
        other_proj.mkdir()
        sub_proj.mkdir()
        self.folder_mode = 'parent'
        self.write_pool([
            {'account': 'user2', 'mount': str(self.mount_dir), 'project': str(self.project), 'id': 'sidebar.conversation.c_u2'},
            {'account': 'user1', 'mount': str(other_mount), 'project': str(self.project), 'id': 'sidebar.conversation.c_m2'},
            {'account': 'user1', 'mount': str(self.root), 'project': str(self.project), 'id': 'sidebar.conversation.c_parent_m'},
            {'account': 'user1', 'mount': str(self.mount_dir), 'project': str(self.mount_dir), 'id': 'sidebar.conversation.c_parent_p'},
            {'account': 'user1', 'mount': str(self.mount_dir), 'project': str(other_proj), 'id': 'sidebar.conversation.c_sib'},
            {'account': 'user1', 'mount': str(self.mount_dir), 'project': str(sub_proj), 'id': 'sidebar.conversation.c_sub'},
            {'account': 'user1', 'mount': str(self.mount_dir), 'project': str(self.project), 'id': self.slot2},
            {'account': 'user1', 'mount': str(self.mount_dir), 'project': str(self.project), 'id': self.slot2},
        ])
        _, cid = self.turn()
        self.assertEqual(cid, f'user1:{self.slot2}')
        self.assertEqual(self.probes, [self.slot2])

        self.user = 'user2'
        with self.assertRaises(dock.DockError):
            self.turn(cid)
        self.assertEqual(len(self.sent), 1)
        cid.release()

        self.user = 'user1'
        self.write_pool([
            {'account': 'user1', 'mount': str(self.mount_dir), 'project': str(other_proj), 'id': 'sidebar.conversation.c_sib'},
        ])
        with self.assertRaises(dock.DockError):
            self.turn(f'user1:{self.slot2}')
        self.assertEqual(len(self.sent), 1)

    def test_self_check_readonly_and_counts_slots(self):
        other_proj = self.mount_dir / 'proj-b'
        other_proj.mkdir()
        self.write_pool([
            {'account': 'user1', 'mount': str(self.mount_dir), 'project': str(self.project), 'id': self.slot1},
            {'account': 'user1', 'mount': str(self.mount_dir), 'project': str(self.project), 'id': self.slot2},
            {'account': 'user2', 'mount': str(self.mount_dir), 'project': str(self.project), 'id': 'sidebar.conversation.c_u2'},
            {'account': 'user1', 'mount': str(self.mount_dir), 'project': str(other_proj), 'id': 'sidebar.conversation.c_other'},
        ])
        reply, cid = self.turn(text='GeminiDock 自检\n\n<handoff>\nreadonly\n</handoff>')
        self.assertEqual(cid, '')
        self.assertIn('本项目已登记槽位：2 个', reply)
        self.assertIn('未发送 Gemini 消息。', reply)
        self.assertEqual(self.probes, [])
        self.assertEqual(self.sent, [])
        self.assertFalse((self.project / '.gemini-task').exists())

        (self.root / '.geminidock-pool.json').unlink()
        reply_missing, _ = self.turn(text='GeminiDock 自检')
        self.assertIn('本项目已登记槽位：0 个', reply_missing)
        self.assertIn('未发送 Gemini 消息。', reply_missing)
        self.assertEqual(self.sent, [])

    def test_no_folder(self):
        self.mounted = False
        with self.assertRaises(dock.DockError):
            self.turn()
        self.assertFalse(self.sent)
        self.assertFalse((self.project / '.gemini-task').exists())

    def test_remote_target_fallback_to_gemini_workspace(self):
        remote_proj = self.root / 'remote-win'
        remote_proj.mkdir()
        (remote_proj / '.agy-remote-target.json').write_text(
            json.dumps({'target_machine': 'DEVBOX', 'workspace_root': 'D:\\Alma'}),
            encoding='utf-8',
        )
        fallback = self.root / 'Gemini工作区'
        fallback.mkdir()
        self.write_pool([
            {'account': 'user1', 'mount': str(fallback), 'project': str(fallback), 'id': self.slot1},
        ])

        def remote_ax(cmd, *args):
            if cmd == 'check':
                return {'trusted': True}
            if cmd == 'resolve-mount':
                target = self._arg_value(args, '--dir')
                if Path(target).resolve() == fallback.resolve():
                    return {'active_user_alias': self.user, 'mount_dir': str(fallback), 'folder_mode': 'exact'}
                return {'active_user_alias': self.user, 'mount_dir': '', 'folder_mode': 'unconnected'}
            if cmd == 'continue-conv' and '--alma-probe' in args:
                return {'ok': True, 'conv_id': self.slot1, 'continued': False, 'in_progress': False, 'needs_attention': False}
            if cmd == 'continue-conv':
                prompt = self._arg_value(args, '--prompt')
                self.sent.append((self.slot1, args, prompt))
                folder = next(p for p in (fallback / '.gemini-task').iterdir() if p.name in prompt)
                (folder / 'result.md').write_text('远程完成\nDONE\n', encoding='utf-8')
                return {'ok': True, 'conv_id': self.slot1, 'continued': True}
            raise AssertionError(f'unexpected cmd: {cmd}')

        with patch.object(dock, '_ax', remote_ax):
            check_text, _ = dock.run_turn(str(remote_proj), 'GeminiDock 自检', 'gemini-app', None, self.cancel, self.fail)
            self.assertIn('DEVBOX', check_text)
            self.assertIn('已复用 Gemini工作区', check_text)
            self.assertIn('本项目已登记槽位：1 个', check_text)

            reply, cid = dock.run_turn(str(remote_proj), '检查远端', 'Helium', None, self.cancel, self.fail)
            self.assertEqual(reply, '远程完成')
            self.assertIn('workpc_*', self.sent[0][2])
            self.assertIn('DEVBOX', self.sent[0][2])
            cid.release()

    def test_cancel_releases_lease(self):
        self.interrupt = True
        with self.assertRaises(dock.DockError):
            self.turn()
        self.assertEqual(self.stopped, [self.slot1])
        self.interrupt = False
        self.cancel.clear()
        _, cid = self.turn()
        self.assertEqual(cid, f'user1:{self.slot1}')
        cid.release()

    def test_result_link_rejected(self):
        self.symlink = True
        with self.assertRaises((dock.DockError, OSError)):
            self.turn()

    def test_progress_and_model(self):
        self.done = False
        updates = []

        def receive(text):
            updates.append(text)
            result = next(self.project.glob('.gemini-task/*/result.md'))
            result.write_text('部分内容\nDONE', encoding='utf-8')

        result, cid = dock.run_turn(str(self.project), 'only in brief', 'Neon', None, self.cancel, receive)
        self.assertIn('--model', self.sent[0][1])
        self.assertIn('Neon', self.sent[0][1])
        self.assertEqual(updates, ['部分'])
        self.assertEqual(result, '部分内容')
        cid.release()


if __name__ == '__main__':
    unittest.main()
