/* Web Worker: streams, decompresses, indexes, and queries delegated-rir-extended.txt(.gz) */

const RIR_NAMES = ['apnic', 'arin', 'lacnic', 'afrinic', 'ripencc'];
const TYPE_NAMES = ['ipv4', 'ipv6', 'asn'];
const STATUS_NAMES = ['allocated', 'assigned', 'available', 'reserved'];

const RIR_MAP = {
  apnic: 0,
  arin: 1,
  lacnic: 2,
  afrinic: 3,
  ripencc: 4,
};

const TYPE_MAP = {
  ipv4: 0,
  ipv6: 1,
  asn: 2,
};

const STATUS_MAP = {
  allocated: 0,
  assigned: 1,
  available: 2,
  reserved: 3,
};

const decoder = new TextDecoder('ascii');
const utf8Decoder = new TextDecoder('utf-8');
const encoder = new TextEncoder();

let state = null;
let asnNames = new Map();
let lastDelegatedRaw = null;
let lastSourceLabel = '';

self.addEventListener('message', async (event) => {
  const msg = event.data;
  try {
    if (msg.type === 'load-url') {
      await loadFromUrl(msg.url);
    } else if (msg.type === 'load-file') {
      await loadFromFile(msg.file);
    } else if (msg.type === 'query') {
      handleQuery(msg);
    } else if (msg.type === 'export') {
      handleExport(msg);
    }
  } catch (err) {
    self.postMessage({
      type: 'error',
      message: err instanceof Error ? err.message : String(err),
    });
  }
});

function postProgress(phase, loaded, total) {
  self.postMessage({ type: 'progress', phase, loaded, total });
}

async function readStreamToBuffer(stream, isGzip, totalBytes, phase, reportProgress = true) {
  let bytesRead = 0;
  let lastReport = 0;

  const progressStream = new TransformStream({
    transform(chunk, controller) {
      bytesRead += chunk.byteLength;
      if (reportProgress) {
        const now = performance.now();
        if (now - lastReport >= 60) {
          lastReport = now;
          postProgress(phase, bytesRead, totalBytes);
        }
      }
      controller.enqueue(chunk);
    },
  });

  let inputStream = stream.pipeThrough(progressStream);
  if (isGzip) {
    if (typeof DecompressionStream !== 'function') {
      throw new Error('This browser lacks DecompressionStream("gzip"); load an uncompressed .txt file or use a modern browser.');
    }
    inputStream = inputStream.pipeThrough(new DecompressionStream('gzip'));
  }

  if (reportProgress) postProgress(phase, 0, totalBytes);

  const reader = inputStream.getReader();
  let capacity = isGzip ? 52 * 1024 * 1024 : Math.max(totalBytes || 1024 * 1024, 1024 * 1024);
  let buffer = new Uint8Array(capacity);
  let length = 0;

  while (true) {
    const { done, value } = await reader.read();
    if (done) break;
    if (length + value.byteLength > capacity) {
      while (length + value.byteLength > capacity) {
        capacity = Math.ceil(capacity * 1.5);
      }
      const next = new Uint8Array(capacity);
      next.set(buffer.subarray(0, length));
      buffer = next;
    }
    buffer.set(value, length);
    length += value.byteLength;
  }

  if (reportProgress) postProgress(phase, bytesRead, totalBytes || bytesRead);
  return buffer.subarray(0, length);
}

function parseAsnNames(rawBytes) {
  const next = new Map();
  const text = utf8Decoder.decode(rawBytes);
  const lines = text.split('\n');
  for (let i = 0; i < lines.length; i++) {
    const line = lines[i].trim();
    if (!line || line[0] === '#') continue;
    const parts = line.split('|');
    if (parts.length < 3) continue;
    const asn = Number(parts[0]);
    const name = parts[2];
    if (!Number.isSafeInteger(asn) || asn < 0 || !name) continue;
    const handle = parts[1] || '';
    const searchLower = handle ? `${handle.toLowerCase()} ${name.toLowerCase()}` : name.toLowerCase();
    next.set(asn, { handle, name, searchLower });
  }
  asnNames = next;
}

async function loadAsnNamesFromUrl(url) {
  const response = await fetch(url);
  if (!response.ok || !response.body) return;
  const contentLength = Number(response.headers.get('content-length')) || 0;
  const isGzip = url.toLowerCase().endsWith('.gz');
  const rawBytes = await readStreamToBuffer(response.body, isGzip, contentLength, 'asn-names', false);
  parseAsnNames(rawBytes);
}

async function loadFromUrl(url) {
  const asnUrl = url.includes('/') ? `${url.slice(0, url.lastIndexOf('/') + 1)}asn-names.txt.gz` : './asn-names.txt.gz';
  const [asnResult, delegatedResult] = await Promise.allSettled([
    loadAsnNamesFromUrl(asnUrl),
    (async () => {
      const response = await fetch(url);
      if (!response.ok) {
        throw new Error(`Failed to fetch ${url} (HTTP ${response.status})`);
      }
      if (!response.body) {
        throw new Error('Streaming response body is unavailable in this browser.');
      }
      const contentLength = Number(response.headers.get('content-length')) || 0;
      const isGzip = url.toLowerCase().endsWith('.gz');
      return readStreamToBuffer(response.body, isGzip, contentLength, 'downloading', true);
    })(),
  ]);

  if (asnResult.status === 'rejected') {
    asnNames = new Map();
  }
  if (delegatedResult.status === 'rejected') {
    throw delegatedResult.reason;
  }

  lastDelegatedRaw = delegatedResult.value;
  lastSourceLabel = url;
  buildAndPublishIndex(lastDelegatedRaw, url);
}

