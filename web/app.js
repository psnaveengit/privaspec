/* PrivaSpec - frontend
 * Copyright (c) 2026 Naveen P S. MIT License.
 * Vanilla JS, no build step. Chart.js from CDN when available, built-in SVG charts offline.
 */
'use strict';

const $ = (s, el = document) => el.querySelector(s);
const $$ = (s, el = document) => Array.from(el.querySelectorAll(s));
const S = { catalog: null, models: [], ucs: [], modes: [], presets: [], hw: null, state: null, results: [], summary: null,
  logNext: 0, charts: {}, prevJobs: {}, benchRunning: false, cloudRunning: false, wsRunning: false,
  wsUC: null, wsCustom: false, wsMode: 'spec', exUC: null, mnUC: null, benchSel: new Set(), turn: 0 };
const MODE_COLORS = { vanilla: '#64748B', mtp: '#0D6EFD', ngram: '#0F766E', draft: '#7C3AED', current: '#1B3A6B', cloud: '#1B3A6B', manual: '#DB2777' };
const SHORT = {
  gst_invoice_json: ['GST Invoice JSON', 'receipt'], lab_report_summary: ['Lab Report Summary', 'pulse'], lease_contract_qa: ['Lease Clause Q&A', 'building'],
  b2b_overdue_email: ['Overdue B2B Email', 'mail'], po_challan_reconcile: ['PO vs. Challan', 'box'], tds_compliance_qa: ['TDS Compliance', 'calc'],
  support_ticket_triage: ['Support Triage', 'chat'], factory_qa_audit: ['Factory QA Audit', 'factory'], hr_offer_verify: ['HR Offer Check', 'users'], bank_ledger_classify: ['Bank Ledger', 'bank'],
};

