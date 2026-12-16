'use strict';

function networkButton(action, id, text, disabled=false, style='ghost') {
  return '<button class="'+style+'" data-network="'+action+'" data-item="'+id+'"'+(disabled?' disabled':'')+'>'+text+'</button>';
}

function renderNetwork(s) {
  const panel=$('network');
  panel.hidden=!s.Network || !s.Networks?.length;
  if (panel.hidden) { panel.replaceChildren(); delete panel.dataset.render; return; }
  const admin=!s.Me;
  const emergency=s.Networks[0].Emergency;
  const stop=(id,blocked)=>networkButton(blocked?'restore':'isolate',id,
    id ? (blocked?'Restore team':'Isolate team') : (blocked?'Lift emergency stop':'Emergency stop'),
    false, blocked?'ghost':'ghost warning');
  let html='<div class="strip"><div class="eyebrow">'+(admin?'NETWORK MANAGEMENT':'LAB NETWORK')+'</div>'+
    (admin ? stop(0,emergency) : networkButton('guide',0,'Connection guide'))+'</div>';
  if(emergency) html+='<p>Emergency stop active. Lab traffic is blocked for both teams.</p>';
  const cards=[];
  for(const n of s.Networks) {
    const team=s.Teams.find(t=>t.ID===n.Team);
    if(!team) continue;
    const locked=n.Isolated || emergency;
    const access=locked?'Isolated':!n.Online?'Gateway offline':s.Phase!=='running'?'Waiting for play':n.Open?'Access open':'Waiting for VM';
    const devices=n.Devices.map(d=>'<div class="device"><div><b>'+escapeText(d.Name)+'</b>'+
      '<small>'+(!n.Online?'Status unavailable':!d.Applied?'Applying registration':d.Recent?'VPN handshake within 3 min':'No recent handshake')+'</small></div>'+
      (admin||d.Mine?networkButton('revoke',d.ID,admin?'Revoke':'Remove device'):'')+'</div>').join('');
    const controls=admin ? networkButton('invite',n.Team,'Create invitation',locked || !n.Online || n.Devices.length+n.Pending>=3,'primary')+stop(n.Team,n.Isolated) :
      networkButton('connect',0,'Connect to lab',locked || !n.Online || n.Devices.length>=3,'primary')+
      (s.LabAddress?'<code>'+escapeText(s.LabAddress)+'</code>'+networkButton('copy',0,'Copy lab IP'):'');
    cards.push('<article><div class="strip"><b>'+escapeText(team.Name)+'</b><small>'+n.Devices.length+'/3 devices</small></div>'+
      '<div class="network-status"><span>'+access+'</span>'+
      (admin?'':'<span>VM · '+escapeText(s.VMState||'off')+'</span>')+
      '<span>Web · '+(n.WebReply?'Port 80 replied recently':n.Open?'Waiting for a visit':'Unavailable')+'</span></div>'+
      (admin && n.Limits && n.Drops ? '<small>Per team · '+n.Limits.KiB+' KiB/s each way · '+n.Limits.Rate+' starts/s · '+n.Limits.Connections+' TCP connections</small>'+
       '<small>Dropped packets since startup · Bandwidth '+n.Drops.Bandwidth+' · Starts '+n.Drops.Starts+' · Capacity '+n.Drops.Capacity+' · Policy '+n.Drops.Denied+'</small>':'')+
      devices+(n.Pending?'<div class="strip"><small>'+n.Pending+' pending</small>'+networkButton('cancelInvites',n.Team,'Cancel invitations')+'</div>':'')+
      '<div class="strip">'+controls+'</div></article>');
  }
  html+='<div class="networks">'+cards.join('')+'</div>';
  if(!cards.length) html+='<p>Add a team below to issue device invitations.</p>';
  // Preserve keyboard focus during regular status polling.
  if(panel.dataset.render!==html) {
    panel.innerHTML=html;
    panel.dataset.render=html;
  }
}

function networkDialog(html) {
  $('content').innerHTML=html;
  if(!$('modal').open) $('modal').showModal();
}