async function loadFromFile(file) {
  const headerSlice = new Uint8Array(await file.slice(0, 2).arrayBuffer());
  const isGzip = headerSlice.length >= 2 && headerSlice[0] === 0x1f && headerSlice[1] === 0x8b;
  const rawBytes = await readStreamToBuffer(file.stream(), isGzip, file.size, 'reading', true);

  const preview = utf8Decoder.decode(rawBytes.subarray(0, Math.min(256, rawBytes.byteLength)));
  if (preview.startsWith('# asn|handle|name|cc') || file.name.toLowerCase().startsWith('asn-names')) {
    parseAsnNames(rawBytes);
    if (lastDelegatedRaw) {
      buildAndPublishIndex(lastDelegatedRaw, lastSourceLabel);
    }
    return;
  }

  lastDelegatedRaw = rawBytes;
  lastSourceLabel = file.name;
  buildAndPublishIndex(rawBytes, file.name);
}

function asciiEq(bytes, start, end, str) {
  if (end - start !== str.length) return false;
  for (let i = 0; i < str.length; i++) {
    if (bytes[start + i] !== str.charCodeAt(i)) return false;
  }
  return true;
}

function parseUintAscii(bytes, start, end) {
  if (start >= end) return -1;
  let val = 0;
  for (let i = start; i < end; i++) {
    const c = bytes[i] - 48;
    if (c < 0 || c > 9) return -1;
    val = val * 10 + c;
  }
  return val;
}

function parseIpv4Bytes(bytes, start, end) {
  let acc = 0;
  let octet = 0;
  let digits = 0;
  let dots = 0;
  for (let i = start; i < end; i++) {
    const b = bytes[i];
    if (b === 46) {
      if (digits === 0 || octet > 255 || dots >= 3) return -1;
      acc = (acc * 256) + octet;
      octet = 0;
      digits = 0;
      dots++;
    } else {
      const d = b - 48;
      if (d < 0 || d > 9) return -1;
      octet = octet * 10 + d;
      digits++;
      if (digits > 3) return -1;
    }
  }
  if (dots !== 3 || digits === 0 || octet > 255) return -1;
  return ((acc * 256) + octet) >>> 0;
}

function parseIpv6RangeStr(str) {
  const slashIdx = str.indexOf('/');
  let ipPart = str;
  let plen = 128;
  if (slashIdx !== -1) {
    ipPart = str.slice(0, slashIdx);
    const plenStr = str.slice(slashIdx + 1);
    if (!/^\d{1,3}$/.test(plenStr)) return null;
    plen = Number(plenStr);
    if (plen < 0 || plen > 128) return null;
  }

  const dbl = ipPart.indexOf('::');
  if (dbl !== -1 && ipPart.indexOf('::', dbl + 2) !== -1) return null;

  const groups = new Uint16Array(8);
  if (dbl === -1) {
    const parts = ipPart.split(':');
    if (parts.length !== 8) return null;
    for (let i = 0; i < 8; i++) {
      if (!/^[0-9a-fA-F]{1,4}$/.test(parts[i])) return null;
      groups[i] = parseInt(parts[i], 16);
    }
  } else {
    const leftStr = ipPart.slice(0, dbl);
    const rightStr = ipPart.slice(dbl + 2);
    const left = leftStr ? leftStr.split(':') : [];
    const right = rightStr ? rightStr.split(':') : [];
    if (left.length + right.length > 7) return null;
    for (let i = 0; i < left.length; i++) {
      if (!/^[0-9a-fA-F]{1,4}$/.test(left[i])) return null;
      groups[i] = parseInt(left[i], 16);
    }
    const offset = 8 - right.length;
    for (let i = 0; i < right.length; i++) {
      if (!/^[0-9a-fA-F]{1,4}$/.test(right[i])) return null;
      groups[offset + i] = parseInt(right[i], 16);
    }
  }

  const hi =
    (BigInt(groups[0]) << 48n) |
    (BigInt(groups[1]) << 32n) |
    (BigInt(groups[2]) << 16n) |
    BigInt(groups[3]);
  const lo =
    (BigInt(groups[4]) << 48n) |
    (BigInt(groups[5]) << 32n) |
    (BigInt(groups[6]) << 16n) |
    BigInt(groups[7]);

  const full = (hi << 64n) | lo;
  const hostBits = BigInt(128 - plen);
  const mask = hostBits === 128n ? 0n : (~((1n << hostBits) - 1n)) & ((1n << 128n) - 1n);
  const start = full & mask;
  const end = start | ((1n << hostBits) - 1n);
  const mask64 = 0xffffffffffffffffn;
  return {
    sHi: start >> 64n,
    sLo: start & mask64,
    eHi: end >> 64n,
    eLo: end & mask64,
  };
}

function parseOctets(aStr, bStr, cStr, dStr) {
  const a = Number(aStr);
  const b = Number(bStr);
  const c = Number(cStr);
  const d = Number(dStr);
  if (a > 255 || b > 255 || c > 255 || d > 255) return null;
  return (((a * 256 + b) * 256 + c) * 256 + d) >>> 0;
}

