const assert = require('node:assert/strict');
const test = require('node:test');
const {buildStages, estimateCapacity, readCapacity} = require(process.env.CAPACITY_MODULE);
const tunnel = {id:1, name:'示例', type:2, inNodeId:[{nodeId:1},{nodeId:2}], chainNodes:[[{nodeId:3},{nodeId:4}]], outNodeId:[{nodeId:5}]};
test('independent paths: 400/700/1000/1000 -> 400', () => {
 const r=estimateCapacity(buildStages(tunnel), {1:'200',2:'200',3:'500',4:'200',5:'1000'}, '1000');
 assert.equal(r.limit,400); assert.deepEqual(r.bottlenecks,['入口']);
});
test('no invented capacity: incomplete input stays unknown',()=>{
 assert.equal(estimateCapacity(buildStages(tunnel),{1:'200'},'1000').limit,null);
 assert.equal(readCapacity(''),null); assert.equal(readCapacity('-1'),null); assert.equal(readCapacity('Infinity'),null);
});
test('direct port forward has entry only before destination',()=>{
 const stages=buildStages({...tunnel,type:1}); assert.equal(stages.length,1);
 assert.equal(estimateCapacity(stages,{1:'200',2:'100'},'500').limit,300);
});
test('zero capacity and tied bottlenecks',()=>{
 const r=estimateCapacity(buildStages(tunnel),{1:'0',2:'0',3:'100',4:'100',5:'100'},'0');
 assert.equal(r.limit,0); assert.deepEqual(r.bottlenecks,['入口','最终目标']);
});
test('same node is not counted twice within a stage; cross-stage reuse is flagged',()=>{
 const stages=buildStages({...tunnel,inNodeId:[{nodeId:1},{nodeId:1}],outNodeId:[{nodeId:1}]});
 const r=estimateCapacity(stages,{1:'100',3:'100',4:'100'},'1000');
 assert.equal(stages[0].members.length,1); assert.equal(r.limit,100); assert.equal(r.sharedNode,true);
});
test('empty stage is unknown',()=>{assert.equal(estimateCapacity(buildStages({...tunnel,outNodeId:[]}),{1:'200',2:'200',3:'500',4:'200'},'1000').limit,null)});
test('single path upper bound distinguishes parallel aggregate from one connection',()=>{const r=estimateCapacity(buildStages(tunnel),{1:'200',2:'200',3:'500',4:'200',5:'1000'},'1000');assert.equal(r.limit,400);assert.equal(r.singlePathLimit,200)});
test('single path estimate respects target and incomplete data',()=>{const r=estimateCapacity(buildStages(tunnel),{1:'200',2:'200',3:'500',4:'200',5:'1000'},'80');assert.equal(r.singlePathLimit,80);assert.equal(estimateCapacity(buildStages(tunnel),{1:'200'},'1000').singlePathLimit,null)});
test('single path capacity is zero when every member of one stage has zero available bandwidth',()=>{const r=estimateCapacity(buildStages(tunnel),{1:'200',2:'200',3:'0',4:'0',5:'1000'},'1000');assert.equal(r.singlePathLimit,0)});