const api = {
  async get(u) {
    const r = await fetch(u, { cache: 'no-store' });
    const j = await r.json().catch(() => ({}));
    if (!r.ok) throw new Error(j.error || r.statusText);
    return j;
  },
  async post(u, body, method = 'POST') {
    const r = await fetch(u, { method, headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body || {}) });
    const j = await r.json().catch(() => ({}));
    if (!r.ok) throw new Error(j.error || (j.errors && j.errors.join('; ')) || r.statusText);
    return j;
  },
};
function esc(s) { return String(s ?? '').replace(/[&<>"']/g, c => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c])); }
function fmt(n, d = 1) { return (n === null || n === undefined || isNaN(n)) ? '–' : Number(n).toLocaleString('en-IN', { maximumFractionDigits: d, minimumFractionDigits: d }); }
function inr(n, d = 0) { return (n === null || n === undefined || isNaN(n)) ? '–' : '₹' + Number(n).toLocaleString('en-IN', { maximumFractionDigits: d, minimumFractionDigits: d }); }
function gb(bytes) { return (bytes / 1e9).toFixed(1) + ' GB'; }
function fmtBytes(b) { if (!b) return '0 B'; const u = ['B', 'KB', 'MB', 'GB', 'TB']; let i = 0; while (b >= 1024 && i < 4) { b /= 1024; i++; } return b.toFixed(i ? 1 : 0) + ' ' + u[i]; }
function fmtETA(s) { if (!s || !isFinite(s)) return ''; s = Math.round(s); const h = Math.floor(s / 3600), m = Math.floor(s % 3600 / 60), x = s % 60; return h ? `${h}h ${m}m` : (m ? `${m}m ${x}s` : `${x}s`); }
function qClass(q) { return q >= 85 ? 'q-hi' : q >= 60 ? 'q-mid' : 'q-lo'; }
function toast(msg, err = false) { const t = $('#toast'); t.textContent = msg; t.className = 'toast' + (err ? ' err' : ''); clearTimeout(t._h); t._h = setTimeout(() => t.classList.add('hidden'), err ? 7000 : 3500); }
function shortOf(id, title) { return (SHORT[id] && SHORT[id][0]) || String(title || id || '').replace(/ \(.*\)$/, ''); }
function sectorTag(s) { return String(s || '').split('/')[0].replace(' MSME', '').trim(); }
function modeLabel(m) { const x = S.modes.find(o => o.id === m); return x ? x.label : ({ cloud: 'Cloud API', manual: 'Pasted web chat', current: 'Current server' }[m] || m); }
function vramTxt(r) { return r.peak_vram_mb ? fmt(r.peak_vram_mb / 1024, 1) + ' GB' : (r.peak_ram_mb ? 'RAM ' + fmt(r.peak_ram_mb / 1024, 1) + ' GB' : '–'); }
const ico = (n, c = '') => '<svg class="ico ' + c + '" aria-hidden="true"><use href="#i-' + n + '"/></svg>';
const store = { get(k, d) { try { return JSON.parse(localStorage.getItem('zcs.' + k)) ?? d; } catch { return d; } }, set(k, v) { localStorage.setItem('zcs.' + k, JSON.stringify(v)); } };

// use-case sidebar lists (kind: ws | ex | bench | mn)
function renderUCGrid(sel, kind) {
  const el = $(sel); if (!el) return;
  el.innerHTML = S.ucs.map(u => {
    const [t, ic] = SHORT[u.id] || [u.title, 'doc'];
    const on = kind === 'bench' ? S.benchSel.has(u.id) : (kind === 'ws' ? S.wsUC === u.id : kind === 'ex' ? S.exUC === u.id : S.mnUC === u.id);
    const mark = kind === 'bench' ? '<span class="box-ck">' + (on ? ico('check') : '') + '</span>'
      : kind === 'ex' && S.results.some(r => r.use_case_id === u.id && !r.error) ? '<span class="done" title="Results captured">' + ico('check') + '</span>' : '';
    return '<button class="ucc ' + (kind === 'bench' ? 'multi' : '') + ' ' + (on ? 'sel' : '') + '" data-uc="' + u.id + '" title="' + esc(u.title) + ' - ' + esc(u.description) + '"><span class="ic">' + ico(ic) + '</span><span class="tx"><span class="tg">' + esc(sectorTag(u.sector)) + '</span><b>' + esc(t) + '</b></span>' + mark + '</button>';
  }).join('');
  el.onclick = e => { const b = e.target.closest('.ucc'); if (!b) return; ucClick(kind, b.dataset.uc); };
}
function ucClick(kind, id) {
  if (kind === 'ws') selectWsUC(id);
  else if (kind === 'ex') { S.exUC = id; renderUCGrid('#exCards', 'ex'); renderExDetail(); }
  else if (kind === 'bench') { S.benchSel.has(id) ? S.benchSel.delete(id) : S.benchSel.add(id); renderUCGrid('#benchCards', 'bench'); updateBenchLabel(); }
  else if (kind === 'mn') { S.mnUC = id; renderUCGrid('#mnCards', 'mn'); renderChips(); renderPromptPanels(); }
}

// prompt & sample document preview (Cloud Compare)
const META_INSTRUCTION = '---\nAt the very end of your reply (after any JSON or final line), append this exact single line:\n[MODEL_META: provider=<OpenAI|Anthropic|Google|xAI|Meta|Mistral|Other> | model=<exact model name>]';
function promptText(u) { return u.system_prompt + '\n\n' + u.user_prompt + '\n\n' + META_INSTRUCTION; }

// MODEL_META parsing (tolerant of case, spacing, markdown backticks/bold, code fences)
function stripModelMeta(text) {
  const lines = String(text || '').replace(/\r\n/g, '\n').split('\n');
  let idx = -1;
  for (let i = lines.length - 1; i >= 0; i--) {
    const t = lines[i].trim();
    if (!t || /`{3}[a-zA-Z]*$/.test(t)) continue;
    if (/MODEL[_ ]?META\s*:/i.test(t)) idx = i;
    break;
  }
  if (idx < 0) return { text, meta: null };
  const line = lines[idx];
  const pm = line.match(/provider\s*[=:]\s*([^|\]\n*`]+)/i), mm = line.match(/\bmodel\s*[=:]\s*([^|\]\n*`]+)/i);
  const meta = { provider: pm ? pm[1].trim().replace(/^["']|["']$/g, '') : '', model: mm ? mm[1].trim().replace(/^["']|["']$/g, '') : '' };
  const rest = lines.slice(0, idx);
  while (rest.length && (!rest[rest.length - 1].trim() || /\s*(`{3}[a-zA-Z]*|-{3,}|\*{3,}|_{3,})\s*$/.test(rest[rest.length - 1]))) rest.pop();
  return { text: rest.join('\n').trim(), meta };
}
function chatAppFor(provider, model) {
  const s = (provider + ' ' + model).toLowerCase();
  if (/openai|\bgpt\b|gpt-|chatgpt|\bo[134]\b/.test(s)) return 'ChatGPT (web)';
  if (/anthropic|claude/.test(s)) return 'Claude (web)';
  if (/google|gemini/.test(s)) return 'Gemini (web)';
  if (/xai|x\.ai|grok/.test(s)) return 'Grok (web)';
  return 'Other web chat';
}
function detectModelMeta() {
  const el = $('#mnOut'), badge = $('#mnMeta'); if (!el || !badge) return;
  const { meta } = stripModelMeta(el.value);
  if (!meta || (!meta.provider && !meta.model)) { badge.classList.remove('show'); badge.textContent = ''; return; }
  const app = chatAppFor(meta.provider, meta.model);
  $('#mnProv').value = app;
  if (meta.model) $('#mnModel').value = meta.model;
  badge.innerHTML = ico('check') + ' Auto-detected: ' + esc(app) + (meta.model ? ' · ' + esc(meta.model) : '') + ' <span class="muted" style="font-weight:400">(you can change it)</span>';
  badge.classList.add('show');
}
async function copyText(txt) {
  try { if (navigator.clipboard) { await navigator.clipboard.writeText(txt); return true; } } catch { }
  try { const ta = document.createElement('textarea'); ta.value = txt; ta.style.position = 'fixed'; ta.style.opacity = '0'; document.body.appendChild(ta); ta.select(); const ok = document.execCommand('copy'); ta.remove(); return ok; } catch { return false; }
}
function anchorTxt(a) { return typeof a === 'string' ? a : (a && (a.anchor || a.text || (Array.isArray(a.any) ? a.any.join(' / ') : Array.isArray(a.terms) ? a.terms.join(' / ') : JSON.stringify(a)))) || ''; }
function rubricHTML(u) {
  const rb = u.rubric || {}; const li = [];
  if (rb.type === 'json') {
    li.push('Valid JSON output <span class="muted">(25 points; 20 if wrapped in prose or code fences)</span>');
    li.push((rb.checks || []).length + ' field checks against the source document <span class="muted">(55 points)</span>: ' + (rb.checks || []).map(c => '<code>' + esc(c.id) + '</code>').join(', '));
    li.push('Numeric accuracy <span class="muted">(20 points)</span>: every number must trace back to the source document');
  } else {
    li.push('Required factual anchors <span class="muted">(60 points)</span>: ' + (rb.anchors || []).map(a => '<code>' + esc(anchorTxt(a)) + '</code>').join(', '));
    const f = rb.format || {}; const fp = [];
    if (f.required_sections) fp.push('sections: ' + f.required_sections.join(', '));
    if (f.min_bullets) fp.push('at least ' + f.min_bullets + ' bullet points');
    if (f.numbered_lines) fp.push(f.numbered_lines + ' numbered answers');
    if (f.min_table_rows) fp.push('a table with at least ' + f.min_table_rows + ' rows');
    if (f.must_contain) fp.push('must contain: ' + f.must_contain.join(', '));
    if (f.starts_with_regex) fp.push('starts with a Subject line');
    li.push('Format &amp; structure <span class="muted">(20 points)</span>' + (fp.length ? ': ' + esc(fp.join(' · ')) : ''));
    li.push('Conciseness <span class="muted">(20 points)</span>: ' + (rb.max_words ? 'at most ' + rb.max_words + ' words, ' : '') + 'no refusal and no preamble');
  }
  if ((rb.must_not || []).length) li.push('Penalty of 10 points each for: ' + rb.must_not.map(m => '<code>' + esc(typeof m === 'string' ? m : JSON.stringify(m)) + '</code>').join(', '));
  return '<ul class="rub-list">' + li.map(x => '<li>' + x + '</li>').join('') + '</ul><div class="muted small">Deterministic scoring, no human or LLM judge. The same rubric scores local and cloud answers.</div>';
}
function renderPromptPanels() {
  const u = S.ucs.find(x => x.id === S.mnUC); if (!u) return;
  const txt = promptText(u), words = txt.trim().split(/\s+/).length;
  const html = '<div class="pp-h"><div class="pp-t"><span class="ibadge sm">' + ico((SHORT[u.id] || [])[1] || 'doc') + '</span><div><b>Prompt &amp; Sample Document to Send to ChatGPT / Claude / Gemini</b>'
    + '<div class="pp-meta"><span>' + esc(shortOf(u.id, u.title)) + '</span><span class="badge">' + esc(sectorTag(u.sector)) + '</span><span class="muted">' + words.toLocaleString('en-IN') + ' words · ' + txt.length.toLocaleString('en-IN') + ' characters</span></div></div></div>'
    + '<button class="btn btn-primary pp-copy">' + ico('copy') + '<span>Copy Full Prompt &amp; Document</span></button></div>'
    + '<pre class="pp-box"><span class="pp-lbl">System instruction</span>' + esc(u.system_prompt) + '\n\n<span class="pp-lbl">Task + sample business document</span>' + esc(u.user_prompt) + '\n\n<span class="pp-lbl">Model identification request (lets PrivaSpec auto-fill the chat app and model)</span>' + esc(META_INSTRUCTION) + '</pre>'
    + '<details class="opts pp-rub"><summary>View scoring rubric</summary>' + rubricHTML(u) + '</details>';
  for (const id of ['#ppPaste', '#ppAuto']) {
    const el = $(id); if (!el) continue;
    const open = el.querySelector('.pp-rub') && el.querySelector('.pp-rub').open;
    el.innerHTML = html;
    if (open) el.querySelector('.pp-rub').open = true;
    const btn = el.querySelector('.pp-copy');
    btn.onclick = async () => {
      const ok = await copyText(txt);
      if (ok) { btn.classList.add('copied'); btn.innerHTML = ico('check') + '<span>Copied!</span>'; }
      else { const rg = document.createRange(); rg.selectNodeContents(el.querySelector('.pp-box')); const sel = getSelection(); sel.removeAllRanges(); sel.addRange(rg); toast('Clipboard blocked: the text is selected, press Ctrl+C to copy.', true); }
      setTimeout(() => { btn.classList.remove('copied'); btn.innerHTML = ico('copy') + '<span>Copy Full Prompt &amp; Document</span>'; }, 2200);
    };
  }
}
function renderChips() {
  const el = $('#autoChips'); if (!el) return;
  el.innerHTML = S.ucs.map(u => '<button class="chip ' + (S.mnUC === u.id ? 'on' : '') + '" data-uc="' + u.id + '">' + esc(shortOf(u.id, u.title)) + '</button>').join('');
  el.onclick = e => { const b = e.target.closest('.chip'); if (!b) return; S.mnUC = b.dataset.uc; renderUCGrid('#mnCards', 'mn'); renderChips(); renderPromptPanels(); };
}

// tabs
function initTabs() {
  $$('#tabs > button').forEach(b => b.addEventListener('click', () => showTab(b.dataset.tab)));
  $$('[data-go]').forEach(b => b.addEventListener('click', () => showTab(b.dataset.go)));
  const t = location.hash.replace('#', '');
  if (t) showTab(t);
}
function showTab(id) {
  if (!$('#tab-' + id)) return;
  $$('#tabs > button').forEach(b => b.classList.toggle('active', b.dataset.tab === id));
  $$('.tab').forEach(s => s.classList.toggle('active', s.id === 'tab-' + id));
  history.replaceState(null, '', '#' + id);
  window.scrollTo(0, 0);
  if (id === 'bench') loadResults();
  if (id === 'explore') { loadResults().then(() => { renderUCGrid('#exCards', 'ex'); renderExDetail(); }); loadAnalytics(); }
  if (id === 'setup') { loadHardware(false); pollLogs(); }
}

// live state
function startEvents() {
  let es;
  try { es = new EventSource('/api/events'); } catch { es = null; }
  if (!es) return poll();
  es.addEventListener('state', e => { try { onState(JSON.parse(e.data)); } catch (err) { console.error(err); } });
  es.onerror = () => { es.close(); setTimeout(startEvents, 3000); };
}
async function poll() { try { onState(await api.get('/api/state')); } catch { } setTimeout(poll, 1500); }

function onState(st) {
  S.state = st;
  const sv = st.server || {}, eng = st.engine || {};
  const pill = $('#engPill');
  if (sv.state === 'running') { pill.className = 'spill ok'; pill.textContent = 'Server Ready · ' + (sv.mode_label || ''); }
  else if (sv.state === 'starting') { pill.className = 'spill busy'; pill.textContent = 'Server Starting…'; }
  else if (eng.exists) { pill.className = 'spill warn'; pill.textContent = 'Server Stopped'; }
  else { pill.className = 'spill warn'; pill.textContent = 'Setup Needed'; }
  pill.title = sv.command || sv.error || 'Click to open Setup & Models';
  const stTxt = { running: 'Running', starting: 'Starting… (large models take ~1 min)', stopping: 'Stopping…', error: 'Error', stopped: 'Stopped' }[sv.state] || sv.state;
  $('#srvState').innerHTML = esc(stTxt) + (sv.state === 'running' ? `  · <b>${esc(sv.model)}</b> · ${esc(sv.mode_label)} · port ${sv.port}` : '') + (sv.error ? ' · ' + esc(sv.error) : '');
  // workspace banner
  const ban = $('#wsBanner');
  if (sv.state === 'running') ban.classList.add('hidden');
  else {
    ban.classList.remove('hidden');
    $('#wsBannerTxt').textContent = !eng.exists ? 'The local AI engine is not set up yet. It takes a few clicks to install it and download a model.'
      : sv.state === 'starting' ? 'The local AI server is starting. Loading the model can take about a minute.'
      : 'The local AI server is not running. It starts automatically when you press Send if the selected model is downloaded, or you can start it in Setup.';
  }
  renderEngineStatus(eng);
  renderJobs(st.downloads || []);
  // benchmark
  const b = st.bench || {};
  $('#benchBar').style.width = (b.total ? (b.done / b.total * 100) : 0) + '%';
  $('#benchMsg').textContent = b.running ? `${b.paused ? 'Paused' : 'Running'} · ${b.done}/${b.total} · ${b.message || ''}${b.last_tps ? `  · last: ${fmt(b.last_tps)} tok/s, quality ${fmt(b.last_score)}` : ''}` : (b.message ? `Last run: ${b.message} (${b.done}/${b.total})` : 'Idle');
  if (S.benchRunning && !b.running) { loadResults(); toast('Benchmark finished: ' + (b.message || '')); }
  S.benchRunning = !!b.running;
  if (b.running && b.done !== S._lastBenchDone) { S._lastBenchDone = b.done; loadResults(); }
  // cloud
  const c = st.cloud || {};
  $('#clBar').style.width = (c.total ? c.done / c.total * 100 : 0) + '%';
  if (c.running || !S._clTestMsg) $('#clMsg').textContent = c.running ? `${c.model} · ${c.done}/${c.total} · ${c.message || ''}` : (c.message ? `Last run: ${c.message}` : 'Idle');
  if (S.cloudRunning && !c.running) { loadResults(); toast('Cloud run finished: ' + (c.message || '')); }
  S.cloudRunning = !!c.running;
  ['#benchRun', '#clRun', '#wsSend'].forEach(id => { $(id).disabled = !!st.busy; });
  if (sv.state === 'starting' || sv.state === 'running' || $('#tab-setup').classList.contains('active')) pollLogs();
}

// hardware
async function loadHardware(refresh) {
  try {
    const hw = await api.get('/api/hardware' + (refresh ? '?refresh=1' : ''));
    S.hw = hw;
    $('#hwBadge').textContent = hw.badge || 'Hardware';
    const items = [
      ['CPU', esc(hw.cpu_model) + `<div class="muted small">${hw.cpu_threads} threads · ${esc(hw.os)}/${esc(hw.arch)}</div>`],
      ['System RAM', fmt(hw.ram_total_mb / 1024, 1) + ' GB'],
    ];
    (hw.gpus || []).forEach(g => items.push(['GPU ' + g.index, esc(g.name) + `<div class="muted small">${fmt(g.mem_used_mb / 1024, 1)} / ${fmt(g.mem_total_mb / 1024, 1)} GB · ${g.temp_c}°C · ${g.util_pct}%</div><div class="bar"><div style="width:${(g.mem_used_mb / g.mem_total_mb * 100).toFixed(1)}%"></div></div>`]));
    if (!(hw.gpus || []).length) items.push(['GPU', 'No NVIDIA GPU detected<div class="muted small">CPU / Vulkan mode</div>']);
    const auto = hw.mode === 'multi-gpu' ? `Auto-config: ${hw.gpus.length} GPUs pooled with tensor split ${hw.recommended_tensor_split}, all layers on GPU` : hw.mode === 'gpu' ? 'Auto-config: single GPU, all layers offloaded' : 'Auto-config: CPU mode (-ngl 0)';
    $('#hwBody').innerHTML = `<div class="hwgrid">${items.map(([k, v]) => `<div class="hwitem"><div class="k">${k}</div><div class="v">${v}</div></div>`).join('')}</div><div class="autocfg" title="${esc((hw.notes || []).join(' '))}">${esc(auto)}</div>`;
    if (hw.recommended_tensor_split && !$('#cfgTS').value && !store.get('cfg', null)) $('#cfgTS').value = hw.recommended_tensor_split;
    if (hw.mode === 'cpu' && !store.get('cfg', null)) $('#cfgNGL').value = 0;
    updatePreview();
  } catch (e) { $('#hwBody').textContent = 'Hardware detection failed: ' + e.message; }
}

// engine
async function loadEngine(refresh) {
  try {
    const e = await api.get('/api/engine?releases=1' + (refresh ? '&refresh=1' : ''));
    const sel = $('#engineVariant');
    const vars = (e.variants || []).slice().sort((a, b) => (b.native - a.native));
    sel.innerHTML = vars.map(v => `<option value="${v.id}" ${v.missing ? 'disabled' : ''} ${v.id === e.recommended ? 'selected' : ''}>${v.id === e.recommended ? 'Recommended: ' : ''}${esc(v.label)}${v.missing ? ' (not available)' : `  · ${v.tag} · ${fmtBytes(v.total_bytes)}`}${v.native ? '' : ' · other OS'}</option>`).join('');
    const hintOf = () => { const v = vars.find(x => x.id === sel.value); $('#engineHint').textContent = v ? (v.hint || '') : ''; };
    sel.onchange = hintOf; hintOf();
    if (e.release_error) $('#engineHint').textContent = 'GitHub API: ' + e.release_error + ' (set the GITHUB_TOKEN env var if rate-limited, or use an existing binary).';
    if (e.server_path && !$('#enginePath').value) $('#enginePath').value = e.server_path;
  } catch (err) { $('#engineHint').textContent = err.message; }
}
function renderEngineStatus(eng) {
  if (!eng) return;
  const el = $('#engineStatus');
  if (eng.exists) { el.className = 'engine-status ok'; el.textContent = 'Installed' + (eng.version ? ' · ' + eng.version : ''); el.title = eng.server_path; }
  else { el.className = 'engine-status no'; el.textContent = 'Not installed yet'; }
}

// download jobs
function jobHTML(j) {
  const statusTxt = { running: 'Downloading', extracting: 'Extracting…', done: 'Done', error: 'Error', canceled: 'Canceled', queued: 'Queued' }[j.status] || j.status;
  return `<div class="job"><div class="top"><b>${esc(j.label)}</b><span>${statusTxt} · ${fmt(j.percent, 1)}%</span></div>
    <div class="progress"><div style="width:${j.percent}%"></div></div>
    <div class="top muted"><span>${fmtBytes(j.done_bytes)} / ${fmtBytes(j.total_bytes)}${j.items && j.items.length > 1 ? `  · file ${j.current_index + 1}/${j.items.length}` : ''}</span>
    <span>${j.status === 'running' ? fmtBytes(j.speed_bps) + '/s · ETA ' + fmtETA(j.eta_seconds) : ''} ${(j.status === 'running' || j.status === 'queued') ? `<button class="btn btn-sm btn-ghost" onclick="cancelJob('${j.id}')">Cancel</button>` : ''}</span></div>
    ${j.error ? `<div class="err">${esc(j.error)}</div>` : ''}</div>`;
}
function renderJobs(jobs) {
  const recent = jobs.filter(j => j.status !== 'done' || (Date.now() - new Date(j.finished_at).getTime()) < 60000);
  $('#engineJobs').innerHTML = recent.filter(j => j.kind === 'engine').map(jobHTML).join('');
  $('#modelJobs').innerHTML = recent.filter(j => j.kind === 'model').map(jobHTML).join('');
  let changed = false;
  for (const j of jobs) { if (S.prevJobs[j.id] && S.prevJobs[j.id] !== j.status && (j.status === 'done' || j.status === 'error')) { changed = true; if (j.status === 'done') toast(j.label + ' downloaded'); else toast(j.label + ': ' + j.error, true); } S.prevJobs[j.id] = j.status; }
  if (changed) { loadCatalog(); loadEngine(); }
}
async function cancelJob(id) { try { await api.post('/api/downloads/cancel', { id }); } catch (e) { toast(e.message, true); } }
window.cancelJob = cancelJob;

// catalog / model cards
function purposeOf(m) { const s = String(m.notes || '').split(/(?<=\.)\s/)[0]; return s.length > 140 ? s.slice(0, 137) + '…' : s; }
async function loadCatalog() {
  const c = await api.get('/api/catalog');
  S.catalog = c; S.models = c.models; S.modes = c.modes; S.presets = c.cloud_presets;
  $('#catalogVerified').textContent = `Verified on Hugging Face · ${c.verified_on}`;
  $('#catalogVerified').title = 'Stored in ' + c.models_dir;
  $('#modelCards').innerHTML = c.models.map(m => {
    const files = m.files.map(f => (f.present ? '[downloaded] ' : '[ ] ') + esc(f.path) + ' (' + gb(f.size_bytes) + (f.role === 'ple' ? ', SSD PLE table' : '') + ')').join('<br>');
    const side = m.mtp_sidecar ? `<br>${m.mtp_sidecar.present ? '[downloaded]' : '[ ]'} ${esc(m.mtp_sidecar.path)} (${gb(m.mtp_sidecar.size_bytes)}, MTP sidecar)` : '';
    const dl = m.files.length ? `<button class="btn btn-sm ${m.installed ? '' : 'btn-primary'}" onclick="downloadModel('${m.id}')">${m.installed ? (m.mtp_sidecar && !m.mtp_sidecar.present ? 'Get MTP sidecar' : 'Re-check') : 'Download'}</button>` : '';
    const start = m.draft_only ? '' : `<button class="btn btn-sm ${m.installed || m.custom ? 'btn-primary' : ''}" onclick="startModel('${m.id}')" ${m.installed || m.custom || m.hf_spec ? '' : 'disabled'}>${ico('play')}Start Server</button>`;
    return `<div class="mcard ${m.installed ? 'installed' : ''}">
      <h3>${esc(m.name)}</h3>
      <div class="badges"><span class="badge ${m.fit_class}">${esc(m.fit)}</span>${m.disk_bytes ? `<span class="badge">${gb(m.disk_bytes)}</span>` : ''}${m.vram_gb ? `<span class="badge">~${m.vram_gb} GB VRAM</span>` : ''}${m.supports_mtp ? '<span class="badge">MTP</span>' : ''}${m.installed ? '<span class="badge b-inst">Installed</span>' : ''}</div>
      <div class="purpose">${esc(purposeOf(m))}</div>
      <details><summary>Technical details</summary>
        <div class="muted">${esc(m.family || '')} · ${esc(m.license || '')}${m.max_ctx ? ' · ctx ' + esc(m.max_ctx) : ''}</div>
        <div>${esc(m.notes || '')}</div>
        ${m.hf_spec ? `<div class="files">-hf ${esc(m.hf_spec)}</div>` : ''}
        ${files ? `<div class="files">${files}${side}</div>` : ''}
        ${m.mtp_sidecar ? `<label class="chk small"><input type="checkbox" id="mtp-${m.id}" ${m.mtp_sidecar.present || !m.mtp_builtin ? 'checked' : ''}> Also download the MTP sidecar</label>` : ''}
        ${m.repo_url ? `<div><a href="${m.repo_url}" target="_blank" rel="noopener">Open on Hugging Face</a></div>` : ''}
        ${m.custom ? `<button class="btn btn-sm btn-danger" onclick="removeModel('${m.id}')">Remove entry</button>` : ''}
      </details>
      <div class="actions">${dl}${start}</div></div>`;
  }).join('');
  const keepM = $('#cfgModel').value || store.get('cfg', {}).model_id, keepD = $('#cfgDraft').value || store.get('cfg', {}).draft_model_id;
  $('#cfgModel').innerHTML = c.models.filter(m => !m.draft_only).map(m => `<option value="${m.id}">${m.installed ? '' : '(not downloaded) '}${esc(m.name)}</option>`).join('');
  $('#cfgDraft').innerHTML = '<option value="">none</option>' + c.models.map(m => `<option value="${m.id}">${m.installed ? '' : '(not downloaded) '}${esc(m.name)}</option>`).join('');
  const def = c.models.find(m => m.default);
  $('#cfgModel').value = keepM && c.models.some(m => m.id === keepM) ? keepM : (c.models.find(m => m.installed && !m.draft_only) || def || c.models[0]).id;
  if (keepD) $('#cfgDraft').value = keepD;
  const v = $('#cfgMode').value || store.get('cfg', {}).mode || 'mtp';
  $('#cfgMode').innerHTML = c.modes.map(m => `<option value="${m.id}">${esc(m.label)}</option>`).join('');
  $('#cfgMode').value = v;
  $('#benchModes').innerHTML = c.modes.map(m => `<button class="chip ${['vanilla', 'mtp', 'ngram'].includes(m.id) ? 'on' : ''}" data-mode="${m.id}" title="${esc(m.note + '  ' + m.flags)}">${esc(m.label)}</button>`).join('');
  renderPresets();
  updatePreview(); updateBenchLabel();
}
async function downloadModel(id) {
  const cb = $('#mtp-' + id);
  const m = S.models.find(x => x.id === id);
  const inc = cb ? cb.checked : !!(m && m.mtp_sidecar && !m.mtp_builtin);
  try { await api.post('/api/models/download', { id, include_mtp: inc }); toast('Download started'); } catch (e) { toast(e.message, true); }
}
function startModel(id) { $('#cfgModel').value = id; saveCfg(); updatePreview(); startServer(); }
async function removeModel(id) { if (!confirm('Remove this custom model entry? Files on disk are kept.')) return; try { await api.post('/api/models/custom/delete', { id }); loadCatalog(); } catch (e) { toast(e.message, true); } }
Object.assign(window, { downloadModel, startModel, removeModel });

// server config
const CFG_FIELDS = { model_id: '#cfgModel', mode: '#cfgMode', draft_model_id: '#cfgDraft', ngl: '#cfgNGL', tensor_split: '#cfgTS', ctx_size: '#cfgCtx', spec_draft_n_max: '#cfgNMax', port: '#cfgPort', threads: '#cfgThreads', extra_args: '#cfgExtra', flash_attn: '#cfgFA', kv_q8: '#cfgKV', no_mmproj: '#cfgNoMm', thinking_off: '#cfgThink', use_hf: '#cfgHF' };
function getConfig() {
  const c = {};
  for (const [k, sel] of Object.entries(CFG_FIELDS)) {
    const el = $(sel);
    if (el.type === 'checkbox') c[k] = el.checked; else if (el.type === 'number') c[k] = parseInt(el.value || '0', 10); else c[k] = el.value.trim();
  }
  const m = S.models.find(x => x.id === c.model_id); if (m) c.model_name = m.name;
  return c;
}
function extURL() { return $('#cfgExt').value.trim(); }
function saveCfg() { store.set('cfg', getConfig()); store.set('ext', extURL()); }
function loadCfg() {
  $('#cfgExt').value = store.get('ext', '') || '';
  const c = store.get('cfg', null); if (!c) return;
  for (const [k, sel] of Object.entries(CFG_FIELDS)) { const el = $(sel); if (c[k] === undefined) continue; if (el.type === 'checkbox') el.checked = !!c[k]; else if (el.tagName !== 'SELECT') el.value = c[k]; }
}
let _pv;
function updatePreview() {
  clearTimeout(_pv);
  _pv = setTimeout(async () => {
    if (!S.models.length) return;
    try { const r = await api.post('/api/server/preview', getConfig()); $('#cmdPreview').textContent = r.error ? 'Warning: ' + r.error : r.command + (r.warnings && r.warnings.length ? '\nWarning: ' + r.warnings.join('\nWarning: ') : ''); } catch (e) { $('#cmdPreview').textContent = e.message; }
  }, 250);
}
async function startServer() {
  saveCfg();
  try { const r = await api.post('/api/server/start', getConfig()); toast('Starting the server… loading a 20 GB model can take about a minute'); (r.warnings || []).forEach(w => toast(w, true)); S.logNext = 0; $('#srvLogs').textContent = ''; } catch (e) { toast(e.message, true); }
}
async function stopServer() { try { await api.post('/api/server/stop', {}); toast('Server stopped'); } catch (e) { toast(e.message, true); } }
let _logBusy = false;
async function pollLogs() {
  if (_logBusy) return; _logBusy = true;
  try {
    const r = await api.get('/api/server/logs?since=' + S.logNext);
    if (r.lines.length) {
      const el = $('#srvLogs');
      el.textContent += r.lines.join('\n') + '\n';
      if (el.textContent.length > 200000) el.textContent = el.textContent.slice(-150000);
      if ($('#logFollow').checked) el.scrollTop = el.scrollHeight;
    }
    S.logNext = r.next;
  } catch { } finally { _logBusy = false; }
}

// use cases
async function loadUseCases() {
  const r = await api.get('/api/usecases');
  S.ucs = r.use_cases;
  S.benchSel = new Set(S.ucs.map(u => u.id));
  S.mnUC = S.ucs[0] && S.ucs[0].id;
  S.exUC = S.exUC || (S.ucs[0] && S.ucs[0].id);
  renderUCGrid('#wsCards', 'ws'); renderUCGrid('#exCards', 'ex'); renderUCGrid('#benchCards', 'bench'); renderUCGrid('#mnCards', 'mn'); renderChips(); renderPromptPanels(); renderUCGrid('#exCards', 'ex'); renderExDetail();
  $('#fUC').innerHTML = '<option value="">All use cases</option>' + S.ucs.map(u => `<option value="${u.id}">${esc(shortOf(u.id, u.title))}</option>`).join('');
  updateCloudEstimate(); updateBenchLabel();
}

// ------------------------------------------------------------------ AI workspace
function selectWsUC(id) {
  const u = S.ucs.find(x => x.id === id); if (!u) return;
  S.wsUC = id; S.wsCustom = false;
  $('#wsSys').value = u.system_prompt; $('#wsUser').value = u.user_prompt;
  $('#wsAsk').readOnly = true;
  $('#wsAsk').value = `${shortOf(u.id, u.title)}: ${u.description}  (sample document loaded, ${u.user_prompt.length.toLocaleString('en-IN')} characters)`;
  $('#wsSel').innerHTML = `${ico((SHORT[id] || [])[1] || 'doc')} ${esc(shortOf(u.id, u.title))} <span class="muted">· ${esc(sectorTag(u.sector))}</span>`;
  $('#wsSel').classList.add('on');
  $('#wsEditHint').classList.remove('hidden');
  renderUCGrid('#wsCards', 'ws');
  $('#wsEditor').classList.remove('hidden'); $('#wsToggle').textContent = 'Hide Sample Input';
}
function wsCustomPrompt() {
  S.wsUC = null; S.wsCustom = true;
  $('#wsSel').innerHTML = ico('pen') + ' Custom prompt'; $('#wsSel').classList.add('on');
  $('#wsSys').value = 'You are a precise, helpful AI assistant for Indian MSMEs. Answer concisely.';
  $('#wsUser').value = '';
  $('#wsAsk').readOnly = false; $('#wsAsk').value = ''; $('#wsAsk').focus();
  $('#wsEditHint').classList.add('hidden');
  renderUCGrid('#wsCards', 'ws');
}
function specMode() {
  const v = $('#wsSpec').value; if (v !== 'auto') return v;
  const m = S.models.find(x => x.id === $('#cfgModel').value);
  return m && m.supports_mtp ? 'mtp' : 'ngram';
}
function wsModes() { const sp = specMode(); return S.wsMode === 'std' ? ['vanilla'] : S.wsMode === 'race' ? ['vanilla', sp] : [sp]; }
function lastVanilla(ucId, model) {
  return S.results.filter(r => r.source === 'local' && r.mode === 'vanilla' && r.use_case_id === ucId && r.model === model && !r.error && r.tok_per_sec > 0)[0];
}
function ansCard(t, i, mode) {
  return `<div class="ans"><div class="ans-h"><span class="mtag m-${mode}">${mode === 'vanilla' ? 'Standard (Vanilla)' : ico('zap') + ' ' + esc(modeLabel(mode))}</span><span class="ans-st" id="t${t}s${i}">Preparing…</span></div>
    <div class="ans-body cursor" id="t${t}b${i}"></div>
    <div class="stats"><div class="stat"><b id="t${t}tps${i}">–</b><span>Speed (tok/s)</span></div><div class="stat hl"><b id="t${t}spd${i}">–</b><span>Speedup (×)</span></div>
    <div class="stat"><b id="t${t}q${i}">–</b><span>Quality (/100)</span></div><div class="stat"><b id="t${t}vr${i}">–</b><span>Peak VRAM</span></div></div>
    <details class="more"><summary>Details &amp; score breakdown</summary><div class="breakdown" id="t${t}bd${i}"></div></details></div>`;
}
function breakdownHTML(sc) {
  if (!sc) return '<div class="muted small">Not scored (custom or edited prompt).</div>';
  return sc.components.map(c => `<div class="c"><span>${esc(c.name)}: <b>${fmt(c.points)}</b>${c.max ? ' / ' + c.max : ''}</span><span>${esc(c.detail)}</span></div>`).join('');
}
async function wsSend() {
  if (S.wsRunning) return;
  let ucId = S.wsUC, sys = $('#wsSys').value, user = $('#wsUser').value, title, snippet;
  if (S.wsCustom || !ucId) {
    if (!S.wsCustom) return toast('Pick one of the 10 industry tasks first, or press Custom', true);
    user = $('#wsAsk').value.trim() || user.trim();
    if (!user) return toast('Type your question first', true);
    ucId = 'custom'; title = 'Custom prompt'; snippet = user.slice(0, 220);
  } else {
    const u = S.ucs.find(x => x.id === ucId);
    title = `${shortOf(u.id, u.title)}`; snippet = u.description;
    if (sys !== u.system_prompt || user !== u.user_prompt) { ucId = 'custom'; title += ' (edited, not scored)'; }
  }
  const modes = wsModes(), t = ++S.turn, u0 = S.ucs.find(x => x.id === ucId);
  $('#welcome') && $('#welcome').remove();
  const turn = document.createElement('div');
  turn.innerHTML = `<div class="msg user"><div class="bubble"><b>${esc(title)}</b><div class="snip">${esc(snippet)}</div></div></div>
    <div class="answers ${modes.length > 1 ? 'race' : ''}">${modes.map((m, i) => ansCard(t, i, m)).join('')}</div><div class="verdict hidden" id="t${t}v"></div>`;
  turn.style.display = 'contents';
  $('#thread').appendChild(turn);
  turn.querySelector('.msg').scrollIntoView({ behavior: 'smooth', block: 'start' });
  if (u0 && u0.output_format === 'json') modes.forEach((m, i) => $(`#t${t}b${i}`).classList.add('mono'));
  const body = { use_case_id: ucId, custom_system: sys, custom_user: user, modes, config: getConfig(), max_tokens: +$('#wsMax').value || 0, temperature: +$('#wsTemp').value || 0, save: $('#wsSave').checked, external_url: extURL() };
  saveCfg();
  S.wsRunning = true; $('#wsSend').disabled = true;
  const results = [];
  const id = (k, i) => $(`#t${t}${k}${i}`);
  try {
    const resp = await fetch('/api/playground/run', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) });
    if (!resp.ok) { const j = await resp.json().catch(() => ({})); throw new Error(j.error || resp.statusText); }
    const reader = resp.body.getReader(); const dec = new TextDecoder(); let buf = '';
    for (;;) {
      const { value, done } = await reader.read(); if (done) break;
      buf += dec.decode(value, { stream: true });
      let k;
      while ((k = buf.indexOf('\n\n')) >= 0) {
        const chunk = buf.slice(0, k); buf = buf.slice(k + 2);
        const line = chunk.split('\n').find(l => l.startsWith('data:')); if (!line) continue;
        const ev = JSON.parse(line.slice(5)); const i = ev.lane;
        if (ev.type === 'status') id('s', i).textContent = ev.message;
        else if (ev.type === 'delta') {
          const st = id('b', i);
          if (ev.kind === 'reasoning') { let r = st.querySelector('.reason:last-child'); if (!r) { r = document.createElement('span'); r.className = 'reason'; st.appendChild(r); } r.textContent += ev.text; }
          else st.appendChild(document.createTextNode(ev.text));
          st.scrollTop = st.scrollHeight;
        } else if (ev.type === 'result') {
          const r = ev.result; results[i] = r; id('b', i).classList.remove('cursor');
          id('s', i).textContent = r.error ? 'Warning: ' + r.error : `Done · ${r.completion_tokens} tokens · ${fmt(r.total_ms / 1000, 1)} s · TTFT ${fmt(r.ttft_ms, 0)} ms`;
          id('tps', i).textContent = fmt(r.tok_per_sec);
          id('vr', i).textContent = vramTxt(r);
          id('q', i).innerHTML = r.score ? `<span class="score-pill ${qClass(r.quality)}">${fmt(r.quality, 0)}</span>` : 'n/a';
          let base = modes[i] === 'vanilla' ? r : (results[0] && modes[0] === 'vanilla' ? results[0] : lastVanilla(r.use_case_id, r.model));
          id('spd', i).textContent = base && base.tok_per_sec ? fmt(r.tok_per_sec / base.tok_per_sec, 2) + '×' : '–';
          if (base && base !== r && base !== results[0]) id('spd', i).title = 'vs. the last saved Vanilla run of this task';
          id('bd', i).innerHTML = breakdownHTML(r.score) + `<div class="hint">${esc(r.model)} · ${esc(r.mode_label)}${r.draft_n ? `  · draft acceptance ${fmt(r.acceptance_rate * 100, 0)}%` : ''}${r.note ? ' · ' + esc(r.note) : ''}</div>`;
        } else if (ev.type === 'error') { id('s', i).textContent = 'Error: ' + ev.message; id('b', i).classList.remove('cursor'); toast(ev.message, true); if (/engine|llama-server|not installed|model/i.test(ev.message)) $('#wsBanner').classList.remove('hidden'); }
        else if (ev.type === 'done' && ev.speedup && results[0] && results[1]) {
          const v = $(`#t${t}v`); v.classList.remove('hidden');
          v.innerHTML = `<span class="big">${fmt(ev.speedup, 2)}×</span><span><b>${ev.speedup >= 1 ? 'Speculative Decoding was faster' : 'Speculative Decoding was slower on this run'}</b> (${esc(modeLabel(modes[1]))} vs Standard)<br><span class="muted">${fmt(results[0].tok_per_sec)} → ${fmt(results[1].tok_per_sec)} tok/s · quality ${fmt(results[0].quality, 0)} vs ${fmt(results[1].quality, 0)} · same prompt, model and GPUs</span></span>`;
          v.scrollIntoView({ behavior: 'smooth', block: 'nearest' });
        }
      }
    }
    if (body.save) loadResults();
  } catch (e) { toast(e.message, true); modes.forEach((m, i) => { const s = id('s', i); if (s && s.textContent === 'Preparing…') s.textContent = 'Error: ' + e.message; id('b', i) && id('b', i).classList.remove('cursor'); }); }
  finally { S.wsRunning = false; $('#wsSend').disabled = !!(S.state && S.state.busy); }
}

