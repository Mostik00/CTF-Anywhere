import assert from 'node:assert/strict';
import {test} from 'node:test';
import {spawnSync} from 'node:child_process';
import {mkdirSync,mkdtempDisposableSync,readdirSync,readFileSync,writeFileSync} from 'node:fs';
import {tmpdir} from 'node:os';
import {dirname,join} from 'node:path';
import {checkEngine,localEngine} from './portability.mjs';
import {checksums,files,images,runtime,verifyKit} from './practice-kit.mjs';

test('rehearsals use a local engine only',()=>{
  for(const socket of ['unix:///var/run/docker.sock','npipe:////./pipe/dockerDesktopLinuxEngine'])
    assert.ok(localEngine(socket));
  for(const endpoint of ['','ssh://example','tcp://example','npipe:////example/pipe/docker_engine'])
    assert.ok(!localEngine(endpoint));
});

test('qualification fails on incompatible hosts and omits identifying fields',()=>{
  const host={OSType:'linux',Architecture:'x86_64',NCPU:2,MemTotal:3328*1048576,CgroupVersion:'2',
    Name:'private',Labels:['private'],ServerVersion:'29.6.1',KernelVersion:'6.1'};
  for(const version of ['2.24.4','v2.25.0','5.1.4']){
    const info=checkEngine(host,version);
    assert.equal(info.memoryMiB,3328);
    assert.ok(!JSON.stringify(info).includes('private'));
  }
  for(const version of ['2.24.3','1.28.0','2.23.9','unknown'])
    assert.throws(()=>checkEngine(host,version),/Compose/);
  for(const bad of [{NCPU:1},{MemTotal:host.MemTotal-1},{Architecture:'arm64'},
    {OSType:'windows'},{CgroupVersion:'1'}])
    assert.throws(()=>checkEngine({...host,...bad},'2.24.4'));
});

test('runtime fingerprints distinguish stale layers and launch settings across stores',()=>{
  const record={Os:'linux',Architecture:'amd64',RootFS:{Layers:['base','app']},
    Config:{User:'65532',Env:['SAMPLE=private']}};
  const inspect=change=>runtime(()=>JSON.stringify(images.map((_,i)=>i?record:{...record,...change})));
  const expected=inspect({});
  assert.ok(!JSON.stringify(expected).includes('private'));
  assert.deepEqual(inspect({Id:'another store'}),expected);
  assert.notDeepEqual(inspect({RootFS:{Layers:['base','old']}}),expected);
  assert.notDeepEqual(inspect({Config:{...record.Config,User:'0'}}),expected);
  assert.throws(()=>inspect({Architecture:'arm64'}));
});

test('kit checks cover every exported script, payload and manifest entry',async t=>{
  const dir=mkdtempDisposableSync(join(tmpdir(),'ctfa-kit-'));
  t.after(()=>dir.remove());
  const root=dir.path;
  const write=(name,data)=>writeFileSync(join(root,name),data);
  for (const name of files) {
    mkdirSync(dirname(join(root,name)),{recursive:true});
    write(name,readFileSync(new URL('../'+name,import.meta.url)));
  }
  const iso=Buffer.alloc(33000);
  iso.write('CD001',32769);
  write('practice.iso',iso);
  write('images.tar','archive');
  write('runtime.json','{}');
  await assert.rejects(verifyKit(root),/SHA256SUMS/);
  const sums=await checksums(root);
  write('SHA256SUMS',sums);
  assert.deepEqual((await verifyKit(root)).iso,iso);
  for (const altered of [sums.slice(sums.indexOf('\n')+1),sums+'abc  ../other\n']){
    write('SHA256SUMS',altered);
    await assert.rejects(verifyKit(root),/modified kit/);
  }
  write('SHA256SUMS',sums);
  write('images.tar','changed');
  await assert.rejects(verifyKit(root),/modified kit/);
  const result=spawnSync(process.execPath,['scripts/network.mjs','--kit'],{
    cwd:root,env:{PATH:'',CTF_ORIGIN:'secret.example'},encoding:'utf8',timeout:15000
  });
  assert.equal(result.status,1,result.stderr);
  assert.match(result.stderr,/modified kit/);
  const [file]=readdirSync(join(root,'dist'));
  const report=JSON.parse(readFileSync(join(root,'dist',file),'utf8'));
  assert.equal(report.stage,'verification');
  assert.equal(report.result,'failed');
  assert.ok(!JSON.stringify(report).includes('secret.example'));
  write('images.tar','archive');
  write('practice.iso','invalid');
  write('SHA256SUMS',await checksums(root));
  await assert.rejects(verifyKit(root),/Invalid practice ISO/);
});
