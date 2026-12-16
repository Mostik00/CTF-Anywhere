// Run only against a throwaway Compose project. Never creates data in the main event.
import assert from 'node:assert/strict';
import { execFileSync } from 'node:child_process';
import { randomBytes } from 'node:crypto';
import { createServer } from 'node:net';

const project = 'ctfa-test-' + randomBytes(6).toString('hex');
const server = createServer();
await new Promise(resolve => server.listen(0, '127.0.0.1', resolve));
const port = String(server.address().port);
await new Promise(resolve => server.close(resolve));
const origin = 'http://127.0.0.1:' + port;
const env = { ...process.env, CTF_PORT: port, CTF_ORIGIN: '' };
const docker = (...args) => execFileSync('docker', args, { env, encoding: 'utf8' }).trim();
const compose = (...args) => docker('compose', '-p', project, ...args);

function client() {
  let cookie = '';
  return async (action, body = {}, expected = 200) => {
    const res = await fetch(origin + '/api/' + action, {
      // Synchronous Docker restarts can leave a stale connection in Node's pool.
      method: 'POST', headers: { Origin: origin, Cookie: cookie, Connection: 'close', 'Content-Type': 'application/json' },
      body: JSON.stringify(body)
    });
    const data = await res.text();
    assert.equal(res.status, expected, action + ' returned HTTP ' + res.status);
    if (res.headers.has('set-cookie')) cookie = res.headers.get('set-cookie').split(';')[0];
    if (res.ok) return JSON.parse(data);
  };
}

try {
  compose('up', '-d', '--no-build', '--pull', 'never', '--wait', '--wait-timeout', '60');
  for (const name of ['blue', 'green']) {
    const id = compose('ps', '-q', name);
    const [info] = JSON.parse(docker('inspect', id));
    const networks = Object.keys(info.NetworkSettings.Networks);
    assert.deepEqual(networks, [project + '_' + name]);
    assert.equal(docker('network', 'inspect', networks[0], '--format', '{{.Internal}}'), 'true');
    assert.equal(info.HostConfig.ReadonlyRootfs, true);
    assert.equal(Object.keys(info.HostConfig.PortBindings ?? {}).length, 0);
  }
  for (const path of ['/', '/style.css', '/app.js']) {
    const res = await fetch(origin + path, {headers: {Connection: 'close'}});
    assert.equal(res.status, 200);
    await res.arrayBuffer();
  }
  const host = client(), first = client(), second = client();
  await host('login', { Code: compose('exec', '-T', 'portal', '/ctf', 'key') });
  await host('team', { Name: 'First' });
  await host('team', { Name: 'Second' });
  const { Teams, Mode, Workspace, VMWorker, Network } = await host('state');
  assert.equal(Mode, 'puzzles');
  assert.ok(!Workspace && !VMWorker && !Network);
  await first('login', { Code: Teams[0].Code });
  await second('login', { Code: Teams[1].Code });
  await host('start', { Minutes: 10 });
  const before = await second('lab', { Cell: -1 });
  const original = await first('lab', { Cell: -1 });
  const moved = await first('lab', { Cell: 0 });
  assert.notEqual(original.Lights, moved.Lights);
  assert.deepEqual(await second('lab', { Cell: -1 }), before);
  const puzzle = (await first('state')).Challenges.find(c => c.Title === 'Backwards compatible');
  await first('submit', { ID: puzzle.ID, Flag: 'CTF{turn_left}' });
  await host('pause');
  await second('submit', { ID: puzzle.ID, Flag: 'CTF{turn_left}' }, 403);
  compose('restart', 'portal');
  compose('up', '-d', '--no-build', '--pull', 'never', '--wait', '--wait-timeout', '60');
  assert.equal((await host('state')).Teams[0].Score, 50);
  await host('resume');
  await host('end');
  assert.equal((await first('state')).Phase, 'ended');
  console.log('Passed: portal assets, two internal networks, separate puzzle boards, scoring, pause, persistence and finish.');
} finally {
  compose('down', '--volumes');
}