// ------------------------------------------------------------------ explore: use-case detail
function renderExDetail() {
  const el = $('#exDetail'); const u = S.ucs.find(x => x.id === S.exUC);
  if (!u) { el.innerHTML = '<div class="empty">Select one of the 10 use cases above.</div>'; return; }
  const rs = S.results.filter(r => r.use_case_id === u.id && !r.error);
  const loc = rs.filter(r => r.source === 'local');
  const van = loc.filter(r => r.mode === 'vanilla')[0];
  const spec = loc.filter(r => r.mode !== 'vanilla').sort((a, b) => b.tok_per_sec - a.tok_per_sec)[0];
  const cloud = rs.filter(r => r.source !== 'local').sort((a, b) => b.quality - a.quality)[0];
  const nChecks = Object.values(u.rubric || {}).reduce((a, v) => a + (Array.isArray(v) ? v.length : 0), 0);
  const card = (label, r) => r ? `<div class="cmp-card"><div class="t">${label}</div><div class="muted small">${esc(r.model)} · ${esc(r.mode_label || r.mode)}</div>
    <div><span class="score-pill ${qClass(r.quality)}">${fmt(r.quality, 0)}/100</span> · <b>${fmt(r.tok_per_sec)}</b> tok/s · ${r.cost_inr ? inr(r.cost_inr, 3) + '/req' : '₹0 API fee'}</div><pre>${esc(r.output)}</pre></div>`
    : `<div class="cmp-card"><div class="t">${label}</div><div class="muted">Not captured yet.</div></div>`;
  el.innerHTML = `<div class="ex-grid"><div><h3>Sample business document (synthetic)</h3><pre class="doc">${esc(u.user_prompt)}</pre></div>
    <div><h3>${ico((SHORT[u.id] || [])[1] || 'doc')} ${esc(u.title)}</h3><div class="facts">
      <div>Sector</div><div>${esc(u.sector)}</div><div>What the AI does</div><div>${esc(u.description)}</div>
      <div>Output</div><div>${esc(String(u.output_format || '').toUpperCase())}</div><div>Speculative benefit</div><div>${esc(u.expected_spec_benefit)}</div>
      <div>Scoring</div><div>Deterministic 0–100 rubric${nChecks ? ' · ' + nChecks + ' automated checks' : ''}</div></div>
      <div class="row"><button class="btn btn-primary" onclick="tryInWorkspace('${u.id}')">Try it in AI Workspace →</button></div></div></div>
    <h3 style="margin-top:14px">Captured results</h3>
    <div class="cmp">${card('Local · Standard', van)}${card('Local · Speculative', spec)}${card('Cloud / web chat', cloud)}</div>
    ${van && spec && van.tok_per_sec ? `<div class="verdict" style="margin-top:12px"><span class="big">${fmt(spec.tok_per_sec / van.tok_per_sec, 2)}×</span><span>Speculative Decoding speedup on this task (${esc(spec.mode_label)})</span></div>` : ''}`;
}
function tryInWorkspace(id) { showTab('workspace'); setMode('platform', true); selectWsUC(id); }
window.tryInWorkspace = tryInWorkspace;

