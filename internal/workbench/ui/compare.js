import { get, runCompare } from './compare-http.js';
import { download } from './download.js';

const byId = id => document.getElementById(id);
const statusEl = byId('status');
const requestEl = byId('request');
const resultEl = byId('result');
const report = document.createElement('div');
report.id = 'report';
resultEl.appendChild(report);

const REF_COLORS = ['#7fd1ff', '#8be0a4', '#c9a7ff', '#ff9ecb', '#ffd479', '#9ef0e6'];
const TEST_COLOR = '#ffcf6e';

let state = null;
let lastOutput = null;
let revision = 0;

const setStatus = (msg, error = false) => {
  statusEl.textContent = msg;
  statusEl.className = `status-msg${error ? ' error' : ''}`;
};

const clone = v => JSON.parse(JSON.stringify(v));

function serialize() {
  requestEl.value = JSON.stringify(state, null, 2);
}

function readEditorJSON() {
  const parsed = JSON.parse(requestEl.value);
  if (parsed === null || typeof parsed !== 'object' || Array.isArray(parsed)) {
    throw new Error('请求必须是 JSON 对象');
  }
  return parsed;
}

// ---------- 方差场重建（与后端演示同风格的确定性场） ----------
function rebuildVariances(mode, scale) {
  const [nx, ny, nz] = state.size;
  const n = nx * ny * nz;
  const out = new Array(n);
  const hash = (x, y, z) => {
    let h = (x * 73856093) ^ (y * 19349663) ^ (z * 83492791);
    h = (h ^ (h >>> 13)) >>> 0;
    return (h % 1000) / 1000;
  };
  for (let z = 0; z < nz; z++) {
    const zn = nz > 1 ? z / (nz - 1) : 0;
    for (let y = 0; y < ny; y++) {
      const yn = ny > 1 ? y / (ny - 1) : 0;
      for (let x = 0; x < nx; x++) {
        const xn = nx > 1 ? x / (nx - 1) : 0;
        const idx = (z * ny + y) * nx + x;
        if (mode === 'zero') out[idx] = 0;
        else if (mode === 'uniform') out[idx] = scale;
        else if (mode === 'sparse') out[idx] = hash(x, y, z) < 0.15 ? scale * (0.2 + hash(y, z, x)) : 0;
        else { // smooth
          const pattern = 0.5 + 0.5 * Math.sin(2.1 * Math.PI * xn + 0.7) *
            Math.cos(1.7 * Math.PI * yn - 0.3) * (0.35 + 0.65 * zn);
          out[idx] = scale * (0.375 + 2.25 * pattern);
        }
      }
    }
  }
  state.variances = out;
  serialize();
  setStatus(`已重建 ${n} 个 RAW 格的方差（${mode}）`);
}

// ---------- 矩形卡片编辑 ----------
function field(label, key, rc, { step = 'any', min, max, type = 'number' } = {}) {
  const lab = document.createElement('label');
  lab.textContent = label;
  const input = document.createElement('input');
  input.type = type;
  input.step = step;
  if (min !== undefined) input.min = min;
  if (max !== undefined) input.max = max;
  input.value = rc[key];
  input.addEventListener('input', () => {
    const v = type === 'number' ? input.valueAsNumber : input.value;
    rc[key] = Number.isFinite(v) ? v : rc[key];
    serialize();
    updateBudget();
  });
  lab.appendChild(input);
  return lab;
}

function buildCard(rc, role, index, container, onRemove) {
  const card = document.createElement('div');
  card.className = `rect-card ${role === 'test' ? 'role-test' : 'role-ref'}`;
  const head = document.createElement('h4');
  const tag = document.createElement('span');
  tag.className = 'role-tag';
  tag.textContent = role === 'test' ? '待测' : `参考 ${index + 1}`;
  const nameInput = document.createElement('input');
  nameInput.type = 'text';
  nameInput.value = rc.name || '';
  nameInput.placeholder = '矩形名称';
  nameInput.style.flex = '1';
  nameInput.addEventListener('input', () => { rc.name = nameInput.value; serialize(); });
  head.append(tag, nameInput);
  card.appendChild(head);

  const fields = document.createElement('div');
  fields.className = 'fields';
  fields.appendChild(field('x0', 'x0', rc, { step: 1, min: 0 }));
  fields.appendChild(field('y0', 'y0', rc, { step: 1, min: 0 }));
  fields.appendChild(field('x1', 'x1', rc, { step: 1, min: 1 }));
  fields.appendChild(field('y1', 'y1', rc, { step: 1, min: 1 }));
  fields.appendChild(field('方位 yaw', 'yaw', rc, { min: -360, max: 360, step: 0.1 }));
  fields.appendChild(field('俯仰 pitch', 'pitch', rc, { min: -85, max: 85, step: 0.1 }));
  fields.appendChild(field('Z 裁切 clip', 'clip', rc, { min: 0.05, max: 1, step: 0.01 }));
  fields.appendChild(field('吸收倍率', 'absorption', rc, { min: 0.1, max: 30, step: 0.1 }));
  card.appendChild(fields);

  if (onRemove) {
    const actions = document.createElement('div');
    actions.className = 'card-actions';
    const btn = document.createElement('button');
    btn.type = 'button';
    btn.className = 'mini-btn';
    btn.textContent = '删除该参考';
    btn.addEventListener('click', onRemove);
    actions.appendChild(btn);
    card.appendChild(actions);
  }
  container.appendChild(card);
}

