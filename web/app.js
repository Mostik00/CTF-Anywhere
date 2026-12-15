'use strict';
const $ = id => document.getElementById(id);
const escapeText = text => String(text).replaceAll('&', '&amp;').replaceAll('<', '&lt;').replaceAll('>', '&gt;').replaceAll('"', '&quot;');
let state, deadline, toastTimer, boardID, pending = false;
function notice(text) {
  $('notice').textContent = text;
  $('notice').hidden = false;
  if ($('modal').open) $('modal').append($('notice'));
  else document.body.append($('notice'));
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => $('notice').hidden = true, 4000);
}

async function request(action, data = {}) {
  const response = await fetch('/api/' + action, {
    method: 'POST', headers: {'Content-Type': 'application/json'}, body: JSON.stringify(data)
  });
  if (!response.ok) {
    if (response.status === 401 && action !== 'login') {
      if (state) location.reload();
      $('login').hidden = false;
      return;
    }
    throw Error((await response.text()).trim());
  }
  return response.json();
}

function tick() {
  if (!state) return;
  const left = state.Phase === 'running' ? Math.max(0, Math.ceil((deadline - Date.now()) / 1000)) : state.Left;
  $('clock').textContent = ['lobby', 'ended'].includes(state.Phase) ? '' :
    [Math.floor(left / 3600), Math.floor(left / 60) % 60, left % 60].map(n => String(n).padStart(2, '0')).join(':');
}

async function refresh() {
  const s = await request('state');
  if (!s) return;
  if (state && s.Me !== state.Me) return location.reload();
  const admin = s.Me === 0;
  const player = s.Teams.find(t => t.ID === s.Me);
  const lobby = s.Phase === 'lobby';
  const running = s.Phase === 'running';
  const changed = s.Phase !== state?.Phase;
  if (changed && $('modal').open) $('modal').close();
  state = s;
  deadline = Date.now() + s.Left * 1000;
  tick();
  $('login').hidden = true;
  $('workspace').hidden = false;
  $('phase').textContent = 'EVENT / ' + s.Phase.toUpperCase();
  $('heading').textContent = admin ? 'Event control' : player.Name;
  $('account').innerHTML = (admin ? 'Organizer' : player.Score + ' pts') + ' <button class="ghost" data-action="logout">Sign out</button>';
  if (changed) {
    $('controls').innerHTML = admin ? (lobby ?
      '<form class="strip" id="start"><label>Duration in minutes <input type="number" name="Minutes" value="60" min="1" max="600" required></label><button>Start event →</button></form>' :
      s.Phase === 'ended' ? '<p>Final results · Submissions closed</p>' :
      '<div class="strip"><button data-action="' + (running ? 'pause">Pause' : 'resume">Resume') + '</button><button class="ghost" data-action="end">End event</button></div>') :
      (running ? '' : '<p>' + ({lobby:'Waiting for the organizer to start.', paused:'Play is paused.', ended:'Final results · Submissions closed'})[s.Phase] + '</p>');
    $('setup').innerHTML = admin && lobby ?
      '<div class="panel"><h2>Invite a team</h2><form id="team" class="strip"><input name="Name" aria-label="Team name" placeholder="Team name" maxlength="48" required><button>Add team</button></form><p>Share the code under each team privately. ' + (s.LabCap ? s.LabCap + ' lab slots available in this deployment.' : 'Static challenges only.') + '</p></div><button class="ghost" id="custom">+ New challenge</button>' : '';
  }
  $('rank').innerHTML = s.Teams.map((t, i) => '<div class="line' + (t.ID === s.Me ? ' mine' : '') + '"><span>' + (i + 1) + '</span><div><b>' + escapeText(t.Name) + '</b><small>' + t.Count + ' solved</small>' + (admin && s.Phase !== 'ended' ? '<code>' + t.Code + '</code>' : '') + '</div><strong>' + t.Score + '</strong></div>').join('') || '<p>Invite your first team to get started.</p>';
  $('cards').innerHTML = s.Challenges.map(c => '<button data-id="' + c.ID + '" class="card' + (c.Solved ? ' solved' : '') + '"' + (!admin && !running ? ' disabled' : '') + '><small>' + escapeText(c.Category) + '</small><strong>' + (c.Solved ? '✓ Solved' : c.Points + ' pts') + '</strong><b>' + escapeText(c.Title) + '</b></button>').join('');
}