// ------------------------------------------------------------------ benchmark lab
function benchModesSel() { return $$('#benchModes .chip.on').map(x => x.dataset.mode); }
function updateBenchLabel() {
  const n = S.benchSel.size, m = benchModesSel().length;
  $('#benchRun').innerHTML = ico('play') + `Run ${n}-Case Benchmark${m ? ' × ' + m + ' mode' + (m > 1 ? 's' : '') : ''}`;
  const cfg = S.models.length ? getConfig() : {};
  $('#benchModelInfo').textContent = cfg.model_name ? '· Model: ' + cfg.model_name + ' (change in Setup)' : '';
}
async function runBench() {
  const ucs = S.ucs.filter(u => S.benchSel.has(u.id)).map(u => u.id), modes = benchModesSel();
  if (!ucs.length || !modes.length) return toast('Select at least one use case and one mode', true);
  saveCfg();
  try {
    await api.post('/api/benchmark/start', { use_case_ids: ucs, modes, repeats: +$('#benchRep').value || 1, config: getConfig(), max_tokens: +$('#benchMax').value || 0, temperature: +$('#benchTemp').value || 0, external_url: extURL() });
    toast(`Benchmark started: ${ucs.length} use cases × ${modes.length} modes`);
  } catch (e) { toast(e.message, true); }
}
async function loadResults() {
  try {
    const r = await api.get('/api/results'); S.results = r.results.slice().reverse();
    const modes = [...new Set(S.results.map(x => x.mode))], fmo = $('#fMode').value;
    $('#fMode').innerHTML = '<option value="">All modes</option>' + modes.map(m => `<option value="${m}">${esc(modeLabel(m))}</option>`).join(''); $('#fMode').value = fmo;
    renderResults();
  } catch (e) { toast(e.message, true); }
}
function renderResults() {
  const f = { source: $('#fSource').value, mode: $('#fMode').value, uc: $('#fUC').value };
  const rows = S.results.filter(r => (!f.source || r.source === f.source) && (!f.mode || r.mode === f.mode) && (!f.uc || r.use_case_id === f.uc));
  $('#resTable tbody').innerHTML = rows.map(r => `<tr onclick="showResult('${r.id}')">
    <td>${new Date(r.timestamp).toLocaleString('en-IN', { day: '2-digit', month: 'short', hour: '2-digit', minute: '2-digit' })}</td>
    <td><span class="src src-${r.source}">${r.source}</span> ${esc(r.model)}</td><td style="color:${MODE_COLORS[r.mode] || 'inherit'};font-weight:600">${esc(r.mode_label || r.mode)}</td>
    <td>${esc(shortOf(r.use_case_id, r.use_case_title))}</td><td><b>${fmt(r.tok_per_sec)}</b></td><td>${fmt(r.ttft_ms, 0)}</td>
    <td>${r.error ? '<span class="score-pill q-lo">error</span>' : `<span class="score-pill ${qClass(r.quality)}">${fmt(r.quality, 0)}</span>`}</td>
    <td>${vramTxt(r)}</td><td>${r.cost_inr ? inr(r.cost_inr, 3) : (r.source === 'local' ? '₹0' : '–')}</td>
    <td><button class="btn btn-sm btn-ghost" title="Delete" onclick="event.stopPropagation();deleteResult('${r.id}')"' + ico('x') + '</button></td></tr>`).join('') || '<tr><td colspan="10" class="empty">No results yet. Run the benchmark above.</td></tr>';
  $('#resCount').textContent = `${rows.length} of ${S.results.length} results · saved in results/benchmarks.json`;
}
function showResult(id) {
  const r = S.results.find(x => x.id === id); if (!r) return;
  const uc = S.ucs.find(u => u.id === r.use_case_id);
  const checks = r.score && r.score.checks ? '<table class="tbl"><tr><th>Check</th><th>Credit</th><th>Detail</th></tr>' + r.score.checks.map(c => `<tr><td>${esc(c.id)}</td><td>${c.credit === 1 ? 'Full' : c.credit > 0 ? 'Partial' : 'Missed'}</td><td>${esc(c.detail)}</td></tr>`).join('') + '</table>' : '';
  $('#modalBody').innerHTML = `<h2 style="margin-top:0">${esc(r.use_case_title)} · ${esc(r.mode_label)}</h2>
    <div class="kpis">
      <div class="kpi"><div class="k">Quality</div><div class="v">${fmt(r.quality, 0)}</div></div><div class="kpi"><div class="k">tok/s</div><div class="v">${fmt(r.tok_per_sec)}</div></div>
      <div class="kpi"><div class="k">TTFT</div><div class="v">${fmt(r.ttft_ms, 0)} ms</div></div><div class="kpi"><div class="k">Latency</div><div class="v">${fmt(r.total_ms / 1000, 2)} s</div></div>
      <div class="kpi"><div class="k">Cost</div><div class="v">${r.cost_inr ? inr(r.cost_inr, 4) : '₹0'}</div><div class="sub">${r.cost_inr_per_10k ? inr(r.cost_inr_per_10k) + ' per 10k req' : 'local: electricity only'}</div></div></div>
    <div class="muted small">${esc(r.model)} · ${esc(r.provider)} · ${esc(r.hardware)} · tokens ${r.prompt_tokens}/${r.completion_tokens} · VRAM ${vramTxt(r)}${r.draft_n ? `  · drafted ${r.draft_n}, accepted ${r.draft_accepted} (${fmt(r.acceptance_rate * 100, 0)}%)` : ''}</div>
    ${r.server_command ? `<div class="cmd"><span class="muted small">Server command</span><code>${esc(r.server_command)}</code></div>` : ''}
    ${r.error ? `<p style="color:var(--red)">${esc(r.error)}</p>` : ''}
    <h3>Output</h3><pre>${esc(r.output)}</pre><h3>Rubric</h3><div class="breakdown">${breakdownHTML(r.score)}</div>${checks}
    ${uc ? `<details><summary>Prompt</summary><pre>${esc(uc.system_prompt)}\n\n${esc(uc.user_prompt)}</pre></details>` : ''}`;
  $('#modal').classList.remove('hidden');
}
async function deleteResult(id) { try { await fetch('/api/results/' + id, { method: 'DELETE' }); loadResults(); } catch (e) { toast(e.message, true); } }
Object.assign(window, { showResult, deleteResult });