function parseIpv4Query(str) {
  const mCount = /^(\d{1,3})\.(\d{1,3})\.(\d{1,3})\.(\d{1,3})\s*\(\+(\d+)\)$/.exec(str);
  if (mCount) {
    const ip = parseOctets(mCount[1], mCount[2], mCount[3], mCount[4]);
    const count = Number(mCount[5]);
    if (ip === null || !Number.isSafeInteger(count) || count < 1) return null;
    return { start: ip, end: Math.min(0xffffffff, ip + count - 1) >>> 0 };
  }

  const m = /^(\d{1,3})\.(\d{1,3})\.(\d{1,3})\.(\d{1,3})(?:\/(\d{1,2}))?$/.exec(str);
  if (!m) return null;
  const ip = parseOctets(m[1], m[2], m[3], m[4]);
  if (ip === null) return null;
  if (m[5] === undefined) {
    return { start: ip, end: ip };
  }
  const plen = Number(m[5]);
  if (plen < 0 || plen > 32) return null;
  const mask = plen === 0 ? 0 : (0xffffffff << (32 - plen)) >>> 0;
  const start = (ip & mask) >>> 0;
  const count = plen === 0 ? 0x100000000 : 2 ** (32 - plen);
  const end = Math.min(0xffffffff, start + count - 1) >>> 0;
  return { start, end };
}

function buildRangeIndex32(rawStarts, rawEnds, rawRows, count) {
  const order = new Int32Array(count);
  for (let i = 0; i < count; i++) order[i] = i;
  order.sort((a, b) => {
    const sa = rawStarts[a];
    const sb = rawStarts[b];
    if (sa !== sb) return sa < sb ? -1 : 1;
    const ea = rawEnds[a];
    const eb = rawEnds[b];
    return ea < eb ? -1 : ea > eb ? 1 : 0;
  });

  const starts = new Uint32Array(count);
  const ends = new Uint32Array(count);
  const rows = new Uint32Array(count);
  for (let i = 0; i < count; i++) {
    const idx = order[i];
    starts[i] = rawStarts[idx];
    ends[i] = rawEnds[idx];
    rows[i] = rawRows[idx];
  }

  let size = 1;
  while (size < count) size <<= 1;
  const treeMaxEnd = new Uint32Array(size * 2);
  for (let i = 0; i < count; i++) {
    treeMaxEnd[size + i] = ends[i];
  }
  for (let i = size - 1; i >= 1; i--) {
    const left = treeMaxEnd[i * 2];
    const right = treeMaxEnd[i * 2 + 1];
    treeMaxEnd[i] = left >= right ? left : right;
  }

  function query(qStart, qEnd) {
    const hits = [];
    if (count === 0) return hits;
    const stackNode = [1];
    const stackL = [0];
    const stackR = [size - 1];

    while (stackNode.length > 0) {
      const node = stackNode.pop();
      const l = stackL.pop();
      const r = stackR.pop();
      if (l >= count || starts[l] > qEnd || treeMaxEnd[node] < qStart) {
        continue;
      }
      if (l === r) {
        hits.push(rows[l]);
        continue;
      }
      const mid = (l + r) >>> 1;
      stackNode.push(node * 2 + 1, node * 2);
      stackL.push(mid + 1, l);
      stackR.push(r, mid);
    }
    return hits;
  }

  return { query };
}

function cmp128(aHi, aLo, bHi, bLo) {
  if (aHi !== bHi) return aHi < bHi ? -1 : 1;
  if (aLo !== bLo) return aLo < bLo ? -1 : 1;
  return 0;
}

function buildRangeIndex128(rawSHi, rawSLo, rawEHi, rawELo, rawRows, count) {
  const order = new Int32Array(count);
  for (let i = 0; i < count; i++) order[i] = i;
  order.sort((a, b) => {
    const c1 = cmp128(rawSHi[a], rawSLo[a], rawSHi[b], rawSLo[b]);
    if (c1 !== 0) return c1;
    return cmp128(rawEHi[a], rawELo[a], rawEHi[b], rawELo[b]);
  });

  const sHi = new BigUint64Array(count);
  const sLo = new BigUint64Array(count);
  const eHi = new BigUint64Array(count);
  const eLo = new BigUint64Array(count);
  const rows = new Uint32Array(count);
  for (let i = 0; i < count; i++) {
    const idx = order[i];
    sHi[i] = rawSHi[idx];
    sLo[i] = rawSLo[idx];
    eHi[i] = rawEHi[idx];
    eLo[i] = rawELo[idx];
    rows[i] = rawRows[idx];
  }

  let size = 1;
  while (size < count) size <<= 1;
  const maxHi = new BigUint64Array(size * 2);
  const maxLo = new BigUint64Array(size * 2);
  for (let i = 0; i < count; i++) {
    maxHi[size + i] = eHi[i];
    maxLo[size + i] = eLo[i];
  }
  for (let i = size - 1; i >= 1; i--) {
    const li = i * 2;
    const ri = li + 1;
    if (cmp128(maxHi[li], maxLo[li], maxHi[ri], maxLo[ri]) >= 0) {
      maxHi[i] = maxHi[li];
      maxLo[i] = maxLo[li];
    } else {
      maxHi[i] = maxHi[ri];
      maxLo[i] = maxLo[ri];
    }
  }

  function query(qSHi, qSLo, qEHi, qELo) {
    const hits = [];
    if (count === 0) return hits;
    const stackNode = [1];
    const stackL = [0];
    const stackR = [size - 1];

    while (stackNode.length > 0) {
      const node = stackNode.pop();
      const l = stackL.pop();
      const r = stackR.pop();
      if (
        l >= count ||
        cmp128(sHi[l], sLo[l], qEHi, qELo) > 0 ||
        cmp128(maxHi[node], maxLo[node], qSHi, qSLo) < 0
      ) {
        continue;
      }
      if (l === r) {
        hits.push(rows[l]);
        continue;
      }
      const mid = (l + r) >>> 1;
      stackNode.push(node * 2 + 1, node * 2);
      stackL.push(mid + 1, l);
      stackR.push(r, mid);
    }
    return hits;
  }

  return { query };
}