async function board(cell) {
  const id = boardID;
  const b = await request('lab', {Cell:cell});
  if (id !== boardID || !$('grid')) return;
  $('grid').innerHTML = b.Lights ? '<div class="lights">' + Array.from({length:9}, (_,i) =>
    '<button aria-label="Light ' + (i+1) + '" aria-pressed="' + Boolean(b.Lights & (1<<i)) + '" data-cell="' + i + '"></button>').join('') +
    '</div><button class="ghost" data-cell="-2">Reset board</button>' : '<p>Lights out! Submit the flag below.</p>';
  if (!b.Lights) $('submit').elements.Flag.value = b.Flag;
}

async function openChallenge(id) {
  const c = state.Challenges.find(c => c.ID === id);
  const play = state.Me && !c.Solved && state.Phase === 'running';
  $('content').innerHTML = '<small>' + escapeText(c.Category) + ' / ' + c.Points + ' pts</small><h2>' + escapeText(c.Title) + '</h2><p class="body">' + escapeText(c.Body) + '</p>' +
    (play ? (id === -1 ? '<div id="grid"></div>' : '') + '<form class="strip" id="submit"><input name="Flag" placeholder="CTF{…}" autocomplete="off" aria-label="Flag" required><button>Submit</button></form>' : '');
  boardID = id;
  $('modal').showModal();
  if ($('grid')) await board(-1);
}

function custom() {
  $('content').innerHTML = '<h2>Add challenge</h2><form id="challenge"><label>Title<input name="Title" maxlength="100" required></label><label>Puzzle<textarea name="Body" maxlength="4000" required></textarea></label><label>Answer<input name="Flag" maxlength="256" required autocomplete="off"></label><label>Points<input type="number" name="Points" min="1" max="10000" value="100" required></label><button>Add challenge</button></form>';
  $('modal').showModal();
}

async function run(task) {
  if (pending) return;
  pending = true;
  try { await task(); }
  catch (e) { notice(e.message); }
  finally { pending = false; }
}

document.addEventListener('submit', event => {
  event.preventDefault();
  const f = event.target;
  run(async () => {
    const values = Object.fromEntries(new FormData(f));
    for (const key of ['Minutes', 'Points']) if (key in values) values[key] = Number(values[key]);
    if (f.id === 'submit') values.ID = boardID;
    await request(f.id === 'signin' ? 'login' : f.id, values);
    f.reset();
    $('modal').close();
    if (f.id === 'submit') notice('Flag accepted! Points awarded.');
    await refresh();
  });
});
document.addEventListener('click', event => {
  const btn = event.target.closest('button');
  if (!btn) return;
  if (btn.id === 'close') return $('modal').close();
  if (btn.id === 'custom') return custom();
  const {action, id, cell} = btn.dataset;
  if (action) run(async () => {
    if (action === 'end' && !confirm('End the event permanently?')) return;
    await request(action);
    if (action === 'logout') location.reload();
    else await refresh();
  });
  if (id) run(() => openChallenge(Number(id)));
  if (cell && (cell !== '-2' || confirm('Reset the board for your team?'))) run(() => board(Number(cell)));
});
$('modal').addEventListener('close', () => {
  boardID = null;
  $('content').replaceChildren();
});
setInterval(tick, 1000);
setInterval(() => {
  if (state && !document.hidden) run(async () => {
    await refresh();
    if ($('grid')) await board(-1);
  });
}, 4000);
run(refresh);
