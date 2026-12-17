// Two actual WireGuard clients and two QEMU guests. No live event volumes,
// external VPN listeners, host network configuration or player keys required.
import {createSocket} from 'node:dgram';
import {observe} from './network-soak.mjs';
import {rehearsal} from './portability.mjs';
import assert from 'node:assert/strict';
import { execFileSync } from 'node:child_process';
import { randomBytes } from 'node:crypto';
import { createServer } from 'node:net';
import { setTimeout as sleep } from 'node:timers/promises';

const project = 'ctfa-network-' + randomBytes(6).toString('hex');
const server = createServer();
await new Promise(r => server.listen(0, '127.0.0.1', r));
const port = String(server.address().port);
await new Promise(r => server.close(r));
const origin = 'http://127.0.0.1:' + port;
const env = {...process.env, CTF_PORT:port, CTF_ORIGIN:'', CTF_NET_POOL:'10.203.0.0/16', COMPOSE_PROFILES:'',
  COMPOSE_DISABLE_ENV_FILE:'1'};
delete env.COMPOSE_ENV_FILES;
// Optional Docker Desktop check via host forwarding, bound to loopback only.
const desktop=process.argv.includes('--desktop');
const limits=process.argv.includes('--limits');
const recovery=process.argv.includes('--recovery');
const peers=process.argv.includes('--peers');
const extended=process.argv.includes('--soak');
const sample=process.argv.includes('--sample');
const kit=process.argv.includes('--kit');
const options=process.argv.slice(2);
assert.ok(options.every(arg=>['--kit','--desktop','--sample','--soak','--peers','--limits','--recovery'].includes(arg)),
  'Unknown test option');
if((extended || sample) && (limits || desktop || (extended && sample))){
  throw Error('Select --sample or --soak alone, with internal transport and standard limits.');
}
Object.assign(env,limits
  ? {CTF_TEAM_KIB:'64',CTF_TEAM_RATE:'4',CTF_TEAM_CONNECTIONS:'3'}
  : {CTF_TEAM_KIB:'1024',CTF_TEAM_RATE:'24',CTF_TEAM_CONNECTIONS:'64'});
env.CTF_NET_BIND='127.0.0.1';
env.CTF_BLUE_PORT='51821';
env.CTF_GREEN_PORT='51822';
if(desktop) {
  const sockets=[];
  try {
    for(const key of ['CTF_BLUE_PORT','CTF_GREEN_PORT']){
      const socket=createSocket('udp4');
      await new Promise((resolve,reject)=>socket.once('error',reject).bind(0,'127.0.0.1',resolve));
      sockets.push(socket);
      env[key]=String(socket.address().port);
    }
  } finally { for(const socket of sockets) socket.close(); }
}
const docker = (...args) => execFileSync('docker', args, {env, encoding:'utf8',timeout:150000}).trim();
const compose = (...args) => docker('compose','--progress','quiet','-p',project,
  ...(desktop ? ['-f','compose.practice.yaml'] :
    ['-f','compose.yaml','-f','compose.labs.yaml','-f','compose.network.yaml','-f','scripts/network-fixture/compose.yaml']), ...args);
const clients = [];
const admin = (team,...args) => compose('exec','-T',team+'-link','/network',...args);
const local = (team,...args) => docker('exec',project+'-'+team,...args);
const shell = (team,script) => local(team,'sh','-ec',script);
const targets = {blue:'10.203.1.15', green:'10.203.2.15'};

function session() {
  let cookie='';
  return async (action,data={}) => {
    const upload=action==='media';
    const headers = {Origin:origin, Cookie:cookie, Connection:'close'};
    if (!upload) headers['Content-Type']='application/json';
    const res=await fetch(origin+(upload?'/media':'/api/'+action),{
      method:'POST',headers,body:upload?data:JSON.stringify(data)
    });
    if(!res.ok) throw Error(action+' failed '+res.status+' '+await res.text());
    if(res.headers.has('set-cookie')) cookie=res.headers.get('set-cookie').split(';')[0];
    return res.json();
  };
}

