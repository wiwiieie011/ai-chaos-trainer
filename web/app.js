/* ────────────────────────────────────────────────────────────────
   AI Chaos Trainer — frontend logic (Vanilla JS)
   ──────────────────────────────────────────────────────────────── */

'use strict';

// ── API base: если открывают через file:// — стучимся на localhost:8080
const API_BASE = (location.protocol === 'file:') ? 'http://localhost:8080' : '';

// ── Глобальное состояние ─────────────────────────────────────────
const state = {
  userName: '',
  scenarios: [],
  session: null,      // { id, scenarioId, scenario, health, hintsUsed, startedAt, extraLogsUnlocked }
  timerHandle: null,
  chartHandle: null,
};

// ────────────────────────────────────────────────────────────────
// Утилиты
// ────────────────────────────────────────────────────────────────

function $(sel) { return document.querySelector(sel); }
function $$(sel) { return Array.from(document.querySelectorAll(sel)); }

async function api(path, { method = 'GET', body } = {}) {
  const opts = {
    method,
    headers: { 'Content-Type': 'application/json' },
  };
  if (body !== undefined) opts.body = JSON.stringify(body);
  const res = await fetch(API_BASE + path, opts);
  let data = {};
  try { data = await res.json(); } catch { /* not json */ }
  if (!res.ok) throw new Error(data.error || `HTTP ${res.status}`);
  return data;
}

function toast(message, kind = 'info') {
  const colors = {
    info:    'bg-ink-700 border-ink-500 text-gray-200',
    success: 'bg-emerald-500/15 border-emerald-500/50 text-emerald-300',
    error:   'bg-red-500/15 border-red-500/50 text-red-300',
    warn:    'bg-amber-500/15 border-amber-500/50 text-amber-300',
  };
  const el = document.createElement('div');
  el.className = `border rounded px-4 py-3 text-sm shadow-lg max-w-sm ${colors[kind] || colors.info}`;
  el.textContent = message;
  $('#toast-container').appendChild(el);
  setTimeout(() => { el.style.transition = 'opacity .4s'; el.style.opacity = '0'; }, 3200);
  setTimeout(() => el.remove(), 3700);
}

function esc(s) {
  return String(s)
    .replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;').replace(/'/g, '&#39;');
}

function fmtTime(sec) {
  sec = Math.max(0, Math.floor(sec));
  const m = String(Math.floor(sec / 60)).padStart(2, '0');
  const s = String(sec % 60).padStart(2, '0');
  return `${m}:${s}`;
}

function badgeClass(category) {
  const map = {
    Backend:  'bg-blue-500/15 text-blue-300 border-blue-500/40',
    SQL:      'bg-violet-500/15 text-violet-300 border-violet-500/40',
    Security: 'bg-rose-500/15 text-rose-300 border-rose-500/40',
  };
  return map[category] || 'bg-gray-500/15 text-gray-300 border-gray-500/40';
}

function diffClass(d) {
  const map = {
    Junior: 'bg-emerald-500/15 text-emerald-300 border-emerald-500/40',
    Middle: 'bg-amber-500/15 text-amber-300 border-amber-500/40',
    Senior: 'bg-red-500/15 text-red-300 border-red-500/40',
  };
  return map[d] || 'bg-gray-500/15 text-gray-300 border-gray-500/40';
}

// ────────────────────────────────────────────────────────────────
// Пользователь
// ────────────────────────────────────────────────────────────────

function initUserName() {
  const saved = localStorage.getItem('chaos_username') || '';
  const input = $('#user-name-input');
  input.value = saved;
  state.userName = saved;

  input.addEventListener('change', () => {
    const v = input.value.trim();
    state.userName = v;
    localStorage.setItem('chaos_username', v);
    refreshStats();
  });

  if (!saved) {
    const auto = 'dev-' + Math.random().toString(36).slice(2, 6);
    input.value = auto;
    input.dispatchEvent(new Event('change'));
  }
}

// ────────────────────────────────────────────────────────────────
// Экран 1: список сценариев + статистика
// ────────────────────────────────────────────────────────────────

