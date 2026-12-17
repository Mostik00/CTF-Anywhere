// Shared by the exporter and the disconnected rehearsal. Only built-in Node
// modules are available on the destination. Trust SHA256SUMS separately.
import assert from 'node:assert/strict';
import {createHash} from 'node:crypto';
import {createReadStream,lstatSync,readFileSync} from 'node:fs';
import {join} from 'node:path';

export const images = ['ctf-anywhere-network-portal:local','ctf-anywhere-network-vm:local','ctf-anywhere-network:local'];
export const files = [
  'compose.practice.yaml','compose.yaml','compose.labs.yaml','compose.network.yaml',
  'docs/network.md','docs/venue-test.md','docs/labs.md','docs/hosting.md','docs/offline.md',
  'docs/portability.md','scripts/network.mjs','scripts/network-soak.mjs',
  'scripts/network-fixture/compose.yaml','scripts/practice-kit.mjs','scripts/portability.mjs'
];
const payload = [...files,'practice.iso','images.tar','runtime.json'];

export async function checksums(root) {
  const sums=[];
  // Never use an input manifest as a list of paths to open.
  for (const name of payload) {
    const path=join(root,name);
    assert.ok(lstatSync(path).isFile(),'Expected a regular file: '+name);
    const hash=createHash('sha256');
    for await (const chunk of createReadStream(path)) hash.update(chunk);
    sums.push(hash.digest('hex')+'  '+name);
  }
  return sums.join('\n')+'\n';
}

export async function verifyKit(root) {
  const manifest=readFileSync(join(root,'SHA256SUMS'),'utf8');
  const actual=await checksums(root);
  if(actual!==manifest) throw Error('Incomplete or modified kit. Recopy it and verify against the trusted checksums.');
  const iso=readFileSync(join(root,'practice.iso'));
  assert.equal(iso.toString('ascii',32769,32774),'CD001','Invalid practice ISO');
  return {iso, digest:createHash('sha256').update(manifest).digest('hex'),
    runtime:JSON.parse(readFileSync(join(root,'runtime.json'),'utf8'))};
}

// Docker image IDs can refer to an OCI index on one engine and an image
// config on another. Compare the ordered, uncompressed filesystem layers
// and launch settings across stores. Archive integrity is checked separately.
export function runtime(docker) {
  const records=JSON.parse(docker('image','inspect',...images));
  assert.equal(records.length,images.length);
  return Object.fromEntries(records.map(({Os,Architecture,RootFS,Config},i)=>{
    assert.equal(Os+'/'+Architecture,'linux/amd64',images[i]+' requires linux/amd64');
    assert.ok(RootFS.Layers.length>0);
    const settings=['Entrypoint','Cmd','User','WorkingDir','Env','Volumes','Healthcheck']
      .map(key=>Config[key] ?? null);
    const fingerprint=createHash('sha256').update(JSON.stringify([RootFS.Layers,settings])).digest('hex');
    return [images[i],fingerprint];
  }));
}