function buildAndPublishIndex(rawBytes, sourceLabel) {
  postProgress('indexing', 0, 1);

  const estimatedRows = Math.max(1024, Math.ceil(rawBytes.byteLength / 48));
  let cap = estimatedRows;
  let lineStart = new Uint32Array(cap);
  let lineEnd = new Uint32Array(cap);
  let rowMeta = new Uint8Array(cap);
  let rowCc = new Uint16Array(cap);
  let rowOpaqueIdx = new Uint32Array(cap);

  const opaqueKeyToIdx = new Map();
  let nextOpaqueIdx = 1;
  const opaqueTally = new Map();
  const asnEntries = [];

  let v4Cap = Math.ceil(cap * 0.4);
  let v4Start = new Uint32Array(v4Cap);
  let v4End = new Uint32Array(v4Cap);
  let v4Row = new Uint32Array(v4Cap);
  let v4Count = 0;

  let v6Cap = Math.ceil(cap * 0.55);
  let v6SHi = new BigUint64Array(v6Cap);
  let v6SLo = new BigUint64Array(v6Cap);
  let v6EHi = new BigUint64Array(v6Cap);
  let v6ELo = new BigUint64Array(v6Cap);
  let v6Row = new Uint32Array(v6Cap);
  let v6Count = 0;

  let asnCap = Math.ceil(cap * 0.2);
  let asnStart = new Uint32Array(asnCap);
  let asnEnd = new Uint32Array(asnCap);
  let asnRow = new Uint32Array(asnCap);
  let asnCount = 0;

  let numRows = 0;
  const counts = { ipv4: 0, ipv6: 0, asn: 0 };
  const ccSet = new Set();

  const len = rawBytes.byteLength;
  let pos = 0;

  while (pos < len) {
    let nl = rawBytes.indexOf(10, pos);
    if (nl === -1) nl = len;
    let end = nl;
    if (end > pos && rawBytes[end - 1] === 13) end--;

    if (end > pos && rawBytes[pos] !== 35) {
      const p1 = rawBytes.indexOf(124, pos);
      const p2 = p1 !== -1 && p1 < end ? rawBytes.indexOf(124, p1 + 1) : -1;
      const p3 = p2 !== -1 && p2 < end ? rawBytes.indexOf(124, p2 + 1) : -1;
      const p4 = p3 !== -1 && p3 < end ? rawBytes.indexOf(124, p3 + 1) : -1;
      const p5 = p4 !== -1 && p4 < end ? rawBytes.indexOf(124, p4 + 1) : -1;
      const p6 = p5 !== -1 && p5 < end ? rawBytes.indexOf(124, p5 + 1) : -1;

      if (p6 !== -1 && p6 < end) {
        const p7 = rawBytes.indexOf(124, p6 + 1);
        const statusEnd = p7 !== -1 && p7 < end ? p7 : end;

        let rirId = 5;
        if (asciiEq(rawBytes, pos, p1, 'apnic')) rirId = 0;
        else if (asciiEq(rawBytes, pos, p1, 'arin')) rirId = 1;
        else if (asciiEq(rawBytes, pos, p1, 'lacnic')) rirId = 2;
        else if (asciiEq(rawBytes, pos, p1, 'afrinic')) rirId = 3;
        else if (asciiEq(rawBytes, pos, p1, 'ripencc')) rirId = 4;

        let ccCode = 0;
        if (p2 - (p1 + 1) === 2) {
          const c0 = rawBytes[p1 + 1];
          const c1 = rawBytes[p1 + 2];
          if (c0 >= 65 && c0 <= 90 && c1 >= 65 && c1 <= 90) {
            ccCode = (c0 << 8) | c1;
            ccSet.add(String.fromCharCode(c0, c1));
          }
        }

        let typeId = -1;
        if (asciiEq(rawBytes, p2 + 1, p3, 'ipv4')) typeId = 0;
        else if (asciiEq(rawBytes, p2 + 1, p3, 'ipv6')) typeId = 1;
        else if (asciiEq(rawBytes, p2 + 1, p3, 'asn')) typeId = 2;

        if (typeId !== -1) {
          let statusId = 4;
          if (asciiEq(rawBytes, p6 + 1, statusEnd, 'allocated')) statusId = 0;
          else if (asciiEq(rawBytes, p6 + 1, statusEnd, 'assigned')) statusId = 1;
          else if (asciiEq(rawBytes, p6 + 1, statusEnd, 'available')) statusId = 2;
          else if (asciiEq(rawBytes, p6 + 1, statusEnd, 'reserved')) statusId = 3;

          if (numRows >= cap) {
            cap = Math.ceil(cap * 1.5);
            lineStart = growU32(lineStart, cap);
            lineEnd = growU32(lineEnd, cap);
            rowMeta = growU8(rowMeta, cap);
            rowCc = growU16(rowCc, cap);
            rowOpaqueIdx = growU32(rowOpaqueIdx, cap);
          }

          const rowIdx = numRows++;
          lineStart[rowIdx] = pos;
          lineEnd[rowIdx] = end;
          rowMeta[rowIdx] = rirId | (typeId << 3) | (statusId << 5);
          rowCc[rowIdx] = ccCode;

          let opaqueIdx = 0;
          if (p7 !== -1 && p7 + 1 < end) {
            const p8 = rawBytes.indexOf(124, p7 + 1);
            const opaqueEnd = p8 !== -1 && p8 < end ? p8 : end;
            if (opaqueEnd > p7 + 1) {
              const opaqueKey = `${rirId}:${decoder.decode(rawBytes.subarray(p7 + 1, opaqueEnd))}`;
              opaqueIdx = opaqueKeyToIdx.get(opaqueKey) || 0;
              if (opaqueIdx === 0) {
                opaqueIdx = nextOpaqueIdx++;
                opaqueKeyToIdx.set(opaqueKey, opaqueIdx);
              }
              rowOpaqueIdx[rowIdx] = opaqueIdx;
            }
          }

          if (typeId === 0) {
            counts.ipv4++;
            const ipStart = parseIpv4Bytes(rawBytes, p3 + 1, p4);
            const countVal = parseUintAscii(rawBytes, p4 + 1, p5);
            if (ipStart >= 0 && countVal > 0) {
              if (v4Count >= v4Cap) {
                v4Cap = Math.ceil(v4Cap * 1.5);
                v4Start = growU32(v4Start, v4Cap);
                v4End = growU32(v4End, v4Cap);
                v4Row = growU32(v4Row, v4Cap);
              }
              v4Start[v4Count] = ipStart;
              v4End[v4Count] = Math.min(0xffffffff, ipStart + countVal - 1) >>> 0;
              v4Row[v4Count] = rowIdx;
              v4Count++;
            }
          } else if (typeId === 1) {
            counts.ipv6++;
            const plen = parseUintAscii(rawBytes, p4 + 1, p5);
            if (plen >= 0 && plen <= 128) {
              const range = parseIpv6RangeStr(`${decoder.decode(rawBytes.subarray(p3 + 1, p4))}/${plen}`);
              if (range) {
                if (v6Count >= v6Cap) {
                  v6Cap = Math.ceil(v6Cap * 1.5);
                  v6SHi = growU64(v6SHi, v6Cap);
                  v6SLo = growU64(v6SLo, v6Cap);
                  v6EHi = growU64(v6EHi, v6Cap);
                  v6ELo = growU64(v6ELo, v6Cap);
                  v6Row = growU32(v6Row, v6Cap);
                }
                v6SHi[v6Count] = range.sHi;
                v6SLo[v6Count] = range.sLo;
                v6EHi[v6Count] = range.eHi;
                v6ELo[v6Count] = range.eLo;
                v6Row[v6Count] = rowIdx;
                v6Count++;
              }
            }
          } else {
            counts.asn++;
            const aStart = parseUintAscii(rawBytes, p3 + 1, p4);
            const aVal = parseUintAscii(rawBytes, p4 + 1, p5);
            if (aStart >= 0 && aVal > 0) {
              if (asnCount >= asnCap) {
                asnCap = Math.ceil(asnCap * 1.5);
                asnStart = growU32(asnStart, asnCap);
                asnEnd = growU32(asnEnd, asnCap);
                asnRow = growU32(asnRow, asnCap);
              }
              const aEnd = Math.min(0xffffffff, aStart + aVal - 1) >>> 0;
              asnStart[asnCount] = aStart >>> 0;
              asnEnd[asnCount] = aEnd;
              asnRow[asnCount] = rowIdx;
              asnCount++;
              asnEntries.push({ rowIdx, start: aStart >>> 0, end: aEnd, opaqueIdx });

              if (opaqueIdx !== 0 && asnNames.size > 0) {
                const limit = Math.min(aEnd, (aStart >>> 0) + 63);
                let nameMap = opaqueTally.get(opaqueIdx);
                for (let a = aStart >>> 0; a <= limit; a++) {
                  const info = asnNames.get(a);
                  if (!info) continue;
                  if (!nameMap) {
                    nameMap = new Map();
                    opaqueTally.set(opaqueIdx, nameMap);
                  }
                  const keyLabel = info.handle || info.name;
                  const rec = nameMap.get(keyLabel);
                  if (rec) {
                    rec.count++;
                    if (a < rec.viaAsn) {
                      rec.viaAsn = a;
                      rec.name = info.name;
                    }
                  } else {
                    nameMap.set(keyLabel, {
                      name: info.name,
                      handle: info.handle,
                      viaAsn: a,
                      count: 1,
                    });
                  }
                }
              }
            }
          }
        }
      }
    }

    pos = nl + 1;
  }

  const opaqueOrgByIdx = new Array(nextOpaqueIdx);
  for (const [opaqueIdx, nameMap] of opaqueTally.entries()) {
    let best = null;
    for (const rec of nameMap.values()) {
      if (
        !best ||
        rec.count > best.count ||
        (rec.count === best.count && rec.viaAsn < best.viaAsn)
      ) {
        best = rec;
      }
    }
    if (best) opaqueOrgByIdx[opaqueIdx] = best;
  }

  const v4Index = buildRangeIndex32(v4Start, v4End, v4Row, v4Count);
  const v6Index = buildRangeIndex128(v6SHi, v6SLo, v6EHi, v6ELo, v6Row, v6Count);
  const asnIndex = buildRangeIndex32(asnStart, asnEnd, asnRow, asnCount);

  state = {
    rawBytes,
    lineStart: lineStart.subarray(0, numRows),
    lineEnd: lineEnd.subarray(0, numRows),
    rowMeta: rowMeta.subarray(0, numRows),
    rowCc: rowCc.subarray(0, numRows),
    rowOpaqueIdx: rowOpaqueIdx.subarray(0, numRows),
    opaqueOrgByIdx,
    asnEntries,
    numRows,
    v4Index,
    v6Index,
    asnIndex,
  };

  postProgress('indexing', 1, 1);

  self.postMessage({
    type: 'ready',
    sourceLabel,
    total: numRows,
    counts,
    asnNamesCount: asnNames.size,
    countries: Array.from(ccSet).sort(),
  });
}