// ------------------------------------------------------------------ cloud compare
function renderPresets() {
  const sel = $('#clPreset'); if (sel.options.length) return;
  sel.innerHTML = S.presets.map(p => `<option value="${p.id}">${esc(p.label)}</option>`).join('');
  const saved = store.get('cloud', null);
  if (saved) { sel.value = saved.preset || sel.value; $('#clBase').value = saved.base_url; $('#clModel').value = saved.model; $('#clIn').value = saved.in; $('#clOut').value = saved.out; $('#clRate').value = saved.rate || 86; }
  else applyPreset();
  const k = sessionStorage.getItem('zcs.key.' + $('#clBase').value); if (k) { $('#clKey').value = k; $('#clRemember').checked = true; }
  updateCloudEstimate();
}
function applyPreset() {
  const p = S.presets.find(x => x.id === $('#clPreset').value); if (!p) return;
  $('#clBase').value = p.base_url; $('#clModel').value = p.model; $('#clIn').value = p.input_usd_per_1m; $('#clOut').value = p.output_usd_per_1m; $('#clKey').placeholder = p.key_hint || 'API key';
  const k = sessionStorage.getItem('zcs.key.' + p.base_url); $('#clKey').value = k || '';
  if (p.id === 'custom') $('#clp-auto details.opts').open = true;
  saveCloud(); updateCloudEstimate();
}
function saveCloud() { store.set('cloud', { preset: $('#clPreset').value, base_url: $('#clBase').value, model: $('#clModel').value, in: $('#clIn').value, out: $('#clOut').value, rate: $('#clRate').value }); if ($('#clRemember').checked && $('#clKey').value) sessionStorage.setItem('zcs.key.' + $('#clBase').value, $('#clKey').value); else sessionStorage.removeItem('zcs.key.' + $('#clBase').value); }
function cloudConfig() { return { provider: (S.presets.find(x => x.id === $('#clPreset').value) || {}).provider || 'Custom', base_url: $('#clBase').value.trim(), api_key: $('#clKey').value.trim(), model: $('#clModel').value.trim(), input_usd_per_1m: +$('#clIn').value || 0, output_usd_per_1m: +$('#clOut').value || 0, inr_per_usd: +$('#clRate').value || 86 }; }
function updateCloudEstimate() {
  if (!S.ucs.length || !$('#clRate')) return;
  const avgIn = S.ucs.reduce((a, u) => a + (u.system_prompt.length + u.user_prompt.length) / 4, 0) / S.ucs.length, avgOut = 350;
  const c = cloudConfig(); const per = (avgIn / 1e6 * c.input_usd_per_1m + avgOut / 1e6 * c.output_usd_per_1m) * c.inr_per_usd;
  $('#clEst').innerHTML = `Estimated cost: <b>${inr(per, 3)}</b> per request · <b>${inr(per * 10000 * 1.18)}</b> per 10,000 requests incl. 18% GST (≈${fmt(avgIn, 0)} input + ${avgOut} output tokens)`;
}
async function cloudTest() {
  saveCloud(); S._clTestMsg = true; $('#clMsg').textContent = 'Testing…';
  try { const r = await api.post('/api/cloud/test', { config: cloudConfig() }); $('#clMsg').textContent = r.ok ? `Connected · replied in ${fmt(r.latency_ms, 0)} ms` : 'Failed: ' + r.error; } catch (e) { $('#clMsg').textContent = 'Failed: ' + e.message; }
  setTimeout(() => { S._clTestMsg = false; }, 6000);
}
async function cloudRun() {
  saveCloud();
  const c = cloudConfig(); if (!c.api_key && !confirm('No API key entered. Continue anyway (e.g. a local OpenAI-compatible server)?')) return;
  try { await api.post('/api/cloud/run', { config: c, use_case_ids: S.ucs.map(u => u.id) }); toast('Cloud run started on all ' + S.ucs.length + ' use cases'); } catch (e) { toast(e.message, true); }
}
function manualBody() { const c = cloudConfig(); return { use_case_id: S.mnUC, provider: $('#mnProv').value, model: $('#mnModel').value.trim() || $('#mnProv').value.replace(' (web)', ''), output: stripModelMeta($('#mnOut').value).text, latency_s: +$('#mnLat').value || 0, input_usd_per_1m: c.input_usd_per_1m, output_usd_per_1m: c.output_usd_per_1m, inr_per_usd: c.inr_per_usd }; }
async function manualScore() {
  if (!$('#mnOut').value.trim()) return toast('Paste the reply first', true);
  try { const r = await api.post('/api/score', { use_case_id: S.mnUC, output: stripModelMeta($('#mnOut').value).text }); $('#mnResult').innerHTML = `<div class="verdict"><span class="big">${fmt(r.total, 0)}</span><span>/100 quality score (not saved)</span></div><div class="breakdown">${breakdownHTML(r)}</div>`; } catch (e) { toast(e.message, true); }
}
async function manualAdd() {
  if (!$('#mnOut').value.trim()) return toast('Paste the reply first', true);
  try { const r = await api.post('/api/cloud/manual', manualBody()); const s = r.saved[0]; $('#mnResult').innerHTML = `<div class="verdict"><span class="big">${fmt(s.quality, 0)}</span><span><b>/100 · saved to the comparison log</b><br><span class="muted">${esc(s.model)} · same rubric as local runs</span></span></div><div class="breakdown">${breakdownHTML(s.score)}</div>`; toast('Scored & saved'); loadResults(); } catch (e) { toast(e.message, true); }
}

