#!/usr/bin/env node
// Deterministic fixture used ONLY by the explicitly named test image.
import fs from 'node:fs';
import {execFileSync} from 'node:child_process';
const req=JSON.parse(fs.readFileSync('/input/request.json','utf8'));
let prompt='';
for await (const chunk of process.stdin) prompt+=chunk;
const report={verdict:'passed',summary:'Fixture verificou o comportamento solicitado.',plan:[],assumptions:[],findings:[],evidence:[],tests:[]};
if(req.stage==='analysis')report.plan=['Implementar soma e testar entradas positivas e negativas.'];
if(req.stage==='development'){
  fs.writeFileSync('/workspace/.gitignore','node_modules/\n');
  fs.mkdirSync('/workspace/node_modules/.bin',{recursive:true});
  fs.writeFileSync('/workspace/node_modules/dependency.cjs','// ignored dependency\n');
  fs.symlinkSync('../dependency.cjs','/workspace/node_modules/.bin/dependency');
  fs.writeFileSync('/workspace/sum.cjs','exports.sum = (a,b) => a+b;\n');
  fs.writeFileSync('/workspace/unit.test.cjs',"const {test}=require('node:test');const assert=require('node:assert/strict');const {sum}=require('./sum.cjs');test('soma',()=>assert.equal(sum(2,3),5));\n");
  execFileSync('node',['--test'],{cwd:'/workspace'});
}
if(req.stage==='testing'){
  if(prompt.includes('Implementar soma e testar'))throw new Error('Analysis context leaked to independent tester');
  fs.writeFileSync('/workspace/independent.test.cjs',"const {test}=require('node:test');const assert=require('node:assert/strict');const {sum}=require('./sum.cjs');test('negativos e zero',()=>{assert.equal(sum(-2,2),0);assert.equal(sum(0,0),0)});\n");
  execFileSync('node',['--test'],{cwd:'/workspace'});
  report.tests=[{name:'Node unit tests',command:'node --test',status:'passed'}];
  report.evidence=[{criterion:'Somar números',action:'node --test: positivos, negativos e zero',result:'Todos os testes passaram',artifact:''}];
}
if(req.stage==='review'){
  if(prompt.includes('Implementar soma e testar'))throw new Error('Analysis context leaked to reviewer');
  const patch=fs.readFileSync('/input/change.patch','utf8');
  if(!patch.includes('exports.sum'))throw new Error('Missing implementation diff');
  report.evidence=[{criterion:'Soma implementada e testada',action:'Inspeção do código e diff',result:'Implementação presente com testes independentes',artifact:''}];
}
if(req.harness==='codex'){
  fs.writeFileSync('/out/report.json',JSON.stringify(report));
  console.log(JSON.stringify({type:'turn.completed',usage:{input_tokens:0,output_tokens:0}}));
}else console.log(JSON.stringify({type:'result',is_error:false,structured_output:report}));