async function loadScenarios() {
  $('#scenarios-loading').classList.remove('hidden');
  $('#scenarios-empty').classList.add('hidden');
  $('#scenarios-list').innerHTML = '';

  try {
    const data = await api('/api/scenarios');
    state.scenarios = data.scenarios || [];
  } catch (e) {
    $('#scenarios-loading').classList.add('hidden');
    toast('Не удалось загрузить сценарии: ' + e.message, 'error');
    return;
  } finally {
    $('#scenarios-loading').classList.add('hidden');
  }

  const list = $('#scenarios-list');
  if (!state.scenarios.length) {
    $('#scenarios-empty').classList.remove('hidden');
    return;
  }

  for (const sc of state.scenarios) {
    const card = document.createElement('button');
    card.type = 'button';
    card.className = 'text-left bg-ink-800 hover:bg-ink-700 border border-ink-600 hover:border-accent rounded-lg p-5 transition group';
    card.innerHTML = `
      <div class="flex items-start justify-between gap-3 mb-3">
        <div class="flex flex-wrap gap-2">
          <span class="text-[10px] uppercase tracking-widest font-semibold px-2 py-0.5 rounded border ${badgeClass(sc.category)}">${esc(sc.category)}</span>
          <span class="text-[10px] uppercase tracking-widest font-semibold px-2 py-0.5 rounded border ${diffClass(sc.difficulty)}">${esc(sc.difficulty)}</span>
          ${sc.is_generated ? '<span class="text-[10px] uppercase tracking-widest font-semibold px-2 py-0.5 rounded border bg-cyan-500/15 text-cyan-300 border-cyan-500/40">AI</span>' : ''}
        </div>
        <span class="text-ink-500 group-hover:text-accent transition text-xl">→</span>
      </div>
      <h3 class="text-base font-semibold text-gray-100 mb-2">${esc(sc.title)}</h3>
      <p class="text-sm text-gray-400 leading-snug line-clamp-3">${esc(sc.description)}</p>
    `;
    card.addEventListener('click', () => startSession(sc.id));
    list.appendChild(card);
  }
}

async function refreshStats() {
  if (!state.userName) {
    $('#stat-total').textContent = '—';
    $('#stat-solved').textContent = '—';
    $('#stat-avg').textContent = '—';
    $('#stat-by-category').innerHTML = '';
    $('#stat-weak').classList.add('hidden');
    return;
  }
  try {
    const s = await api('/api/stats?user=' + encodeURIComponent(state.userName));
    $('#stat-total').textContent = s.total_attempts ?? 0;
    $('#stat-solved').textContent = s.solved_count ?? 0;
    $('#stat-avg').textContent = (s.average_score ?? 0).toFixed(1);

    const byCat = $('#stat-by-category');
    byCat.innerHTML = '';
    if (Array.isArray(s.by_category) && s.by_category.length) {
      for (const c of s.by_category) {
        const row = document.createElement('div');
        row.className = 'flex items-center justify-between text-xs';
        row.innerHTML = `
          <span class="text-gray-400">${esc(c.category)}</span>
          <span class="font-mono">
            <span class="text-emerald-400">${c.solved}</span>
            <span class="text-gray-600">/</span>
            <span class="text-gray-300">${c.attempts}</span>
            <span class="text-gray-500 ml-2">${(c.avg_score ?? 0).toFixed(0)}%</span>
          </span>
        `;
        byCat.appendChild(row);
      }
    }

    const weak = $('#stat-weak');
    if (Array.isArray(s.weak_categories) && s.weak_categories.length) {
      weak.classList.remove('hidden');
      $('#stat-weak-list').innerHTML = s.weak_categories.map(c =>
        `<span class="text-[10px] uppercase tracking-widest font-semibold px-2 py-0.5 rounded border bg-amber-500/15 text-amber-300 border-amber-500/40">${esc(c)}</span>`
      ).join('');
    } else {
      weak.classList.add('hidden');
    }
  } catch (e) {
    toast('Статистика недоступна: ' + e.message, 'warn');
  }
}

// ────────────────────────────────────────────────────────────────
// Старт сессии
// ────────────────────────────────────────────────────────────────

