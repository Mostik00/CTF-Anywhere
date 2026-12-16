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

const format = ['iso','qcow2','vmdk','vdi','ovf','ova'].find(f => process.argv.includes('--'+f)) || 'img';
const descriptor = Buffer.from(`<Envelope xmlns:ovf="urn:ovf" xmlns:rasd="urn:rasd">
  <References><File ovf:id="file1" ovf:href="demo.vmdk"/></References>
  <DiskSection><Disk ovf:fileRef="file1"/></DiskSection>
  <VirtualSystem><VirtualHardwareSection>
    <Item><rasd:ResourceType>3</rasd:ResourceType><rasd:VirtualQuantity>2</rasd:VirtualQuantity></Item>
    <Item><rasd:ResourceType>4</rasd:ResourceType><rasd:AllocationUnits>byte * 2^20</rasd:AllocationUnits><rasd:VirtualQuantity>512</rasd:VirtualQuantity></Item>
  </VirtualHardwareSection></VirtualSystem></Envelope>`);
function fixture(input) {
  const driver = ['ova','ovf'].includes(format) ? 'vmdk' : format;
  const opts = format === 'ova' ? '-o subformat=streamOptimized' : '';
  const emit = format === 'ova' ?
    'echo ' + descriptor.toString('base64') + ' | base64 -d >demo.ovf && tar cf - demo.ovf demo.vmdk' :
    'cat demo.' + driver;
  return execFileSync('docker',['run','--rm','-i','--network','none','--read-only','--tmpfs','/tmp:size=8m',
    '--entrypoint','/bin/sh','ctf-anywhere-vm:local','-c',
    'cd /tmp && cat >demo.img && qemu-img convert -f raw -O '+driver+' '+opts+' demo.img demo.'+driver+' && '+emit],
    {input,maxBuffer:4*1024*1024});
}

