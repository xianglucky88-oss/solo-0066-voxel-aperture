// 体窗 · 三投影基准点核对 —— 页面逻辑（原生 ES Module，无外部依赖）。
//
// 左侧编辑核对单（阈值/容差/基准点/高级 JSON），右侧三张图卡（取景与吸收设置、
// 标记编辑、点击画面加标记、SVG 叠加投影与关联），下方给出逐点可见性表与
// 按（点, 图, 标记）区分共有/部分/未入最优的关联表。

import { element } from './dom.js';

const $ = id => document.getElementById(id);
const SVGNS = 'http://www.w3.org/2000/svg';

const state = {
  req: null,
  result: null,
};

let runToken = 0;
let debounceTimer = null;

/* ---------------- 通用 UI ---------------- */

function setStatus(message, kind = '') {
  const el = $('status');
  el.textContent = message;
  el.classList.toggle('error', kind === 'error');
}

const banner = document.createElement('div');
banner.className = 'error-panel';
banner.id = 'error-banner';
banner.hidden = true;
$('status').closest('.toolbar').after(banner);
function showError(message) {
  banner.textContent = message;
  banner.hidden = false;
}
function clearError() {
  banner.hidden = true;
}

function syncJSON() {
  if (state.req) $('json-editor').value = JSON.stringify(state.req, null, 2);
}

function scheduleRun() {
  clearTimeout(debounceTimer);
  debounceTimer = setTimeout(() => run(false), 450);
}

function svgNode(tag, attrs = {}, text) {
  const node = document.createElementNS(SVGNS, tag);
  for (const [key, value] of Object.entries(attrs)) node.setAttribute(key, value);
  if (text !== undefined) node.textContent = text;
  return node;
}

// 创建带 class 的 HTML 元素（dom.js 的 element 只接收 tag/text 两个参数）。
function tagged(tagName, className, text) {
  const node = document.createElement(tagName);
  node.className = className;
  if (text !== undefined) node.textContent = text;
  return node;
}

function tableEl(headers, rows, opts = {}) {
  const table = document.createElement('table');
  table.className = 'cc-table';
  const headRow = table.createTHead().insertRow();
  headers.forEach((h, ci) => {
    const th = document.createElement('th');
    th.scope = 'col';
    th.textContent = h;
    if (opts.numCols && opts.numCols.includes(ci)) th.className = 'num';
    headRow.append(th);
  });
  const body = table.createTBody();
  rows.forEach((row, ri) => {
    const tr = body.insertRow();
    if (opts.rowClassAt) {
      const cls = opts.rowClassAt(ri);
      if (cls) tr.className = cls;
    }
    row.forEach((cell, ci) => {
      const td = tr.insertCell();
      if (opts.numCols && opts.numCols.includes(ci)) td.className = 'num';
      if (cell && cell.nodeType) {
        td.append(cell);
      } else if (cell && typeof cell === 'object') {
        if (cell.html !== undefined) td.innerHTML = cell.html;
        else td.textContent = cell.text ?? '';
        if (cell.title) td.title = cell.title;
      } else {
        td.textContent = cell ?? '—';
      }
    });
  });
  return table;
}

function badge(status) {
  const b = document.createElement('span');
  if (status === 'common') {
    b.className = 'badge badge-common';
    b.textContent = '共有 · 所有最优';
  } else if (status === 'partial') {
    b.className = 'badge badge-partial';
    b.textContent = '部分 · 部分最优';
  } else {
    b.className = 'badge badge-unused';
    b.textContent = '未入最优';
  }
  return b;
}

/* ---------------- 表单渲染 ---------------- */

function renderGlobalInputs() {
  $('threshold').value = state.req.threshold;
  $('tolerance').value = state.req.tolerance;
}

function renderPoints() {
  const box = $('points-editor');
  box.replaceChildren();
  state.req.points.forEach((p, j) => {
    const row = element('div');
    row.className = 'point-row';
    row.append(tagged('span', 'point-tag', `P${j + 1}`));
    for (const key of ['x', 'y', 'z']) {
      const label = element('label', key.toUpperCase());
      const input = document.createElement('input');
      input.type = 'number';
      input.step = 'any';
      input.min = '0';
      input.max = '1';
      input.value = p[key];
      input.addEventListener('input', () => {
        const value = parseFloat(input.value);
        if (Number.isFinite(value)) {
          p[key] = value;
          syncJSON();
          scheduleRun();
        }
      });
      label.append(input);
      row.append(label);
    }
    const del = document.createElement('button');
    del.type = 'button';
    del.className = 'icon-btn';
    del.textContent = '×';
    del.title = `删除 P${j + 1}`;
    del.disabled = state.req.points.length <= 1;
    del.addEventListener('click', () => {
      state.req.points.splice(j, 1);
      renderPoints();
      syncJSON();
      scheduleRun();
    });
    row.append(del);
    box.append(row);
  });
  $('add-point').disabled = state.req.points.length >= 12;
}

