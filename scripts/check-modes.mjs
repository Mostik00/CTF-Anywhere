// Render only. No engine, images, event volumes or VPN access required.
import assert from 'node:assert/strict';
import {execFileSync} from 'node:child_process';

function config(...files) {
  const args = ['compose','-p','ctfa-mode-check','--profile','*',
    ...files.flatMap(file => ['-f',file]),'config','--format','json'];
  return JSON.parse(execFileSync('docker',args,{encoding:'utf8',env:{
    ...process.env, CTF_PORT:'8380', CTF_ORIGIN:'', CTF_NET_BIND:'127.0.0.1',
    CTF_BLUE_PORT:'41821', CTF_GREEN_PORT:'41822', COMPOSE_PROFILES:''
  }}));
}

const base = ['compose.yaml'];
const demo = [...base,'compose.labs.yaml'];
const overlays = [...demo,'compose.network.yaml'];
const boards = ['blue','green','portal'];
const workers = [...boards,'blue-vm','green-vm','blue-link','green-link','converter'];
const names = model => Object.keys(model.services).sort();
const puzzles = config(...base);
assert.deepEqual(names(puzzles),boards);
assert.equal(puzzles.services.portal.environment.CTF_WORKERS,undefined);
const legacy = config(...demo);
assert.deepEqual(names(legacy),[...workers,'blue-kali','green-kali'].sort());
assert.equal(legacy.services.portal.environment.CTF_NETWORK,undefined);

const practice = config('compose.practice.yaml');
const original = config(...overlays);
assert.deepEqual(practice.services,original.services);
assert.deepEqual(practice.volumes,original.volumes);
assert.deepEqual(practice.networks,original.networks);
assert.deepEqual(names(practice),[...workers,'blue-ingress','green-ingress'].sort());
assert.deepEqual(Object.keys(practice.volumes).sort(),
  ['access1','access2','convert-link','convert-temp','event','media','vm1','vm2']);
for (const name of ['event','media']) assert.equal(practice.volumes[name].name,'ctfa-mode-check_'+name);

const {services} = practice;
assert.equal(services.portal.environment.CTF_NETWORK,'1');
assert.equal(services.portal.environment.CTF_WORKERS,'1');
assert.equal(services.portal.ports[0].published,'8380');
assert.equal(services.portal.ports[0].host_ip,'127.0.0.1');
for (const [name,service] of Object.entries(services)) {
  assert.ok(!service.privileged && service.read_only,name);
  assert.ok(!service.image.includes('kali'),name);
  assert.ok(!service.volumes?.some(v => /kali|docker\.sock|^\/board/.test(v.target)),name);
  if (!name.endsWith('-ingress') && name !== 'portal') assert.equal(service.ports?.length ?? 0,0,name);
}
for (const [index,team] of ['blue','green'].entries()) {
  const ingress = services[team+'-ingress'];
  const vm = services[team+'-vm'];
  assert.equal(vm.environment.CTF_NETWORK,'1');
  assert.equal(vm.network_mode,'service:'+team+'-link');
  assert.equal(services[team+'-link'].network_mode,'none');
  assert.equal(services[team].environment?.CTF_BOARD_SOCKET,undefined);
  assert.equal(ingress.ports.length,1);
  assert.equal(ingress.ports[0].published,String(41821+index));
  assert.equal(ingress.ports[0].host_ip,'127.0.0.1');
  assert.equal(ingress.ports[0].protocol,'udp');
  assert.ok(services.portal.volumes.some(v => v.target==='/slots/'+(index+1)+'/network' && v.read_only));
}
console.log('Verified puzzles, legacy labs and both practice launch paths with all profiles enabled.');
