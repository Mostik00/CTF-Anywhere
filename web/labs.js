'use strict';
let socket, term, upload, display, generation = 0;

function allocation(r) {
  return (r.CPU || '?') + ' vCPU · ' + (r.RAM || '?') + ' MiB';
}

function editResources() {
  const {Limit, Resources, Source, FixedRAM} = state.Media;
  const options = (max, step, start, chosen) => {
    let html = '';
    for (let n=start; n<=max; n+=step) html += '<option' + (n===chosen?' selected':'') + '>' + n + '</option>';
    return html;
  };
  $('content').innerHTML = '<h2>VM resources</h2><p>Each team gets the same allocation. Both VMs must be off to save changes.</p>' +
    (Source && (Source.CPU || Source.RAM) ? '<small>Appliance request · ' + allocation(Source) + '</small>' : '') +
    '<form id="resources"><div class="resource-grid"><label>vCPUs<select required name="CPU">' + options(Limit.CPU,1,1,Resources.CPU) +
    '</select></label><label>RAM (MiB)<select required name="RAM">' + options(Limit.RAM,128,256,Resources.RAM) +
    '</select></label></div><output></output><button>Save resources</button></form>';
  const f = $('resources');
  f.onchange = () => {
    const guests = 2*f.elements.RAM.value;
    f.querySelector('output').textContent = 'Two guests · ' + 2*f.elements.CPU.value + ' vCPUs · ' +
      guests + ' MiB guest RAM + ' + FixedRAM + ' MiB overhead. Budget ' + (guests + FixedRAM) + ' MiB in Docker’s Linux environment.';
  };
  f.onchange();
  $('modal').showModal();
}
function renderLabs(s, changed) {
  if (changed) disconnect();
  const admin = s.Me === 0;
  const slot = $('tools');
  slot.hidden = !['interactive','practice'].includes(s.Mode) || (!admin && s.Phase !== 'running');
  if (slot.hidden) return;
  const m = s.Media;
  const src = m?.Source;
  const info = m ? (src ? escapeText(src.Kind.toUpperCase()) + ' → ' : '') + escapeText(m.Kind.toUpperCase()) + ' · ' + (m.Bytes / 1048576).toFixed(2) + ' MiB' : 'No image loaded';
  if (admin) {
    const fitsMinimum = m && m.Limit.RAM >= 256 && m.Limit.CPU >= 1;
    slot.innerHTML = '<div class="eyebrow">TEAM LABS</div><div class="strip">' +
      (s.Network ? '<b>WireGuard practice</b><small>Use a guest with DHCP and HTTP on port 80.' :
        '<b>Kali terminal</b><small>' + (s.Workspace ? 'Available to players during play' : 'Disabled')) +
      '</small></div><div class="strip"><b>VM or live ISO</b><small>' + info + '</small>' +
      (s.Phase === 'lobby' && s.VMWorker ? '<button class="ghost" id="import">' + (m ? 'Replace image' : '+ Import VM / ISO') + '</button>' : '') +
      '</div>' + (src && (src.CPU || src.RAM) ? '<p>Appliance request · ' + allocation(src) + '</p>' : '') +
      (m ? '<div class="strip"><small class="assigned">Per team · ' + allocation(m.Resources) + '</small>' +
        (fitsMinimum && s.VMWorker && ['lobby','paused'].includes(s.Phase) ? '<button class="ghost" id="editResources">VM resources</button>' : '') +
        '</div>' + (!fitsMinimum ? '<p>Insufficient CPU or memory for two guest slots. Check Docker’s Linux resources.</p>' :
          m.Resources.RAM > m.Limit.RAM || m.Resources.CPU > m.Limit.CPU ? '<p>Saved allocation exceeds the host budget. Reduce VM resources or increase Docker’s allocation.</p>' :
          src && (src.RAM > m.Resources.RAM || src.CPU > m.Resources.CPU) ? '<p>This appliance requests more resources than assigned. Check the guest requirements before play.</p>' : '') : '') +
      (m ? '<details><summary>Image SHA-256</summary>' + (src ? '<small>' + (src.Kind === 'ovf' ? 'Companion disk' : 'Uploaded file') + '</small><code>' + escapeText(src.SHA) + '</code><small>Converted template</small>' : '') + '<code>' + escapeText(m.SHA) + '</code></details>' : '') +
      (!s.Network && (!s.Workspace || !s.VMWorker) ? '<p>For interactive labs, run both commands in the project folder.</p><code>docker compose -f compose.yaml -f compose.labs.yaml build</code><code>docker compose -f compose.yaml -f compose.labs.yaml up -d --wait --pull never</code>' : '');
    return;
  }
  if (!s.Workspace && !m) { slot.hidden = true; return; }
  const powered = s.VMState === 'powered on';
  const live = powered || s.VMState === 'verifying';
  slot.innerHTML = '<div class="eyebrow">' + (s.Network ? 'TEAM VM' : 'TEAM WORKSPACE') + '</div>' +
    (s.Workspace ? '<div class="strip"><button data-console="kali">Open Kali terminal</button><small>3 shells per team · Shared temporary files</small></div><p>Run <kbd>lab</kbd> to play Lights out. Files disappear when the workspace restarts.</p>' : '') +
    (m ? '<div class="strip"><b>Private VM</b><small>' + info + ' · ' + allocation(m.Resources) + ' · ' + escapeText(s.VMState || 'offline') + '</small>' +
      (s.VMWorker ? (live ?
        (powered && !s.Network ? '<button data-console="display">Graphical console</button><button class="ghost" data-console="serial">Serial console</button>' : '') +
        '<button class="ghost" data-action="reset">Reset VM</button><button class="ghost" data-action="shutdown">Power off</button>' :
        '<button data-action="boot">Start VM</button>') : '') +
      '</div><p>' + (s.VMState === 'failed' ? 'Boot failed. Ask the organizer to check the image and VM worker logs.' :
       s.Network ? 'Activate your registered WireGuard profile and start the VM. Allow time for the guest to boot. Your team address is <b>' + escapeText(s.LabAddress) + '</b> (HTTP and ping).' :
       'Your private VM uses <b>10.0.2.15</b> with DHCP. After it boots, try <kbd>ping -c 3 $LAB_IP</kbd> or <kbd>lab web /</kbd> in Kali. The sample ISO has no network.') + '</p>' : '');
}