// ------------------------------------------------------------------ charts (Chart.js or SVG fallback), light theme
const INK = '#0F172A', MUTED = '#475569', GRID = '#E2E8F0';
function useChartJs() { return !!window.Chart; }
const bgPlugin = { id: 'bg', beforeDraw(c) { const x = c.ctx; x.save(); x.fillStyle = '#FFFFFF'; x.fillRect(0, 0, c.width, c.height); x.restore(); } };
function drawChart(id, spec) {
  const el = document.getElementById(id); if (!el) return;
  if (S.charts[id]) { try { S.charts[id].destroy(); } catch { } delete S.charts[id]; }
  el._spec = spec;
  if (!spec || spec.empty) { el.innerHTML = `<div class="empty">${esc(spec && spec.emptyMsg || 'No data yet. Run the Benchmark Lab first.')}</div>`; return; }
  if (useChartJs()) { el.innerHTML = ''; const cv = document.createElement('canvas'); el.appendChild(cv); S.charts[id] = new Chart(cv, chartJsConfig(spec)); }
  else el.innerHTML = svgChart(spec, 800, 330);
}
function chartJsConfig(spec) {
  const grid = { color: GRID }, ticks = { color: MUTED };
  const base = { responsive: true, maintainAspectRatio: false, animation: { duration: 400 },
    plugins: { legend: { labels: { color: INK, boxWidth: 12 } }, title: { display: !!spec.title, text: spec.title, color: INK },
      tooltip: { callbacks: spec.type === 'scatter' ? { label: c => `${c.raw.label}: quality ${fmt(c.raw.y)}, ${fmt(c.raw.x)} tok/s${c.raw.cost !== undefined ? ', ' + inr(c.raw.cost) + '/10k req' : ''}` } : {} } },
    scales: { x: { grid, ticks, title: { display: !!spec.xTitle, text: spec.xTitle, color: MUTED } }, y: { grid, ticks, beginAtZero: true, title: { display: !!spec.yTitle, text: spec.yTitle, color: MUTED } } } };
  if (spec.type === 'scatter') return { type: 'bubble', data: { datasets: spec.datasets.map(d => ({ label: d.label, data: d.data, backgroundColor: d.color + '99', borderColor: d.color })) }, options: base, plugins: [bgPlugin] };
  return { type: spec.type, data: { labels: spec.labels, datasets: spec.datasets.map(d => ({ label: d.label, data: d.data, backgroundColor: spec.type === 'line' ? d.color : d.color + 'dd', borderColor: d.color, borderWidth: spec.type === 'line' ? 3 : 1, borderRadius: 4, tension: .25, pointRadius: spec.type === 'line' ? 0 : 3, fill: false, borderDash: d.dash })) }, options: base, plugins: [bgPlugin] };
}
function niceTicks(max, n = 5) {
  if (max <= 0) return [0, 1];
  const raw = max / n, mag = Math.pow(10, Math.floor(Math.log10(raw))), f = raw / mag;
  const step = (f <= 1 ? 1 : f <= 2 ? 2 : f <= 5 ? 5 : 10) * mag;
  const out = []; for (let v = 0; v <= max + step * 0.001; v += step) out.push(+v.toFixed(10)); if (out[out.length - 1] < max) out.push(out[out.length - 1] + step); return out;
}
function tickLabel(v) { return Math.abs(v) >= 1e5 ? (v / 1e5).toFixed(1) + 'L' : Math.abs(v) >= 1000 ? (v / 1000).toFixed(v % 1000 ? 1 : 0) + 'k' : String(+v.toFixed(2)); }
function svgChart(spec, W, H) {
  const P = { l: 64, r: 16, t: spec.title ? 52 : 34, b: spec.type === 'bar' ? 78 : 48 };
  const iw = W - P.l - P.r, ih = H - P.t - P.b;
  let s = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 ${W} ${H}" width="${W}" height="${H}" font-family="Segoe UI,Inter,Arial,sans-serif"><rect width="${W}" height="${H}" fill="#FFFFFF"/>`;
  if (spec.title) s += `<text x="${W / 2}" y="20" fill="${INK}" font-size="14" text-anchor="middle" font-weight="600">${esc(spec.title)}</text>`;
  let lx = P.l; const ly = spec.title ? 38 : 18;
  spec.datasets.forEach(d => { s += `<rect x="${lx}" y="${ly - 9}" width="11" height="11" rx="2" fill="${d.color}"/><text x="${lx + 16}" y="${ly}" fill="${INK}" font-size="11">${esc(d.label)}</text>`; lx += 26 + d.label.length * 6.4; });
  let ymax = 0, xmax = 0;
  if (spec.type === 'scatter') spec.datasets.forEach(d => d.data.forEach(p => { ymax = Math.max(ymax, p.y); xmax = Math.max(xmax, p.x); }));
  else spec.datasets.forEach(d => d.data.forEach(v => { ymax = Math.max(ymax, v || 0); }));
  const yt = niceTicks(ymax), ytop = yt[yt.length - 1] || 1, Y = v => P.t + ih - (v / ytop) * ih;
  yt.forEach(v => { s += `<line x1="${P.l}" x2="${W - P.r}" y1="${Y(v)}" y2="${Y(v)}" stroke="${GRID}"/><text x="${P.l - 8}" y="${Y(v) + 4}" fill="${MUTED}" font-size="10.5" text-anchor="end">${tickLabel(v)}</text>`; });
  if (spec.yTitle) s += `<text transform="translate(14 ${P.t + ih / 2}) rotate(-90)" fill="${MUTED}" font-size="11" text-anchor="middle">${esc(spec.yTitle)}</text>`;
  if (spec.xTitle) s += `<text x="${P.l + iw / 2}" y="${H - 6}" fill="${MUTED}" font-size="11" text-anchor="middle">${esc(spec.xTitle)}</text>`;
  if (spec.type === 'bar') {
    const n = spec.labels.length, gw = iw / n, nd = spec.datasets.length, bw = Math.min(28, gw * 0.8 / nd);
    spec.labels.forEach((lab, i) => {
      const gx = P.l + i * gw + (gw - bw * nd) / 2;
      spec.datasets.forEach((d, j) => { const v = d.data[i] || 0; s += `<rect x="${gx + j * bw}" y="${Y(v)}" width="${bw - 2}" height="${Math.max(0, P.t + ih - Y(v))}" rx="3" fill="${d.color}"><title>${esc(d.label)} · ${esc(lab)}: ${fmt(v, 2)}</title></rect>`; });
      s += `<text transform="translate(${P.l + i * gw + gw / 2} ${P.t + ih + 14}) rotate(-28)" fill="${MUTED}" font-size="10" text-anchor="end">${esc(String(lab).slice(0, 26))}</text>`;
    });
  } else if (spec.type === 'line') {
    const n = spec.labels.length, X = i => P.l + (n > 1 ? i / (n - 1) : 0) * iw;
    spec.datasets.forEach(d => { s += `<polyline fill="none" stroke="${d.color}" stroke-width="3" ${d.dash ? 'stroke-dasharray="6 5"' : ''} points="${d.data.map((v, i) => X(i) + ',' + Y(v || 0)).join(' ')}"/>`; });
    spec.labels.forEach((lab, i) => { if (i % Math.ceil(n / 12) === 0) s += `<text x="${X(i)}" y="${P.t + ih + 16}" fill="${MUTED}" font-size="10" text-anchor="middle">${esc(lab)}</text>`; });
  } else if (spec.type === 'scatter') {
    const xt = niceTicks(xmax), xr = xt[xt.length - 1] || 1, X = v => P.l + v / xr * iw;
    xt.forEach(v => { s += `<text x="${X(v)}" y="${P.t + ih + 16}" fill="${MUTED}" font-size="10.5" text-anchor="middle">${tickLabel(v)}</text>`; });
    spec.datasets.forEach(d => d.data.forEach(p => { s += `<circle cx="${X(p.x)}" cy="${Y(p.y)}" r="${p.r || 7}" fill="${d.color}99" stroke="${d.color}"><title>${esc(p.label)}</title></circle><text x="${X(p.x) + (p.r || 7) + 4}" y="${Y(p.y) + 4}" fill="${INK}" font-size="10">${esc(String(p.label).slice(0, 34))}</text>`; }));
  }
  return s + '</svg>';
}
function downloadPNG(id) {
  const el = document.getElementById(id), name = 'PrivaSpec_' + id + '_' + new Date().toISOString().slice(0, 10) + '.png';
  const save = url => { const a = document.createElement('a'); a.href = url; a.download = name; a.click(); };
  const ch = S.charts[id];
  if (ch) { const old = ch.options.devicePixelRatio; ch.options.devicePixelRatio = 3; ch.resize(); save(ch.toBase64Image('image/png', 1)); ch.options.devicePixelRatio = old; ch.resize(); return; }
  if (!el._spec || el._spec.empty) return toast('Nothing to export yet', true);
  const W = 1600, H = 660, svg = svgChart(el._spec, W, H), img = new Image();
  img.onload = () => { const c = document.createElement('canvas'); c.width = W * 2; c.height = H * 2; const x = c.getContext('2d'); x.scale(2, 2); x.drawImage(img, 0, 0); save(c.toDataURL('image/png')); };
  img.src = 'data:image/svg+xml;charset=utf-8,' + encodeURIComponent(svg);
}