async function enroll(team,host,player,device=team) {
  const id=docker('run','-d','--pull','never','--name',project+'-'+device,
    '--network',desktop?'bridge':project+'_'+team+'-transport','--read-only','--tmpfs','/tmp:size=1m',
    '--cap-drop','ALL','--cap-add','NET_ADMIN','--cap-add','NET_RAW',
    '--entrypoint','sleep','ctf-anywhere-network:local',extended?'16200':'1200');
  clients.push(id);
  const pub=shell(device,'ip link add wg0 type wireguard; wg genkey | wg set wg0 private-key /dev/stdin; wg show wg0 public-key');
  const Code=await host('invite',{ID:team==='blue'?1:2});
  const {Address,Target:target,Server:key,Endpoint}=await player('enroll',{Code,Name:device,PublicKey:pub});
  const addr=Address+'/32';
  assert.equal(target,targets[team]);
  const port=team==='blue'?env.CTF_BLUE_PORT:env.CTF_GREEN_PORT;
  assert.equal(Endpoint,'127.0.0.1:'+port);
  if(desktop) assert.equal(compose('port','--protocol','udp',team+'-ingress','51820'),Endpoint);
  // Deliberately widen only the disposable client's routes. Server policy
  // must still prevent access to the wrong team and the untranslated guest.
  local(device,'wg','set','wg0','peer',key,'endpoint',desktop?'host.docker.internal:'+port:team+'-ingress:51820',
    'allowed-ips','10.203.0.0/16,10.0.2.15/32');
  shell(device,'ip addr add '+addr+' dev wg0; ip link set wg0 mtu 1380 up; ip route add 10.203.0.0/16 dev wg0; ip route add 10.0.2.15/32 dev wg0');
  return Address;
}

function read(team,ip=targets[team],port=80) {
  return shell(team,'{ timeout 2 wget -qO- http://'+ip+':'+port+'/ || echo blocked; } 2>/dev/null');
}

async function ready(team,ip=targets[team]) {
  for(let i=0;i<36;i++) {
    const id=read(team,ip);
    if (/^[a-f0-9-]{36}$/.test(id)) return id;
    await sleep(1000);
  }
  throw Error(team+' guest did not respond');
}

async function checkPeers(host,blue,first,second){
  const extra='blue-second';
  assert.equal(await enroll('blue',host,blue,extra),'10.203.1.3');
  await sleep(2000);
  assert.equal(await ready(extra,targets.blue),first);
  assert.equal(read('blue'),first);
  const counts=async()=> (await host('state')).Networks[0].Drops.Denied;
  const before=await counts();
  for(const [device,address] of [['blue','10.203.1.3'],[extra,'10.203.1.2']]){
    local(device,'ping','-c','1','-W','2',targets.blue);
    assert.equal(shell(device,'if ping -c 1 -W 1 '+address+' >/dev/null; then echo reachable; else echo blocked; fi'),'blocked');
  }
  await sleep(1500);
  assert.ok((await counts())>=before+2,'gateway did not observe both peer denials');
  const device=(await blue('state')).Networks[0].Devices.find(d=>d.Name===extra);
  docker('exec','-d',project+'-'+extra,'sh','-c','wget -qO /tmp/stream http://'+targets.blue+'/stream');
  await sleep(1400);
  const bytes=()=>Number(shell(extra,'wc -c </tmp/stream'));
  assert.ok(bytes()>0);
  await host('revoke',{ID:device.ID});
  await sleep(4000);
  const stopped=bytes();
  assert.equal(read(extra,targets.blue),'blocked');
  assert.equal(bytes(),stopped,'revoked peer still receiving bytes');
  assert.equal(read('blue'),first);
  assert.equal(read('green'),second);
  console.log('Two devices shared one guest. Peer traffic failed in both directions and individual revocation stopped a live stream.');
}

// Only the bundled fixture is used. Lower the test budgets so a handful
// of ordinary HTTP requests exercises each limit.
async function checkLimits(host,first,second) {
  const url='http://'+targets.blue;
  const blueJob=cmd=>docker('exec','-d',project+'-blue','sh','-c',cmd);
  const drops=async()=> (await host('state')).Networks[0].Drops;
  const reset=async()=>{
    await host('isolate',{ID:1});
    await sleep(2200);
    await host('restore',{ID:1});
    await sleep(2200);
  };
  await reset();
  blueJob('timeout 12 wget -qO /dev/null '+url+'/sample');
  await sleep(2200);
  assert.equal(read('green'),second);
  assert.ok((await drops()).Bandwidth>0,'no bandwidth limit observed, rebuild ctfa-network-fixture:test');
  await reset();
  shell('blue','for n in 1 2 3 4 5 6 7 8; do timeout 3 wget -qO /dev/null '+url+'/ & done; wait');
  await sleep(1400);
  assert.ok((await drops()).Starts>0,'connection rate cap not observed');
  await reset();
  for(let i=1;i<=3;i++) blueJob('timeout 24 wget -qO /tmp/hold'+i+' '+url+'/stream');
  await sleep(1400);
  shell('blue','for n in 1 2 3; do test -s /tmp/hold$n; done');
  const before=await drops();
  assert.equal(read('blue'),'blocked');
  assert.equal(read('green'),second);
  await sleep(1300);
  assert.ok((await drops()).Capacity>before.Capacity,'concurrency cap not observed');
  await reset();
  assert.equal(await ready('blue'),first);
  console.log('All three team budgets enforced. Green responded while Blue was limited.');
}