const VIEW_SETTINGS = [
  ['yaw', '方位角 °', -360, 360, 1],
  ['pitch', '俯仰角 °', -85, 85, 1],
  ['clip', 'Z 保留比例', 0.05, 1, 0.01],
  ['resolution', '像素边长', 32, 320, 1],
  ['density', '吸收系数', 0.1, 30, 0.1],
];

function renderMarkerRows(i) {
  const med = $(`markers-${i}`);
  med.replaceChildren();
  const view = state.req.views[i];
  view.markers.forEach((m, k) => {
    const row = element('div');
    row.className = 'marker-row';
    row.append(tagged('span', 'marker-tag', `M${k + 1}`));
    for (const key of ['x', 'y']) {
      const label = element('label', key);
      const input = document.createElement('input');
      input.type = 'number';
      input.step = 'any';
      input.value = Math.round(m[key] * 100) / 100;
      input.addEventListener('input', () => {
        const value = parseFloat(input.value);
        if (Number.isFinite(value)) {
          m[key] = value;
          syncJSON();
          renderOverlay(i);
          scheduleRun();
        }
      });
      label.append(input);
      row.append(label);
    }
    const del = document.createElement('button');
    del.type = 'button';
    del.className = 'icon-btn';
    del.textContent = '×';
    del.title = `删除标记 M${k + 1}`;
    del.addEventListener('click', () => {
      view.markers.splice(k, 1);
      renderMarkerRows(i);
      renderOverlay(i);
      syncJSON();
      scheduleRun();
    });
    row.append(del);
    med.append(row);
  });
  const card = $(`frame-${i}`).closest('.view-card');
  card.querySelector('.marker-count').textContent = `${view.markers.length}/6 个标记`;
  card.querySelector('.marker-add-row button').disabled = view.markers.length >= 6;
}

function addMarker(i, x, y) {
  const view = state.req.views[i];
  if (view.markers.length >= 6) {
    setStatus(`图 ${i + 1} 最多 6 个标记`, 'error');
    return;
  }
  const n = view.resolution;
  view.markers.push({
    x: Math.round((x ?? n / 2) * 100) / 100,
    y: Math.round((y ?? n / 2) * 100) / 100,
  });
  renderMarkerRows(i);
  renderOverlay(i);
  syncJSON();
  scheduleRun();
}

function onImageClick(i, event) {
  const img = $(`frame-${i}`).querySelector('img');
  const rect = img.getBoundingClientRect();
  if (rect.width === 0) return;
  const n = state.result?.views[i]?.resolution || state.req.views[i].resolution;
  const px = ((event.clientX - rect.left) / rect.width) * n;
  const py = ((event.clientY - rect.top) / rect.height) * n;
  addMarker(i, px, py);
}

