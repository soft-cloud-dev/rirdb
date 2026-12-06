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

const regionNames = typeof Intl !== 'undefined' && typeof Intl.DisplayNames === 'function'
  ? new Intl.DisplayNames(['en'], { type: 'region' })
  : null;

function getCountryInfo(cc) {
  if (!cc || !/^[A-Z]{2}$/.test(cc)) {
    return { code: cc || '—', flag: '', name: '' };
  }
  let name = '';
  if (regionNames) {
    try {
      const resolved = regionNames.of(cc);
      if (resolved && resolved !== cc && resolved !== 'Unknown Region') {
        name = resolved;
      }
    } catch {
      name = '';
    }
  }
  const hasFlag = cc !== 'AP' && cc !== 'ZZ' && (!regionNames || Boolean(name));
  const flag = hasFlag
    ? String.fromCodePoint(0x1f1e6 + cc.charCodeAt(0) - 65, 0x1f1e6 + cc.charCodeAt(1) - 65)
    : '';
  return { code: cc, flag, name };
}

function createCcBadge(cc) {
  const { code, flag, name } = getCountryInfo(cc);
  if (!flag) {
    return document.createTextNode(code);
  }
  const wrapper = document.createElement('span');
  wrapper.className = 'cc-badge';
  if (name) wrapper.title = name;

  const flagEl = document.createElement('span');
  flagEl.className = 'cc-flag';
  flagEl.setAttribute('aria-hidden', 'true');
  flagEl.textContent = flag;

  const codeEl = document.createElement('span');
  codeEl.textContent = code;

  wrapper.append(flagEl, codeEl);
  return wrapper;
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

function syncUrlFromForm(page = 1, { replace = false } = {}) {
  const nextUrl = buildSearchHref(readFormState(), page);
  const currentUrl = `${window.location.pathname}${window.location.search}`;
  if (nextUrl === currentUrl) return;
  if (replace) {
    window.history.replaceState(null, '', nextUrl);
  } else {
    window.history.pushState(null, '', nextUrl);
  }
}

function buildSearchHref(stateObj, page = 1) {
  const params = new URLSearchParams();
  if (stateObj.q) params.set('q', stateObj.q);
  if (stateObj.rir && stateObj.rir !== 'all') params.set('rir', stateObj.rir);
  if (stateObj.resourceType && stateObj.resourceType !== 'all') params.set('type', stateObj.resourceType);
  if (stateObj.cc) params.set('cc', stateObj.cc);
  const allStatusesCount = els.statusBoxes.length;
  if (stateObj.statuses.length > 0 && stateObj.statuses.length < allStatusesCount) {
    params.set('status', stateObj.statuses.join(','));
  }
  if (page > 1) {
    params.set('page', String(page));
  }
  const qs = params.toString();
  return qs ? `${window.location.pathname}?${qs}` : window.location.pathname;
}

function readPageFromUrl() {
  const params = new URLSearchParams(window.location.search);
  const p = Number(params.get('page'));
  return Number.isSafeInteger(p) && p > 0 ? p : 1;
}

function pivotState(q) {
  return {
    q,
    rir: 'all',
    resourceType: 'all',
    cc: '',
    statuses: els.statusBoxes.map((cb) => cb.value),
  };
}

function isQuerySpecificToOtherType(q, nextType) {
  if (!q || nextType === 'all') return false;
  const isV4 = /^\d{1,3}(?:\.\d{1,3}){3}(?:\/\d{1,2}|\s*\(\+\d+\))?$/.test(q);
  const isV6 = q.includes(':');
  const isAsn = /^(?:as)?\d+(?:\s*[–-]\s*(?:as)?\d+)?$/i.test(q);
  if (nextType === 'ipv4') return isV6 || isAsn;
  if (nextType === 'ipv6') return isV4 || isAsn;
  if (nextType === 'asn') return isV4 || isV6;
  return false;
}

function refineState(patch) {
  const current = readFormState();
  const next = { ...current, ...patch };
  if (patch.resourceType && isQuerySpecificToOtherType(next.q, patch.resourceType)) {
    next.q = '';
  }
  return next;
}

function createCellLink(content, href, title = '') {
  const a = document.createElement('a');
  a.className = 'cell-link';
  a.href = href;
  if (title) a.title = title;
  if (typeof content === 'string') {
    a.textContent = content;
  } else {
    a.appendChild(content);
  }
  return a;
}

function applyUrlToForm() {
  const params = new URLSearchParams(window.location.search);
  els.q.value = params.get('q') || '';
  els.rir.value = params.has('rir') ? params.get('rir') : 'all';
  els.type.value = params.has('type') ? params.get('type') : 'all';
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

function runQuery(page = 1, { syncHistory = true, replaceHistory = false } = {}) {
  if (!datasetReady) return;
  currentPage = page;
  if (syncHistory) {
    syncUrlFromForm(currentPage, { replace: replaceHistory });
  }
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
    td.colSpan = 10;
    td.textContent = 'No delegated records matched your query.';
    tr.appendChild(td);
    fragment.appendChild(tr);
  } else {
    for (const row of rows) {
      const tr = document.createElement('tr');

      const th = document.createElement('th');
      th.scope = 'row';
      th.appendChild(createCellLink(row.resource, buildSearchHref(pivotState(row.resource))));
      tr.appendChild(th);

      const formattedDate = formatDate(row.date);
      const hasValidDate = /^\d{8}$/.test(row.date);

      const cells = [
        {
          node: row.orgName
            ? createCellLink(row.orgName, buildSearchHref(pivotState(row.orgName)), row.orgMeta)
            : null,
          text: '—',
          cls: 'mono org-cell',
        },
        {
          node: row.registry
            ? createCellLink(row.registry, buildSearchHref(refineState({ rir: row.registry })))
            : null,
          text: '—',
          cls: '',
        },
        {
          node: row.cc
            ? createCellLink(createCcBadge(row.cc), buildSearchHref(refineState({ cc: row.cc })), getCountryInfo(row.cc).name)
            : null,
          text: '—',
          cls: 'mono',
        },
        {
          node: row.type
            ? createCellLink(row.type, buildSearchHref(refineState({ resourceType: row.type })))
            : null,
          text: '—',
          cls: 'mono',
        },
        { text: row.start, cls: 'mono' },
        { text: row.value, cls: 'mono' },
        {
          node: hasValidDate
            ? createCellLink(formattedDate, buildSearchHref(refineState({ q: formattedDate })))
            : null,
          text: formattedDate,
          cls: 'mono',
        },
        {
          node: row.status
            ? createCellLink(row.status, buildSearchHref(refineState({ statuses: [row.status] })))
            : null,
          text: '—',
          cls: '',
        },
        {
          node: row.opaqueId
            ? createCellLink(row.opaqueId, buildSearchHref(pivotState(row.opaqueId)))
            : null,
          text: '—',
          cls: 'mono opaque-cell',
        },
      ];

      for (const cell of cells) {
        const td = document.createElement('td');
        if (cell.cls) td.className = cell.cls;
        if (cell.node) {
          td.appendChild(cell.node);
        } else {
          td.textContent = cell.text;
        }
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
      const { flag, name } = getCountryInfo(code);
      if (flag && name) {
        opt.textContent = `${flag} ${name}`;
      } else if (name) {
        opt.textContent = name;
      }
      ccFrag.appendChild(opt);
    }
    els.ccOptions.replaceChildren(ccFrag);

    runQuery(readPageFromUrl(), { replaceHistory: true });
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

els.resultsBody.addEventListener('click', (e) => {
  if (e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
  const link = e.target.closest('a.cell-link');
  if (!link) return;
  e.preventDefault();
  const url = new URL(link.href, window.location.href);
  const nextUrl = url.search ? `${window.location.pathname}${url.search}` : window.location.pathname;
  if (nextUrl !== `${window.location.pathname}${window.location.search}`) {
    window.history.pushState(null, '', nextUrl);
  }
  applyUrlToForm();
  runQuery(readPageFromUrl(), { syncHistory: false });
});

window.addEventListener('popstate', () => {
  applyUrlToForm();
  runQuery(readPageFromUrl(), { syncHistory: false });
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
    runQuery(readPageFromUrl(), { replaceHistory: true });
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
