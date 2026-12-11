#!/usr/bin/env python3
"""Actual component on local Chromium/React UMD; mock API and no full panel build."""
import os, pathlib, subprocess, json, sys
from playwright.sync_api import sync_playwright, expect
root=pathlib.Path(__file__).resolve().parents[1]
react_root=pathlib.Path(os.environ.get('REACT_UMD_ROOT','/opt/pyvenv/lib/python3.13/site-packages/nbclassic/static/components'))
react=react_root/'react/umd/react.production.min.js'; dom=react_root/'react-dom/umd/react-dom.production.min.js'
assert react.is_file() and dom.is_file()
env={**os.environ,'NODE_PATH':subprocess.check_output(['npm','root','-g'],text=True).strip()}
files=[root/'vite-frontend/src/pages/tunnel/weight-plan.ts',root/'vite-frontend/src/pages/tunnel/components/weight-plan.tsx']
script='''const ts=require('typescript'),fs=require('fs');for(const p of process.argv.slice(1)){const r=ts.transpileModule(fs.readFileSync(p,'utf8'),{fileName:p,reportDiagnostics:true,compilerOptions:{target:ts.ScriptTarget.ES2020,module:ts.ModuleKind.CommonJS,jsx:ts.JsxEmit.React}});if(r.diagnostics.some(d=>d.category===ts.DiagnosticCategory.Error)){console.error(r.diagnostics);process.exit(1)}console.log(JSON.stringify(r.outputText))}'''
a,b=[json.loads(x) for x in subprocess.check_output(['node','-e',script,*map(str,files)],env=env,text=True).splitlines()]
js='''const core={exports:{}};(function(exports){%s})(core.exports);
let mode='ready',calls=[],draft={id:1,type:2,inNodeId:[{nodeId:9}],chainNodes:[[{nodeId:1,strategy:'w:5',dialPort:31000},{nodeId:2,strategy:'w:2'}]]};
let nodes=[{id:1,name:'NODE-1',status:1},{id:2,name:'NODE-2',status:1}],applied=0;
const network={default:{post:async(path,body)=>{calls.push({path,body});let at=Date.now()-(mode==='expired'?61000:0);return {code:0,data:{policy:body.policy,at,expiresAt:at+60000,ready:mode!=='blocked',rows:body.members.map((m,i)=>({nodeId:m.nodeId,name:'NODE-'+m.nodeId,capacityMbps:m.capacityMbps,remainingGB:1000,daysLeft:5,headroomMbps:m.capacityMbps,cpu:10,memory:20,quotaAt:at,metricAt:at,weight:i===0?1000:400,share:i===0?5/7:2/7,...(mode==='blocked'&&i===1?{problem:'监控数据缺失'}:{})}))}}}}};
const ui={exports:{}};(function(exports,require){%s})(ui.exports,n=>n==='react'?React:n==='@/api/network'?network:core.exports);
function render(){ReactDOM.render(React.createElement(ui.exports.WeightPlanner,{members:draft.chainNodes[0],nodes,disabled:false,onApply:r=>{const next=core.exports.applyWeightPlan(draft,{role:'chain',index:0},core.exports.weightDraftSignature(draft),r,Date.now());if(next!==draft){draft=next;applied++;}}}),document.getElementById('app'))};window.readState=()=>({draft,calls,applied});window.setMode=m=>mode=m;render();'''%(a,b)
expect.set_options(timeout=5000)
with sync_playwright() as p:
    browser=p.chromium.launch(executable_path=os.environ.get('CHROMIUM_PATH','/usr/bin/chromium'),headless=True,args=['--no-sandbox'])
    page=browser.new_page(viewport={'width':1000,'height':900});page.set_default_timeout(4000); errors=[];page.on('pageerror',lambda e:(errors.append(str(e)),print('BROWSER ERROR:',e,flush=True)));page.on('dialog',lambda d:d.accept())
    page.set_content('<meta charset="utf-8"><div id="app"></div>');page.add_script_tag(path=str(react));page.add_script_tag(path=str(dom));
    if not page.evaluate("typeof React.useState === 'function' && typeof React.useEffect === 'function'"):
        print('BLOCKED: local React '+page.evaluate('React.version')+' does not support Hooks; supply React 18 UMD via REACT_UMD_ROOT');browser.close();sys.exit(77)
    page.add_script_tag(content=js);page.locator('summary').click()
    run=page.get_by_role('button',name='读取监控并计算权重');apply=page.get_by_role('button',name='应用权重到草稿')
    expect(run).to_be_disabled();page.get_by_label('NODE-1 · 可用带宽 (Mbps)').fill('500');page.get_by_label('NODE-2 · 可用带宽 (Mbps)').fill('200');expect(run).to_be_enabled();run.click();expect(apply).to_be_enabled();assert page.evaluate('readState().calls[0].body.members[0].capacityMbps')==500;print('PASS real browser preview request')
    apply.click();assert page.evaluate('readState().applied')==1;assert page.evaluate('readState().draft.chainNodes[0][0].dialPort')==31000;print('PASS real browser apply preserves NAT')
    page.get_by_label('调度目标').select_option('reset');expect(apply).to_have_count(0);print('PASS changed policy invalidates preview')
    page.evaluate("setMode('blocked')");run.click();expect(apply).to_be_disabled();expect(page.get_by_text('监控数据缺失',exact=True)).to_be_visible();print('PASS blocked row prevents application')
    page.evaluate("setMode('expired')");run.click();expect(page.get_by_text('预览已过期',exact=False)).to_be_visible();expect(apply).to_be_disabled();print('PASS expired result prevents application')
    assert not errors,errors;print('PASS no JavaScript exceptions; React '+page.evaluate('React.version'));browser.close()