function buildViewCard(view, i) {
  const card = element('article');
  card.className = 'view-card';

  const head = element('h3');
  head.append(tagged('span', 'view-tag', `图 ${i + 1}`));
  const nameInput = document.createElement('input');
  nameInput.className = 'name';
  nameInput.type = 'text';
  nameInput.value = view.name || '';
  nameInput.placeholder = '图名（可选）';
  nameInput.addEventListener('input', () => {
    view.name = nameInput.value;
    syncJSON();
    scheduleRun();
  });
  head.append(nameInput);
  card.append(head);

  const grid = element('div');
  grid.className = 'setting-grid';
  for (const [key, label, min, max, step] of VIEW_SETTINGS) {
    const labelEl = element('label', label);
    const input = document.createElement('input');
    input.type = 'number';
    input.min = min;
    input.max = max;
    input.step = step;
    input.value = view[key];
    input.addEventListener('input', () => {
      const value = parseFloat(input.value);
      if (Number.isFinite(value)) {
        view[key] = key === 'resolution' ? Math.round(value) : value;
        syncJSON();
        scheduleRun();
      }
    });
    labelEl.append(input);
    grid.append(labelEl);
  }
  card.append(grid);

  const frame = element('div');
  frame.className = 'image-frame';
  frame.id = `frame-${i}`;
  const img = document.createElement('img');
  img.alt = `图 ${i + 1} 的吸收合成投影`;
  img.style.display = 'none';
  img.addEventListener('click', event => onImageClick(i, event));
  const placeholder = tagged('div', 'img-placeholder', '运行核对后显示该图的吸收合成投影；点击画面可按像素坐标添加标记。');
  const svg = document.createElementNS(SVGNS, 'svg');
  svg.setAttribute('class', 'overlay');
  svg.setAttribute('aria-hidden', 'true');
  frame.append(img, placeholder, svg);
  card.append(frame);

  const markerEditor = element('div');
  markerEditor.className = 'marker-editor';
  markerEditor.id = `markers-${i}`;
  card.append(markerEditor);

  const addRow = element('div');
  addRow.className = 'marker-add-row';
  const addBtn = document.createElement('button');
  addBtn.type = 'button';
  addBtn.className = 'ghost';
  addBtn.textContent = '添加标记';
  addBtn.addEventListener('click', () => addMarker(i));
  addRow.append(addBtn, tagged('span', 'marker-count'));
  card.append(addRow);

  return card;
}

function renderViews() {
  const wrap = $('view-cards');
  wrap.replaceChildren();
  state.req.views.forEach((view, i) => {
    const card = buildViewCard(view, i);
    wrap.append(card); // 先挂入文档，getElementById/querySelector 才能找到卡内节点
    renderMarkerRows(i);
    renderOverlay(i);
  });
}

function renderAll() {
  renderGlobalInputs();
  renderPoints();
  renderViews();
}

/* ---------------- SVG 叠加 ---------------- */

function renderOverlay(i) {
  const svg = document.querySelector(`#frame-${i} .overlay`);
  if (!svg || !state.req) return;
  svg.replaceChildren();
  const viewReq = state.req.views[i];
  const n = state.result?.views[i]?.resolution || viewReq.resolution;
  svg.setAttribute('viewBox', `0 0 ${n} ${n}`);
  const data = state.result;

  const assignmentKeys = new Set();
  const assignmentByPoint = new Map();
  const altPartial = [];
  if (data) {
    for (const e of data.assignment) {
      if (e.view !== i) continue;
      assignmentKeys.add(`${e.point}:${e.marker}`);
      assignmentByPoint.set(e.point, e);
    }
    for (const e of data.partialEdges) {
      if (e.view === i && !assignmentKeys.has(`${e.point}:${e.marker}`)) altPartial.push(e);
    }
  }

  // 容差环（围绕可见点投影）。
  if (data) {
    for (const pr of data.points) {
      const pv = pr.views[i];
      if (pv && pv.visible) {
        svg.append(svgNode('circle', { class: 'tol-ring', cx: pv.px, cy: pv.py, r: state.req.tolerance }));
      }
    }
  }

  // 未被代表方案选中的备选部分最优关联：细橙点线。
  if (data) {
    for (const e of altPartial) {
      const pv = data.points[e.point].views[i];
      svg.append(svgNode('line', {
        class: 'link-alt', x1: pv.px, y1: pv.py, x2: e.mx, y2: e.my,
      }));
    }
    // 代表方案关联：共有绿实线 / 部分橙虚线。
    for (const e of data.assignment) {
      if (e.view !== i) continue;
      const pv = data.points[e.point].views[i];
      svg.append(svgNode('line', {
        class: `link ${e.status}`, x1: pv.px, y1: pv.py, x2: e.mx, y2: e.my,
      }));
    }
  }

  // 基准点投影十字与标签。
  if (data) {
    const arm = Math.max(3.5, n * 0.028);
    const fs = Math.max(6, n * 0.052);
    for (const pr of data.points) {
      const pv = pr.views[i];
      if (!pv) continue;
      const cls = pr.confirmed ? 'pt-confirmed' : pv.visible ? 'pt-visible' : 'pt-hidden';
      svg.append(svgNode('line', { class: `pt-cross ${cls}`, x1: pv.px - arm, y1: pv.py, x2: pv.px + arm, y2: pv.py }));
      svg.append(svgNode('line', { class: `pt-cross ${cls}`, x1: pv.px, y1: pv.py - arm, x2: pv.px, y2: pv.py + arm }));
      svg.append(svgNode('text', {
        class: 'pt-label', x: pv.px + arm + 1, y: pv.py - arm - 1, 'font-size': fs,
      }, `P${pr.index + 1}`));
    }
  }

  // 输入标记圆环与序号；被代表方案认领的标记按分类着色。
  const claimStatus = new Map();
  if (data) {
    for (const e of data.assignment) {
      if (e.view === i) claimStatus.set(e.marker, e.status);
    }
  }
  const radius = Math.max(3.5, n * 0.03);
  const fs = Math.max(6, n * 0.05);
  viewReq.markers.forEach((m, k) => {
    const st = claimStatus.get(k);
    const cls = st ? `mk-claimed-${st}` : 'mk-unclaimed';
    svg.append(svgNode('circle', { class: `mk-circle ${cls}`, cx: m.x, cy: m.y, r: radius }));
    svg.append(svgNode('text', {
      class: 'mk-label', x: m.x + radius + 1, y: m.y - radius * 0.6, 'font-size': fs,
    }, `M${k + 1}`));
  });
}