async function checkRecovery(host,blue,green) {
  await host('isolate',{ID:2});
  await sleep(2100);
  compose('stop','--timeout','2','portal');
  await sleep(4200);
  assert.equal(read('blue'),'blocked');
  assert.equal(read('green'),'blocked');
  // Allow both disposable VM leases (15 s) to expire too.
  await sleep(13000);
  compose('up','-d','--no-deps','--no-build','--pull','never','--wait','portal');
  await sleep(2300);
  const recovered=await host('state');
  assert.ok(recovered.Networks[1].Isolated);
  assert.equal(recovered.Teams.find(t=>t.ID===1).Score,10);
  for(const player of [blue,green]) {
    const v=await player('state');
    assert.ok(!v.Networks[0].Open && v.Networks[0].Devices[0].Applied);
    assert.equal(v.VMState,'stopped');
    await player('boot');
  }
  await ready('blue');
  assert.equal(read('green'),'blocked');
  await host('restore',{ID:2});
  const next=await ready('green');
  console.log('Portal outage closed both leases. Scores, isolation and enrolled devices survived recovery.');
  return next;
}

// Verify the kit before any Compose command, including cleanup on failure.
const report=kit?rehearsal(project,desktop,options):null;
const iso=kit?await report.prepare(docker):execFileSync('docker',['run','--pull','never','--network','none','--rm','--read-only',
  '--cap-drop','ALL','ctfa-network-fixture:test'],{maxBuffer:48*1024*1024});