function renderEditors() {
  byId('resolution').value = state.resolution;
  byId('sizes').value = state.size.join(',');
  const testCard = byId('test-card');
  testCard.innerHTML = '';
  buildCard(state.test, 'test', 0, testCard, null);

  const refBox = byId('ref-cards');
  refBox.innerHTML = '';
  state.references.forEach((rc, i) => {
    buildCard(rc, 'ref', i, refBox, () => {
      if (state.references.length <= 2) {
        setStatus('参考矩形至少需要 2 个', true);
        return;
      }
      state.references.splice(i, 1);
      renderEditors();
      serialize();
      updateBudget();
    });
  });
  byId('add-ref').disabled = state.references.length >= 6;
  updateBudget();
}

function updateBudget() {
  const N = state.resolution | 0;
  let used = 0;
  const area = rc => Math.max(0, (rc.x1 - rc.x0)) * Math.max(0, (rc.y1 - rc.y0));
  used += area(state.test);
  state.references.forEach(rc => { used += area(rc); });
  const el = byId('budget');
  const over = used > N * N;
  el.textContent = `像素合计 ${used} / 一帧 ${N * N}（${N}×${N}）`;
  el.className = `budget${over ? ' over' : ''}`;
}

// ---------- 结果渲染 ----------
function fmt(x, digits = 6) {
  if (!Number.isFinite(x)) return '—';
  return x.toFixed(digits);
}

function drawFrameCanvas(resp) {
  const canvas = document.createElement('canvas');
  canvas.id = 'frame-canvas';
  const S = 520;
  canvas.width = S;
  canvas.height = S;
  const ctx = canvas.getContext('2d');
  const N = resp.resolution;
  const k = S / N;
  ctx.fillStyle = '#0e171b';
  ctx.fillRect(0, 0, S, S);
  // 网格
  ctx.strokeStyle = 'rgba(255,255,255,0.05)';
  ctx.lineWidth = 1;
  for (let i = 0; i <= N; i += Math.max(1, Math.round(N / 16))) {
    ctx.beginPath(); ctx.moveTo(i * k, 0); ctx.lineTo(i * k, S); ctx.stroke();
    ctx.beginPath(); ctx.moveTo(0, i * k); ctx.lineTo(S, i * k); ctx.stroke();
  }
  const drawRect = (r, color, label) => {
    const x = r.x0 * k, y = r.y0 * k, w = (r.x1 - r.x0) * k, h = (r.y1 - r.y0) * k;
    ctx.fillStyle = color + '2e';
    ctx.fillRect(x, y, w, h);
    ctx.strokeStyle = color;
    ctx.lineWidth = 2;
    ctx.strokeRect(x + 1, y + 1, Math.max(1, w - 2), Math.max(1, h - 2));
    ctx.fillStyle = color;
    ctx.font = '12px system-ui, sans-serif';
    const text = label.length > 14 ? label.slice(0, 13) + '…' : label;
    const tw = ctx.measureText(text).width;
    ctx.fillRect(x, Math.max(0, y - 16), tw + 8, 16);
    ctx.fillStyle = '#10191d';
    ctx.fillText(text, x + 4, Math.max(12, y - 4));
  };
  drawRect(resp.rectangles[0], TEST_COLOR, resp.rectangles[0].name || '待测');
  resp.rectangles.slice(1).forEach((r, i) => drawRect(r, REF_COLORS[i % REF_COLORS.length], r.name || `参考${i + 1}`));
  return canvas;
}

