// Minimal pipe: encode UTF-8 string to QR module matrix.
// Exposes QRCode.make(text) -> { size, version, modules: boolean[][] }.
(function (root) {
  var ECC_PER_BLOCK_M = [10, 16, 26, 18, 24, 16, 18, 22, 22, 26];
  var NUM_BLOCKS_M = [1, 1, 1, 2, 2, 4, 4, 4, 5, 5];
  var ALIGN_POS = [
    [], [], [6, 18], [6, 22], [6, 26], [6, 30], [6, 34],
    [6, 22, 38], [6, 24, 42], [6, 26, 46], [6, 28, 50]
  ];

  function rawDataModules(ver) {
    var result = (16 * ver + 128) * ver + 64;
    if (ver >= 2) {
      var numAlign = Math.floor(ver / 7) + 2;
      result -= (25 * numAlign - 10) * numAlign - 55;
      if (ver >= 7) result -= 36;
    }
    return result;
  }

  function gfMul(x, y) {
    var z = 0;
    for (var i = 7; i >= 0; i--) {
      z = (z << 1) ^ ((z >>> 7) * 0x11d);
      z ^= ((y >>> i) & 1) * x;
    }
    return z;
  }

  function rsDivisor(degree) {
    var result = [];
    for (var i = 0; i < degree - 1; i++) result.push(0);
    result.push(1);
    var root = 1;
    for (var j = 0; j < degree; j++) {
      for (var k = 0; k < result.length; k++) {
        result[k] = gfMul(result[k], root);
        if (k + 1 < result.length) result[k] ^= result[k + 1];
      }
      root = gfMul(root, 0x02);
    }
    return result;
  }

  function rsRemainder(data, divisor) {
    var result = divisor.map(function () { return 0; });
    data.forEach(function (b) {
      var factor = b ^ result.shift();
      result.push(0);
      for (var i = 0; i < divisor.length; i++) result[i] ^= gfMul(divisor[i], factor);
    });
    return result;
  }

  function utf8Bytes(str) {
    if (typeof TextEncoder !== "undefined") return Array.from(new TextEncoder().encode(str));
    var out = [];
    var s = unescape(encodeURIComponent(str));
    for (var i = 0; i < s.length; i++) out.push(s.charCodeAt(i));
    return out;
  }

  function make(text) {
    var bytes = utf8Bytes(String(text));
    var ver = 0;
    for (var v = 1; v <= 10; v++) {
      var totalCw = Math.floor(rawDataModules(v) / 8);
      var dataCw = totalCw - ECC_PER_BLOCK_M[v - 1] * NUM_BLOCKS_M[v - 1];
      var countBits = v <= 9 ? 8 : 16;
      if (bytes.length < (1 << countBits) && 4 + countBits + bytes.length * 8 <= dataCw * 8) {
        ver = v;
        break;
      }
    }
    if (!ver) throw new Error("text too long for QR encoder");

    var totalCw = Math.floor(rawDataModules(ver) / 8);
    var eccLen = ECC_PER_BLOCK_M[ver - 1];
    var numBlocks = NUM_BLOCKS_M[ver - 1];
    var dataCw = totalCw - eccLen * numBlocks;
    var countBits = ver <= 9 ? 8 : 16;

    // Build bit stream (mode 0100 + count + data + terminator + padding).
    var bits = [];
    function pushBits(val, len) {
      for (var i = len - 1; i >= 0; i--) bits.push((val >>> i) & 1);
    }
    pushBits(4, 4);
    pushBits(bytes.length, countBits);
    bytes.forEach(function (b) { pushBits(b, 8); });
    var capBits = dataCw * 8;
    for (var t = 0; t < 4 && bits.length < capBits; t++) bits.push(0);
    while (bits.length % 8 !== 0) bits.push(0);
    var data = [];
    for (var p = 0; p < bits.length; p += 8) {
      var b = 0;
      for (var q = 0; q < 8; q++) b = (b << 1) | bits[p + q];
      data.push(b);
    }
    var pad = [0xec, 0x11];
    for (var pi = 0; data.length < dataCw; pi++) data.push(pad[pi & 1]);

    // Split into blocks and compute ECC.
    var shortLen = Math.floor(totalCw / numBlocks);
    var numShort = numBlocks - (totalCw % numBlocks);
    var divisor = rsDivisor(eccLen);
    var blocks = [];
    var off = 0;
    for (var bi = 0; bi < numBlocks; bi++) {
      var datLen = shortLen - eccLen + (bi < numShort ? 0 : 1);
      var dat = data.slice(off, off + datLen);
      off += datLen;
      blocks.push(dat.concat(rsRemainder(dat, divisor)));
    }
    var codewords = [];
    var maxDatLen = shortLen - eccLen + (numShort < numBlocks ? 1 : 0);
    for (var i = 0; i < maxDatLen; i++) {
      for (var j = 0; j < numBlocks; j++) {
        if (i < blocks[j].length - eccLen) codewords.push(blocks[j][i]);
      }
    }
    for (var i2 = 0; i2 < eccLen; i2++) {
      for (var j2 = 0; j2 < numBlocks; j2++) {
        codewords.push(blocks[j2][blocks[j2].length - eccLen + i2]);
      }
    }

    var size = ver * 4 + 17;
    var modules = [];
    var isFunc = [];
    for (var r = 0; r < size; r++) {
      modules.push(new Array(size).fill(false));
      isFunc.push(new Array(size).fill(false));
    }
    function setFunc(x, y, dark) {
      if (x < 0 || x >= size || y < 0 || y >= size) return;
      modules[y][x] = !!dark;
      isFunc[y][x] = true;
    }
    function finder(cx, cy) {
      for (var dy = -4; dy <= 4; dy++) {
        for (var dx = -4; dx <= 4; dx++) {
          var dist = Math.max(Math.abs(dx), Math.abs(dy));
          setFunc(cx + dx, cy + dy, dist !== 2 && dist !== 4);
        }
      }
    }
    for (var ti = 0; ti < size; ti++) {
      setFunc(6, ti, ti % 2 === 0);
      setFunc(ti, 6, ti % 2 === 0);
    }
    finder(3, 3);
    finder(size - 4, 3);
    finder(3, size - 4);

    var pos = ALIGN_POS[ver];
    for (var ai = 0; ai < pos.length; ai++) {
      for (var aj = 0; aj < pos.length; aj++) {
        var corner = (ai === 0 && aj === 0) || (ai === 0 && aj === pos.length - 1) || (ai === pos.length - 1 && aj === 0);
        if (corner) continue;
        var acx = pos[ai], acy = pos[aj];
        for (var ady = -2; ady <= 2; ady++) {
          for (var adx = -2; adx <= 2; adx++) {
            setFunc(acx + adx, acy + ady, Math.max(Math.abs(adx), Math.abs(ady)) !== 1);
          }
        }
      }
    }
    // Reserve format areas; actual bits drawn after mask is fixed (mask 0).
    var mask = 0;
    var formatData = (0 << 3) | mask; // EC level M = 00
    var rem = formatData;
    for (var fi = 0; fi < 10; fi++) rem = (rem << 1) ^ ((rem >>> 9) * 0x537);
    var formatBits = ((formatData << 10) | rem) ^ 0x5412;
    function fbit(i) { return ((formatBits >>> i) & 1) !== 0; }
    for (var k = 0; k <= 5; k++) setFunc(8, k, fbit(k));
    setFunc(8, 7, fbit(6));
    setFunc(8, 8, fbit(7));
    setFunc(7, 8, fbit(8));
    for (var k2 = 9; k2 < 15; k2++) setFunc(14 - k2, 8, fbit(k2));
    for (var k3 = 0; k3 < 8; k3++) setFunc(size - 1 - k3, 8, fbit(k3));
    for (var k4 = 8; k4 < 15; k4++) setFunc(8, size - 15 + k4, fbit(k4));
    setFunc(8, size - 8, true);
    if (ver >= 7) {
      var vrem = ver;
      for (var vi = 0; vi < 12; vi++) vrem = (vrem << 1) ^ ((vrem >>> 11) * 0x1f25);
      var vbits = (ver << 12) | vrem;
      for (var vb = 0; vb < 18; vb++) {
        var dark = ((vbits >>> vb) & 1) !== 0;
        var a = size - 11 + (vb % 3);
        var bb = Math.floor(vb / 3);
        setFunc(a, bb, dark);
        setFunc(bb, a, dark);
      }
    }

    // Place data bits with mask 0: (x + y) % 2 === 0.
    var bitIdx = 0;
    var totalBits = codewords.length * 8;
    for (var right = size - 1; right >= 1; right -= 2) {
      if (right === 6) right = 5;
      for (var vert = 0; vert < size; vert++) {
        for (var jj = 0; jj < 2; jj++) {
          var x = right - jj;
          var upward = ((right + 1) & 2) === 0;
          var y = upward ? size - 1 - vert : vert;
          if (!isFunc[y][x]) {
            var bit = 0;
            if (bitIdx < totalBits) bit = (codewords[bitIdx >>> 3] >>> (7 - (bitIdx & 7))) & 1;
            bitIdx++;
            if ((x + y) % 2 === 0) bit ^= 1;
            modules[y][x] = bit === 1;
          }
        }
      }
    }
    return { size: size, version: ver, modules: modules };
  }

  var api = { make: make };
  if (typeof module !== "undefined" && module.exports) module.exports = api;
  else root.XingyuQR = api;
})(typeof window !== "undefined" ? window : this);