async function networkControl(button) {
  const action=button.dataset.network;
  const ID=Number(button.dataset.item);
  if(action==='guide') {
    networkDialog('<h2>Connect with WireGuard</h2><ol>'+
      '<li>Install WireGuard before going offline. If you work inside a VM, run the tunnel there.</li>'+
      '<li>Ask the organizer for a private device invitation. Select <b>Connect to lab</b> and enter it within ten minutes.</li>'+
      '<li>Import the downloaded file into WireGuard and activate the tunnel. On Linux with wg-quick, save the profile securely and bring it up locally.</li>'+
      '<li>During play, start the VM. Open the assigned address over HTTP. A handshake shows VPN activity. A web reply means port 80 accepted a connection in the last 30 seconds.</li>'+
      '<li>Turn off the tunnel in WireGuard when done. Removing the device also revokes the profile. Signing out leaves it registered.</li></ol>');
    return;
  }
  if(action==='copy' || action==='copyInvite') {
    await navigator.clipboard.writeText(action==='copy'?state.LabAddress:$('invitation').textContent);
    return notice('Copied.');
  }
  if(action==='invite') {
    const code=await request('invite',{ID});
    const team=state.Teams.find(t=>t.ID===ID);
    networkDialog('<h2>Invite a device</h2><p>Share privately with one member of <b>'+escapeText(team.Name)+'</b>. This invitation expires in ten minutes and works once.</p>'+
      '<code id="invitation">'+escapeText(code)+'</code><div class="strip">'+networkButton('copyInvite',0,'Copy invitation')+'</div><small>Closing this window hides the code. Unused reservations expire automatically.</small>');
    return;
  }
  if(action==='connect') {
    networkDialog('<h2>Connect to lab</h2><p>Install WireGuard on this device. Your browser generates the profile locally. Only the public key goes to the organizer.</p>'+
      '<form id="enroll" autocomplete="off"><label>Device name<input name="Name" maxlength="48" placeholder="My laptop" required></label>'+
      '<label>One-time invitation<input name="Code" maxlength="64" required spellcheck="false" autocomplete="off"></label>'+
      '<details><summary>Use a key from WireGuard instead</summary><p>Paste only the public key. Keep your private key in WireGuard.</p><label>Public key<input name="PublicKey" maxlength="44" spellcheck="false"></label></details>'+
      '<button>Register device</button></form>');
    return;
  }
  const message=action==='cancelInvites'?'Cancel all unused device invitations for this team?':
    action==='revoke'?'Permanently revoke this device profile?':
    action==='restore'?'Lift this network restriction?':ID?'Block this team’s lab traffic?':'Block all lab traffic for both teams?';
  if(!confirm(message)) return;
  await request(action,{ID});
  await refresh();
}

// WebCrypto exports X25519 as base64url. WireGuard uses padded base64.
async function deviceKey() {
  try {
    const pair=await crypto.subtle.generateKey({name:'X25519'},true,['deriveBits']);
    const jwk=await crypto.subtle.exportKey('jwk',pair.privateKey);
    const raw=Uint8Array.from(atob(jwk.d.replaceAll('-','+').replaceAll('_','/')),c=>c.charCodeAt(0));
    raw[0]&=248; raw[31]=(raw[31]&127)|64;
    const pub=await crypto.subtle.exportKey('raw',pair.publicKey);
    return {privateKey:btoa(String.fromCharCode(...raw)),publicKey:btoa(String.fromCharCode(...new Uint8Array(pub)))};
  } catch {
    throw Error('Local key generation unavailable. Use a public key from WireGuard instead.');
  }
}

async function enrollDevice(form) {
  const fields=Object.fromEntries(new FormData(form));
  const local=fields.PublicKey.trim()?null:await deviceKey();
  const p=await request('enroll',{Name:fields.Name,Code:fields.Code,PublicKey:local?.publicKey||fields.PublicKey.trim()});
  const settings='Address = '+p.Address+'/32\nMTU = 1380\n\n[Peer]\nPublicKey = '+p.Server+
    '\nAllowedIPs = '+p.Target+'/32\nEndpoint = '+p.Endpoint+'\n';
  if(!local) {
    networkDialog('<h2>Device registered</h2><p>Keep your existing [Interface] and private key. Add the following lines in WireGuard and activate the tunnel.</p><code class="body">'+escapeText(settings)+'</code>');
  } else {
    const filename='ctfa-'+p.Address.split('.').slice(-2).join('-')+'.conf';
    networkDialog('<h2>Device registered</h2><p>Download your profile now and import it into WireGuard. Keep this file private. Closing this window discards the browser copy.</p><button id="profile">Download '+filename+'</button>');
    $('profile').onclick=()=>{
      const link=document.createElement('a');
      link.href=URL.createObjectURL(new Blob(['[Interface]\nPrivateKey = '+local.privateKey+'\n'+settings],{type:'application/octet-stream'}));
      link.download=filename;
      link.click();
      setTimeout(()=>URL.revokeObjectURL(link.href),5000);
    };
  }
  $('content').querySelector('h2').id='profileSettings';
  await refresh();
}