function renderResult(resp) {
  lastOutput = resp;
  byId('save').disabled = false;
  const dClass = resp.difference >= 0 ? 'pos' : 'neg';
  const metrics = document.createElement('div');
  metrics.className = 'metric-grid';
  metrics.innerHTML = `
    <div class="metric"><div class="k">有符号差值 D = M待测 − Σw·M参考</div>
      <div class="v ${dClass}">${fmt(resp.difference, 9)}</div></div>
    <div class="metric"><div class="k">一阶标准差 σ = √Var₁(D)</div>
      <div class="v">${fmt(resp.std, 9)}</div></div>
    <div class="metric"><div class="k">最小一阶方差 V</div>
      <div class="v">${fmt(resp.variance, 12)}</div></div>
    <div class="metric"><div class="k">像素预算</div>
      <div class="v" style="font-size:1.15rem">${resp.pixelsUsed} / ${resp.pixelFrame}</div></div>`;
  report.appendChild(metrics);

  // 画幅矩形图
  const wrap = document.createElement('div');
  wrap.className = 'canvas-wrap';
  wrap.appendChild(drawFrameCanvas(resp));
  const legend = document.createElement('div');
  legend.className = 'legend';
  const legItem = (color, text) => {
    const s = document.createElement('span');
    const i = document.createElement('i');
    i.style.background = color;
    s.append(i, document.createTextNode(text));
    return s;
  };
  legend.appendChild(legItem(TEST_COLOR, '待测矩形'));
  resp.rectangles.slice(1).forEach((r, i) =>
    legend.appendChild(legItem(REF_COLORS[i % REF_COLORS.length], `${r.name || `参考${i + 1}`} · 均值 ${fmt(r.mean, 5)}`)));
  wrap.appendChild(legend);
  report.appendChild(wrap);

  // 权重表
  const wTable = document.createElement('table');
  wTable.className = 'detail-table';
  wTable.innerHTML = `<thead><tr><th>#</th><th>参考矩形</th><th class="num">权重 w</th><th style="width:38%">分布（上限 0.5）</th><th class="num">矩形均值</th></tr></thead>`;
  const wb = document.createElement('tbody');
  resp.weightDetails.forEach((wd, i) => {
    const tr = document.createElement('tr');
    const pct = Math.min(100, wd.weight / 0.55 * 100);
    const bar = document.createElement('div');
    bar.className = 'weight-bar';
    bar.innerHTML = `<i style="width:${pct.toFixed(2)}%;background:${REF_COLORS[i % REF_COLORS.length]}"></i><span class="cap" style="left:${(0.5 / 0.55 * 100).toFixed(2)}%"></span>`;
    tr.innerHTML = `<td>${i + 1}</td><td></td><td class="num">${fmt(wd.weight, 10)}</td><td></td><td class="num">${fmt(wd.mean, 8)}</td>`;
    tr.children[1].textContent = wd.name;
    tr.children[3].appendChild(bar);
    wb.appendChild(tr);
  });
  wTable.appendChild(wb);
  report.appendChild(wTable);

  // 矩形明细表
  const rTable = document.createElement('table');
  rTable.className = 'detail-table';
  rTable.style.marginTop = '1rem';
  rTable.innerHTML = `<thead><tr><th>角色</th><th>名称</th><th class="num">像素</th><th class="num">yaw</th><th class="num">pitch</th><th class="num">clip</th><th class="num">吸收倍率</th><th class="num">均值</th></tr></thead>`;
  const rb = document.createElement('tbody');
  resp.rectangles.forEach((r, i) => {
    const tr = document.createElement('tr');
    const color = r.role === 'test' ? TEST_COLOR : REF_COLORS[(i - 1) % REF_COLORS.length];
    tr.innerHTML = `<td style="color:${color}">${r.role === 'test' ? '待测' : '参考'}</td>
      <td></td><td class="num">${r.pixels}</td><td class="num">${fmt(r.yaw, 2)}</td>
      <td class="num">${fmt(r.pitch, 2)}</td><td class="num">${fmt(r.clip, 3)}</td>
      <td class="num">${fmt(r.absorption, 2)}</td><td class="num"><strong>${fmt(r.mean, 8)}</strong></td>`;
    tr.children[1].textContent = r.name;
    rb.appendChild(tr);
  });
  rTable.appendChild(rb);
  report.appendChild(rTable);

  const note = document.createElement('p');
  note.className = 'hint';
  note.textContent = '一阶方差按每个 RAW 格的独立误差方差、经三线性权重与 exp 一阶导数聚合；' +
    '同一格在所有像素与视角中的贡献先按格合并再平方，因此跨矩形共享格误差被共担。';
  report.appendChild(note);
}

function showError(msg) {
  report.innerHTML = `<div class="metric"><div class="k error" style="color:#ffb9a7">求解失败</div><div class="v" style="font-size:1rem;color:#ffb9a7">${escapeHTML(msg)}</div></div>`;
  byId('save').disabled = true;
}

