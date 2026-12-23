// Minimal QR Code encoder (byte mode, EC level M, versions 1-10, mask 0).
// Self-contained so invite links can be rendered offline without external services.

export type QrMatrix = { size: number; version: number; modules: boolean[][] };

const ECC_PER_BLOCK_M = [10, 16, 26, 18, 24, 16, 18, 22, 22, 26];
const NUM_BLOCKS_M = [1, 1, 1, 2, 2, 4, 4, 4, 5, 5];
const ALIGN_POS: number[][] = [
  [], [], [6, 18], [6, 22], [6, 26], [6, 30], [6, 34],
  [6, 22, 38], [6, 24, 42], [6, 26, 46], [6, 28, 50],
];

function rawDataModules(ver: number): number {
  let result = (16 * ver + 128) * ver + 64;
  if (ver >= 2) {
    const numAlign = Math.floor(ver / 7) + 2;
    result -= (25 * numAlign - 10) * numAlign - 55;
    if (ver >= 7) result -= 36;
  }
  return result;
}

function gfMul(x: number, y: number): number {
  let z = 0;
  for (let i = 7; i >= 0; i--) {
    z = (z << 1) ^ ((z >>> 7) * 0x11d);
    z ^= ((y >>> i) & 1) * x;
  }
  return z;
}

function rsDivisor(degree: number): number[] {
  const result: number[] = [];
  for (let i = 0; i < degree - 1; i++) result.push(0);
  result.push(1);
  let root = 1;
  for (let j = 0; j < degree; j++) {
    for (let k = 0; k < result.length; k++) {
      result[k] = gfMul(result[k], root);
      if (k + 1 < result.length) result[k] ^= result[k + 1];
    }
    root = gfMul(root, 0x02);
  }
  return result;
}

function rsRemainder(data: number[], divisor: number[]): number[] {
  const result = divisor.map(() => 0);
  for (const b of data) {
    const factor = b ^ (result.shift() as number);
    result.push(0);
    for (let i = 0; i < divisor.length; i++) result[i] ^= gfMul(divisor[i], factor);
  }
  return result;
}

