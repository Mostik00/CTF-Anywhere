// Keep reports portable and free of hostnames, user paths, event state,
// keys, cookies, Docker environment variables and raw failure messages.
import assert from 'node:assert/strict';
import {mkdirSync,writeFileSync} from 'node:fs';
import {arch,cpus,platform,release,totalmem} from 'node:os';
import {runtime,verifyKit} from './practice-kit.mjs';

export function localEngine(endpoint) {
  return endpoint.startsWith('unix:///') || /^npipe:\/\/\/\/\.\/pipe\/[\w.-]+$/i.test(endpoint);
}

export function checkEngine(info,version) {
  const parts=/^v?(\d+)\.(\d+)\.(\d+)/.exec(version);
  const [major,minor,patch]=parts?.slice(1).map(Number) ?? [];
  assert.ok(major>2 || (major===2 && (minor>24 || (minor===24 && patch>=4))),
    'Use Docker Compose 2.24.4 or newer.');
  assert.ok(info.OSType==='linux' && ['amd64','x86_64'].includes(info.Architecture),
    'Select a Linux x86-64 Docker engine.');
  assert.equal(info.CgroupVersion,'2','The rehearsal requires cgroup v2.');
  assert.ok(info.NCPU>=2 && info.MemTotal>=3328*1024*1024,
    'The two 384 MiB fixtures need two CPUs and 3328 MiB visible to Docker. Allocate at least 4 GiB.');
  return {compose:version,docker:info.ServerVersion,kernel:info.KernelVersion,
    arch:info.Architecture,cpus:info.NCPU,memoryMiB:Math.floor(info.MemTotal/1048576),
    cgroup:info.CgroupVersion};
}

export function rehearsal(project,desktop,options) {
  mkdirSync('dist',{recursive:true});
  const path='dist/'+project+'.json';
  const start=performance.now();
  const report={
    started:new Date().toISOString(),result:'incomplete',stage:'verification',
    transport:desktop?'desktop-loopback':'internal',options,
    teams:2,guestMiB:384,guestCPUs:1,acceleration:'tcg',
    host:{platform:platform(),release:release(),arch:arch(),cpus:cpus().length,
      memoryMiB:Math.floor(totalmem()/1048576),node:process.version}
  };
  const save=(flag='w')=>{
    report.elapsedSeconds=Math.round((performance.now()-start)/1000);
    writeFileSync(path,JSON.stringify(report,null,2)+'\n',{flag});
  };
  save('wx');
  console.log('Rehearsal report:',path);
  process.once('exit',code=>{
    report.result=code===0 && report.stage==='complete'?'passed':'failed';
    save();
  });
  function stage(name) {
    report.stage=name;
    save();
  }
  async function prepare(docker) {
    const kit=await verifyKit('.');
    report.manifestSHA256=kit.digest;
    stage('engine');
    const endpoint=docker('context','inspect','--format','{{.Endpoints.docker.Host}}');
    assert.ok(localEngine(endpoint) && (!process.env.DOCKER_HOST || localEngine(process.env.DOCKER_HOST)),
      'Run the rehearsal on the Docker host using a local socket or named pipe.');
    const info=JSON.parse(docker('info','--format','{{json .}}'));
    report.engine=checkEngine(info,docker('compose','version','--short'));
    stage('images');
    assert.deepEqual(runtime(docker),kit.runtime,'Practice images differ. Load images.tar on a clean host.');
    stage('startup');
    return kit.iso;
  }
  return {prepare,stage};
}