function escapeHTML(s) {
  return String(s).replace(/[&<>"']/g, c => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));
}

// ---------- 动作 ----------
async function loadDemo() {
  const id = ++revision;
  setStatus('载入演示…');
  try {
    const data = await get('/api/compare/demo');
    if (id !== revision) return;
    state = data;
    renderEditors();
    serialize();
    report.innerHTML = '<p class="hint">演示请求已载入，点击“运行比对”查看权重与一阶标准差。</p>';
    byId('save').disabled = true;
    setStatus('演示已载入（38³ phantom，1 待测 + 4 参考，N=96）');
  } catch (e) {
    setStatus(e.message, true);
  }
}

async function run() {
  const id = ++revision;
  let payload;
  try {
    payload = readEditorJSON();
  } catch (e) {
    setStatus(e.message, true);
    return;
  }
  setStatus('比对计算中…');
  report.innerHTML = '<p class="hint">计算中…</p>';
  try {
    const data = await runCompare(payload);
    if (id !== revision) return;
    state = payload;
    renderEditors();
    serialize();
    report.innerHTML = '';
    renderResult(data);
    setStatus(`完成：${data.rectCount - 1} 个参考权重已优化，用时 ${data.elapsedMs} ms`);
  } catch (e) {
    if (id !== revision) return;
    setStatus(e.message, true);
    showError(e.message);
  }
}

function bindFiles() {
  byId('json-file').addEventListener('change', async ev => {
    const file = ev.target.files[0];
    if (!file) return;
    try {
      const text = await file.text();
      const data = JSON.parse(text);
      if (data === null || typeof data !== 'object') throw new Error('JSON 不是对象');
      state = data;
      renderEditors();
      serialize();
      setStatus('已载入请求文件 ' + file.name);
    } catch (e) {
      setStatus('请求文件无效：' + e.message, true);
    } finally {
      ev.target.value = '';
    }
  });
  byId('media').addEventListener('change', async ev => {
    const file = ev.target.files[0];
    if (!file) return;
    try {
      if (!state) throw new Error('请先载入演示或 JSON，以确定尺寸');
      const [nx, ny, nz] = state.size || [];
      const expect = nx * ny * nz;
      if (!Number.isInteger(nx) || !Number.isInteger(ny) || !Number.isInteger(nz) ||
        nx < 2 || nx > 80 || ny < 2 || ny > 80 || nz < 2 || nz > 80) {
        throw new Error('请先在 JSON 中设置三个体素维度，各为 2–80');
      }
      if (file.size !== expect) throw new Error(`RAW 字节数 ${file.size} 与尺寸乘积 ${expect} 不一致`);
      const bytes = new Uint8Array(await file.arrayBuffer());
      let binary = '';
      for (let i = 0; i < bytes.length; i += 8192) {
        binary += String.fromCharCode(...bytes.subarray(i, i + 8192));
      }
      state.voxels = btoa(binary);
      serialize();
      setStatus(`已载入 RAW ${file.name}（${file.size} 字节）`);
    } catch (e) {
      setStatus(e.message, true);
    } finally {
      ev.target.value = '';
    }
  });
}

function init() {
  byId('demo').addEventListener('click', loadDemo);
  byId('run').addEventListener('click', run);
  byId('save').addEventListener('click', () => {
    if (lastOutput) download('voxel-compare-result.json', JSON.stringify(lastOutput, null, 2));
  });
  byId('add-ref').addEventListener('click', () => {
    if (!state || state.references.length >= 6) return;
    const i = state.references.length;
    state.references.push({
      name: `参考 ${i + 1}`, x0: 0, y0: 0, x1: 16, y1: 16,
      yaw: 0, pitch: 0, clip: 0.8, absorption: 3,
    });
    renderEditors();
    serialize();
  });
  byId('resolution').addEventListener('input', ev => {
    if (state) { state.resolution = ev.target.valueAsNumber; serialize(); updateBudget(); }
  });
  byId('sizes').addEventListener('change', ev => {
    if (!state) return;
    const parts = ev.target.value.split(/[,\s]+/).map(Number);
    if (parts.length === 3 && parts.every(Number.isInteger)) {
      state.size = [parts[0], parts[1], parts[2]];
      serialize();
      setStatus('尺寸已更新；请确认 voxels 与 variances 长度匹配');
    } else {
      setStatus('尺寸格式应为 X,Y,Z 三个整数', true);
    }
  });
  byId('rebuild-var').addEventListener('click', () => {
    if (!state) { setStatus('请先载入演示或请求', true); return; }
    const mode = byId('varmode').value;
    const scale = byId('varscale').valueAsNumber;
    rebuildVariances(mode, Number.isFinite(scale) ? scale : 0.004);
  });
  requestEl.addEventListener('change', () => setStatus('JSON 已编辑，点击“运行比对”生效'));
  bindFiles();
  loadDemo();
}

init();
