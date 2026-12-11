const test=require('node:test');const assert=require('node:assert/strict');
const ws=require(process.env.WORKSPACE_MODULE);const session=require(process.env.SESSION_MODULE);
const storage=()=>{const m=new Map();return {getItem:k=>m.get(k)??null,setItem:(k,v)=>m.set(k,String(v)),removeItem:k=>m.delete(k)}};
test('workspace labels normalize safely and reject remote or SVG images',()=>{
 assert.equal(ws.normalizeWorkspace({name:'  My network  ',emblem:'https://example.test/logo.png'}).name,'My network');
 assert.equal(ws.normalizeWorkspace({emblem:'data:image/svg+xml;base64,AAAA'}).emblem,'');
 assert.equal(ws.normalizeWorkspace({name:'😀'.repeat(60)}).name,'😀'.repeat(40));
 assert.equal(ws.normalizeWorkspace({name:'\u0000'}).name,ws.WORKSPACE_DEFAULT.name);
});
test('personal profiles persist separately and reset without affecting other accounts',()=>{
 const s=storage();ws.saveWorkspace('A',{name:'Network A',emblem:''},s);ws.saveWorkspace('B',{name:'Network B',emblem:''},s);
 assert.equal(ws.loadWorkspace('A',s).name,'Network A');assert.equal(ws.loadWorkspace('B',s).name,'Network B');
 ws.resetWorkspace('A',s);assert.equal(ws.loadWorkspace('A',s).name,ws.WORKSPACE_DEFAULT.name);assert.equal(ws.loadWorkspace('B',s).name,'Network B');
});
test('invalid saved preferences recover, storage errors do not claim successful saves',()=>{
 assert.deepEqual(ws.loadWorkspace('A',{getItem:()=>'{broken'}),ws.WORKSPACE_DEFAULT);
 assert.throws(()=>ws.saveWorkspace('A',{name:'Test',emblem:''},{setItem:()=>{throw new Error('quota')}}));
});
test('default-password UI state survives reload until login or logout clears it',()=>{
 global.localStorage=storage();global.window=new EventTarget();
 session.writeLoginSession({token:'test',name:'admin_user',role_id:0,requirePasswordChange:true});
 assert.equal(session.getPasswordChangeRequired(),true);assert.equal(session.readSession().isAdmin,true);
 session.clearSession();assert.equal(session.getPasswordChangeRequired(),false);assert.equal(session.getToken(),null);
 session.writeLoginSession({token:'test2',name:'newadmin',role_id:0});assert.equal(session.getPasswordChangeRequired(),false);
});
test('signed claim routing hint recovers when local flag is missing; JWT base64url handles Unicode',()=>{
 global.localStorage=storage();global.window=new EventTarget();
 const payload=Buffer.from(JSON.stringify({sub:'1',role_id:0,user:'测试管理员',exp:Math.floor(Date.now()/1000)+60,must_change_password:true})).toString('base64url');
 const token='header.'+payload+'.signature';
 session.writeLoginSession({token,name:'测试管理员',role_id:0});
 assert.equal(session.getPasswordChangeRequired(),true);
 const jwt=require(require('node:path').join(require('node:path').dirname(process.env.SESSION_MODULE),'jwt.js'));
 assert.equal(jwt.getUsernameFromToken(token),'测试管理员');assert.equal(jwt.isTokenValid(token),true);
});