async function startSession(scenarioId) {
  if (!state.userName) {
    toast('Сначала введи своё имя в шапке', 'warn');
    $('#user-name-input').focus();
    return;
  }

  try {
    const data = await api('/api/sessions/start', {
      method: 'POST',
      body: { scenario_id: scenarioId, user_name: state.userName },
    });

    state.session = {
      id: data.session_id,
      scenarioId: data.scenario.id,
      scenario: data.scenario,
      health: data.health ?? 100,
      hintsUsed: 0,
      startedAt: new Date(data.started_at),
      extraLogsUnlocked: false,
      solved: false,
    };

    showConsole();
    renderConsoleStart(data);
  } catch (e) {
    toast('Не удалось стартовать сессию: ' + e.message, 'error');
  }
}

// ────────────────────────────────────────────────────────────────
// Экран 2: пульт дежурного
// ────────────────────────────────────────────────────────────────

function showConsole() {
  $('#screen-missions').classList.add('hidden');
  $('#screen-console').classList.remove('hidden');
}

function showMissions() {
  $('#screen-console').classList.add('hidden');
  $('#screen-missions').classList.remove('hidden');
  stopTimer();
  stopChart();
  state.session = null;
  loadScenarios();
  refreshStats();
}

function renderConsoleStart(data) {
  const sc = data.scenario;

  // header
  $('#server-status').textContent = 'CRITICAL';
  $('#server-status').className = 'text-lg font-bold text-red-400 pulse-critical';
  setHealth(data.health ?? 100);

  // метрики
  const baseline = sc.initial_metrics && Number(sc.initial_metrics.cpu) > 0
    ? {
        cpu: sc.initial_metrics.cpu,
        latency: sc.initial_metrics.latency,
        normalCpu: sc.initial_metrics.normal_cpu,
        normalLatency: sc.initial_metrics.normal_latency,
      }
    : baselineMetricsFor(sc);
  $('#editor-lang').textContent = (sc.category === 'SQL') ? 'sql' : (sc.broken_code.includes('func ') ? 'go' : 'sql');
  $('#metric-cpu').textContent = baseline.cpu + '%';
  $('#metric-cpu').className = 'text-red-400';
  $('#metric-lat').textContent = baseline.latency + 'ms';
  $('#metric-lat').className = 'text-red-400';

  // логи
  const term = $('#log-terminal');
  term.innerHTML = '';
  appendLogs(sc.initial_logs || []);
  updateLogsCount();

  // код
  const editor = $('#code-editor');
  editor.value = sc.broken_code || '';
  updateGutter();
  editor.addEventListener('input', onEditorInput);
  editor.addEventListener('scroll', syncGutterScroll);
  $('#editor-status').textContent = 'edited: 0';

  // deep logs button
  const btnDeep = $('#btn-deep-logs');
  btnDeep.disabled = false;
  btnDeep.innerHTML = '🔍 Запросить глубокие логи (−10% health)';
  btnDeep.classList.remove('opacity-50');

  // чат
  $('#chat-messages').innerHTML = '';
  addChatMessage('assistant', sc.initial_greeting ||
    `Привет! Я твой ИИ-напарник. Инцидент: «${sc.title}». ` +
    `Опиши, что видишь в логах — начнём с гипотезы.`
  );
  $('#hints-count').textContent = 'hints: 0';

  // таймер
  startTimer();

  // график
  startChart(baseline);
}

function baselineMetricsFor(sc) {
  // примерно, по типу сценария
  if (sc.category === 'SQL') {
    return { cpu: 88, latency: 4200, normalCpu: 30, normalLatency: 110 };
  }
  if (sc.category === 'Security') {
    return { cpu: 55, latency: 320, normalCpu: 30, normalLatency: 110 };
  }
  // Backend: утечка памяти / горутин
  return { cpu: 94, latency: 680, normalCpu: 28, normalLatency: 120 };
}

// ── HEALTH ───────────────────────────────────────────────────────