/* ---------------- 结果表 ---------------- */

function renderVisibilityTable(data) {
  const headers = ['点', '坐标 (x, y, z)', '图 1', '图 2', '图 3', '可见数', '结论'];
  const rows = data.points.map(pr => {
    const cells = [`P${pr.index + 1}`, `(${pr.x.toFixed(2)}, ${pr.y.toFixed(2)}, ${pr.z.toFixed(2)})`];
    for (const pv of pr.views) {
      if (pv.visible) {
        cells.push({
          html: `<span class="cell-ok">✓ 可见</span><div class="cell-sub">T=${pv.transmittance.toFixed(3)}<br>像素 (${pv.px.toFixed(1)}, ${pv.py.toFixed(1)})</div>`,
        });
      } else {
        const why = !pv.inFrame ? '不在画幅内' : !pv.inBody ? '不在闭合保留体' : '透射率低于阈值';
        cells.push({
          html: `<span class="cell-no">✗ ${why}</span><div class="cell-sub">T=${pv.transmittance.toFixed(3)} · (${pv.px.toFixed(1)}, ${pv.py.toFixed(1)})</div>`,
          title: pv.reason || why,
        });
      }
    }
    cells.push({ text: String(pr.visibleCount) });
    cells.push(pr.confirmed
      ? Object.assign(document.createElement('span'), { className: 'badge badge-common', textContent: '已确认' })
      : Object.assign(document.createElement('span'), { className: 'badge badge-unused', textContent: '未确认' }));
    return cells;
  });
  $('visibility-table').replaceChildren(tableEl(headers, rows, { numCols: [5] }));
}

function renderEdgesTable(data) {
  const select = $('edge-filter');
  const draw = () => {
    const filter = select.value;
    const edges = data.edges.filter(e => filter === 'all' || e.status === filter);
    const headers = ['点', '图', '标记', '标记坐标 (px, py)', '距离 px', '距离平方 px²', '分类'];
    const rows = edges.map(e => [
      `P${e.point + 1}`,
      `图 ${e.view + 1}`,
      `M${e.marker + 1}`,
      `(${e.mx.toFixed(2)}, ${e.my.toFixed(2)})`,
      { text: e.distance.toFixed(2) },
      { text: e.distanceSq.toFixed(2) },
      badge(e.status),
    ]);
    $('edges-table').replaceChildren(tableEl(headers, rows, {
      numCols: [4, 5],
      rowClassAt: ri => `row-${edges[ri].status}`,
    }));
  };
  select.onchange = draw;
  draw();
}

function renderResult(data) {
  // 后端对空切片也应输出 []；这里再兜底一次，避免 null.length 类问题。
  for (const key of ['views', 'points', 'edges', 'commonEdges', 'partialEdges', 'assignment']) {
    if (!Array.isArray(data[key])) data[key] = [];
  }
  state.result = data;
  $('result').hidden = false;
  $('download').disabled = false;
  $('m-confirmed').textContent = `${data.confirmed} / ${data.pointCount}`;
  $('m-cost').textContent = data.cost.toFixed(2);
  $('m-common').textContent = String(data.commonEdges.length);
  $('m-partial').textContent = String(data.partialEdges.length);
  $('ambiguity-note').textContent = data.partialEdges.length
    ? `存在 ${data.partialEdges.length} 条“仅部分最优结果出现”的关联：在确认点数与距离平方和都最优的前提下存在等价认领组合；图中橙色虚线为代表方案的可变关联，细橙点线为未被代表方案选中的备选关联。`
    : '所有最优方案的关联完全一致：每条合格关联要么为所有最优结果共有，要么不进入任何最优结果。';
  data.views.forEach((view, i) => {
    const frame = $(`frame-${i}`);
    const img = frame.querySelector('img');
    const placeholder = frame.querySelector('.img-placeholder');
    img.src = `data:image/png;base64,${view.image}`;
    img.style.display = 'block';
    placeholder.style.display = 'none';
    renderOverlay(i);
  });
  renderVisibilityTable(data);
  renderEdgesTable(data);
}