export function makeQr(text: string): QrMatrix {
  const bytes = Array.from(new TextEncoder().encode(text));
  let ver = 0;
  for (let v = 1; v <= 10; v++) {
    const totalCw = Math.floor(rawDataModules(v) / 8);
    const dataCw = totalCw - ECC_PER_BLOCK_M[v - 1] * NUM_BLOCKS_M[v - 1];
    const countBits = v <= 9 ? 8 : 16;
    if (bytes.length < (1 << countBits) && 4 + countBits + bytes.length * 8 <= dataCw * 8) {
      ver = v;
      break;
    }
  }
  if (!ver) throw new Error("text too long for QR encoder");

  const totalCw = Math.floor(rawDataModules(ver) / 8);
  const eccLen = ECC_PER_BLOCK_M[ver - 1];
  const numBlocks = NUM_BLOCKS_M[ver - 1];
  const dataCw = totalCw - eccLen * numBlocks;
  const countBits = ver <= 9 ? 8 : 16;

  const bits: number[] = [];
  const pushBits = (val: number, len: number) => {
    for (let i = len - 1; i >= 0; i--) bits.push((val >>> i) & 1);
  };
  pushBits(4, 4);
  pushBits(bytes.length, countBits);
  for (const b of bytes) pushBits(b, 8);
  const capBits = dataCw * 8;
  for (let t = 0; t < 4 && bits.length < capBits; t++) bits.push(0);
  while (bits.length % 8 !== 0) bits.push(0);
  const data: number[] = [];
  for (let p = 0; p < bits.length; p += 8) {
    let b = 0;
    for (let q = 0; q < 8; q++) b = (b << 1) | bits[p + q];
    data.push(b);
  }
  const pad = [0xec, 0x11];
  for (let pi = 0; data.length < dataCw; pi++) data.push(pad[pi & 1]);

  const shortLen = Math.floor(totalCw / numBlocks);
  const numShort = numBlocks - (totalCw % numBlocks);
  const divisor = rsDivisor(eccLen);
  const blocks: number[][] = [];
  let off = 0;
  for (let bi = 0; bi < numBlocks; bi++) {
    const datLen = shortLen - eccLen + (bi < numShort ? 0 : 1);
    const dat = data.slice(off, off + datLen);
    off += datLen;
    blocks.push(dat.concat(rsRemainder(dat, divisor)));
  }
  const codewords: number[] = [];
  const maxDatLen = shortLen - eccLen + (numShort < numBlocks ? 1 : 0);
  for (let i = 0; i < maxDatLen; i++) {
    for (let j = 0; j < numBlocks; j++) {
      if (i < blocks[j].length - eccLen) codewords.push(blocks[j][i]);
    }
  }
  for (let i2 = 0; i2 < eccLen; i2++) {
    for (let j2 = 0; j2 < numBlocks; j2++) {
      codewords.push(blocks[j2][blocks[j2].length - eccLen + i2]);
    }
  }

  const size = ver * 4 + 17;
  const modules: boolean[][] = [];
  const isFunc: boolean[][] = [];
  for (let r = 0; r < size; r++) {
    modules.push(new Array<boolean>(size).fill(false));
    isFunc.push(new Array<boolean>(size).fill(false));
  }
  const setFunc = (x: number, y: number, dark: boolean) => {
    if (x < 0 || x >= size || y < 0 || y >= size) return;
    modules[y][x] = !!dark;
    isFunc[y][x] = true;
  };
  for (let ti = 0; ti < size; ti++) {
    setFunc(6, ti, ti % 2 === 0);
    setFunc(ti, 6, ti % 2 === 0);
  }
  const finder = (cx: number, cy: number) => {
    for (let dy = -4; dy <= 4; dy++) {
      for (let dx = -4; dx <= 4; dx++) {
        const dist = Math.max(Math.abs(dx), Math.abs(dy));
        setFunc(cx + dx, cy + dy, dist !== 2 && dist !== 4);
      }
    }
  };
  finder(3, 3);
  finder(size - 4, 3);
  finder(3, size - 4);
  const pos = ALIGN_POS[ver] || [];
  for (let ai = 0; ai < pos.length; ai++) {
    for (let aj = 0; aj < pos.length; aj++) {
      const corner =
        (ai === 0 && aj === 0) ||
        (ai === 0 && aj === pos.length - 1) ||
        (ai === pos.length - 1 && aj === 0);
      if (corner) continue;
      const acx = pos[ai];
      const acy = pos[aj];
      for (let ady = -2; ady <= 2; ady++) {
        for (let adx = -2; adx <= 2; adx++) {
          setFunc(acx + adx, acy + ady, Math.max(Math.abs(adx), Math.abs(ady)) !== 1);
        }
      }
    }
  }

  const mask = 0;
  const formatData = (0 << 3) | mask; // EC level M = 00
  let rem = formatData;
  for (let fi = 0; fi < 10; fi++) rem = (rem << 1) ^ ((rem >>> 9) * 0x537);
  const formatBits = ((formatData << 10) | rem) ^ 0x5412;
  const fbit = (i: number) => ((formatBits >>> i) & 1) !== 0;
  for (let k = 0; k <= 5; k++) setFunc(8, k, fbit(k));
  setFunc(8, 7, fbit(6));
  setFunc(8, 8, fbit(7));
  setFunc(7, 8, fbit(8));
  for (let k2 = 9; k2 < 15; k2++) setFunc(14 - k2, 8, fbit(k2));
  for (let k3 = 0; k3 < 8; k3++) setFunc(size - 1 - k3, 8, fbit(k3));
  for (let k4 = 8; k4 < 15; k4++) setFunc(8, size - 15 + k4, fbit(k4));
  setFunc(8, size - 8, true);
  if (ver >= 7) {
    let vrem = ver;
    for (let vi = 0; vi < 12; vi++) vrem = (vrem << 1) ^ ((vrem >>> 11) * 0x1f25);
    const vbits = (ver << 12) | vrem;
    for (let vb = 0; vb < 18; vb++) {
      const dark = ((vbits >>> vb) & 1) !== 0;
      const a = size - 11 + (vb % 3);
      const bb = Math.floor(vb / 3);
      setFunc(a, bb, dark);
      setFunc(bb, a, dark);
    }
  }

  let bitIdx = 0;
  const totalBits = codewords.length * 8;
  for (let right = size - 1; right >= 1; right -= 2) {
    if (right === 6) right = 5;
    for (let vert = 0; vert < size; vert++) {
      for (let jj = 0; jj < 2; jj++) {
        const x = right - jj;
        const upward = ((right + 1) & 2) === 0;
        const y = upward ? size - 1 - vert : vert;
        if (!isFunc[y][x]) {
          let bit = 0;
          if (bitIdx < totalBits) bit = (codewords[bitIdx >>> 3] >>> (7 - (bitIdx & 7))) & 1;
          bitIdx++;
          if ((x + y) % 2 === 0) bit ^= 1;
          modules[y][x] = bit === 1;
        }
      }
    }
  }
  return { size, version: ver, modules };
}

export function qrSvg(text: string, border = 4): { viewBox: string; path: string; size: number } {
  const m = makeQr(text);
  const dim = m.size + border * 2;
  let d = "";
  for (let y = 0; y < m.size; y++) {
    const row = m.modules[y];
    for (let x = 0; x < m.size; x++) {
      if (row[x]) d += "M" + (x + border) + " " + (y + border) + "h1v1h-1z";
    }
  }
  return { viewBox: "0 0 " + dim + " " + dim, path: d, size: dim };
}