function growU8(arr, cap) {
  const next = new Uint8Array(cap);
  next.set(arr);
  return next;
}
function growU16(arr, cap) {
  const next = new Uint16Array(cap);
  next.set(arr);
  return next;
}
function growU32(arr, cap) {
  const next = new Uint32Array(cap);
  next.set(arr);
  return next;
}
function growU64(arr, cap) {
  const next = new BigUint64Array(cap);
  next.set(arr);
  return next;
}

function buildFilterPredicate(filters) {
  let rirMask = 0x3f;
  if (filters.rir && filters.rir !== 'all') {
    const id = RIR_MAP[filters.rir];
    rirMask = id !== undefined ? 1 << id : 0;
  }

  let typeMask = 0x07;
  if (filters.resourceType && filters.resourceType !== 'all') {
    const id = TYPE_MAP[filters.resourceType];
    typeMask = id !== undefined ? 1 << id : 0;
  }

  let statusMask = 0;
  if (Array.isArray(filters.statuses) && filters.statuses.length > 0) {
    for (const s of filters.statuses) {
      const id = STATUS_MAP[s];
      if (id !== undefined) statusMask |= 1 << id;
    }
  } else {
    statusMask = 0x1f;
  }

  let ccCode = 0;
  if (filters.cc && /^[A-Za-z]{2}$/.test(filters.cc.trim())) {
    const upper = filters.cc.trim().toUpperCase();
    ccCode = (upper.charCodeAt(0) << 8) | upper.charCodeAt(1);
  }

  return { rirMask, typeMask, statusMask, ccCode };
}

