'use strict';
// Original BIOS demo. Poll the COM1 status register, read a byte, send
// the two letters OK and loop. No OS, network access or external assets.
function sampleDisk() {
  const b = new Uint8Array(1024*1024);
  b.set([0xba,0xfd,0x03, 0xec,0xa8,1,0x74,0xfb, 0xba,0xf8,3,0xec,
         0xb0,79,0xee,0xb0,75,0xee,0xeb,0xec]);
  b.set([85,170],510);
  return b;
}

// Minimal El Torito boot catalog and no-emulation boot image.
function sampleISO() {
  const b = new Uint8Array(2048*32);
  const view = new DataView(b.buffer);
  const ascii = new TextEncoder();
  for (const [i,type] of [[16,1],[17,0],[18,255]]) {
    b[i*2048]=type;
    b.set(ascii.encode('CD001'),i*2048+1);
    b[i*2048+6]=1;
  }
  b.set(ascii.encode('EL TORITO SPECIFICATION'),17*2048+7);
  view.setUint32(17*2048+71,19,true);
  const c=19*2048;
  b[c]=1;
  view.setUint16(c+28,0x55aa,true);
  b.set([85,170,136,0],c+30);
  view.setUint16(c+38,4,true);
  view.setUint32(c+40,20,true);
  b.set(sampleDisk().subarray(0,512),20*2048);
  return b;
}
