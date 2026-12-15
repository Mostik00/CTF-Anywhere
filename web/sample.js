'use strict';
// Original BIOS demo. Accept keyboard or COM1 input and reply on both.
function sampleDisk() {
  const b = new Uint8Array(1024*1024);
  const code = [0xb8,3,0,0xcd,0x10, 0xbb,7,0]; // 80x25 text mode, page 0
  const print = text => {
    for (const ch of text) code.push(0xb8,ch.charCodeAt(0),0x0e,0xcd,0x10);
  };
  print('CTF Anywhere  /  First contact\r\n\r\nPress Enter to receive a reply.\r\n');
  const poll = code.length;
  code.push(0xb4,1,0xcd,0x16,0x74,6, // No key? Check the serial port.
            0x30,0xe4,0xcd,0x16,0xeb,12, // Read key and jump to reply.
            0xba,0xfd,3,0xec,0xa8,1,0x74,(poll-code.length-20)&255,
            0xba,0xf8,3,0xec);
  code.push(0xba,0xf8,3,0xb0,79,0xee,0xb0,75,0xee);
  print('OK\r\n');
  code.push(0xeb,(poll-code.length-2)&255);
  b.set(code);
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
