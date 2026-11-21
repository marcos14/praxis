#!/usr/bin/env node
// Deterministic fixture used ONLY by the explicitly named test image.
import fs from 'node:fs';
import {execFileSync} from 'node:child_process';
const req=JSON.parse(fs.readFileSync('/input/request.json','utf8'));
const args=process.argv.slice(2);
// Same event formats as the real CLIs: Claude stream-json and Codex exec --json.
const emit=event=>console.log(JSON.stringify(event));
if(req.harness==='claude'){
  for(const flag of ['stream-json','--verbose','--json-schema'])if(!args.includes(flag))throw new Error('adapter did not pass '+flag);
  emit({type:'system',subtype:'init',cwd:'/workspace',session_id:'fixture',tools:['Bash','Read','Edit','Write'],model:'fixture'});
}else{
  if(!args.includes('--json'))throw new Error('adapter did not pass --json');
  emit({type:'thread.started',thread_id:'fixture'});
  emit({type:'turn.started'});
}
let step=0;
function action(command,output){
  const id='fixture_'+(++step);
  if(req.harness==='claude'){
    emit({type:'assistant',message:{role:'assistant',content:[{type:'tool_use',id,name:'Bash',input:{command,description:'fixture'}}]},parent_tool_use_id:null,session_id:'fixture'});
    emit({type:'user',message:{role:'user',content:[{type:'tool_result',tool_use_id:id,content:output,is_error:false}]},parent_tool_use_id:null,session_id:'fixture'});
  }else{
    emit({type:'item.started',item:{id,type:'command_execution',command:`/bin/bash -lc '${command}'`,aggregated_output:'',exit_code:null,status:'in_progress'}});
    emit({type:'item.completed',item:{id,type:'command_execution',command:`/bin/bash -lc '${command}'`,aggregated_output:output,exit_code:0,status:'completed'}});
  }
}
let prompt='';
for await (const chunk of process.stdin) prompt+=chunk;
// Inputs of the later phases, when the stage has them: listed in the activity, where the
// Docker tests look for them (attachment, repository guidance, Claude skills, test environment).
const inputs=['/input/anexos','/input/configuracao',(process.env.CLAUDE_CONFIG_DIR||'/nonexistent')+'/skills'].filter(p=>fs.existsSync(p));
if(inputs.length)action('ls -R '+inputs.join(' '),execFileSync('ls',['-R',...inputs]).toString());
for(const name of Object.keys(process.env).filter(k=>k.startsWith('FIXTURE_')).sort())action('echo $'+name,process.env[name]);
const report={verdict:'passed',summary:'Fixture verificou o comportamento solicitado.',plan:[],assumptions:[],findings:[],evidence:[],tests:[]};
if(req.stage==='analysis')report.plan=['Implementar soma e testar entradas positivas e negativas.'];
if(req.stage==='development'){
  fs.writeFileSync('/workspace/.gitignore','node_modules/\n');
  fs.mkdirSync('/workspace/node_modules/.bin',{recursive:true});
  fs.writeFileSync('/workspace/node_modules/dependency.cjs','// ignored dependency\n');
  fs.symlinkSync('../dependency.cjs','/workspace/node_modules/.bin/dependency');
  fs.writeFileSync('/workspace/sum.cjs','exports.sum = (a,b) => a+b;\n');
  fs.writeFileSync('/workspace/unit.test.cjs',"const {test}=require('node:test');const assert=require('node:assert/strict');const {sum}=require('./sum.cjs');test('soma',()=>assert.equal(sum(2,3),5));\n");
  action('node --test',execFileSync('node',['--test'],{cwd:'/workspace'}).toString());
}
if(req.stage==='testing'){
  if(prompt.includes('Implementar soma e testar'))throw new Error('Analysis context leaked to independent tester');
  fs.writeFileSync('/workspace/independent.test.cjs',"const {test}=require('node:test');const assert=require('node:assert/strict');const {sum}=require('./sum.cjs');test('negativos e zero',()=>{assert.equal(sum(-2,2),0);assert.equal(sum(0,0),0)});\n");
  action('node --test',execFileSync('node',['--test'],{cwd:'/workspace'}).toString());
  report.tests=[{name:'Node unit tests',command:'node --test',status:'passed'}];
  // A web product (playwright.config.js): the tester also runs passing navigation cases with the
  // platform tool, whose evidence goes to /out/navegar.
  if(fs.existsSync('/workspace/playwright.config.js')){
    const cmd=['executar','--grep','abre|inclui','--lento','400'];
    action('navegar '+cmd.join(' '),execFileSync('navegar',cmd,{cwd:'/workspace'}).toString());
    report.tests.push({name:'Navegação web',command:'navegar '+cmd.join(' '),status:'passed'});
  }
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
  emit({type:'turn.completed',usage:{input_tokens:0,output_tokens:0}});
}else emit({type:'result',subtype:'success',is_error:false,num_turns:step+1,structured_output:report});
