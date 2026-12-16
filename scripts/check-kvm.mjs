// A paused, diskless QEMU capability check. Never starts a challenge.
import {spawnSync} from 'node:child_process';
import {randomBytes} from 'node:crypto';

const name='ctfa-kvm-check-'+randomBytes(6).toString('hex');
const group=process.argv[2];
if(process.argv.length>3 || group!==undefined && (!/^[1-9]\d{0,8}$/.test(group))) {
  throw Error('Optional argument must be the numeric, non-root KVM group ID.');
}
const input=['qmp_capabilities','query-kvm','quit'].map(execute=>JSON.stringify({execute,id:execute})).join('\n')+'\n';
const result=spawnSync('docker',[
  'run','--rm','-i','--name',name,'--pull','never','--network','none','--read-only',
  '--cap-drop','ALL','--security-opt','no-new-privileges:true','--device','/dev/kvm:/dev/kvm:rw',
  ...(group?['--group-add',group]:[]),
  '--user','65532:65532','--memory','256m','--pids-limit','32','--entrypoint','qemu-system-x86_64',
  'ctf-anywhere-network-vm:local','-machine','pc,accel=kvm','-m','64','-smp','1',
  '-no-user-config','-nodefaults','-S','-display','none','-monitor','none','-qmp','stdio'
],{encoding:'utf8',input,timeout:20000,maxBuffer:65536});
if(result.error?.code==='ETIMEDOUT') spawnSync('docker',['rm','-f',name],{timeout:10000});
const lines=(result.stdout||'').split('\n').map(s=>{try{return JSON.parse(s);}catch{return null;}});
const kvm=lines.find(line=>line?.id==='query-kvm')?.return;
if(result.status===0 && kvm?.present===true && kvm.enabled===true) {
  console.log('KVM initialized as the VM worker user'+(group?' with supplemental group '+group:'')+' in a paused, diskless test. Tournament mode remains disabled.');
} else {
  console.error('KVM unavailable to the worker. Tournament mode remains disabled.');
  console.error(result.error?.message || result.stderr?.trim() || 'No positive query-kvm response.');
  process.exitCode=1;
}
