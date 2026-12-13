'use strict';
const test = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const {Cases, identity} = require('../casos.cjs');
const {spawnSync} = require('node:child_process');

function fixture() {
  const folder = fs.mkdtempSync(path.join(os.tmpdir(), 'casos-'));
  const file = path.join(folder, 'a.spec.js'); fs.writeFileSync(file, 'test source');
  const project = {name:'chromium'};
  const parent = {type:'describe',title:'Invoices',project:()=>project,parent:{type:'file',title:'a.spec.js'}};
  const cases = ['passes','fails','skips'].map(title=>({title, location:{file},parent,expectedStatus:'passed'}));
  const reporter = new Cases(folder);
  reporter.begin({version:'1.58.2',workers:1}, {allTests:()=>cases});
  const read=()=>JSON.parse(fs.readFileSync(path.join(folder,'casos.json'),'utf8'));
  return {reporter,cases,read};
}

test('partial inventory is written before cases run; retry history and final result remain factual',()=>{
  const {reporter:r,cases:t,read}=fixture();
  assert.equal(read().complete,false); assert.equal(read().expected,3);
  assert.ok(read().cases.every(c=>c.status==='not_run'&&c.reason==='pending'));
  r.endTest(t[0],{status:'passed',duration:10},[]);
  r.endTest(t[1],{status:'failed',duration:20,errors:[{message:'Expected 12, received 13'}]},[]);
  r.endTest(t[1],{status:'passed',duration:30,retry:1},[]);
  r.endTest(t[2],{status:'skipped',duration:0},[]);
  r.end({status:'passed'});
  const report=read(); assert.equal(report.complete,true);
  assert.deepEqual(report.cases.map(c=>c.status),['passed','passed','not_run']);
  assert.equal(report.cases[1].attempts.length,2); assert.equal(report.cases[1].attempts[0].message,'Expected 12, received 13');
  assert.equal(report.cases[2].reason,'skipped');
});

test('identities include file/project/full suite, exclude line numbers and distinguish repetitions',()=>{
  const {cases:t}=fixture(); const a=identity(t[0]); t[0].location.line=500; assert.deepEqual(identity(t[0]),a);
  assert.equal(a.project,'chromium'); assert.deepEqual(a.suite,['Invoices']); assert.match(a.source_digest,/^[a-f0-9]{64}$/);
  t[0].repeatEachIndex=1; assert.notEqual(identity(t[0]).variant,a.variant);
});

test('interruption and global errors never complete the inventory; expected failure is separate',()=>{
  const {reporter:r,cases:t,read}=fixture();
  t[0].expectedStatus='failed';r.endTest(t[0],{status:'failed',duration:10,error:{message:'expected failure'}},[]);
  r.endTest(t[1],{status:'interrupted',duration:20},[]);r.end({status:'interrupted'});
  assert.equal(read().complete,false); assert.equal(read().cases[0].expected_failure,true); assert.equal(read().cases[0].status,'failed');
  assert.equal(read().cases[1].status,'not_run'); assert.equal(read().cases[1].attempts[0].duration_complete,false);
});

test('invalid invocation records incomplete protocol before any reporter can start',()=>{
  const folder=fs.mkdtempSync(path.join(os.tmpdir(),'casos-invalid-'));
  const child=spawnSync(process.execPath,[path.join(__dirname,'..','navegar.mjs'),'executar','--config'],{env:{...process.env,PRAXIS_EVIDENCE:folder},encoding:'utf8'});
  assert.notEqual(child.status,0);
  const report=JSON.parse(fs.readFileSync(path.join(folder,'casos.json'),'utf8'));
  assert.equal(report.version,'praxis-cases-v1');assert.equal(report.complete,false);assert.equal(report.expected,0);
});