/* ---------------- 求解与示例 ---------------- */

async function run(scrollToResult = false) {
  if (!state.req) return;
  const token = ++runToken;
  clearError();
  setStatus('核对中…', 'busy');
  $('run').disabled = true;
  try {
    const response = await fetch('/api/crosscheck/solve', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(state.req),
    });
    const data = await response.json().catch(() => null);
    if (token !== runToken) return;
    if (!response.ok || !data || data.ok === false) {
      state.result = null;
      $('result').hidden = true;
      $('download').disabled = true;
      const message = (data && data.error) || `核对请求失败（HTTP ${response.status}）`;
      showError(message);
      setStatus('核对失败', 'error');
      return;
    }
    renderResult(data);
    setStatus(`核对完成：确认 ${data.confirmed}/${data.pointCount} 点；共有 ${data.commonEdges.length} 条、部分最优 ${data.partialEdges.length} 条关联；服务端耗时 ${data.elapsedMs} ms。`, 'ok');
    if (scrollToResult) $('result').scrollIntoView({ behavior: 'smooth', block: 'start' });
  } catch (error) {
    if (token !== runToken) return;
    showError('请求出错：' + error.message);
    setStatus('核对请求出错', 'error');
  } finally {
    if (token === runToken) $('run').disabled = false;
  }
}

async function loadDemo() {
  setStatus('正在载入示例核对单…', 'busy');
  clearError();
  try {
    const response = await fetch('/api/crosscheck/demo');
    if (!response.ok) throw new Error(`HTTP ${response.status}`);
    state.req = await response.json();
    state.result = null;
    $('result').hidden = true;
    $('download').disabled = true;
    renderAll();
    syncJSON();
    await run(false);
  } catch (error) {
    showError('载入示例失败：' + error.message);
    setStatus('载入示例失败', 'error');
  }
}

/* ---------------- 事件绑定与初始化 ---------------- */

$('threshold').addEventListener('input', event => {
  const value = parseFloat(event.target.value);
  if (Number.isFinite(value)) {
    state.req.threshold = value;
    syncJSON();
    scheduleRun();
  }
});
$('tolerance').addEventListener('input', event => {
  const value = parseFloat(event.target.value);
  if (Number.isFinite(value)) {
    state.req.tolerance = value;
    syncJSON();
    scheduleRun();
  }
});
$('add-point').addEventListener('click', () => {
  if (!state.req || state.req.points.length >= 12) return;
  state.req.points.push({ x: 0.5, y: 0.5, z: 0.5 });
  renderPoints();
  syncJSON();
  scheduleRun();
});
$('apply-json').addEventListener('click', () => {
  try {
    const parsed = JSON.parse($('json-editor').value);
    if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) {
      throw new Error('请输入一个 JSON 对象');
    }
    if (!Array.isArray(parsed.points) || !Array.isArray(parsed.views) || parsed.views.length !== 3) {
      throw new Error('JSON 需包含 points 数组与恰好 3 张 views');
    }
    state.req = parsed;
    state.result = null;
    renderAll();
    syncJSON();
    setStatus('已应用 JSON，正在核对…', 'ok');
    run(true);
  } catch (error) {
    setStatus('JSON 解析失败：' + error.message, 'error');
  }
});
$('load-demo').addEventListener('click', loadDemo);
$('run').addEventListener('click', () => run(true));
$('download').addEventListener('click', () => {
  if (!state.result) return;
  const blob = new Blob([JSON.stringify(state.result, null, 2)], { type: 'application/json' });
  const href = URL.createObjectURL(blob);
  const link = document.createElement('a');
  link.href = href;
  link.download = 'crosscheck-result.json';
  document.body.append(link);
  link.click();
  link.remove();
  setTimeout(() => URL.revokeObjectURL(href), 1000);
});

loadDemo();