function rowMatchesFacets(rowIdx, pred) {
  const meta = state.rowMeta[rowIdx];
  const rirBit = 1 << (meta & 7);
  const typeBit = 1 << ((meta >>> 3) & 3);
  const statusBit = 1 << ((meta >>> 5) & 7);
  if ((rirBit & pred.rirMask) === 0) return false;
  if ((typeBit & pred.typeMask) === 0) return false;
  if ((statusBit & pred.statusMask) === 0) return false;
  if (pred.ccCode !== 0 && state.rowCc[rowIdx] !== pred.ccCode) return false;
  return true;
}

function rowDateEquals(bytes, start, end, needle8) {
  let pipes = 0;
  let dateStart = -1;
  for (let i = start; i < end; i++) {
    if (bytes[i] === 124) {
      pipes++;
      if (pipes === 5) {
        dateStart = i + 1;
      } else if (pipes === 6) {
        if (i - dateStart !== 8) return false;
        for (let j = 0; j < 8; j++) {
          if (bytes[dateStart + j] !== needle8[j]) return false;
        }
        return true;
      }
    }
  }
  return false;
}

function lineContainsAsciiCI(bytes, start, end, lowerNeedleBytes) {
  const nLen = lowerNeedleBytes.length;
  if (nLen === 0) return true;
  if (end - start < nLen) return false;
  const limit = end - nLen;
  const first = lowerNeedleBytes[0];

  outer: for (let i = start; i <= limit; i++) {
    let b = bytes[i];
    if (b >= 65 && b <= 90) b += 32;
    if (b !== first) continue;
    for (let j = 1; j < nLen; j++) {
      let c = bytes[i + j];
      if (c >= 65 && c <= 90) c += 32;
      if (c !== lowerNeedleBytes[j]) continue outer;
    }
    return true;
  }
  return false;
}