function setHealth(value) {
  const h = Math.max(0, Math.min(100, Math.round(value)));
  if (state.session) state.session.health = h;

  const bar = $('#health-bar');
  const lbl = $('#health-value');
  bar.style.width = h + '%';
  lbl.textContent = h + '%';

  let cls = 'bg-red-500';
  let statusText = 'CRITICAL';
  let statusCls = 'text-lg font-bold text-red-400 pulse-critical';

  if (h > 60) {
    cls = 'bg-emerald-500';
    statusText = 'RECOVERED';
    statusCls = 'text-lg font-bold text-emerald-400';
  } else if (h > 30) {
    cls = 'bg-amber-500';
    statusText = 'DEGRADED';
    statusCls = 'text-lg font-bold text-amber-400';
  }
  bar.className = `health-bar h-full ${cls}`;

  const st = $('#server-status');
  st.textContent = statusText;
  st.className = statusCls;

  if (h <= 0 && state.session && !state.session.solved) {
    toast('Сервер упал. Инцидент провален — сессия закрыта.', 'error');
    setTimeout(() => showMissions(), 1200);
  }
}

// ── ТАЙМЕР ───────────────────────────────────────────────────────

function startTimer() {
  stopTimer();
  const tick = () => {
    if (!state.session) return;
    const elapsed = Math.floor((Date.now() - state.session.startedAt.getTime()) / 1000);
    $('#timer').textContent = fmtTime(elapsed);
  };
  tick();
  state.timerHandle = setInterval(tick, 1000);
}

function stopTimer() {
  if (state.timerHandle) { clearInterval(state.timerHandle); state.timerHandle = null; }
}

// ── ЛОГИ ─────────────────────────────────────────────────────────

function classifyLog(line) {
  const up = line.toUpperCase();
  if (up.includes('ERROR') || up.includes('FATAL') || up.includes('OOMKILLED')) return 'error';
  if (up.includes('WARN')) return 'warn';
  if (up.includes('INFO')) return 'info';
  return 'debug';
}

function appendLogs(lines) {
  const term = $('#log-terminal');
  for (const raw of lines) {
    const kind = classifyLog(raw);
    const el = document.createElement('div');
    el.className = 'log-line whitespace-pre-wrap break-all ' + kind;
    el.textContent = raw;
    term.appendChild(el);
  }
  term.scrollTop = term.scrollHeight;
}

function updateLogsCount() {
  const n = $('#log-terminal').children.length;
  $('#logs-count').textContent = `· ${n} lines`;
}

// ── РЕДАКТОР С НУМЕРАЦИЕЙ ────────────────────────────────────────

function updateGutter() {
  const editor = $('#code-editor');
  const gutter = $('#editor-gutter');
  const count = editor.value.split('\n').length;
  let out = '';
  for (let i = 1; i <= count; i++) out += i + '\n';
  gutter.textContent = out;
}

function syncGutterScroll() {
  const editor = $('#code-editor');
  $('#editor-gutter').scrollTop = editor.scrollTop;
}

function onEditorInput() {
  updateGutter();
  const sc = state.session?.scenario;
  if (!sc) return;
  const changed = $('#code-editor').value !== (sc.broken_code || '');
  $('#editor-status').textContent = changed ? 'edited ✎' : 'edited: 0';
  $('#editor-status').className = changed
    ? 'text-[10px] text-amber-400 font-mono'
    : 'text-[10px] text-gray-500 font-mono';
}

// ── ЧАТ ──────────────────────────────────────────────────────────

function addChatMessage(role, text) {
  const box = $('#chat-messages');
  const wrap = document.createElement('div');
  const isUser = role === 'user';
  wrap.className = isUser ? 'flex justify-end' : 'flex justify-start';

  const bubble = document.createElement('div');
  bubble.className =
    'chat-msg max-w-[90%] rounded-lg px-3 py-2 text-xs leading-relaxed whitespace-pre-wrap ' +
    (isUser
      ? 'bg-accent/15 border border-accent/40 text-cyan-100'
      : 'bg-ink-700 border border-ink-500 text-gray-200');
  bubble.textContent = text;
  wrap.appendChild(bubble);
  box.appendChild(wrap);
  box.scrollTop = box.scrollHeight;
}