// ------------------------------------------------------------------ explore analytics
async function loadAnalytics() {
  try { S.summary = await api.get('/api/export/summary'); } catch (e) { return toast(e.message, true); }
  const sm = S.summary, groups = sm.groups || [];
  const local = groups.filter(g => g.source === 'local'), remote = groups.filter(g => g.source !== 'local');
  const bestSp = local.filter(g => g.mode !== 'vanilla').sort((a, b) => b.speedup_vs_vanilla - a.speedup_vs_vanilla)[0];
  const avg = (xs, f) => xs.length ? xs.reduce((a, g) => a + f(g), 0) / xs.length : NaN;
  const cheapCloud = remote.filter(g => g.cost_inr_per_10k > 0).sort((a, b) => a.cost_inr_per_10k - b.cost_inr_per_10k)[0];
  $('#kpis').innerHTML = [
    ['Best speculative speedup', bestSp ? fmt(bestSp.speedup_vs_vanilla, 2) + '×' : '–', bestSp ? bestSp.mode_label : 'run Standard + Speculative', 'pos'],
    ['Avg local quality', fmt(avg(local, g => g.avg_quality)), 'deterministic rubric / 100', ''],
    ['Avg cloud quality', fmt(avg(remote, g => g.avg_quality)), remote.length ? remote.length + ' cloud configs' : 'add runs in Cloud Compare', ''],
    ['Cloud cost / 10k requests', cheapCloud ? inr(cheapCloud.cost_inr_per_10k) : '–', 'local API fee: ₹0', ''],
    ['Captured runs', sm.total_runs, groups.length + ' model × mode configs', ''],
  ].map(([k, v, sub, c]) => `<div class="kpi ${c}"><div class="k">${esc(k)}</div><div class="v">${esc(v)}</div><div class="sub">${esc(sub)}</div></div>`).join('');
  $('#sumTable tbody').innerHTML = groups.map(g => `<tr><td><span class="src src-${g.source}">${g.source}</span></td><td>${esc(g.model)}</td><td>${esc(g.mode_label)}</td><td>${g.runs}</td><td><span class="score-pill ${qClass(g.avg_quality)}">${fmt(g.avg_quality)}</span></td><td>${fmt(g.avg_tok_per_sec)}</td><td>${g.speedup_vs_vanilla ? fmt(g.speedup_vs_vanilla, 2) + '×' : '–'}</td><td>${fmt(g.avg_ttft_ms, 0)}</td><td>${g.source === 'local' ? '₹0*' : inr(g.cost_inr_per_10k)}</td></tr>`).join('') || '<tr><td colspan="9" class="muted">No results yet.</td></tr>';
  const per = sm.per_use_case || [], models = [...new Set(per.map(p => p.model))];
  const sel = $('#chModel'), keep = sel.value; sel.innerHTML = models.map(m => `<option>${esc(m)}</option>`).join(''); if (models.includes(keep)) sel.value = keep;
  sel.style.display = models.length > 1 ? '' : 'none';
  drawSpeedChart();
  const ds = {}; groups.forEach(g => { const key = g.source === 'local' ? 'Local (PrivaSpec)' : g.source === 'cloud' ? 'Cloud API' : 'Pasted web chat'; (ds[key] = ds[key] || []).push({ x: g.avg_tok_per_sec, y: g.avg_quality, r: g.source === 'local' ? 8 : Math.min(22, 6 + Math.log10(1 + g.cost_inr_per_10k) * 3), label: g.model + ' · ' + g.mode_label, cost: g.cost_inr_per_10k }); });
  const colors = { 'Local (PrivaSpec)': '#0D6EFD', 'Cloud API': '#1B3A6B', 'Pasted web chat': '#DB2777' };
  drawChart('chartQual', groups.length ? { type: 'scatter', xTitle: 'Speed (tokens/sec)', yTitle: 'Quality (0-100)', datasets: Object.entries(ds).map(([k, v]) => ({ label: k + (k.startsWith('Local') ? '' : ' (bubble size = ₹/10k req)'), data: v, color: colors[k] })) } : { empty: true });
  renderTCO();
}
function drawSpeedChart() {
  const per = (S.summary && S.summary.per_use_case) || [], m = $('#chModel').value;
  const rows = per.filter(p => p.model === m);
  const modes = [...new Set(rows.flatMap(r => Object.keys(r.speedup)))].sort((a, b) => (a === 'vanilla' ? -1 : b === 'vanilla' ? 1 : a.localeCompare(b)));
  if (!rows.length || !modes.length) return drawChart('chartSpeed', { empty: true, emptyMsg: 'Run Standard + at least one Speculative mode in the Benchmark Lab to see per-task speedups.' });
  drawChart('chartSpeed', { type: 'bar', yTitle: 'Speedup vs Standard (×)', labels: rows.map(r => shortOf(r.use_case_id, r.title)), datasets: modes.map(md => ({ label: modeLabel(md), data: rows.map(r => r.speedup[md] || 0), color: MODE_COLORS[md] || '#94A3B8' })) });
}

// ------------------------------------------------------------------ TCO
// [id, label, min, max, step, default, unit, primary]
const TCO_FIELDS = [
  ['team', 'Team size (people using AI)', 1, 200, 1, 10, '', 1],
  ['ppd', 'Prompts per person per day', 5, 500, 5, 40, '', 1],
  ['capex', 'Hardware cost (Dual RTX 3060 PC)', 30000, 400000, 5000, 115000, '₹', 1],
  ['pout', 'Cloud price, output ($/1M tokens)', 0, 80, 0.1, 10, '$', 1],
  ['pin', 'Cloud price, input ($/1M tokens)', 0, 20, 0.05, 2.5, '$', 0],
  ['days', 'Working days per month', 20, 31, 1, 26, '', 0],
  ['tin', 'Avg input tokens / prompt', 200, 8000, 100, 1200, '', 0],
  ['tout', 'Avg output tokens / prompt', 50, 4000, 50, 400, '', 0],
  ['rate', '₹ per USD', 70, 100, 0.5, 86, '₹', 0],
  ['watts', 'Avg system power under load (W)', 60, 1000, 10, 380, '', 0],
  ['hours', 'Active hours per day', 1, 24, 1, 10, '', 0],
  ['kwh', 'Electricity tariff (₹/kWh)', 4, 15, 0.5, 8, '₹', 0],
  ['maint', 'Annual upkeep (₹)', 0, 50000, 1000, 6000, '₹', 0],
];
function renderTCO() {
  const box = $('#tcoInputs');
  if (!box.dataset.init) {
    const saved = store.get('tco', {});
    const sl = ([id, lab, mn, mx, st, def]) => `<div class="slider"><div class="top"><span>${esc(lab)}</span><b id="tv-${id}"></b></div><input type="range" id="t-${id}" min="${mn}" max="${mx}" step="${st}" value="${saved[id] ?? def}"></div>`;
    box.innerHTML = '<select id="t-preset"></select>' + TCO_FIELDS.filter(f => f[7]).map(sl).join('') +
      '<details class="opts"><summary>More assumptions</summary>' + TCO_FIELDS.filter(f => !f[7]).map(sl).join('') + '<label class="chk small"><input type="checkbox" id="t-gst" checked> Add 18% GST on cloud invoices</label></details>';
    box.dataset.init = 1;
    box.addEventListener('input', () => { store.set('tco', Object.fromEntries(TCO_FIELDS.map(([id]) => [id, +$('#t-' + id).value]))); computeTCO(); });
    $('#t-preset').addEventListener('change', e => { const p = S.presets.find(x => x.id === e.target.value); if (p) { $('#t-pin').value = p.input_usd_per_1m; $('#t-pout').value = p.output_usd_per_1m; computeTCO(); } });
  }
  $('#t-preset').innerHTML = '<option value="">Compare against cloud model…</option>' + S.presets.filter(p => p.input_usd_per_1m > 0).map(p => `<option value="${p.id}">${esc(p.label)} ($${p.input_usd_per_1m} / $${p.output_usd_per_1m})</option>`).join('');
  computeTCO();
}
function computeTCO() {
  const v = Object.fromEntries(TCO_FIELDS.map(([id]) => [id, +$('#t-' + id).value]));
  TCO_FIELDS.forEach(([id, , , , , , unit]) => { $('#tv-' + id).textContent = unit === '₹' ? (id === 'rate' || id === 'kwh' ? '₹' + v[id] : inr(v[id])) : unit === '$' ? '$' + v[id] : v[id].toLocaleString('en-IN'); });
  const gst = $('#t-gst').checked ? 1.18 : 1;
  const reqMonth = v.team * v.ppd * v.days;
  const cloudMonth = reqMonth * (v.tin / 1e6 * v.pin + v.tout / 1e6 * v.pout) * v.rate * gst;
  const powerMonth = v.watts / 1000 * v.hours * v.days * v.kwh;
  const localMonth = powerMonth + v.maint / 12;
  const saving = cloudMonth - localMonth, breakEven = saving > 0 ? v.capex / saving : Infinity;
  const months = 36, cloudCum = [], localCum = [], labels = [];
  for (let m = 0; m <= months; m++) { labels.push(m === 0 ? 'Start' : 'M' + m); cloudCum.push(Math.round(cloudMonth * m)); localCum.push(Math.round(v.capex + localMonth * m)); }
  const save3 = cloudCum[months] - localCum[months];
  $('#tcoKpis').innerHTML = [
    ['Cloud API / month', inr(cloudMonth), reqMonth.toLocaleString('en-IN') + ' requests', ''],
    ['PrivaSpec / month', inr(localMonth), 'electricity + upkeep', ''],
    ['Break-even', isFinite(breakEven) ? (breakEven < 1 ? '< 1 month' : 'Month ' + Math.ceil(breakEven)) : 'never', isFinite(breakEven) ? 'hardware pays for itself' : 'cloud cheaper at this volume', isFinite(breakEven) ? 'pos' : 'neg'],
    ['3-year ₹ savings', inr(save3), save3 >= 0 ? 'after hardware cost' : 'cloud cheaper over 3 years', save3 >= 0 ? 'pos' : 'neg'],
  ].map(([k, val, sub, c]) => `<div class="kpi ${c}"><div class="k">${esc(k)}</div><div class="v">${esc(val)}</div><div class="sub">${esc(sub)}</div></div>`).join('');
  drawChart('chartTCO', { type: 'line', yTitle: 'Cumulative cost (₹)', labels, datasets: [{ label: 'Cloud API (cumulative)', data: cloudCum, color: '#B91C1C' }, { label: 'PrivaSpec: hardware + power + upkeep', data: localCum, color: '#0F766E' }] });
}

