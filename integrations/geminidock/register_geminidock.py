"""Register or refresh only this local GeminiDock provider and its managed Task profiles."""
import json
from pathlib import Path
import re
import subprocess
from urllib.request import Request, build_opener, ProxyHandler

from dock_models import available_models

ROOT = Path(__file__).resolve().parent
PROVIDER = 'geminidock-local'
MODEL = 'gemini-app'
AGENT = 'gemini-app'
API = 'http://127.0.0.1:23001/api/providers'
client = build_opener(ProxyHandler({}))


def providers(path='', body=None, method=None):
    request = Request(API + path, data=json.dumps(body).encode() if body is not None else None,
                      headers={'Content-Type': 'application/json'}, method=method)
    with client.open(request, timeout=40) as response:
        return json.load(response)


def settings():
    return json.loads(subprocess.check_output(['alma', 'config', 'list']))


def profile_for(model):
    default = model == MODEL
    suffix = re.sub('[^a-z0-9]+', '-', model.lower()).strip('-') or model.encode().hex()
    return dict(id=AGENT if default else AGENT + '-' + suffix,
                name='Gemini App' if default else 'Gemini App · ' + model,
                category='custom', executionMode='general-purpose', enabled=True, builtIn=False,
                color='#3274db', model=PROVIDER + ':' + model,
                summary=('仅当用户明确指定 Gemini App 或 GeminiDock 时，通过本机 Gemini 任务模式执行独立任务。' if default
                         else f'仅在明确指定 Gemini App 的 {model} 时使用，独立执行一个任务。') + '可能消耗 Google 账户额度。',
                focus=['本地项目问答', '独立编程任务', '代码审查'], delegatesTo=[],
                prompt='只执行本轮明确委派的工作，遵循目录和读写边界。遇到需要批准的操作先停下。报告结果及验证限制。')


def with_profiles(existing, models):
    result = list(existing)
    by_id = {p['id']: p for p in result}
    for model in models:
        profile = profile_for(model)
        old = by_id.get(profile['id'])
        if old and old.get('model') != profile['model']:
            raise SystemExit(f'同名专家 {profile["id"]} 已绑定其他模型，未覆盖。')
        if not old:
            result.append(profile)
            by_id[profile['id']] = profile
    return result


def main():
    before = settings()
    script = ROOT / 'geminidock_acp.py'
    if not script.is_file() or not (ROOT / 'GeminiDock/gemini-ax-helper').is_file():
        raise SystemExit('请先准备适配器和已编译的辅助程序。')
    proposed = dict(id=PROVIDER, name='Gemini App · GeminiDock', type='acp', enabled=True,
                    models=[MODEL], acpCommand='/usr/bin/python3', acpArgs=['-B', str(script)], acpMcpServerIds=[],
                    acpEnv={'GEMINIDOCK_ALMA_TOOLS':'1','ALMA_API_URL':'http://127.0.0.1:23001'})
    existing = next((p for p in providers() if p['id'] == PROVIDER), None)
    if existing and any(existing.get(k) != proposed[k] for k in ('type', 'acpCommand', 'acpArgs', 'enabled')):
        raise SystemExit('供应商已自定义或停用，未覆盖。')
    # Fail before changing Alma on a failed live probe or an ambiguous expert name.
    ids = [MODEL, *available_models(force=True)]
    old = before['agents']['profiles']
    profiles = with_profiles(old, ids)
    if not existing:
        existing = providers(body=proposed)
        if existing['id'] != PROVIDER or existing['type'] != 'acp':
            raise SystemExit('供应商注册返回值不符。')
    env = dict(existing.get('acpEnv') or {})
    if not proposed['acpEnv'].keys() <= env.keys():
        env = {**proposed['acpEnv'], **env}
        providers('/' + PROVIDER, {'acpEnv':env}, method='PUT')
    result = providers('/' + PROVIDER + '/test', {})
    if not result.get('success') or result.get('error'):
        raise SystemExit('ACP 握手失败，请检查命令和模型发现。')
    print('ACP handshake OK', result.get('latencyMs'), 'ms')
    catalog = providers('/' + PROVIDER + '/models/fetch', {}).get('models', [])
    if not set(ids).issubset(m['id'] for m in catalog):
        raise SystemExit('Alma 与 Gemini 模型目录不一致，未更新专家。')
    # Apply persistent overrides so Fetch Models does not re-enable guessed capabilities.
    for entry in catalog:
        if entry['id'] in ids:
            entry['capabilityOverrides'] = dict(entry.get('capabilityOverrides') or {},
                                              streaming=True, vision=False, functionCalling=False,
                                              functionCallingViaXml=False)
    previous_ids = [m if isinstance(m, str) else m['id'] for m in existing['models']]
    known = {m['id'] for m in existing.get('availableModels') or []}
    enabled = [key for key in previous_ids if key in ids or any(m.get('isManual') and m['id'] == key for m in catalog)]
    enabled += [key for key in ids if key not in enabled and key not in known]
    providers('/' + PROVIDER + '/models', {'models': enabled, 'availableModels': catalog}, method='PUT')
    if profiles != old:
        if settings()['agents']['profiles'] != old:
            raise SystemExit('专家列表已变化，请重新运行。')
        subprocess.run(['alma', 'config', 'set', 'agents.profiles', json.dumps(profiles, ensure_ascii=False)],
                       check=True, stdout=subprocess.DEVNULL)
    after = settings()
    current = after['agents']['profiles']
    assert all(p in current for p in old), '已有专家配置发生变化'
    assert after['chat'].get('defaultModel') == before['chat'].get('defaultModel')
    assert all(any(p['id'] == profile_for(key)['id'] and p.get('model') == PROVIDER + ':' + key for p in current) for key in ids)
    record = next(p for p in providers() if p['id'] == PROVIDER)
    assert record['enabled'] and set(enabled) == {v if isinstance(v, str) else v['id'] for v in record['models']}
    print('已启用', enabled, '专家绑定核对通过，默认聊天模型保持不变。')


if __name__ == '__main__':
    main()