function collectMatchingRows(filters) {
  const pred = buildFilterPredicate(filters);
  const q = (filters.q || '').trim();
  const numRows = state.numRows;

  if (!q) {
    const matches = [];
    for (let i = 0; i < numRows; i++) {
      if (rowMatchesFacets(i, pred)) matches.push(i);
    }
    return { mode: 'facets', matches };
  }

  // 1. IPv4 or IPv4 CIDR
  const v4 = parseIpv4Query(q);
  if (v4) {
    const hits = state.v4Index.query(v4.start, v4.end);
    hits.sort((a, b) => a - b);
    const matches = [];
    for (let i = 0; i < hits.length; i++) {
      if (rowMatchesFacets(hits[i], pred)) matches.push(hits[i]);
    }
    return { mode: 'ipv4', matches };
  }

  // 2. IPv6 or IPv6 CIDR
  if (q.includes(':')) {
    const v6 = parseIpv6RangeStr(q);
    if (v6) {
      const hits = state.v6Index.query(v6.sHi, v6.sLo, v6.eHi, v6.eLo);
      hits.sort((a, b) => a - b);
      const matches = [];
      for (let i = 0; i < hits.length; i++) {
        if (rowMatchesFacets(hits[i], pred)) matches.push(hits[i]);
      }
      return { mode: 'ipv6', matches };
    }
  }

  // 3. ASN (AS14618, plain integer, or AS<start>–AS<end> range)
  const asnRangeMatch = /^(?:as)?(\d+)\s*[–-]\s*(?:as)?(\d+)$/i.exec(q);
  if (asnRangeMatch) {
    const rStart = Number(asnRangeMatch[1]);
    const rEnd = Number(asnRangeMatch[2]);
    if (Number.isSafeInteger(rStart) && Number.isSafeInteger(rEnd) && rStart <= rEnd && rEnd <= 0xffffffff) {
      const hits = state.asnIndex.query(rStart >>> 0, rEnd >>> 0);
      hits.sort((a, b) => a - b);
      const matches = [];
      for (let i = 0; i < hits.length; i++) {
        if (rowMatchesFacets(hits[i], pred)) matches.push(hits[i]);
      }
      return { mode: 'asn', matches };
    }
  }

  const asnExplicit = /^as(\d+)$/i.exec(q);
  const asnPlain = /^\d+$/.exec(q);
  if (asnExplicit || (asnPlain && (filters.resourceType === 'asn' || q.length !== 8))) {
    const num = Number(asnExplicit ? asnExplicit[1] : q);
    if (Number.isSafeInteger(num) && num >= 0 && num <= 0xffffffff) {
      const hits = state.asnIndex.query(num >>> 0, num >>> 0);
      hits.sort((a, b) => a - b);
      const matches = [];
      for (let i = 0; i < hits.length; i++) {
        if (rowMatchesFacets(hits[i], pred)) matches.push(hits[i]);
      }
      return { mode: 'asn', matches };
    }
  }

  // 4. 2-letter country code shortcut (only if explicit cc filter isn't set)
  if (/^[A-Za-z]{2}$/.test(q) && !pred.ccCode) {
    const upper = q.toUpperCase();
    const qCc = (upper.charCodeAt(0) << 8) | upper.charCodeAt(1);
    const matches = [];
    for (let i = 0; i < numRows; i++) {
      if (state.rowCc[i] === qCc && rowMatchesFacets(i, pred)) {
        matches.push(i);
      }
    }
    return { mode: 'cc', matches };
  }

  // 4b. Formatted YYYY-MM-DD date match on field 6
  const dateMatch = /^(\d{4})-(\d{2})-(\d{2})$/.exec(q);
  if (dateMatch) {
    const dateNeedle = encoder.encode(`${dateMatch[1]}${dateMatch[2]}${dateMatch[3]}`);
    const matches = [];
    const { rawBytes, lineStart, lineEnd } = state;
    for (let i = 0; i < numRows; i++) {
      if (rowMatchesFacets(i, pred) && rowDateEquals(rawBytes, lineStart[i], lineEnd[i], dateNeedle)) {
        matches.push(i);
      }
    }
    return { mode: 'date', matches };
  }

  // 5. Text / AS Name / Handle search across raw ASCII lines and ASN names
  const qLower = q.toLowerCase();
  const lowerNeedleBytes = encoder.encode(qLower);

  let matchedAsnRows = null;
  let matchedOpaqueIdx = null;
  if (asnNames.size > 0) {
    const matchedAsns = new Set();
    for (const [asn, info] of asnNames.entries()) {
      if (info.searchLower.includes(qLower)) {
        matchedAsns.add(asn);
      }
    }
    if (matchedAsns.size > 0) {
      matchedAsnRows = new Set();
      matchedOpaqueIdx = new Set();
      for (const entry of state.asnEntries) {
        const limit = Math.min(entry.end, entry.start + 63);
        let hit = false;
        for (let a = entry.start; a <= limit; a++) {
          if (matchedAsns.has(a)) {
            hit = true;
            break;
          }
        }
        if (hit) {
          matchedAsnRows.add(entry.rowIdx);
          if (entry.opaqueIdx !== 0) {
            matchedOpaqueIdx.add(entry.opaqueIdx);
          }
        }
      }
    }
  }

  const matches = [];
  const { rawBytes, lineStart, lineEnd, rowOpaqueIdx } = state;
  for (let i = 0; i < numRows; i++) {
    if (!rowMatchesFacets(i, pred)) continue;
    if (
      (matchedAsnRows && matchedAsnRows.has(i)) ||
      (matchedOpaqueIdx && rowOpaqueIdx[i] !== 0 && matchedOpaqueIdx.has(rowOpaqueIdx[i])) ||
      lineContainsAsciiCI(rawBytes, lineStart[i], lineEnd[i], lowerNeedleBytes)
    ) {
      matches.push(i);
    }
  }

  // If q is an 8-digit integer (like 20261204) and type !== 'ipv4'/'ipv6', merge any ASN range hits too
  if (asnPlain && q.length === 8 && (filters.resourceType === 'all' || !filters.resourceType)) {
    const num = Number(q);
    if (num <= 0xffffffff) {
      const asnHits = state.asnIndex.query(num >>> 0, num >>> 0);
      if (asnHits.length > 0) {
        const seen = new Set(matches);
        for (const r of asnHits) {
          if (!seen.has(r) && rowMatchesFacets(r, pred)) matches.push(r);
        }
        matches.sort((a, b) => a - b);
      }
    }
  }

  return { mode: 'text', matches };
}