async function askMentor(message) {
  if (!state.session) return;
  addChatMessage('user', message);

  const btn = $('#btn-send-hint');
  btn.disabled = true;
  try {
    const data = await api(`/api/sessions/${state.session.id}/hint`, {
      method: 'POST',
      body: {
        message,
        logs: Array.from($('#log-terminal').querySelectorAll('.log-line'), line => line.textContent),
        editor_code: $('#code-editor').value,
        metrics: {
          status: $('#server-status').textContent,
          cpu: Number.parseFloat($('#metric-cpu').textContent) || 0,
          latency: Number.parseFloat($('#metric-lat').textContent) || 0,
        },
      },
    });
    addChatMessage('assistant', data.reply || '…');
    state.session.hintsUsed = data.hints_used ?? state.session.hintsUsed + 1;
    $('#hints-count').textContent = 'hints: ' + state.session.hintsUsed;
    setHealth(data.new_health);
  } catch (e) {
    addChatMessage('assistant', '⚠ Напарник недоступен: ' + e.message);
    toast('Напарник недоступен', 'error');
  } finally {
    btn.disabled = false;
  }
}

// ── DEEP LOGS ────────────────────────────────────────────────────

async function requestDeepLogs() {
  if (!state.session) return;
  const btn = $('#btn-deep-logs');
  btn.disabled = true;
  try {
    const data = await api(`/api/sessions/${state.session.id}/logs`, { method: 'POST' });
    appendLogs(data.hidden_logs || []);
    updateLogsCount();
    setHealth(data.new_health);
    state.session.extraLogsUnlocked = true;
    btn.innerHTML = '✓ Глубокие логи получены';
    btn.classList.add('opacity-50');
    toast(data.message || 'Получены глубокие логи', 'warn');
  } catch (e) {
    btn.disabled = false;
    toast('Не удалось получить логи: ' + e.message, 'error');
  }
}

// ── SUBMIT ───────────────────────────────────────────────────────

async function submitSolution() {
  if (!state.session) return;
  const solution = $('#code-editor').value.trim();
  if (solution.length < 10) {
    toast('Фикс слишком короткий (минимум 10 символов)', 'warn');
    return;
  }
  const btn = $('#btn-submit');
  btn.disabled = true;
  btn.textContent = '⏳ Проверяем…';
  try {
    const data = await api(`/api/sessions/${state.session.id}/submit`, {
      method: 'POST',
      body: { solution },
    });
    state.session.solved = !!data.is_success;
    setHealth(data.new_health);
    if (data.is_success) {
      // график падает в норму
      chartToNormal();
    }
    showPostMortem(data);
  } catch (e) {
    toast('Ошибка проверки: ' + e.message, 'error');
  } finally {
    btn.disabled = false;
    btn.textContent = '🚀 Применить патч в прод';
  }
}

// ── POST-MORTEM ──────────────────────────────────────────────────

function showPostMortem(data) {
  const pm = data.post_mortem || {};

  const header = $('#pm-header');
  const title = $('#pm-title');
  const subtitle = $('#pm-subtitle');
  const score = $('#pm-score');

  if (data.is_success) {
    header.className = 'px-6 py-4 border-b border-ink-600 flex items-center justify-between bg-emerald-500/10';
    title.textContent = '✅ Инцидент разрешён';
    title.className = 'text-xl font-bold text-emerald-300';
    score.className = 'text-3xl font-bold text-emerald-400';
  } else {
    header.className = 'px-6 py-4 border-b border-ink-600 flex items-center justify-between bg-red-500/10';
    title.textContent = '❌ Инцидент не устранён';
    title.className = 'text-xl font-bold text-red-300';
    score.className = 'text-3xl font-bold text-red-400';
  }
  subtitle.textContent = `Время в инциденте: ${fmtTime(data.time_spent_sec || 0)} · Health: ${data.new_health}%`;
  score.textContent = `${data.score ?? 0} / 100`;

  $('#pm-verdict').textContent = data.detailed_review || '—';
  $('#pm-broken').textContent = pm.broken_code || '—';
  $('#pm-reference').textContent = pm.reference_fix || '—';
  $('#pm-user-solution').textContent = pm.user_solution || '—';
  $('#pm-explanation').textContent = pm.explanation || '—';

  const lessons = $('#pm-lessons');
  lessons.innerHTML = '';
  for (const l of pm.lessons_learned || []) {
    const li = document.createElement('li');
    li.textContent = l;
    lessons.appendChild(li);
  }

  $('#modal-postmortem').classList.remove('hidden');
  stopTimer();
}