try {
  compose('up','-d','--no-build','--pull','never','--wait','--wait-timeout','90');
  report?.stage('enrollment');
  const host=session(),blue=session(),green=session();
  await host('login',{Code:compose('exec','-T','portal','/ctf','key')});
  await host('team',{Name:'Blue'});
  await host('team',{Name:'Green'});
  const {Teams,Mode,Workspace}=await host('state');
  assert.equal(Mode,'practice');
  assert.equal(Workspace,false);
  await blue('login',{Code:Teams.find(t=>t.ID===1).Code});
  await green('login',{Code:Teams.find(t=>t.ID===2).Code});
  const data=new FormData();
  data.append('challenge',JSON.stringify({Title:'Network test',Body:'HTTP fixture',Flag:'ok',Points:10}));
  data.append('image',new Blob([iso]),'fixture.iso');
  const media=await host('media',data);
  assert.equal(media.FixedRAM,2560);
  await host('resources',{CPU:1,RAM:384});
  await sleep(1500);
  for(const team of ['blue','green']) {
    const link=compose('ps','-q',team+'-link');
    assert.equal(docker('inspect','-f','{{.HostConfig.NetworkMode}}',link),'none');
    assert.equal(compose('exec','-T',team+'-link','ip','route','show','default'),'');
    assert.equal(compose('exec','-T',team+'-link','cat','/proc/sys/net/ipv6/conf/all/disable_ipv6'),'1');
    for(const state of ['sent','recv']){
      assert.equal(compose('exec','-T',team+'-link','cat','/proc/sys/net/netfilter/nf_conntrack_tcp_timeout_syn_'+state),'8');
    }
    assert.equal(compose('exec','-T',team+'-link','wg','show','wg0','peers'),'');
    await enroll(team,host,team==='blue'?blue:green);
  }
  console.log('Two enrolled devices, isolated namespaces, no lab default routes.');
  report?.stage('guest access and isolation');
  await host('start',{Minutes:extended?270:20});
  await assert.rejects(blue('ticket',{Name:'kali'}),/ticket failed 403/);
  assert.equal((await blue('state')).LabAddress, targets.blue);
  assert.equal((await green('state')).LabAddress, targets.green);
  await blue('boot');
  await green('boot');
  const [first,second]=await Promise.all([ready('blue'),ready('green')]);
  assert.notEqual(first,second);
  for(const team of ['blue','green']) {
    local(team,'ping','-c','1','-W','2',targets[team]);
    assert.equal(read(team,targets[team==='blue'?'green':'blue']),'blocked');
    assert.equal(read(team,'10.0.2.15'),'blocked');
    assert.equal(read(team,targets[team],8080),'blocked');
  }
  assert.equal(read('blue'),first);
  assert.equal(read('green'),second);
  console.log('Distinct guest responses and ICMP. Wrong team, direct IP and disallowed service denied.');
  const net=async p=>(await p('state')).Networks[0];
  await sleep(1500);
  const stats=await net(blue);
  assert.ok(stats.WebReply && stats.Devices[0].Recent && stats.Devices[0].Mine && stats.Open);
  assert.ok(!('Drops' in stats) && !('Limits' in stats));
  for(const n of (await host('state')).Networks) {
    assert.ok(n.Drops.Denied>0);
    assert.equal(n.Limits.Connections,Number(env.CTF_TEAM_CONNECTIONS));
  }
  await blue('submit',{ID:-2,Flag:'ok'});
  report?.stage('workload and peer checks');
  if(peers) await checkPeers(host,blue,first,second);
  if(extended || sample) await observe({project,docker,compose,targets,ids:{blue:first,green:second},read,local,host,extended});
  if(limits) await checkLimits(host,first,second);
  report?.stage('isolation controls and lease expiry');
  await host('isolate',{ID:1});
  await sleep(2500);
  assert.equal(read('blue'),'blocked');
  assert.equal(read('green'),second);
  await host('restore',{ID:1});
  assert.equal(await ready('blue'),first);
  await host('isolate',{ID:0});
  await sleep(2500);
  for(const team of ['blue','green']) assert.equal(read(team),'blocked');
  await host('restore',{ID:0});
  assert.equal(await ready('green'),second);
  assert.equal(await ready('blue'),first);
  console.log('Portal status, team isolation and emergency stop passed.');
  docker('exec','-d',project+'-blue','sh','-c','wget -qO /tmp/stream http://'+targets.blue+'/stream');
  await sleep(1200);
  const size=()=>Number(shell('blue','wc -c </tmp/stream'));
  assert.ok(size()>0);
  await host('pause');
  await sleep(4200);
  const paused=size();
  assert.equal(read('blue'),'blocked');
  assert.equal(size(),paused,'existing connection still receiving bytes');
  await host('resume');
  assert.equal(await ready('blue'),first);
  // Freeze the controller. Kernel expiry must work without a user-space cleanup.
  const gateway=compose('ps','-q','blue-link');
  docker('pause',gateway);
  try {
    await sleep(4100);
    assert.equal(read('blue'),'blocked');
    assert.equal(read('green'),second);
  } finally {docker('unpause',gateway);}
  assert.equal(await ready('blue'),first);
  console.log('Pause stopped the stream. Kernel lease expired with frozen worker. Green stayed online.');
  report?.stage('reset and revocation');
  await blue('reset');
  assert.notEqual(await ready('blue'),first);
  assert.equal(read('green'),second);
  console.log('Reset replaced only the assigned guest.');
  const expectedGreen=recovery ? await checkRecovery(host,blue,green) : second;
  await host('revoke',{ID:stats.Devices[0].ID});
  await sleep(2100);
  assert.equal(read('blue'),'blocked');
  assert.equal(read('green'),expectedGreen);
  await host('rotate',{ID:2});
  await sleep(2000);
  assert.match(admin('green','status'),/devices=false,false,false/);
  assert.equal(read('green'),'blocked');
  await host('end');
  const final=await host('state');
  assert.equal(final.Teams.find(t=>t.ID===1).Score,10);
  assert.equal(final.Teams.find(t=>t.ID===2).Score,0);
  console.log('Passed device revocation and team-code rotation.');
  report?.stage('cleanup');
} catch (err) {
  console.error(compose('logs','--tail','12','blue-link','green-link','blue-ingress','green-ingress','blue-vm','green-vm'));
  throw err;
} finally {
  try {
    if(clients.length) docker('rm','-f',...clients);
  } finally {
    compose('down','--volumes','--timeout','2');
  }
}
report?.stage('complete');