function formatResource(type, start, value) {
  if (type === 'ipv4') {
    const count = Number(value);
    if (count > 0 && count <= 0x80000000 && (count & (count - 1)) === 0) {
      const parsed = parseIpv4Query(start);
      if (parsed && ((parsed.start & (count - 1)) >>> 0) === 0) {
        const prefix = 32 - Math.log2(count);
        return `${start}/${prefix}`;
      }
    }
    return `${start} (+${value})`;
  }
  if (type === 'ipv6') {
    return `${start}/${value}`;
  }
  const count = Number(value);
  if (count > 1) {
    const endAsn = Number(start) + count - 1;
    return `AS${start}–AS${endAsn}`;
  }
  return `AS${start}`;
}

function lookupRowOrg(rowIdx, type, start, value) {
  if (type === 'asn') {
    const aStart = Number(start);
    const aVal = Number(value) || 1;
    const limit = aStart + Math.min(aVal, 64) - 1;
    for (let a = aStart; a <= limit; a++) {
      const info = asnNames.get(a);
      if (info) {
        return {
          orgName: info.handle || info.name,
          orgMeta: info.handle ? info.name : '',
        };
      }
    }
    return { orgName: '', orgMeta: '' };
  }
  const opaqueIdx = state.rowOpaqueIdx[rowIdx];
  if (opaqueIdx !== 0) {
    const org = state.opaqueOrgByIdx[opaqueIdx];
    if (org) {
      return {
        orgName: org.handle || org.name,
        orgMeta: org.handle ? `${org.name} (via AS${org.viaAsn})` : `via AS${org.viaAsn}`,
      };
    }
  }
  return { orgName: '', orgMeta: '' };
}

function decodeRow(rowIdx) {
  const line = decoder.decode(state.rawBytes.subarray(state.lineStart[rowIdx], state.lineEnd[rowIdx]));
  const parts = line.split('|');
  const registry = parts[0] || '';
  const cc = parts[1] || '';
  const type = parts[2] || '';
  const start = parts[3] || '';
  const value = parts[4] || '';
  const date = parts[5] || '';
  const status = parts[6] || '';
  const opaqueId = parts[7] || '';
  const { orgName, orgMeta } = lookupRowOrg(rowIdx, type, start, value);
  return {
    resource: formatResource(type, start, value),
    orgName,
    orgMeta,
    registry,
    cc,
    type,
    start,
    value,
    date,
    status,
    opaqueId,
  };
}

function handleQuery(msg) {
  if (!state) return;
  const t0 = performance.now();
  const { mode, matches } = collectMatchingRows(msg);
  const pageSize = Math.max(1, Math.min(500, Number(msg.pageSize) || 100));
  const totalMatches = matches.length;
  const totalPages = Math.max(1, Math.ceil(totalMatches / pageSize));
  const page = Math.max(1, Math.min(totalPages, Number(msg.page) || 1));
  const offset = (page - 1) * pageSize;
  const end = Math.min(totalMatches, offset + pageSize);

  const rows = [];
  for (let i = offset; i < end; i++) {
    rows.push(decodeRow(matches[i]));
  }

  const elapsedMs = Math.round((performance.now() - t0) * 10) / 10;
  self.postMessage({
    type: 'query-result',
    requestId: msg.requestId,
    mode,
    totalMatches,
    page,
    totalPages,
    pageSize,
    elapsedMs,
    rows,
  });
}

function handleExport(msg) {
  if (!state) return;
  const { matches } = collectMatchingRows(msg);
  const header = encoder.encode('# registry|cc|type|start|value|date|status|opaque-id\n');
  const { rawBytes, lineStart, lineEnd } = state;

  let totalLen = header.byteLength;
  for (let i = 0; i < matches.length; i++) {
    const r = matches[i];
    totalLen += (lineEnd[r] - lineStart[r]) + 1;
  }

  const out = new Uint8Array(totalLen);
  out.set(header, 0);
  let offset = header.byteLength;
  for (let i = 0; i < matches.length; i++) {
    const r = matches[i];
    const slice = rawBytes.subarray(lineStart[r], lineEnd[r]);
    out.set(slice, offset);
    offset += slice.byteLength;
    out[offset++] = 10;
  }

  const blob = new Blob([out], { type: 'text/plain;charset=utf-8' });
  self.postMessage({
    type: 'export-ready',
    requestId: msg.requestId,
    count: matches.length,
    blob,
  });
}