function closePostMortem() {
  $('#modal-postmortem').classList.add('hidden');
}

// ────────────────────────────────────────────────────────────────
// График CPU / Latency (Canvas)
// ────────────────────────────────────────────────────────────────

const chart = {
  cpu: 30, cpuTarget: 30,
  lat: 110, latTarget: 110,
  history: [],       // [{cpu, lat}]
  raf: null,
  lastSample: 0,
};

function startChart(baseline) {
  stopChart();
  chart.cpu = baseline.cpu;
  chart.lat = baseline.latency;
  chart.cpuTarget = baseline.cpu;
  chart.latTarget = baseline.latency;
  chart.history = Array(60).fill(0).map(() => ({ cpu: baseline.cpu, lat: baseline.latency }));
  chart.lastSample = 0;

  const canvas = $('#metrics-chart');
  const ctx = canvas.getContext('2d');

  const loop = (ts) => {
    // ресайз под контейнер
    const dpr = window.devicePixelRatio || 1;
    const rect = canvas.getBoundingClientRect();
    if (canvas.width !== Math.floor(rect.width * dpr) ||
        canvas.height !== Math.floor(rect.height * dpr)) {
      canvas.width = Math.floor(rect.width * dpr);
      canvas.height = Math.floor(rect.height * dpr);
    }

    // плавное приближение к целям
    chart.cpu += (chart.cpuTarget - chart.cpu) * 0.06;
    chart.lat += (chart.latTarget - chart.lat) * 0.06;

    // сэмпл в историю примерно раз в 100 мс
    if (ts - chart.lastSample > 100) {
      chart.history.push({ cpu: chart.cpu, lat: chart.lat });
      if (chart.history.length > 60) chart.history.shift();
      chart.lastSample = ts;

      // метрики в топбаре
      const cpuEl = $('#metric-cpu');
      const latEl = $('#metric-lat');
      if (cpuEl && latEl) {
        cpuEl.textContent = Math.round(chart.cpu) + '%';
        latEl.textContent = Math.round(chart.lat) + 'ms';
        const cpuHot = chart.cpu > 60;
        const latHot = chart.lat > 500;
        cpuEl.className = cpuHot ? 'text-red-400' : 'text-emerald-400';
        latEl.className = latHot ? 'text-red-400' : 'text-emerald-400';
      }
    }

    drawChart(ctx, canvas.width, canvas.height, dpr);
    chart.raf = requestAnimationFrame(loop);
  };

  chart.raf = requestAnimationFrame(loop);
}

function stopChart() {
  if (chart.raf) { cancelAnimationFrame(chart.raf); chart.raf = null; }
}

function chartToNormal() {
  const sc = state.session?.scenario;
  const base = sc ? baselineMetricsFor(sc) : { normalCpu: 30, normalLatency: 110 };
  chart.cpuTarget = base.normalCpu;
  chart.latTarget = base.normalLatency;
}

function drawChart(ctx, W, H, dpr) {
  ctx.clearRect(0, 0, W, H);

  // сетка
  ctx.strokeStyle = 'rgba(255,255,255,0.05)';
  ctx.lineWidth = 1;
  for (let i = 1; i < 4; i++) {
    const y = (H / 4) * i;
    ctx.beginPath();
    ctx.moveTo(0, y);
    ctx.lineTo(W, y);
    ctx.stroke();
  }

  const pts = chart.history;
  if (pts.length < 2) return;
  const step = W / (pts.length - 1);

  // CPU (0..100) — нормируем по высоте
  drawLine(ctx, pts, step, H, 'cpu', 0, 100, 'rgba(34,211,238,0.9)', 'rgba(34,211,238,0.15)');
  // Latency (0..5000ms)
  drawLine(ctx, pts, step, H, 'lat', 0, 5000, 'rgba(244,114,182,0.9)', 'rgba(244,114,182,0.12)');

  // legend
  ctx.font = `${10 * dpr}px ui-monospace, monospace`;
  ctx.fillStyle = 'rgba(34,211,238,1)';
  ctx.fillText('CPU', 10 * dpr, 14 * dpr);
  ctx.fillStyle = 'rgba(244,114,182,1)';
  ctx.fillText('Latency', 50 * dpr, 14 * dpr);
}