function disconnect() {
  generation++;
  if (document.fullscreenElement === $('console')) document.exitFullscreen().catch(()=>{});
  const old = socket;
  socket = null;
  if (display) display.disconnect();
  display = null;
  $('display').replaceChildren();
  if (old) old.close();
  if (term) term.dispose();
  term = null;
  $('terminal').replaceChildren();
  $('console').hidden = true;
}

async function connect(kind) {
  if (state.Mode !== 'interactive') return;
  disconnect();
  const current = generation;
  const graphical = kind === 'display';
  if (!graphical && !window.Terminal) {
    const style = document.createElement('link');
    style.rel = 'stylesheet';
    style.href = '/vendor/xterm.css';
    document.head.append(style);
    await new Promise((resolve, reject) => {
      const script = document.createElement('script');
      script.src = '/vendor/xterm.js';
      script.onload = resolve;
      script.onerror = () => reject(Error('Could not load the terminal. Reconnect to retry.'));
      document.head.append(script);
    });
  }
  const RFB = graphical ? (await import('/vendor/novnc/core/rfb.js')).default : null;
  if (generation !== current) return;
  const key = await request('ticket', { Name:kind });
  if (!key || current !== generation) return;
  const ws = new WebSocket((location.protocol === 'https:' ? 'wss://' : 'ws://') + location.host + '/console');
  ws.binaryType = 'arraybuffer';
  socket = ws;
  $('console').hidden = false;
  $('display').hidden = !graphical;
  $('terminal').hidden = graphical;
  $('disconnect').textContent = graphical ? 'Close display' : 'Close terminal';
  $('fullscreen').hidden = !graphical || !document.fullscreenEnabled;
  $('consoleName').textContent = graphical ? 'VM display · one viewer per team' : kind === 'kali' ? 'Kali Linux' : 'VM serial · one viewer per team';
  $('connection').textContent = 'Connecting…';
  if (graphical) {
    $('console').scrollIntoView({block:'nearest'});
    ws.addEventListener('open', () => { if (socket === ws) ws.send(key); }, {once:true});
    try {
      const screen = display = new RFB($('display'), ws);
      screen.scaleViewport = true;
      screen.showDotCursor = true;
      screen.addEventListener('connect', () => {
        if (socket !== ws) return;
        $('connection').textContent = 'Connected';
        screen.focus();
      });
      screen.addEventListener('disconnect', () => {
        if (socket !== ws) return;
        display = null;
        $('connection').textContent = 'Disconnected. Reopen the display or check if a teammate is viewing it.';
      });
    } catch (e) { disconnect(); throw e; }
    return;
  }
  const t = term = new Terminal({cols:90, rows:24, fontSize:14, scrollback:1200, cursorBlink:true,
    theme:{background:'#090d13', foreground:'#e0edfa',cursor:'#c0f87d'}});
  t.open($('terminal'));
  $('console').scrollIntoView({block:'nearest'});
  const encoder = new TextEncoder();
  t.onData(str => {
    if (ws.readyState !== WebSocket.OPEN) return;
    const b = encoder.encode(str);
    if (b.length > 32768 || ws.bufferedAmount > 65536) return notice('Input too long. Paste a smaller block.');
    for (let i=0; i<b.length; i+=4096) ws.send(b.slice(i,i+4096));
  });
  ws.onopen = () => {
    if (socket !== ws) return;
    ws.send(key);
    $('connection').textContent = 'Connected';
    t.focus();
  };
  ws.onmessage = event => { if (socket === ws) t.write(new Uint8Array(event.data)); };
  ws.onclose = () => {
    if (socket !== ws) return;
    $('connection').textContent = 'Disconnected. Reopen to retry or check your team’s session limit.';
  };
}

