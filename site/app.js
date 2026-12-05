const DEFAULT_DATASET_URL = './delegated-rir-extended.txt.gz';
const PAGE_SIZE = 100;

const els = {
  form: document.getElementById('query-form'),
  q: document.getElementById('q'),
  rir: document.getElementById('rir'),
  type: document.getElementById('type'),
  cc: document.getElementById('cc'),
  ccOptions: document.getElementById('cc-options'),
  statusBoxes: Array.from(document.querySelectorAll('input[name="status"]')),
  submitBtn: document.getElementById('submit-btn'),
  resetBtn: document.getElementById('reset-btn'),
  exportBtn: document.getElementById('export-btn'),
  prevBtn: document.getElementById('prev-btn'),
  nextBtn: document.getElementById('next-btn'),
  pageIndicator: document.getElementById('page-indicator'),
  resultsStatus: document.getElementById('results-status'),
  resultsBody: document.getElementById('results-body'),
  loadPanel: document.getElementById('load-panel'),
  loadLabel: document.getElementById('load-label'),
  loadProgress: document.getElementById('load-progress'),
  loadError: document.getElementById('load-error'),
  snapshotLabel: document.getElementById('snapshot-label'),
  releaseLink: document.getElementById('release-link'),
  statTotal: document.getElementById('stat-total'),
  statIpv4: document.getElementById('stat-ipv4'),
  statIpv6: document.getElementById('stat-ipv6'),
  statAsn: document.getElementById('stat-asn'),
  localFile: document.getElementById('local-file'),
  chips: Array.from(document.querySelectorAll('.chip[data-example]')),
};

const worker = new Worker('./worker.js');
let datasetReady = false;
let currentPage = 1;
let totalPages = 1;
let nextRequestId = 1;
let latestQueryId = 0;

function formatNumber(n) {
  return Number(n).toLocaleString('en-US');
}

function formatDate(yyyymmdd) {
  if (!/^\d{8}$/.test(yyyymmdd)) return yyyymmdd || '—';
  return `${yyyymmdd.slice(0, 4)}-${yyyymmdd.slice(4, 6)}-${yyyymmdd.slice(6, 8)}`;
}

function readFormState() {
  const statuses = els.statusBoxes.filter((cb) => cb.checked).map((cb) => cb.value);
  return {
    q: els.q.value.trim(),
    rir: els.rir.value,
    resourceType: els.type.value,
    cc: els.cc.value.trim().toUpperCase(),
    statuses,
  };
}

function syncUrlFromForm() {
  const s = readFormState();
  const params = new URLSearchParams();
  if (s.q) params.set('q', s.q);
  if (s.rir !== 'all') params.set('rir', s.rir);
  if (s.resourceType !== 'all') params.set('type', s.resourceType);
  if (s.cc) params.set('cc', s.cc);
  if (s.statuses.length > 0 && s.statuses.length < els.statusBoxes.length) {
    params.set('status', s.statuses.join(','));
  }
  const qs = params.toString();
  const nextUrl = qs ? `${window.location.pathname}?${qs}` : window.location.pathname;
  window.history.replaceState(null, '', nextUrl);
}

function applyUrlToForm() {
  const params = new URLSearchParams(window.location.search);
  els.q.value = params.get('q') || '';
  if (params.has('rir')) els.rir.value = params.get('rir');
  if (params.has('type')) els.type.value = params.get('type');
  els.cc.value = (params.get('cc') || '').toUpperCase();
  if (params.has('status')) {
    const wanted = new Set(params.get('status').split(',').filter(Boolean));
    for (const cb of els.statusBoxes) {
      cb.checked = wanted.has(cb.value);
    }
  } else {
    for (const cb of els.statusBoxes) cb.checked = true;
  }
}

function runQuery(page = 1) {
  if (!datasetReady) return;
  currentPage = page;
  syncUrlFromForm();
  const s = readFormState();
  latestQueryId = nextRequestId++;
  worker.postMessage({
    type: 'query',
    requestId: latestQueryId,
    page: currentPage,
    pageSize: PAGE_SIZE,
    ...s,
  });
}

function renderRows(rows) {
  const fragment = document.createDocumentFragment();
  if (rows.length === 0) {
    const tr = document.createElement('tr');
    tr.className = 'empty-row';
    const td = document.createElement('td');
    td.colSpan = 9;
    td.textContent = 'No delegated records matched your query.';
    tr.appendChild(td);
    fragment.appendChild(tr);
  } else {
    for (const row of rows) {
      const tr = document.createElement('tr');

      const th = document.createElement('th');
      th.scope = 'row';
      th.textContent = row.resource;
      tr.appendChild(th);

      const cells = [
        { text: row.registry, cls: '' },
        { text: row.cc || '—', cls: 'mono' },
        { text: row.type, cls: 'mono' },
        { text: row.start, cls: 'mono' },
        { text: row.value, cls: 'mono' },
        { text: formatDate(row.date), cls: 'mono' },
        { text: row.status, cls: '' },
        { text: row.opaqueId || '—', cls: 'mono opaque-cell' },
      ];

      for (const cell of cells) {
        const td = document.createElement('td');
        if (cell.cls) td.className = cell.cls;
        td.textContent = cell.text;
        tr.appendChild(td);
      }

      fragment.appendChild(tr);
    }
  }
  els.resultsBody.replaceChildren(fragment);
}

function setLoadingError(message) {
  els.loadPanel.hidden = true;
  els.loadError.hidden = false;
  els.loadError.textContent = `Error: ${message} You can still inspect a local file using "Open local .txt.gz / .txt".`;
}

