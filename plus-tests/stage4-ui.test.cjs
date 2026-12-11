const {test}=require('node:test'); const assert=require('node:assert/strict');
const w=require(process.env.WEIGHT_MODULE); const c=require(process.env.COST_MODULE);
test('valid weights and legacy strategies',()=>{assert.equal(w.validateWeights('weighted:5,2',2),null);assert.equal(w.validateWeights('fifo',1),null);assert.deepEqual(w.splitTargets(' A:1, B:2\n[::1]:3 '),['A:1','B:2','[::1]:3']);});
test('invalid weight count, limits and format',()=>{for(const v of ['weighted:5','weighted:0,2','weighted:1001,2','weighted:1.5,2','weighted:1,','weighted:1,2,3'])assert.notEqual(w.validateWeights(v,2),null);});
test('cost prediction and whole pack rounding',()=>{const x=c.costEstimate({monthly:'100',quotaGB:'2000',usedGB:'1500',daysLeft:'15',extraGB:'800',extraCost:'50'},30);assert.equal(x.forecast,3000);assert.equal(x.packs,2);assert.equal(x.total,200);assert.equal(x.remaining,500);});
test('zero extra cost when quota sufficient',()=>{const x=c.costEstimate({monthly:'100',quotaGB:'2000',usedGB:'500',daysLeft:'15',extraGB:'',extraCost:''},30);assert.equal(x.total,100);});
test('unknown or invalid input does not fabricate forecast',()=>{assert.equal(c.costEstimate(c.blankCost(),30).total,null);assert.equal(c.costEstimate({...c.blankCost(),usedGB:'100',daysLeft:'30'},30).forecast,null);assert.equal(c.readNumber('Infinity'),null);assert.equal(c.readNumber('-1'),null);});

const h=require(process.env.HOP_MODULE);
test('per-node weights and existing policy are preserved',()=>{assert.equal(h.groupStrategy('w:5'),'weighted');assert.equal(h.hopWeightValue('w:5'),'5');assert.equal(h.groupStrategy('best'),'best');assert.equal(h.validHopWeights(['w:5','w:2']),true);assert.equal(h.validHopWeights(['w:5','round']),false);assert.equal(h.validHopWeights(['w:0']),false);assert.equal(h.validHopWeights(['w:']),false);});