// ------------------------------------------------------------------ branding, modes, onboarding, wiring
const APP = { name: 'PrivaSpec', tagline: 'Zero-Cloud Speculative Decoding · Affordable Private AI for Indian MSMEs' };
function applyBrand() {
  $$('[data-app=name]').forEach(e => { e.textContent = APP.name; });
  $$('[data-app=tagline]').forEach(e => { e.textContent = APP.tagline; });
  document.title = APP.name + ' · Naveen P S · M.Sc. Data Science · Amity University Jaipur · Minor Project';
}
const GROUP = { workspace: 'platform', explore: 'platform', bench: 'eval', cloud: 'eval' };
function setMode(m, jump) {
  S.mode = m; store.set('mode', m);
  document.body.classList.toggle('mode-platform', m === 'platform'); document.body.classList.toggle('mode-eval', m === 'eval');
  $$('#modeSw button').forEach(b => b.classList.toggle('on', b.dataset.mode === m));
  if (jump) showTab(m === 'platform' ? 'workspace' : 'cloud');
}
function scrollToTCO() {
  let tries = 0;
  const go = () => {
    const el = $('#tcoCard'); tries++;
    if (!el) return;
    el.scrollIntoView({ behavior: 'smooth', block: 'start' });
    el.classList.add('flash'); setTimeout(() => el.classList.remove('flash'), 2600);
    if (tries < 3) setTimeout(go, 700); // re-align after Explore charts and KPIs finish loading
  };
  setTimeout(go, 250);
}
function initOnboard() {
  const ob = $('#onboard');
  $$('#onboard [data-choose]').forEach(c => { c.addEventListener('keydown', e => { if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); c.click(); } }); c.addEventListener('click', () => {
    if ($('#obSkip').checked) store.set('skipOnboard', true);
    ob.classList.add('hidden');
    if (c.dataset.choose === 'savings') { setMode('platform', false); showTab('explore'); scrollToTCO(); }
    else setMode(c.dataset.choose, true);
  }); });
  $$('#modeSw button').forEach(b => b.addEventListener('click', () => setMode(b.dataset.mode, true)));
  $('#obOpen') && $('#obOpen').addEventListener('click', () => ob.classList.remove('hidden'));
  if (store.get('skipOnboard', false) && !location.hash) { ob.classList.add('hidden'); setMode(store.get('mode', 'platform'), true); }
  else if (location.hash) { ob.classList.add('hidden'); setMode(GROUP[location.hash.slice(1)] || store.get('mode', 'platform'), false); }
}
function wire() {
  $('#exportBtn').addEventListener('click', e => { e.stopPropagation(); $('.dropdown').classList.toggle('open'); });
  document.addEventListener('click', () => $('.dropdown').classList.remove('open'));
  $$('#tabs > button').forEach(b => b.addEventListener('click', () => { if (GROUP[b.dataset.tab]) setMode(GROUP[b.dataset.tab], false); }));
  $('#engPill').onclick = () => showTab('setup');
  $('#hwRefresh').onclick = () => loadHardware(true);
  $('#engineDownload').onclick = async () => { try { await api.post('/api/engine/download', { variant: $('#engineVariant').value }); toast('llama.cpp download started'); } catch (e) { toast(e.message, true); } };
  $('#enginePathSet').onclick = async () => { try { const r = await api.post('/api/engine/path', { path: $('#enginePath').value }); toast('Using ' + r.server_path); updatePreview(); } catch (e) { toast(e.message, true); } };
  $('#cmAdd').onclick = async () => {
    try { await api.post('/api/models/custom', { name: $('#cmName').value, hf_spec: $('#cmHF').value, repo: $('#cmRepo').value, file: $('#cmFile').value, local_path: $('#cmLocal').value, vram_gb: +$('#cmVRAM').value || 0, mtp: $('#cmMTP').checked }); toast('Custom model added'); ['#cmName', '#cmHF', '#cmRepo', '#cmFile', '#cmLocal', '#cmVRAM'].forEach(s => $(s).value = ''); loadCatalog(); } catch (e) { toast(e.message, true); }
  };
  Object.values(CFG_FIELDS).forEach(sel => $(sel).addEventListener('change', () => { saveCfg(); updatePreview(); updateBenchLabel(); }));
  $('#cfgExtra').addEventListener('input', updatePreview); $('#cfgExt').addEventListener('change', saveCfg);
  $('#srvStart').onclick = startServer; $('#srvStop').onclick = stopServer;
  // workspace
  $('#wsToggle').onclick = () => { const h = $('#wsEditor').classList.toggle('hidden'); $('#wsToggle').textContent = h ? 'View / Edit Sample Input' : 'Hide Sample Input'; };
  $('#wsCustom').onclick = wsCustomPrompt;
  $('#wsClear').onclick = () => { $('#thread').innerHTML = '<div class="welcome" id="welcome"><div class="w-ic">' + ico('chat', 'lg') + '</div><b>Conversation cleared.</b><span>Pick an industry task above and press Send.</span></div>'; };
  $$('#wsMode button').forEach(b => b.onclick = () => { S.wsMode = b.dataset.m; $$('#wsMode button').forEach(x => x.classList.toggle('on', x === b)); });
  $('#wsSend').onclick = wsSend;
  $('#wsAsk').addEventListener('keydown', e => { if (e.key === 'Enter' && (e.ctrlKey || e.metaKey)) wsSend(); });
  // benchmark
  $('#ucAll').onclick = () => { S.benchSel = new Set(S.ucs.map(u => u.id)); renderUCGrid('#benchCards', 'bench'); updateBenchLabel(); };
  $('#ucNone').onclick = () => { S.benchSel = new Set(); renderUCGrid('#benchCards', 'bench'); updateBenchLabel(); };
  $('#benchModes').addEventListener('click', e => { const c = e.target.closest('.chip'); if (c) { c.classList.toggle('on'); updateBenchLabel(); } });
  $('#benchRun').onclick = runBench;
  $('#benchPause').onclick = () => api.post('/api/benchmark/pause', {});
  $('#benchResume').onclick = () => api.post('/api/benchmark/resume', {});
  $('#benchStop').onclick = () => api.post('/api/benchmark/stop', {});
  ['#fSource', '#fMode', '#fUC'].forEach(s => $(s).addEventListener('change', renderResults));
  $('#resRefresh').onclick = loadResults;
  $('#resClear').onclick = async () => { if (!confirm('Delete ALL captured results? Export first if needed.')) return; await api.post('/api/results/clear', {}); loadResults(); };
  // cloud
  $$('#clTabs button').forEach(b => b.onclick = () => { $$('#clTabs button').forEach(x => x.classList.toggle('on', x === b)); $('#clp-auto').classList.toggle('hidden', b.dataset.p !== 'auto'); $('#clp-paste').classList.toggle('hidden', b.dataset.p !== 'paste'); });
  $('#clPreset').onchange = applyPreset;
  ['#clBase', '#clModel', '#clIn', '#clOut', '#clRate', '#clKey', '#clRemember'].forEach(s => $(s).addEventListener('change', () => { saveCloud(); updateCloudEstimate(); }));
  $('#clTest').onclick = cloudTest; $('#clRun').onclick = cloudRun; $('#clStop').onclick = () => api.post('/api/cloud/stop', {});
  $('#mnScore').onclick = manualScore; $('#mnAdd').onclick = manualAdd;
  ['input', 'paste', 'change'].forEach(ev => $('#mnOut').addEventListener(ev, () => setTimeout(detectModelMeta, 0)));
  // explore
  $('#chModel').onchange = drawSpeedChart;
  $$('[data-png]').forEach(b => b.onclick = () => downloadPNG(b.dataset.png));
  $('#modalX').onclick = () => $('#modal').classList.add('hidden');
  $('#modal').addEventListener('click', e => { if (e.target.id === 'modal') $('#modal').classList.add('hidden'); });
  document.addEventListener('keydown', e => { if (e.key === 'Escape') $('#modal').classList.add('hidden'); });
}
async function init() {
  applyBrand(); wire(); initTabs(); loadCfg(); initOnboard();
  try { await Promise.all([loadCatalog(), loadUseCases()]); } catch (e) { toast('Failed to load: ' + e.message, true); }
  loadHardware(false); loadEngine(false); loadResults(); startEvents();
  setInterval(() => { if ($('#tab-setup').classList.contains('active')) loadHardware(false); }, 15000);
  if (!window.Chart && !window.__chartFailed) { const t = setInterval(() => { if (window.Chart || window.__chartFailed) { clearInterval(t); if ($('#tab-explore').classList.contains('active')) loadAnalytics(); } }, 500); setTimeout(() => clearInterval(t), 10000); }
}
document.addEventListener('DOMContentLoaded', init);