document.getElementById('fullscreen').onclick = () => run(async () => {
  if (document.fullscreenElement) await document.exitFullscreen();
  else await $('console').requestFullscreen();
  display?.focus();
});
document.addEventListener('fullscreenchange', () => {
  $('fullscreen').textContent = document.fullscreenElement ? 'Exit full screen' : 'Full screen';
});

function importLab() {
  $('content').innerHTML = '<h2>Import a VM lab</h2><p>Use a trusted x86 BIOS image. Each team gets a disposable copy with graphical and serial consoles. Adjust CPU and RAM under VM resources after import.</p>' +
    '<form id="importLab"><button type="button" id="sample" class="ghost">Use sample live ISO</button><label>OVA, OVF, VMDK, VDI, ISO, QCOW2 or raw · 4 GiB max<input name="image" type="file" multiple required accept=".iso,.img,.raw,.qcow2,.ova,.ovf,.vmdk,.vdi"></label>' +
    '<p>Choose one image or select an OVF and its matching disk together. Single-disk appliances convert to QCOW2 automatically.</p>' +
    '<label>Challenge title<input name="Title" maxlength="100" required></label><label>Player instructions<textarea name="Body" maxlength="4000" required></textarea></label>' +
    '<label>Answer in the guest<input name="Flag" maxlength="256" autocomplete="off" required></label><label>Points<input name="Points" type="number" value="300" min="1" max="10000" required></label>' +
    '<button>' + (state.Media ? 'Replace current VM lab' : 'Add VM lab') + '</button><progress hidden max="100"></progress><small role="status"></small></form>';
  if (state.Network) {
    $('sample').hidden = true;
    $('content').querySelector('p').textContent = 'Use a trusted x86 BIOS guest with e1000 DHCP and a web service on port 80. Browser consoles are disabled in network practice.';
  }
  $('sample').onclick = () => {
    const files = new DataTransfer();
    files.items.add(new File([sampleISO()], 'serial-demo.iso', {type:'application/octet-stream'}));
    const f = $('importLab').elements;
    f.image.files = files.files;
    f.Title.value = 'First contact';
    f.Body.value = 'Start the VM and open the graphical or serial console. Wait for boot, then press Enter. Submit the two letters the guest sends back.';
    f.Flag.value = 'OK';
  };
  $('modal').showModal();
}

function uploadLab(f) {
  if (upload) return;
  const {Title, Body, Flag, Points} = Object.fromEntries(new FormData(f));
  const files = Array.from(f.elements.image.files);
  const descriptor = files.find(file => /\.ovf$/i.test(file.name));
  const companion = files.find(file => /\.(vmdk|vdi)$/i.test(file.name));
  if (descriptor && (!companion || files.length !== 2)) return notice('Select one OVF and its VMDK or VDI disk together.');
  if (!descriptor && files.length !== 1) return notice('Choose one file or an OVF and disk pair.');
  if (files.some(file => !file.size) || files.reduce((total,file) => total + file.size,0) > 4 * 1024 ** 3) return notice('Choose nonempty files up to 4 GiB total.');
  if (state.Media && !confirm('Replace the event’s existing image and VM challenge?')) return;
  const form = new FormData();
  form.append('challenge', JSON.stringify({Title, Body, Flag, Points:Number(Points)}));
  for (const file of descriptor ? [descriptor,companion] : files) form.append('image', file);
  const progress = f.querySelector('progress');
  const status = f.querySelector('[role=status]');
  status.textContent = 'Uploading…';
  progress.hidden = false;
  f.querySelectorAll('button').forEach(btn => btn.disabled = true);
  const xhr = upload = new XMLHttpRequest();
  xhr.open('POST','/media');
  xhr.upload.onprogress = e => { if (e.lengthComputable) progress.value = e.loaded/e.total*100; };
  xhr.upload.onload = () => {
    progress.removeAttribute('value');
    status.textContent = companion || /\.ova$/i.test(files[0].name) ? 'Checking and converting the disk to QCOW2…' : 'Checking image…';
  };
  xhr.onloadend = () => {
    upload = null;
    progress.hidden = true;
    status.textContent = '';
    f.querySelectorAll('button').forEach(btn => btn.disabled = false);
    if (xhr.status !== 200) return notice(xhr.responseText || 'Upload interrupted.');
    $('modal').close();
    notice('VM lab saved. Start the event to let teams boot it.');
    run(refresh);
  };
  xhr.send(form);
}
document.getElementById('modal').addEventListener('close', () => { if (upload) upload.abort(); });
