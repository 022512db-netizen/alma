import json
import os
from pathlib import Path
import tempfile
import threading
import unittest
from unittest.mock import Mock

import dock_backend as backend
from dock_tools import Permissions, TurnTools, ALLOW, DENY, RESULT_LIMIT
from geminidock_acp import redact_secrets


class ToolRoundTrip(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory(dir=backend.ROOT)
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name)
        self.fd = os.open(tmp.name, os.O_DIRECTORY | os.O_RDONLY)
        self.addCleanup(os.close, self.fd)
        self.events = []
        self.cancel = threading.Event()
        self.choice = ALLOW
        self.client = Mock()
        self.client.catalog.return_value = {'Read': {'inputSchema':{'type':'object', 'default':'do-not-send', 'properties':{'file_path':{'type':'string'}}}}}
        self.client.prepare.side_effect = lambda name,args:args
        self.client.invoke.return_value = 'demo'
        self.permissions = Permissions(self.send)
        self.tools = TurnTools(self.client, 'session-1', self.permissions, self.cancel, redact_secrets)
        self.assertIn('tool-1.json',self.tools.install(self.root))
        self.assertNotIn('do-not-send',(self.root/'alma-tools.json').read_text())

    def send(self, msg):
        self.events.append(msg)
        if msg['method'] != 'session/request_permission':
            return
        self.assertEqual(msg['params']['options'][0]['kind'],'reject_once')
        self.assertNotIn('_meta',msg['params'])
        answer = {'outcome':'selected','optionId':'yes' if self.choice == ALLOW else 'no'}
        if self.choice is None:
            answer = {'outcome':'cancelled'}
        self.permissions.receive({'jsonrpc':'2.0','id':msg['id'],'result':{'outcome':answer}})

    def request(self, n=1):
        (self.root/f'tool-{n}.json').write_text(json.dumps({'name':'Read','args':{'file_path':'demo.txt'}}))

    def test_approved_once_and_reply(self):
        self.request()
        self.assertTrue(self.tools.poll(self.fd))
        self.assertFalse(self.tools.poll(self.fd))
        self.assertEqual(self.client.invoke.call_count,1)
        self.assertEqual(json.loads((self.root/'reply-1.json').read_text()),{'ok':True,'text':'demo'})
        first,ask,last = self.events
        self.assertEqual(first['params']['update']['toolCallId'],last['params']['update']['toolCallId'])
        self.assertEqual(last['params']['update']['status'],'completed')
        self.assertEqual(ask['method'],'session/request_permission')
        self.request(2)
        self.assertTrue(self.tools.poll(self.fd))
        self.assertEqual(self.client.invoke.call_count,2)

    def test_decline_and_no_more_calls(self):
        self.choice = DENY
        self.request()
        self.tools.poll(self.fd)
        self.request(2)
        self.assertFalse(self.tools.poll(self.fd))
        self.client.invoke.assert_not_called()
        self.assertFalse(json.loads((self.root/'reply-1.json').read_text())['ok'])

    def test_native_autoapproval_runs_pwd_without_a_question(self):
        self.tools.catalog = {'Bash':{}}
        (self.root/'tool-1.json').write_text(json.dumps({'name':'Bash','args':{'command':'pwd','description':'查看当前目录'}}))
        self.assertTrue(self.tools.poll(self.fd))
        self.assertEqual(self.client.invoke.call_count,1)
        self.assertEqual(self.client.invoke.call_args.args[0],'Bash')
        self.assertFalse(any('requestUserInput' in str(e) for e in self.events))
        self.assertEqual(self.events[-1]['params']['update']['status'],'completed')

    def test_cancelled_approval_does_not_execute(self):
        self.choice = None
        self.request()
        self.tools.poll(self.fd)
        self.client.invoke.assert_not_called()

    def test_wrong_id_timeout_and_cancel(self):
        permissions = Permissions(lambda m: permissions.receive({'id':'unrelated','result':{}}))
        call = {'title':'Read','rawInput':{}}
        self.assertFalse(permissions.approve('s1',call,self.cancel,0.01))
        self.assertEqual(permissions.pending,{})
        self.cancel.set()
        self.request()
        self.assertFalse(self.tools.poll(self.fd))
        self.client.invoke.assert_not_called()

    def test_incomplete_request_unknown_and_link(self):
        f = self.root/'tool-1.json'
        f.write_text('{')
        self.assertFalse(self.tools.poll(self.fd))
        f.unlink()
        f.symlink_to(self.root/'alma-tools.json')
        with self.assertRaises(backend.DockError):
            self.tools.poll(self.fd)
        f.unlink()
        f.write_text('{"name":"unknown","args":{}}')
        with self.assertRaises(backend.DockError):
            self.tools.poll(self.fd)
        self.assertEqual(self.events,[])
        self.client.invoke.assert_not_called()

    def test_result_size_and_redaction(self):
        self.request()
        self.client.invoke.return_value = json.dumps({'password':'fixture-value','output':'a' * 17000})
        self.tools.poll(self.fd)
        text = (self.root/'reply-1.json').read_text()
        self.assertNotIn('fixture-value',text)
        self.assertLess(len(text), RESULT_LIMIT + 200)
        self.assertNotIn('fixture-value',str(self.events))

    def test_done_prevents_late_execution(self):
        self.request()
        (self.root/'result.md').write_text('ok\nDONE')
        self.assertEqual(backend._wait(self.fd,'cid',self.cancel,self.fail,self.tools), ('ok','cid'))
        self.client.invoke.assert_not_called()

    def test_in_task_result_loop(self):
        self.request()
        def answer(*unused):
            (self.root/'result.md').write_text('response\nDONE')
            return 'demo'
        self.client.invoke.side_effect = answer
        self.assertEqual(backend._wait(self.fd,'cid',self.cancel,self.fail,self.tools),('response','cid'))
        self.assertEqual(self.client.invoke.call_count,1)
        self.assertTrue((self.root/'reply-1.json').exists())
