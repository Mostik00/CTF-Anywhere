// Chrome + Playwright integration test. Only creates disposable project data.
import { chromium } from '../.tools/node_modules/playwright/index.mjs';
import { execFileSync } from 'node:child_process';
import { randomBytes } from 'node:crypto';
import { createServer } from 'node:net';
import assert from 'node:assert/strict';

const project = 'ctfa-interactive-' + randomBytes(5).toString('hex');
const server = createServer();
await new Promise(r => server.listen(0, '127.0.0.1', r));
const port = String(server.address().port);
await new Promise(r => server.close(r));
const url = 'http://127.0.0.1:' + port;
const env = {...process.env, CTF_PORT:port, CTF_ORIGIN:''};
const docker = (...args) => execFileSync('docker', args, {env, encoding:'utf8'}).trim();
const compose = (...args) => docker('compose','--progress','quiet','-p',project,'-f','compose.yaml','-f','compose.labs.yaml',...args);

function qcow2(input) {
  return execFileSync('docker',['run','--rm','-i','--network','none','--read-only','--tmpfs','/tmp:size=8m',
    '--entrypoint','/bin/sh','ctf-anywhere-vm:local','-c',
    'cat >/tmp/demo.img && qemu-img convert -f raw -O qcow2 /tmp/demo.img /tmp/demo.qcow2 && cat /tmp/demo.qcow2'],
    {input,maxBuffer:4*1024*1024});
}

let browser;
const errors = [];
async function login(code) {
  const p = await browser.newPage();
  p.on('pageerror', e => errors.push(e.message));
  p.setDefaultTimeout(15000);
  await p.goto(url);
  await p.locator('#signin input').fill(code);
  await p.locator('#signin button').click();
  await p.locator('#workspace').waitFor();
  return p;
}
const button = (p,name) => p.getByRole('button',{name,exact:true}).click();
const output = (p,s) => p.waitForFunction(text => {
  if (!term) return false;
  const buf = term.buffer.active;
  return Array.from({length:buf.length},(_,i) => buf.getLine(i).translateToString(true)).join('\n').includes(text);
},s);
async function command(p,cmd,expect) {
  await p.locator('.xterm-helper-textarea').focus();
  await p.keyboard.type(cmd);
  await p.keyboard.press('Enter');
  await output(p,expect);
}
try {
  compose('up','-d','--no-build','--pull','never','--wait','--wait-timeout','90');
  for (const service of ['blue-kali','green-kali','blue-vm','green-vm']) {
    const [container]=JSON.parse(docker('inspect',compose('ps','-q',service)));
    assert.equal(container.HostConfig.NetworkMode,'none');
    assert.equal(container.HostConfig.ReadonlyRootfs,true);
    assert.equal(container.Config.User,'65532:65532');
    assert(!container.Mounts.some(x=>x.Type==='bind'));
  }
  browser=await chromium.launch({channel:'chrome',headless:true});
  const admin=await login(compose('exec','-T','portal','/ctf','key'));
  for (const name of ['First','Second']) {
    await admin.locator('#team input').fill(name);
    await admin.locator('#team button').click();
    await admin.getByText(name,{exact:true}).waitFor();
  }
  const [a,b]=await Promise.all((await admin.locator('#rank code').allTextContents()).map(login));
  const useISO=process.argv.includes('--iso');
  await admin.locator('#import').click();
  const form=admin.locator('#importLab');
  const useQCOW=process.argv.includes('--qcow2');
  if (useISO) {
    await form.locator('#sample').click();
  } else {
    const raw=Buffer.from(await admin.evaluate(()=>Array.from(sampleDisk().slice(0,512))));
    const disk=Buffer.alloc(1024*1024);
    raw.copy(disk);
    await form.locator('input[type=file]').setInputFiles({name:useQCOW?'demo.qcow2':'demo.img', mimeType:'application/octet-stream',buffer:useQCOW?qcow2(disk):disk});
    for (const [k,v] of Object.entries({Title:'Serial test',Body:'Type a letter',Flag:'OK'})) await form.locator('[name='+k+']').fill(v);
  }
  await form.getByRole('button',{name:'Add VM lab'}).click();
  await admin.getByText(useISO?'First contact':'Serial test',{exact:true}).waitFor();
  await admin.locator('#start button').click();
  for (const p of [a,b]) {
    await button(p,'Open Kali terminal');
    await output(p,'team@kali');
    await command(p,'cat /etc/os-release','Kali GNU/Linux');
  }
  await command(a,'echo hello > team.txt; lab','Lights out');
  await command(b,'ls team.txt','No such file');
  await button(a,'Close terminal');
  await button(a,'Open Kali terminal');
  await output(a,'team@kali');
  await command(a,'cat team.txt','hello');
  console.log('Passed Kali PTYs, board command, team separation and reconnect.');
  await button(a,'Start VM');
  await a.getByText('Serial console',{exact:true}).waitFor();
  await b.getByText('Start VM',{exact:true}).waitFor();
  await button(a,'Serial console');
  await a.getByText('Connected',{exact:true}).waitFor();
  await a.locator('.xterm-helper-textarea').focus();
  for(let i=0;i<6;i++) {
    await a.keyboard.press('Enter');
    await new Promise(r=>setTimeout(r,500));
  }
  await output(a,'OK');
  await button(a,'Close terminal');
  a.on('dialog',d=>d.accept());
  await button(a,'Reset VM');
  await a.getByText('Serial console',{exact:true}).waitFor();
  await button(a,'Power off');
  await a.getByText('Start VM',{exact:true}).waitFor();
  await button(admin,'Pause');
  await b.waitForFunction(()=>!socket || socket.readyState===3,null,{timeout:5000});
  assert.deepEqual(errors,[]);
  console.log('Passed '+(useISO?'ISO':useQCOW?'QCOW2':'raw disk')+' boot, serial I/O, reset, power off, pause and browser checks.');
} catch (e) {
  console.error(errors);
  console.error(compose('logs','--tail','10','blue-vm','blue-kali','blue','portal'));
  throw e;
} finally {
  await browser?.close();
  compose('down','--volumes');
}
