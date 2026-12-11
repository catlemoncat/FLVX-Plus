#!/usr/bin/env python3
"""Real fresh-stack HTTP smoke test, only called by smoke-compose.sh."""
import json, os, secrets, subprocess, sys, time, urllib.request
base, project, envfile = sys.argv[1:]

def post(path, data, token=None, expected=0):
    req = urllib.request.Request(base + '/api/v1/' + path, data=json.dumps(data).encode(), headers={'Content-Type':'application/json', **({'Authorization':token} if token else {})})
    with urllib.request.urlopen(req, timeout=15) as res:
        obj = json.load(res)
    if obj['code'] != expected:
        raise AssertionError(f'{path}: code {obj["code"]}, expected {expected}: {obj.get("msg","")}')
    return obj.get('data')

def wait_frontend():
    for _ in range(60):
        try:
            with urllib.request.urlopen(base+'/',timeout=3) as res:
                if res.status==200 and '<html' in res.read().decode().lower(): return
        except Exception: time.sleep(2)
    raise RuntimeError('frontend did not serve HTML')

wait_frontend()
print('PASS frontend HTML')
post('node/list',{},expected=401)
restricted=post('user/login',{'username':'admin_user','password':'admin_user','captchaId':''})
assert restricted['requirePasswordChange'] is True
post('node/list',{},restricted['token'],expected=403)
name='plus-smoke-'+secrets.token_hex(4); password=secrets.token_urlsafe(24)
post('user/updatePassword',{'newUsername':name,'currentPassword':'admin_user','newPassword':password,'confirmPassword':password},restricted['token'])
post('node/list',{},restricted['token'],expected=401)
admin=post('user/login',{'username':name,'password':password,'captchaId':''})['token']
post('node/list',{},admin)
print('PASS real login, restricted default credentials, password change, old token invalidation')
post('node/create',{'name':'plus-smoke-node','serverIp':'192.0.2.10','port':'30000-30100'},admin)
node_id=next(n['id'] for n in post('node/list',{},admin) if n['name']=='plus-smoke-node')
plan={'monthly':'321.30','quotaGB':'6000','usedGB':'4000','daysLeft':'15','extraGB':'1000','extraCost':'100','cycleDays':30}
get=lambda:post('node/asset-plan/get',{'nodeId':node_id},admin)
assert get()['savedAt']==0
saved=post('node/asset-plan/save',{'nodeId':node_id,'plan':plan},admin)
assert get()==saved
post('node/asset-plan/save',{'nodeId':node_id,'plan':{**plan,'daysLeft':'31'}},admin,expected=-1)
assert get()==saved
print('PASS real node create, asset save/load, validation')
line_get=lambda:post('node/line-pool/get',{'nodeId':node_id},admin)
assert line_get()['revision']==0
line_request={'nodeId':node_id,'revision':0,'entries':[{'label':'IX','kind':'ix','mode':'direct','ip':'192.0.2.10'},{'label':'IEPL','kind':'iepl','mode':'nat','ip':'192.0.2.20','port':31000,'listenIp':'10.0.0.2','listenPort':30000}]}
line_saved=post('node/line-pool/save',line_request,admin)
assert line_saved['revision']==1 and line_get()==line_saved
post('node/line-pool/save',line_request,admin,expected=409)
assert line_get()==line_saved
print('PASS line inventory save/load, stale update rejected')
subprocess.run(['docker','compose','--env-file',envfile,'-p',project,'-f','compose.plus-dev.yml','restart','backend'],check=True)
for _ in range(60):
    try:
        after=get()
        break
    except Exception: time.sleep(2)
else: raise RuntimeError('backend not ready after restart')
assert after==saved
assert line_get()==line_saved
print('PASS SQLite persistence after backend restart')
print('PASS smoke test; Agent traffic, WebAuthn authenticator and browser UI interactions not covered')
