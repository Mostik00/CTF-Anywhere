// Export only runtime images, a disposable guest and an explicit list of
// public files. Never copy the working directory or interpolate .env values.
import {execFileSync} from 'node:child_process';
import {createHash} from 'node:crypto';
import {copyFileSync, createReadStream, mkdirSync, mkdtempSync, writeFileSync} from 'node:fs';
import {join} from 'node:path';
import {fileURLToPath} from 'node:url';

const root = fileURLToPath(new URL('../',import.meta.url));
const images = ['ctf-anywhere-network-portal:local','ctf-anywhere-network-vm:local','ctf-anywhere-network:local'];
const files = [
  'compose.practice.yaml','compose.yaml','compose.labs.yaml','compose.network.yaml',
  'docs/network.md','docs/venue-test.md','docs/labs.md','docs/hosting.md','docs/offline.md'
];
execFileSync('docker',['image','inspect','--format','{{.Id}}',...images,'ctfa-network-fixture:test']);
const dist = join(root,'dist');
mkdirSync(dist,{recursive:true});
const out = mkdtempSync(join(dist,'practice-'));
console.log('Writing',out);
mkdirSync(join(out,'docs'));
for (const name of files) copyFileSync(join(root,name),join(out,name));
const iso = execFileSync('docker',['run','--rm','--pull','never','--network','none',
  '--read-only','--cap-drop','ALL','ctfa-network-fixture:test'],{maxBuffer:48*1024*1024});
if (iso.toString('ascii',32769,32774)!=='CD001') throw Error('Rebuild the practice fixture.');
writeFileSync(join(out,'practice.iso'),iso);
execFileSync('docker',['image','save','-o',join(out,'images.tar'),...images],{stdio:'inherit'});
const sums = [];
for (const name of [...files,'practice.iso','images.tar']) {
  const hash = createHash('sha256');
  for await (const chunk of createReadStream(join(out,name))) hash.update(chunk);
  sums.push(hash.digest('hex')+'  '+name);
}
writeFileSync(join(out,'SHA256SUMS'),sums.join('\n')+'\n');
console.log('Export complete. Start with docs/offline.md inside the new folder.');