function drawLine(ctx, pts, step, H, key, min, max, stroke, fill) {
  const y = (v) => {
    const t = Math.max(0, Math.min(1, (v - min) / (max - min)));
    return H - t * (H - 8) - 4; // небольшой отступ
  };

  // fill
  ctx.beginPath();
  ctx.moveTo(0, H);
  for (let i = 0; i < pts.length; i++) {
    ctx.lineTo(i * step, y(pts[i][key]));
  }
  ctx.lineTo((pts.length - 1) * step, H);
  ctx.closePath();
  ctx.fillStyle = fill;
  ctx.fill();

  // stroke
  ctx.beginPath();
  for (let i = 0; i < pts.length; i++) {
    const x = i * step;
    const yy = y(pts[i][key]);
    if (i === 0) ctx.moveTo(x, yy);
    else ctx.lineTo(x, yy);
  }
  ctx.strokeStyle = stroke;
  ctx.lineWidth = 2;
  ctx.stroke();
}

// ────────────────────────────────────────────────────────────────
// Модалка генерации
// ────────────────────────────────────────────────────────────────

function openGenerateModal() { $('#modal-generate').classList.remove('hidden'); }
function closeGenerateModal() { $('#modal-generate').classList.add('hidden'); }

async function generateScenario() {
  const topic = $('#gen-topic').value.trim() || 'Backend performance';
  const difficulty = $('#gen-difficulty').value;
  const btn = $('#btn-gen-submit');
  btn.disabled = true;
  btn.textContent = '⏳ Генерируем…';
  try {
    await api('/api/scenarios/generate', {
      method: 'POST',
      body: { topic, difficulty },
    });
    toast('Новый инцидент добавлен в список', 'success');
    closeGenerateModal();
    loadScenarios();
  } catch (e) {
    toast('Не удалось сгенерировать: ' + e.message, 'error');
  } finally {
    btn.disabled = false;
    btn.textContent = 'Сгенерировать';
  }
}

// ────────────────────────────────────────────────────────────────
// Инициализация
// ────────────────────────────────────────────────────────────────

function bindEvents() {
  $('#btn-open-generate').addEventListener('click', openGenerateModal);
  $('#btn-gen-cancel').addEventListener('click', closeGenerateModal);
  $('#btn-gen-submit').addEventListener('click', generateScenario);

  $('#btn-refresh-stats').addEventListener('click', refreshStats);

  $('#btn-back').addEventListener('click', () => {
    if (state.session && !state.session.solved && state.session.health > 0) {
      if (!confirm('Покинуть инцидент? Текущий прогресс сессии будет потерян.')) return;
    }
    showMissions();
  });

  $('#btn-deep-logs').addEventListener('click', requestDeepLogs);
  $('#btn-submit').addEventListener('click', submitSolution);

  $('#chat-form').addEventListener('submit', (e) => {
    e.preventDefault();
    const input = $('#chat-input');
    const msg = input.value.trim();
    if (!msg) return;
    input.value = '';
    askMentor(msg);
  });

  $('#btn-pm-next').addEventListener('click', () => {
    closePostMortem();
    showMissions();
  });

  // Enter в чате не должен перезагружать страницу — уже обработано формой.

  // Esc закрывает модалки
  document.addEventListener('keydown', (e) => {
    if (e.key === 'Escape') {
      closeGenerateModal();
      if (!$('#modal-postmortem').classList.contains('hidden')) {
        closePostMortem();
        showMissions();
      }
    }
  });
}

async function init() {
  initUserName();
  bindEvents();

  $('#header-status').textContent = 'v0.1 · MVP';
  loadScenarios();
  refreshStats();
}

document.addEventListener('DOMContentLoaded', init);