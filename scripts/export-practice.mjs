// Export only runtime images, a disposable guest and an explicit list of
// public files. Never copy the working directory or interpolate .env values.
import {execFileSync} from 'node:child_process';
import {createHash} from 'node:crypto';
import {copyFileSync, mkdirSync, mkdtempSync, writeFileSync} from 'node:fs';
import {dirname,join} from 'node:path';
import {fileURLToPath} from 'node:url';
import {checksums,files,images,runtime} from './practice-kit.mjs';

const root = fileURLToPath(new URL('../',import.meta.url));
const fingerprints=runtime((...args)=>execFileSync('docker',args,{encoding:'utf8'}));
const dist = join(root,'dist');
mkdirSync(dist,{recursive:true});
const out = mkdtempSync(join(dist,'practice-'));
console.log('Writing',out);
for (const name of files) {
  mkdirSync(dirname(join(out,name)),{recursive:true});
  copyFileSync(join(root,name),join(out,name));
}
writeFileSync(join(out,'runtime.json'),JSON.stringify(fingerprints,null,2)+'\n');
const iso = execFileSync('docker',['run','--rm','--pull','never','--network','none',
  '--read-only','--cap-drop','ALL','ctfa-network-fixture:test'],{maxBuffer:48*1024*1024});
if (iso.toString('ascii',32769,32774)!=='CD001') throw Error('Rebuild the practice fixture.');
writeFileSync(join(out,'practice.iso'),iso);
execFileSync('docker',['image','save','-o',join(out,'images.tar'),...images],{stdio:'inherit'});
const sums=await checksums(out);
writeFileSync(join(out,'SHA256SUMS'),sums);
console.log('Keep this SHA-256 of SHA256SUMS separately:',createHash('sha256').update(sums).digest('hex'));
console.log('Export complete. Start with docs/offline.md inside the new folder.');
