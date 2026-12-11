#!/usr/bin/env python3
"""Isolated real Chromium component test; does not build or start FLVX.
Requires Python Playwright, local Chromium, global TypeScript and React/ReactDOM UMD files.
The local UMD version may differ from the panel runtime; use a full build for release validation.
"""
import os, pathlib, subprocess, json, tempfile
from playwright.sync_api import sync_playwright, expect
root=pathlib.Path(__file__).resolve().parents[1]
react_root=pathlib.Path(os.environ.get('REACT_UMD_ROOT','/opt/pyvenv/lib/python3.13/site-packages/nbclassic/static/components'))
react=react_root/'react/umd/react.production.min.js'; dom=react_root/'react-dom/umd/react-dom.production.min.js'
assert react.is_file() and dom.is_file(), 'Provide REACT_UMD_ROOT with react/umd and react-dom/umd files'
env={**os.environ,'NODE_PATH':subprocess.check_output(['npm','root','-g'],text=True).strip()}
files=[root/'vite-frontend/src/pages/tunnel/topology.ts',root/'vite-frontend/src/pages/tunnel/components/topology-editor.tsx']
script='''const ts=require('typescript'),fs=require('fs');for(const p of process.argv.slice(1)){const r=ts.transpileModule(fs.readFileSync(p,'utf8'),{fileName:p,reportDiagnostics:true,compilerOptions:{target:ts.ScriptTarget.ES2020,module:ts.ModuleKind.CommonJS,jsx:ts.JsxEmit.React}});if(r.diagnostics.some(d=>d.category===ts.DiagnosticCategory.Error)){console.error(r.diagnostics);process.exit(1)}console.log(JSON.stringify(r.outputText))}'''
a,b=[json.loads(x) for x in subprocess.check_output(['node','-e',script,*map(str,files)],env=env,text=True).splitlines()]
fixture={'id':1,'type':2,'inNodeId':[{'nodeId':1}], 'chainNodes':[[{'nodeId':2,'strategy':'w:5','dialIp':'192.0.2.5','dialPort':31000,'listenIp':'10.0.0.1','port':30000},{'nodeId':3,'strategy':'w:2'}],[{'nodeId':4,'strategy':'round'}]],'outNodeId':[{'nodeId':5,'strategy':'fifo'},{'nodeId':6,'strategy':'fifo'}]}
js=f'''const core={{exports:{{}}}};(function(exports){{{a}}})(core.exports);const ui={{exports:{{}}}};(function(exports,require){{{b}}})(ui.exports,()=>core.exports);
const original={json.dumps(fixture)};let draft=JSON.parse(JSON.stringify(original));let disabled=false;const nodes=[1,2,3,4,5,6].map(id=>({{id,name:'NODE-'+id,status:1}}));function render(){{ReactDOM.render(React.createElement(ui.exports.TopologyEditor,{{draft,nodes,disabled,onMove:(action,sig)=>{{if(core.exports.topologySignature(draft)===sig){{draft=core.exports.applyTopologyMove(draft,action);render();}}}}}}),document.getElementById('app'));}}window.getDraft=()=>draft;window.getOriginal=()=>original;window.disable=()=>{{disabled=true;render()}};render();'''
with sync_playwright() as p:
    browser=p.chromium.launch(executable_path=os.environ.get('CHROMIUM_PATH','/usr/bin/chromium'),headless=True,args=['--no-sandbox'])
    page=browser.new_page(viewport={'width':1100,'height':900}); errors=[];page.on('pageerror',lambda e:errors.append(str(e)))
    page.set_content('<meta charset="utf-8"><style>body{font:14px sans-serif;margin:20px}section{border:1px solid #ddd;padding:12px}article{padding:5px}button{margin:3px}summary{cursor:pointer}</style><div id="app"></div>')
    page.add_script_tag(path=str(react));page.add_script_tag(path=str(dom));page.add_script_tag(content=js)
    page.locator('summary').click(); expect(page.get_by_role('region',name='中转 1',exact=True)).to_contain_text('NODE-2')
    page.get_by_role('button',name='下移中转 1',exact=True).click();expect(page.get_by_role('region',name='中转 2',exact=True)).to_contain_text('NODE-2');print('PASS button hop reorder')
    page.get_by_role('button',name='拖动中转 2',exact=True).drag_to(page.get_by_role('region',name='中转 1',exact=True));expect(page.get_by_role('region',name='中转 1',exact=True)).to_contain_text('NODE-2');print('PASS real Chromium drag and drop')
    page.get_by_role('button',name='后移中转 1节点 2',exact=True).click();d=page.evaluate('getDraft()');assert [x['nodeId'] for x in d['chainNodes'][0]]==[3,2];assert d['chainNodes'][0][1]['dialPort']==31000 and d['chainNodes'][0][1]['strategy']=='w:5';print('PASS member reorder preserves NAT and weight')
    page.get_by_role('button',name='前移出口节点 6',exact=True).click();assert page.evaluate('getDraft().outNodeId.map(x=>x.nodeId)')==[6,5];print('PASS exit priority reorder')
    assert page.evaluate('getOriginal()')==fixture;page.evaluate('disable()');expect(page.get_by_role('button',name='下移中转 1',exact=True)).to_be_disabled();print('PASS immutable source and disabled state')
    assert not errors,errors;print('PASS no browser JavaScript exceptions; React '+page.evaluate('React.version'))
    browser.close()