let browser;
const errors = [];
async function login(code) {
  const p = await browser.newPage();
  p.on('pageerror', e => errors.push(e.message));
  p.on('console', msg => { if (msg.type()==='error' && !msg.text().includes('Failed to load resource')) console.error(msg.text()); });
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
// Optional end-to-end check with a trusted BIOS guest that accepts DHCP
// and ICMP. The small generated fixtures only exercise console I/O.
async function guestNetwork(admin,players,image) {
  await admin.locator('#import').click();
  const form=admin.locator('#importLab');
  await form.locator('input[type=file]').setInputFiles(image,{timeout:120000});
  for (const [k,v] of Object.entries({Title:'Private link',Body:'Check connectivity',Flag:'OK'})) {
    await form.locator('[name='+k+']').fill(v);
  }
  const saved=admin.waitForResponse(url+'/media',{timeout:1800000});
  await button(form,'Add VM lab');
  const response=await saved;
  assert.equal(response.status(),200,await response.text());
  await button(admin,'VM resources');
  await admin.locator('#resources [name=RAM]').selectOption('768');
  await button(admin,'Save resources');
  await admin.locator('.assigned').filter({hasText:'768 MiB'}).waitFor();
  await admin.locator('#start button').click();
  for(const p of players) {
    p.setDefaultTimeout(190000);
    p.on('dialog',d=>d.accept());
    await button(p,'Start VM');
    await button(p,'Open Kali terminal');
    await output(p,'team@kali');
  }
  for(const p of players) {
    await command(p,'for i in {1..40}; do ping -c 1 -W 1 $LAB_IP >/dev/null && break; sleep 3; done; ping -c 3 -W 2 $LAB_IP','3 packets transmitted, 3 received');
  }
  const [a,b]=players;
  await button(a,'Power off');
  await a.getByText('Start VM',{exact:true}).waitFor();
  await command(a,'ping -c 1 -W 2 $LAB_IP','100% packet loss');
  await command(b,'ping -c 2 -W 2 $LAB_IP','2 packets transmitted, 2 received');
  assert.deepEqual(errors,[]);
  console.log('Passed guest ping and independent team power-off checks.');
}
async function runChecks() {
  compose('up','-d','--no-build','--pull','never','--wait','--wait-timeout','90');
  const links = {};
  for (const team of ['blue','green']) {
    const [link]=JSON.parse(docker('inspect',compose('ps','-q',team+'-link')));
    assert.equal(link.HostConfig.NetworkMode,'none');
    assert.deepEqual(link.HostConfig.CapAdd.map(c=>c.replace(/^CAP_/,'')),['NET_ADMIN']);
    assert.deepEqual(link.Mounts,[]);
    links[team]=link.Id;
  }
  assert.notEqual(links.blue,links.green);
  for (const service of ['blue-kali','green-kali','blue-vm','green-vm','converter']) {
    const [container]=JSON.parse(docker('inspect',compose('ps','-q',service)));
    const team = service.split('-')[0];
    assert.equal(container.HostConfig.NetworkMode,service==='converter'?'none':'container:'+links[team]);
    assert.deepEqual(container.HostConfig.CapDrop,['ALL']);
    assert.equal(container.HostConfig.CapAdd?.length||0,0);
    assert.equal(container.HostConfig.ReadonlyRootfs,true);
    assert.equal(container.Config.User,'65532:65532');
    assert(!container.Mounts.some(x=>x.Type==='bind'));
    if (service.endsWith('-kali')) {
      assert.equal(container.HostConfig.Devices?.length||0,0);
      const routes=compose('exec','-T',service,'cat','/proc/net/route');
      assert.match(routes,/lab0\s+0002000A\s+00000000/);
      assert.doesNotMatch(routes,/^\S+\s+00000000\s/m);
      compose('exec','-T',service,'sh','-ec',
        'for tool in ping curl python3 jq sqlite3 bc file strings xxd readelf objdump sha256sum base64 rg grep gawk sed less nano vi tree 7z zip unzip tar gzip bzip2 xz zstd; do command -v "$tool" || exit 1; done');
    }
    if (service === 'converter') assert.deepEqual(container.Mounts.map(m=>m.Destination).sort(),['/guest','/links']);
  }
  browser=await chromium.launch({channel:'chrome',headless:true});
  const admin=await login(compose('exec','-T','portal','/ctf','key'));
  for (const name of ['First','Second']) {
    await admin.locator('#team input').fill(name);
    await admin.locator('#team button').click();
    await admin.getByText(name,{exact:true}).waitFor();
  }
  const [a,b]=await Promise.all((await admin.locator('#rank code').allTextContents()).map(login));
  const option=process.argv.indexOf('--guest');
  if (option!==-1) {
    assert(process.argv[option+1],'Pass a trusted bootable image path after --guest');
    return guestNetwork(admin,[a,b],process.argv[option+1]);
  }
  const useISO=format==='iso';
  await admin.locator('#import').click();
  const form=admin.locator('#importLab');
  if (useISO) {
    await form.locator('#sample').click();
  } else {
    const raw=Buffer.from(await admin.evaluate(()=>Array.from(sampleDisk().slice(0,512))));
    const disk=Buffer.alloc(1024*1024);
    raw.copy(disk);
    const files=[{name:'demo.'+(format==='ovf'?'vmdk':format), mimeType:'application/octet-stream',buffer:format==='img'?disk:fixture(disk)}];
    if(format==='ovf') files.push({name:'demo.ovf',mimeType:'application/xml',buffer:descriptor});
    await form.locator('input[type=file]').setInputFiles(files);
    for (const [k,v] of Object.entries({Title:'Serial test',Body:'Type a letter',Flag:'OK'})) await form.locator('[name='+k+']').fill(v);
  }
  const saved=admin.waitForResponse(url+'/media');
  await form.getByRole('button',{name:'Add VM lab'}).click();
  const response=await saved;
  assert.equal(response.status(),200,await response.text());
  await admin.getByText(useISO?'First contact':'Serial test',{exact:true}).waitFor();
  if (['ova','ovf','vmdk','vdi'].includes(format)) {
    assert.match(await admin.locator('#tools').innerText(), new RegExp(format.toUpperCase()+' → QCOW2'));
    if (['ova','ovf'].includes(format)) assert.match(await admin.locator('#tools').innerText(),/2 vCPU · 512 MiB/);
    assert.equal(compose('exec','-T','converter','ls','-A','/guest'),'');
  }
  if (format==='ova') {
    const template=(await response.json()).SHA;
    const status=await admin.evaluate(async () => {
      const body=new FormData();
      body.append('challenge',JSON.stringify({Title:'Broken',Body:'Bad replacement',Flag:'bad',Points:1}));
      const broken=new Uint8Array(512);
      broken.set(new TextEncoder().encode('KDMV'));
      broken[12]=1;
      body.append('image',new Blob([broken]),'incomplete.vmdk');
      return (await fetch('/media',{method:'POST',body})).status;
    });
    assert.equal(status,422);
    assert.equal(compose('exec','-T','converter','ls','-A','/guest'),'');
    await admin.reload();
    await admin.getByText('Serial test',{exact:true}).waitFor();
    assert.equal(await admin.locator('#tools details code').last().textContent(),template);
    console.log('Passed failed replacement and scratch cleanup.');
  }
  await button(admin,'VM resources');
  await admin.locator('#resources [name=CPU]').selectOption('2');
  await admin.locator('#resources [name=RAM]').selectOption('512');
  await button(admin,'Save resources');
  await admin.locator('.assigned').filter({hasText:'2 vCPU · 512 MiB'}).waitFor();
  await admin.reload();
  await admin.locator('.assigned').filter({hasText:'2 vCPU · 512 MiB'}).waitFor();
  await admin.locator('#start button').click();
  for (const p of [a,b]) {
    await button(p,'Open Kali terminal');
    await output(p,'team@kali');
    await command(p,'cat /etc/os-release','Kali GNU/Linux');
    await command(p,'lab tools','File inspection');
    await command(p,'echo "guest=$LAB_IP"','guest=10.0.2.15');
    await command(p,'ping -n -c 1 -W 1 $LAB_IP','100% packet loss');
    await command(p,`python3 -c "from PIL import Image; print(Image.new('RGB',(7,9)).size)"`,'(7, 9)');
  }
  await command(a,'printf SGVsbG8K | base64 -d','Hello');
  await command(a,`sqlite3 :memory: 'select 123 * 456;'`,'56088');
  await command(a,`echo '{"count":13}' | jq '.count * 71'`,'923');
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
  const args = compose('exec','-T','blue-vm','sh','-c','cat /proc/[0-9]*/cmdline').replaceAll('\0',' ');
  assert.match(args,/-m 512 -smp 2 .*?-vnc unix:\/links\/display/);
  assert.equal(await b.evaluate(async () => (await fetch('/api/ticket',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({Name:'display'})})).status),503);
  await button(a,'Graphical console');
  await a.getByText('Connected',{exact:true}).waitFor();
  // The BIOS demo writes its prompt on row three, then OK on row four.
  const hasPixels = row => {
    const canvas=document.querySelector('#display canvas');
    if(!canvas || canvas.width!==720 || canvas.height!==400) return false;
    const data=canvas.getContext('2d').getImageData(0,row*16,240,16).data;
    let count=0;
    for(let i=0;i<data.length;i+=4) if(data[i]>90) count++;
    return count>30;
  };
  await a.waitForFunction(hasPixels,2);
  if (useISO && await a.evaluate(()=>document.fullscreenEnabled)) {
    await button(a,'Full screen');
    await a.waitForFunction(()=>document.fullscreenElement?.id==='console');
    await button(a,'Exit full screen');
    await a.waitForFunction(()=>!document.fullscreenElement);
  }
  if (format==='ova') {
    await button(b,'Start VM');
    await button(b,'Graphical console');
    await b.waitForFunction(hasPixels,2);
    await a.bringToFront();
  }
  await a.locator('#display canvas').click();
  await a.keyboard.press('Enter');
  await a.waitForFunction(hasPixels,3);
  if (format==='ova') {
    assert.equal(await b.evaluate(hasPixels,3),false);
    await button(b,'Close display');
    b.on('dialog',d=>d.accept());
    await button(b,'Power off');
    await b.getByText('Start VM',{exact:true}).waitFor();
  }
  if (process.argv.includes('--preview')) await a.locator('#console').screenshot({path:'.tools/display-test.png'});
  await button(a,'Close display');
  console.log('Passed resource assignment, display isolation, framebuffer output and keyboard input.');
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
  assert.equal(compose('exec','-T','blue-vm','ls','-A','/links'),'control');
  await button(a,'Start VM');
  await button(a,'Graphical console');
  await a.waitForFunction(hasPixels,2);
  await button(admin,'Pause');
  await a.waitForFunction(()=>!socket || socket.readyState===3,null,{timeout:5000});
  await b.waitForFunction(()=>!socket || socket.readyState===3,null,{timeout:5000});
  const settings=()=>admin.evaluate(async ()=>(await fetch('/api/resources',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({CPU:1,RAM:384})})).status);
  assert.equal(await settings(),409,'cannot resize an active guest');
  await button(admin,'Resume');
  await button(a,'Power off');
  await a.getByText('Start VM',{exact:true}).waitFor();
  await button(admin,'Pause');
  await button(admin,'VM resources');
  assert.equal(await settings(),200,'can resize paused, powered-off guests');
  await admin.reload();
  await admin.locator('.assigned').filter({hasText:'1 vCPU · 384 MiB'}).waitFor();
  assert.deepEqual(errors,[]);
  console.log('Passed '+format.toUpperCase()+' boot, serial I/O, reset, power off, pause and browser checks.');
}
try {
  await runChecks();
} catch (e) {
  if (browser && process.argv.includes('--preview')) {
    const player=browser.contexts()[1]?.pages()[0];
    if (player) await player.screenshot({path:'.tools/display-failure.png'}).catch(()=>{});
  }
  console.error(errors);
  console.error(compose('logs','--tail','10','blue-link','green-link','blue-vm','blue-kali','blue','portal','converter'));
  throw e;
} finally {
  await browser?.close();
  compose('down','--volumes');
}
