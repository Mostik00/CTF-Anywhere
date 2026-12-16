// Two actual WireGuard clients and two QEMU guests. No live event volumes,
// external VPN listeners, host network configuration or player keys required.
import {createSocket} from 'node:dgram';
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
const env = {...process.env, CTF_PORT:port, CTF_ORIGIN:'', CTF_NET_POOL:'10.203.0.0/16', COMPOSE_PROFILES:''};
// Optional Docker Desktop check via host forwarding, bound to loopback only.
const desktop=process.argv.includes('--desktop');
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
  '-f','compose.yaml','-f','compose.labs.yaml','-f','compose.network.yaml',
  ...(desktop?[]:['-f','scripts/network-fixture/compose.yaml']), ...args);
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

async function enroll(team,host,player) {
  const id=docker('run','-d','--pull','never','--name',project+'-'+team,
    '--network',desktop?'bridge':project+'_'+team+'-transport','--read-only','--tmpfs','/tmp:size=1m',
    '--cap-drop','ALL','--cap-add','NET_ADMIN','--cap-add','NET_RAW',
    '--entrypoint','sleep','ctf-anywhere-network:local','600');
  clients.push(id);
  const pub=shell(team,'ip link add wg0 type wireguard; wg genkey | wg set wg0 private-key /dev/stdin; wg show wg0 public-key');
  const Code=await host('invite',{ID:team==='blue'?1:2});
  const {Address,Target:target,Server:key,Endpoint}=await player('enroll',{Code,Name:team,PublicKey:pub});
  const addr=Address+'/32';
  assert.equal(target,targets[team]);
  const port=team==='blue'?env.CTF_BLUE_PORT:env.CTF_GREEN_PORT;
  assert.equal(Endpoint,'127.0.0.1:'+port);
  if(desktop) assert.equal(compose('port','--protocol','udp',team+'-ingress','51820'),Endpoint);
  // Deliberately widen only the disposable client's routes. Server policy
  // must still prevent access to the wrong team and the untranslated guest.
  local(team,'wg','set','wg0','peer',key,'endpoint',desktop?'host.docker.internal:'+port:team+'-ingress:51820',
    'allowed-ips','10.203.0.0/16,10.0.2.15/32');
  shell(team,'ip addr add '+addr+' dev wg0; ip link set wg0 mtu 1380 up; ip route add 10.203.0.0/16 dev wg0; ip route add 10.0.2.15/32 dev wg0');
}

function read(team,ip=targets[team],port=80) {
  return shell(team,'{ timeout 2 wget -qO- http://'+ip+':'+port+'/ || echo blocked; } 2>/dev/null');
}

async function ready(team) {
  for(let i=0;i<36;i++) {
    const id=read(team);
    if (/^[a-f0-9-]{36}$/.test(id)) return id;
    await sleep(1000);
  }
  throw Error(team+' guest did not respond');
}

try {
  const iso=execFileSync('docker',['run','--pull','never','--network','none','--rm','--read-only',
    '--cap-drop','ALL','ctfa-network-fixture:test'],{maxBuffer:48*1024*1024});
  compose('up','-d','--no-build','--pull','never','--wait','--wait-timeout','90');
  const host=session(),blue=session(),green=session();
  await host('login',{Code:compose('exec','-T','portal','/ctf','key')});
  await host('team',{Name:'Blue'});
  await host('team',{Name:'Green'});
  const {Teams}=await host('state');
  await blue('login',{Code:Teams.find(t=>t.ID===1).Code});
  await green('login',{Code:Teams.find(t=>t.ID===2).Code});
  const data=new FormData();
  data.append('challenge',JSON.stringify({Title:'Network test',Body:'HTTP fixture',Flag:'ok',Points:10}));
  data.append('image',new Blob([iso]),'fixture.iso');
  await host('media',data);
  await sleep(1500);
  for(const team of ['blue','green']) {
    const link=compose('ps','-q',team+'-link');
    assert.equal(docker('inspect','-f','{{.HostConfig.NetworkMode}}',link),'none');
    assert.equal(compose('exec','-T',team+'-link','ip','route','show','default'),'');
    assert.equal(compose('exec','-T',team+'-link','wg','show','wg0','peers'),'');
    await enroll(team,host,team==='blue'?blue:green);
  }
  console.log('Two enrolled devices, isolated namespaces, no lab default routes.');
  await host('start',{Minutes:10});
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
  await blue('reset');
  assert.notEqual(await ready('blue'),first);
  assert.equal(read('green'),second);
  console.log('Reset replaced only the assigned guest.');
  await host('revoke',{ID:stats.Devices[0].ID});
  await sleep(2100);
  assert.equal(read('blue'),'blocked');
  assert.equal(read('green'),second);
  await host('rotate',{ID:2});
  await sleep(2000);
  assert.match(admin('green','status'),/devices=false,false,false/);
  assert.equal(read('green'),'blocked');
  await host('end');
  console.log('Passed device revocation and team-code rotation.');
} catch (err) {
  console.error(compose('logs','--tail','12','blue-link','green-link','blue-ingress','green-ingress','blue-vm','green-vm'));
  throw err;
} finally {
  for(const id of clients) docker('rm','-f',id);
  compose('down','--volumes','--timeout','2');
}