worker.addEventListener('message', (event) => {
  const msg = event.data;
  if (msg.type === 'progress') {
    els.loadPanel.hidden = false;
    els.loadError.hidden = true;
    els.loadProgress.hidden = false;
    if (msg.phase === 'indexing') {
      els.loadLabel.textContent = 'Building IPv4, IPv6, and ASN lookup indexes…';
      els.loadProgress.removeAttribute('value');
    } else {
      const verb = msg.phase === 'reading' ? 'Reading' : 'Downloading';
      if (msg.total > 0) {
        const pct = Math.min(100, Math.round((msg.loaded / msg.total) * 100));
        els.loadProgress.max = 100;
        els.loadProgress.value = pct;
        const mbLoaded = (msg.loaded / (1024 * 1024)).toFixed(1);
        const mbTotal = (msg.total / (1024 * 1024)).toFixed(1);
        els.loadLabel.textContent = `${verb} dataset… ${mbLoaded} / ${mbTotal} MB (${pct}%)`;
      } else {
        els.loadProgress.removeAttribute('value');
        els.loadLabel.textContent = `${verb} dataset…`;
      }
    }
  } else if (msg.type === 'ready') {
    datasetReady = true;
    els.loadPanel.hidden = true;
    els.submitBtn.disabled = false;

    els.statTotal.textContent = formatNumber(msg.total);
    els.statIpv4.textContent = formatNumber(msg.counts.ipv4);
    els.statIpv6.textContent = formatNumber(msg.counts.ipv6);
    els.statAsn.textContent = formatNumber(msg.counts.asn);

    if (msg.sourceLabel && !msg.sourceLabel.startsWith('./')) {
      els.snapshotLabel.textContent = `Local: ${msg.sourceLabel}`;
    }

    const ccFrag = document.createDocumentFragment();
    for (const code of msg.countries) {
      const opt = document.createElement('option');
      opt.value = code;
      ccFrag.appendChild(opt);
    }
    els.ccOptions.replaceChildren(ccFrag);

    runQuery(1);
  } else if (msg.type === 'query-result') {
    if (msg.requestId !== latestQueryId) return;
    currentPage = msg.page;
    totalPages = msg.totalPages;
    renderRows(msg.rows);

    const startIdx = msg.totalMatches === 0 ? 0 : (msg.page - 1) * msg.pageSize + 1;
    const endIdx = Math.min(msg.totalMatches, msg.page * msg.pageSize);
    els.resultsStatus.textContent =
      `Showing ${formatNumber(startIdx)}–${formatNumber(endIdx)} of ${formatNumber(msg.totalMatches)} matches (${msg.elapsedMs} ms)`;
    els.pageIndicator.textContent = `Page ${formatNumber(msg.page)} / ${formatNumber(msg.totalPages)}`;
    els.prevBtn.disabled = msg.page <= 1;
    els.nextBtn.disabled = msg.page >= msg.totalPages;
    els.exportBtn.disabled = msg.totalMatches === 0;
  } else if (msg.type === 'export-ready') {
    els.exportBtn.disabled = false;
    const url = URL.createObjectURL(msg.blob);
    const a = document.createElement('a');
    a.href = url;
    a.download = 'delegated-rir-filtered.txt';
    document.body.appendChild(a);
    a.click();
    a.remove();
    setTimeout(() => URL.revokeObjectURL(url), 1000);
  } else if (msg.type === 'error') {
    setLoadingError(msg.message);
  }
});

els.form.addEventListener('submit', (e) => {
  e.preventDefault();
  runQuery(1);
});

els.resetBtn.addEventListener('click', () => {
  els.q.value = '';
  els.rir.value = 'all';
  els.type.value = 'all';
  els.cc.value = '';
  for (const cb of els.statusBoxes) cb.checked = true;
  runQuery(1);
});

els.prevBtn.addEventListener('click', () => {
  if (currentPage > 1) runQuery(currentPage - 1);
});

els.nextBtn.addEventListener('click', () => {
  if (currentPage < totalPages) runQuery(currentPage + 1);
});

els.exportBtn.addEventListener('click', () => {
  if (!datasetReady) return;
  els.exportBtn.disabled = true;
  worker.postMessage({
    type: 'export',
    requestId: nextRequestId++,
    ...readFormState(),
  });
});

for (const chip of els.chips) {
  chip.addEventListener('click', () => {
    els.q.value = chip.dataset.example || '';
    runQuery(1);
  });
}

els.localFile.addEventListener('change', () => {
  const file = els.localFile.files && els.localFile.files[0];
  if (!file) return;
  datasetReady = false;
  els.submitBtn.disabled = true;
  els.exportBtn.disabled = true;
  worker.postMessage({ type: 'load-file', file });
});

async function loadMetadata() {
  try {
    const res = await fetch('./meta.json');
    if (!res.ok) {
      els.snapshotLabel.textContent = 'Latest snapshot';
      return;
    }
    const meta = await res.json();
    if (meta.tag) {
      els.snapshotLabel.textContent = `${meta.tag} (${meta.day || ''})`.trim();
      els.releaseLink.href = `https://github.com/soft-cloud-dev/rirdb/releases/tag/${encodeURIComponent(meta.tag)}`;
    }
  } catch {
    els.snapshotLabel.textContent = 'Latest snapshot';
  }
}

applyUrlToForm();
loadMetadata();
worker.postMessage({ type: 'load-url', url: DEFAULT_DATASET_URL });
