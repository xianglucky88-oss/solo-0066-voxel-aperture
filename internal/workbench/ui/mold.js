// 体窗 · 条形展件两片直抽模 —— 页面逻辑（原生 ES Module，无外部依赖）。
//
// 坐标约定与后端 mold.go 完全一致：
//   RAW 索引 index = x + X*z（X 最快）；z=0 为最低 Z 层（低 Z 半模，沿 -Z 抽），
//   z=Z-1 为最高层（高 Z 半模，沿 +Z 抽）。
//   横边 H:{a:x列, b:Z边界k(0..Z)}；竖边 V:{a:z行, b:X边界i(0..X)}。

const $ = id => document.getElementById(id);

const CS = 46;          // 每格像素
const ML = 58, MR = 22, MT = 30, MB = 38;

const state = {
  x: 4,
  z: 6,
  threshold: 1,
  margin: { xNeg: 0, xPos: 0, zNeg: 0, zPos: 0 },
  raw: null,            // Uint8Array，长度 x*z
  rawName: '',
  forbidden: new Map(), // key -> {dir,a,b}
  viewLo: 0,
  viewHi: 5,
  result: null,         // /api/mold/solve 响应
  verify: null,         // /api/mold/verify 响应
  extLow: null,
  extHigh: null,
  extLowName: '',
  extHighName: '',
  busy: false,
};

const statusEl = $('status');
function setStatus(message, isError = false) {
  statusEl.textContent = message;
  statusEl.classList.toggle('error', !!isError);
}

/* ---------------- 编解码与 HTTP ---------------- */

function bytesToBase64(bytes) {
  let binary = '';
  const CHUNK = 0x8000;
  for (let i = 0; i < bytes.length; i += CHUNK) {
    binary += String.fromCharCode(...bytes.subarray(i, i + CHUNK));
  }
  return btoa(binary);
}

function base64ToBytes(b64) {
  const binary = atob(b64);
  const out = new Uint8Array(binary.length);
  for (let i = 0; i < binary.length; i++) out[i] = binary.charCodeAt(i);
  return out;
}

async function postJSON(path, payload) {
  const response = await fetch(path, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(payload),
  });
  let data = null;
  try { data = await response.json(); } catch { /* 非 JSON */ }
  if (!response.ok || (data && data.ok === false)) {
    throw new Error((data && data.error) || `HTTP ${response.status}`);
  }
  return data;
}

async function getJSON(path) {
  const response = await fetch(path, { headers: { Accept: 'application/json' } });
  const data = await response.json();
  if (!response.ok) throw new Error(data.error || `HTTP ${response.status}`);
  return data;
}

function downloadBlob(name, blob) {
  const href = URL.createObjectURL(blob);
  const link = document.createElement('a');
  link.href = href;
  link.download = name;
  document.body.appendChild(link);
  link.click();
  link.remove();
  setTimeout(() => URL.revokeObjectURL(href), 1500);
}

/* ---------------- 参数与模腔预览（与后端同一规则） ---------------- */

function readNumber(id, label, min, max) {
  const v = $(id).valueAsNumber;
  if (!Number.isInteger(v) || v < min || v > max) {
    throw new Error(`${label} 必须是 ${min}–${max} 的整数`);
  }
  return v;
}

function readParams() {
  const x = readNumber('dim-x', 'X 格数', 1, 4);
  const z = readNumber('dim-z', 'Z 格数', 1, 6);
  const threshold = readNumber('threshold', '阈值', 1, 255);
  const margin = {
    xNeg: readNumber('m-xn', '−X 余量', 0, 64),
    xPos: readNumber('m-xp', '+X 余量', 0, 64),
    zNeg: readNumber('m-zn', '−Z 余量', 0, 64),
    zPos: readNumber('m-zp', '+Z 余量', 0, 64),
  };
  return {
    x, z, threshold, margin,
    forbidden: [...state.forbidden.values()],
  };
}

function syncInputsFromState() {
  $('dim-x').value = state.x;
  $('dim-z').value = state.z;
  $('threshold').value = state.threshold;
  $('m-xn').value = state.margin.xNeg;
  $('m-xp').value = state.margin.xPos;
  $('m-zn').value = state.margin.zNeg;
  $('m-zp').value = state.margin.zPos;
  $('view-lo').value = state.viewLo;
  $('view-hi').value = state.viewHi;
}

// computeCavity 返回 { P:Uint8Array, C:Uint8Array }，长度 x*z。
function computeCavity(raw, x, z, threshold, m) {
  const n = x * z;
  const P = new Uint8Array(n);
  const C = new Uint8Array(n);
  for (let i = 0; i < n; i++) if (raw[i] >= threshold) P[i] = 1;
  for (let cz = 0; cz < z; cz++) {
    for (let cx = 0; cx < x; cx++) {
      for (let pz = 0; pz < z; pz++) {
        for (let px = 0; px < x; px++) {
          if (!P[px + x * pz]) continue;
          if (cx >= px - m.xNeg && cx <= px + m.xPos &&
              cz >= pz - m.zNeg && cz <= pz + m.zPos) {
            C[cx + x * cz] = 1;
            break;
          }
        }
      }
    }
  }
  return { P, C };
}

/* ---------------- 边标识与几何 ---------------- */

function edgeKey(e) { return `${e.dir}:${e.a}:${e.b}`; }

function parseEdgeKey(key) {
  const parts = key.split(':');
  if (parts.length !== 3) return null;
  const dir = parts[0];
  const a = Number(parts[1]);
  const b = Number(parts[2]);
  if ((dir !== 'H' && dir !== 'V') || !Number.isInteger(a) || !Number.isInteger(b)) return null;
  return { dir, a, b };
}

function edgeLabel(e) {
  if (e.dir === 'H') return `横边 x=${e.a}–${e.a + 1} / Z边界=${e.b}`;
  return `竖边 z=${e.a}–${e.a + 1} / X边界=${e.b}`;
}

function viewWindow() {
  const lo = Math.max(0, Math.min(state.viewLo, state.z - 1));
  const hi = Math.max(lo, Math.min(state.viewHi, state.z - 1));
  return { lo, hi, topK: hi + 1 };
}

function geometry() {
  const { lo, hi, topK } = viewWindow();
  const X = i => ML + i * CS;
  const Yk = k => MT + (topK - k) * CS; // Z 边界 k 的屏幕 y
  const w = ML + state.x * CS + MR;
  const h = MT + (hi - lo + 1) * CS + MB;
  const cellCenter = (x, z) => ({ cx: X(x) + CS / 2, cy: MT + (topK - z - 0.5) * CS });
  return { lo, hi, topK, X, Yk, w, h, cellCenter };
}

function edgePoints(e, g) {
  if (e.dir === 'H') {
    return { x1: g.X(e.a), y1: g.Yk(e.b), x2: g.X(e.a + 1), y2: g.Yk(e.b) };
  }
  return { x1: g.X(e.b), y1: g.Yk(e.a + 1), x2: g.X(e.b), y2: g.Yk(e.a) };
}

function edgeInView(e, g) {
  if (e.dir === 'H') return e.b >= g.lo && e.b <= g.hi + 1 && e.a >= 0 && e.a < state.x;
  return e.a >= g.lo && e.a <= g.hi && e.b >= 0 && e.b <= state.x;
}

function esc(s) {
  return String(s).replace(/[&<>"]/g, c => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;' }[c]));
}

/* ---------------- SVG 格网渲染 ---------------- */

const COLORS = {
  cavity: '#0b1418',
  stock: '#1b2a31',
  low: '#4f86f7',
  high: '#f0a35e',
  original: '#39d98a',
  grid: '#3a4b51',
  gold: '#ffd24a',
  forbidden: '#ff5d5d',
  parting: '#eaf2ff',
};

function setupSvg(svg, g) {
  svg.setAttribute('xmlns', 'http://www.w3.org/2000/svg');
  svg.setAttribute('width', String(g.w));
  svg.setAttribute('height', String(g.h));
  svg.setAttribute('viewBox', `0 0 ${g.w} ${g.h}`);
  svg.setAttribute('font-family', "system-ui, -apple-system, 'Segoe UI', sans-serif");
}

function axisLabels(g) {
  let s = '';
  for (let z = g.lo; z <= g.hi; z++) {
    const cy = MT + (g.topK - z - 0.5) * CS;
    s += `<text x="${ML - 10}" y="${cy + 4}" text-anchor="end" font-size="12" fill="#9fb0ab">z${z}</text>`;
  }
  for (let x = 0; x < state.x; x++) {
    s += `<text x="${g.X(x) + CS / 2}" y="${g.Yk(g.lo) + 24}" text-anchor="middle" font-size="12" fill="#9fb0ab">x${x}</text>`;
  }
  return s;
}

function gridLines(g) {
  let s = '';
  for (let i = 0; i <= state.x; i++) {
    s += `<line x1="${g.X(i)}" y1="${g.Yk(g.hi + 1)}" x2="${g.X(i)}" y2="${g.Yk(g.lo)}" stroke="${COLORS.grid}" stroke-width="1"/>`;
  }
  for (let k = g.lo; k <= g.hi + 1; k++) {
    s += `<line x1="${g.X(0)}" y1="${g.Yk(k)}" x2="${g.X(state.x)}" y2="${g.Yk(k)}" stroke="${COLORS.grid}" stroke-width="1"/>`;
  }
  return s;
}

function forbiddenMark(e, g, extraClass = '') {
  if (!edgeInView(e, g)) return '';
  const p = edgePoints(e, g);
  const mx = (p.x1 + p.x2) / 2;
  const my = (p.y1 + p.y2) / 2;
  return `<line x1="${p.x1}" y1="${p.y1}" x2="${p.x2}" y2="${p.y2}" stroke="${COLORS.forbidden}" stroke-width="4" stroke-dasharray="7 5" stroke-linecap="round" opacity="0.95" class="${extraClass}"/>
    <text x="${mx}" y="${my + 5}" text-anchor="middle" font-size="15" font-weight="800" fill="${COLORS.forbidden}" stroke="#0c1519" stroke-width="3" paint-order="stroke">✕</text>`;
}

// 编辑器：预览腔 + 可点击格边。
function renderEditor() {
  const svg = $('edit-grid');
  const g = geometry();
  setupSvg(svg, g);
  const preview = state.raw
    ? computeCavity(state.raw, state.x, state.z, state.threshold, state.margin)
    : { P: new Uint8Array(state.x * state.z), C: new Uint8Array(state.x * state.z) };
  let body = axisLabels(g);

  for (let z = g.lo; z <= g.hi; z++) {
    for (let x = 0; x < state.x; x++) {
      const i = x + state.x * z;
      const isC = preview.C[i] === 1;
      const isP = preview.P[i] === 1;
      body += `<rect x="${g.X(x) + 1}" y="${g.Yk(z + 1) + 1}" width="${CS - 2}" height="${CS - 2}" rx="4" fill="${isC ? COLORS.cavity : COLORS.stock}"/>`;
      if (isP) {
        body += `<rect x="${g.X(x) + 11}" y="${g.Yk(z + 1) + 11}" width="${CS - 22}" height="${CS - 22}" rx="3" fill="${COLORS.original}" opacity="0.9"/>`;
      }
    }
  }
  body += gridLines(g);

  for (const e of state.forbidden.values()) body += forbiddenMark(e, g);

  // 点击热区（最上层、透明粗矩形，保证有非零命中盒与易用的点击范围）。
  for (let k = g.lo; k <= g.hi + 1; k++) {
    for (let a = 0; a < state.x; a++) {
      const e = { dir: 'H', a, b: k };
      const key = edgeKey(e);
      const y = g.Yk(k);
      body += `<rect class="edge-hit" data-edge="${key}" x="${g.X(a)}" y="${y - 9}" width="${CS}" height="18"><title>${edgeLabel(e)}（点击切换禁缝）</title></rect>`;
    }
  }
  for (let i = 0; i <= state.x; i++) {
    for (let a = g.lo; a <= g.hi; a++) {
      const e = { dir: 'V', a, b: i };
      const key = edgeKey(e);
      const x = g.X(i);
      const yTop = g.Yk(a + 1);
      body += `<rect class="edge-hit" data-edge="${key}" x="${x - 9}" y="${yTop}" width="18" height="${CS}"><title>${edgeLabel(e)}（点击切换禁缝）</title></rect>`;
    }
  }
  svg.innerHTML = body;
  $('forbidden-info').textContent = `已标 ${state.forbidden.size} 条禁缝格边。`;
}

// 结果图：求解归属 + 接缝 + 分界 + 验件定位。
function renderResult() {
  const svg = $('result-grid');
  if (!state.result && !state.verify) {
    svg.innerHTML = '';
    return;
  }
  const g = geometry();
  setupSvg(svg, g);
  const r = state.result;
  const v = state.verify;

  // 基础格配色：有求解结果用归属；否则用当前参数的腔预览。
  let assign = null;
  let preview = null;
  if (r) {
    assign = r.assignment;
  } else if (state.raw) {
    preview = computeCavity(state.raw, state.x, state.z, state.threshold, state.margin);
  }
  const originalSet = new Set((r ? r.original : []).map(c => `${c.x},${c.z}`));

  let body = axisLabels(g);
  for (let z = g.lo; z <= g.hi; z++) {
    for (let x = 0; x < state.x; x++) {
      const i = x + state.x * z;
      let fill = COLORS.stock;
      if (assign) {
        fill = assign[i] === -1 ? COLORS.cavity : assign[i] === 0 ? COLORS.low : COLORS.high;
      } else if (preview) {
        fill = preview.C[i] ? COLORS.cavity : COLORS.stock;
      }
      body += `<rect x="${g.X(x) + 1}" y="${g.Yk(z + 1) + 1}" width="${CS - 2}" height="${CS - 2}" rx="4" fill="${fill}"/>`;
      if (originalSet.has(`${x},${z}`)) {
        body += `<rect x="${g.X(x) + 12}" y="${g.Yk(z + 1) + 12}" width="${CS - 24}" height="${CS - 24}" rx="3" fill="none" stroke="${COLORS.original}" stroke-width="2.5"/>`;
      }
    }
  }
  body += gridLines(g);

  // 两半贴合分界（R-R 异侧共边）。
  if (assign) {
    const partKeys = new Set();
    for (let z = 0; z < state.z; z++) {
      for (let x = 0; x < state.x; x++) {
        const i = x + state.x * z;
        if (assign[i] !== 0 && assign[i] !== 1) continue;
        if (x + 1 < state.x) {
          const j = x + 1 + state.x * z;
          if ((assign[j] === 0 || assign[j] === 1) && assign[i] !== assign[j]) {
            partKeys.add(`V:${z}:${x + 1}`);
          }
        }
        if (z + 1 < state.z) {
          const j = x + state.x * (z + 1);
          if ((assign[j] === 0 || assign[j] === 1) && assign[i] !== assign[j]) {
            partKeys.add(`H:${x}:${z + 1}`);
          }
        }
      }
    }
    for (const key of partKeys) {
      const e = parseEdgeKey(key);
      if (!edgeInView(e, g)) continue;
      const p = edgePoints(e, g);
      body += `<line x1="${p.x1}" y1="${p.y1}" x2="${p.x2}" y2="${p.y2}" stroke="${COLORS.parting}" stroke-width="3.5" stroke-linecap="round" opacity="0.9"/>`;
    }
  }

  // 接缝壁面（金色）与交汇点。
  if (r) {
    const seamEdgeKeys = new Set();
    const vertexCount = new Map();
    for (const s of r.seams || []) {
      seamEdgeKeys.add(edgeKey(s.face1));
      seamEdgeKeys.add(edgeKey(s.face2));
      const vk = `${s.vertex.x},${s.vertex.z}`;
      vertexCount.set(vk, (vertexCount.get(vk) || 0) + 1);
    }
    for (const key of seamEdgeKeys) {
      const e = parseEdgeKey(key);
      if (!e || !edgeInView(e, g)) continue;
      const p = edgePoints(e, g);
      body += `<line x1="${p.x1}" y1="${p.y1}" x2="${p.x2}" y2="${p.y2}" stroke="${COLORS.gold}" stroke-width="5" stroke-linecap="round" opacity="0.95"/>`;
    }
    for (const [vk, n] of vertexCount) {
      const [vx, vz] = vk.split(',').map(Number);
      if (vz < g.lo || vz > g.hi + 1 || vx < 0 || vx > state.x) continue;
      const px = g.X(vx), py = g.Yk(vz), d = 8;
      body += `<polygon points="${px},${py - d} ${px + d},${py} ${px},${py + d} ${px - d},${py}" fill="${COLORS.gold}" stroke="#14202a" stroke-width="1.5"/>`;
      if (n > 1) body += `<text x="${px + 11}" y="${py - 8}" font-size="12" font-weight="800" fill="${COLORS.gold}" stroke="#0c1519" stroke-width="3" paint-order="stroke">×${n}</text>`;
    }
  }

  // 禁缝边（红色虚线）。
  const forbiddenList = r ? r.forbidden || [] : [...state.forbidden.values()];
  for (const e of forbiddenList) body += forbiddenMark(e, g);

  // 验件缺陷叠加。
  if (v) body += renderFindingOverlays(v, g);

  svg.innerHTML = body;
}

function badgeAt(g, x, z, text, color) {
  const c = g.cellCenter(x, z);
  return `<text x="${c.cx}" y="${c.cy + 6}" text-anchor="middle" font-size="17" font-weight="900" fill="${color}" stroke="#0c1519" stroke-width="4" paint-order="stroke">${text}</text>`;
}

function cellRectStroke(g, x, z, color, dash = '', fill = 'none') {
  return `<rect x="${g.X(x) + 2}" y="${g.Yk(z + 1) + 2}" width="${CS - 4}" height="${CS - 4}" rx="4" fill="${fill}" stroke="${color}" stroke-width="3" ${dash ? `stroke-dasharray="${dash}"` : ''}/>`;
}

function renderFindingOverlays(v, g) {
  let s = '';
  for (const f of v.findings || []) {
    if (f.kind === 'missing') {
      for (const c of f.cells || []) {
        if (c.z < g.lo || c.z > g.hi) continue;
        s += cellRectStroke(g, c.x, c.z, '#9aa7ad', '6 4');
        s += badgeAt(g, c.x, c.z, '缺', '#c3ccd0');
      }
    } else if (f.kind === 'intrusion') {
      for (const c of f.cells || []) {
        if (c.z < g.lo || c.z > g.hi) continue;
        s += cellRectStroke(g, c.x, c.z, COLORS.forbidden, '', 'rgba(255,93,93,0.28)');
        s += badgeAt(g, c.x, c.z, '侵', COLORS.forbidden);
      }
    } else if (f.kind === 'overlap') {
      for (const c of f.cells || []) {
        if (c.z < g.lo || c.z > g.hi) continue;
        s += cellRectStroke(g, c.x, c.z, '#c77dff', '', 'rgba(199,125,255,0.30)');
        s += badgeAt(g, c.x, c.z, '叠', '#e3b8ff');
      }
    } else if (f.kind === 'pull') {
      for (const ev of f.events || []) {
        if (ev.cell.z < g.lo || ev.cell.z > g.hi) continue;
        const a = g.cellCenter(ev.cell.x, ev.cell.z);
        const b = g.cellCenter(ev.blocker.x, ev.blocker.z);
        s += `<line x1="${a.cx}" y1="${a.cy}" x2="${b.cx}" y2="${b.cy}" stroke="#ff9f43" stroke-width="3" stroke-dasharray="5 4" marker-end=""/>`;
        s += badgeAt(g, ev.cell.x, ev.cell.z, '阻', '#ffb86b');
      }
    } else if (f.kind === 'forbidden') {
      for (const sm of f.seams || []) {
        const px = g.X(sm.vertex.x), py = g.Yk(sm.vertex.z);
        if (sm.vertex.z < g.lo - 1 || sm.vertex.z > g.hi + 1) continue;
        s += `<circle cx="${px}" cy="${py}" r="12" fill="none" stroke="${COLORS.forbidden}" stroke-width="3"/>`;
      }
      for (const e of f.edges || []) s += forbiddenMark(e, g);
    }
  }
  return s;
}

/* ---------------- 结果面板与验件列表 ---------------- */

function renderResultPanel(r) {
  $('step-result').hidden = false;
  $('m-seams').textContent = r.seamCount;
  $('m-cavity').textContent = r.cavityCount;
  $('m-low').textContent = r.lowCells.length;
  $('m-high').textContent = r.highCells.length;
  $('m-time').textContent = `${r.elapsedMs} ms / ${r.enumerated} 候选`;
  $('download-name').textContent = `文件名形如 mold-low-X${r.x}Z${r.z}.raw / mold-high-X${r.x}Z${r.z}.raw`;
  $('download-low').disabled = false;
  $('download-high').disabled = false;

  const lines = [];
  lines.push(`# 分层归属（每行 z 层；C=模腔  L=低Z半模(-Z)  H=高Z半模(+Z)）`);
  for (let z = r.z - 1; z >= 0; z--) {
    const cells = [];
    for (let x = 0; x < r.x; x++) {
      const a = r.assignment[x + r.x * z];
      cells.push(a === -1 ? 'C' : a === 0 ? 'L' : 'H');
    }
    lines.push(`z=${String(z).padStart(2)}  ${cells.join(' ')}`);
  }
  $('layer-text').textContent = lines.join('\n');
  renderResult();
}

function showNoSolution(show, reason = '') {
  $('no-solution').hidden = !show;
  if (show) $('no-solution-reason').textContent = reason;
  $('step-result').hidden = true;
  $('download-low').disabled = true;
  $('download-high').disabled = true;
}

function renderVerifyPanel(v) {
  const banner = $('verify-banner');
  banner.hidden = false;
  if (v.accepted) {
    banner.className = 'verify-banner accept';
    banner.textContent = `✓ 验件合格：外部一对半模与当前模腔、禁缝要求兼容，可用于生产${v.seamsMore ? `（接缝 ${v.seamCount} 道，多于最优 ${v.optimalSeamCount} 道，按规则接受）` : `（接缝 ${v.seamCount} 道，最优 ${v.optimalSeamCount} 道）`}。`;
  } else {
    banner.className = 'verify-banner reject';
    const kinds = v.findings.map(f => f.title).join('、');
    banner.textContent = `✗ 验件不合格：发现 ${v.findings.length} 类缺陷（${kinds}），请按下方定位修正实物。`;
  }
  const sum = $('verify-summary');
  sum.innerHTML = '';
  const chips = [
    ['接缝数', v.seamCount, false],
    ['最优接缝', v.optimalSeamCount < 0 ? '–' : v.optimalSeamCount, false],
    ['低半模料格', v.lowMaterialCount, false],
    ['高半模料格', v.highMaterialCount, false],
  ];
  for (const [label, val, bad] of chips) {
    const span = document.createElement('span');
    span.className = `count-chip${bad ? ' bad' : ''}`;
    span.textContent = `${label}：${val}`;
    sum.append(span);
  }
  for (const f of v.findings) {
    const chip = document.createElement('span');
    chip.className = `count-chip bad`;
    const num = (f.message || '').match(/\d+/)?.[0] ?? '';
    chip.textContent = `${f.title} ${num}`;
    sum.append(chip);
  }

  const box = $('findings');
  box.innerHTML = '';
  for (const f of v.findings) {
    const card = document.createElement('article');
    card.className = `finding kind-${f.kind}`;
    const h = document.createElement('h3');
    h.textContent = `${f.title}（${f.kind}）`;
    const msg = document.createElement('p');
    msg.className = 'msg';
    msg.textContent = f.message;
    card.append(h, msg);

    const coord = document.createElement('div');
    coord.className = 'coord-chips';
    const cellChips = (f.cells || []).map(c => `<span class="coord-chip">(x=${c.x}, z=${c.z})</span>`).join('');
    const edgeChips = (f.edges || []).map(e => `<span class="coord-chip">${esc(edgeLabel(e))} [${edgeKey(e)}]</span>`).join('');
    const seamChips = (f.seams || []).map(s =>
      `<span class="coord-chip">接缝@格点(x=${s.vertex.x},z=${s.vertex.z})：${edgeKey(s.face1)}[半模${s.half1 === 0 ? '低' : '高'}] × ${edgeKey(s.face2)}[半模${s.half2 === 0 ? '低' : '高'}]</span>`).join('');
    coord.innerHTML = cellChips + edgeChips + seamChips;
    if (coord.children.length) card.append(coord);

    if ((f.details || []).length) {
      const det = document.createElement('details');
      const sumry = document.createElement('summary');
      sumry.textContent = `查看 ${f.details.length} 条抽离路径明细`;
      det.append(sumry);
      for (const line of f.details) {
        const d = document.createElement('div');
        d.className = 'event-line';
        d.textContent = line;
        det.append(d);
      }
      card.append(det);
    }
    box.append(card);
  }
}

/* ---------------- 流程动作 ---------------- */

function invalidateResult(reason) {
  if (state.result || state.verify) {
    state.result = null;
    state.verify = null;
    showNoSolution(false);
    $('verify-banner').hidden = true;
    $('verify-summary').innerHTML = '';
    $('findings').innerHTML = '';
    $('result-grid').innerHTML = '';
    setStatus(reason || '参数或禁缝已修改，请重新求解。');
  }
}

async function solve() {
  if (state.busy) return;
  let req;
  try {
    req = readParams();
  } catch (e) {
    setStatus(e.message, true);
    return;
  }
  if (!state.raw) {
    setStatus('请先载入坯料 RAW，或点击“载入示例条形坯料与禁缝”。', true);
    return;
  }
  if (state.raw.length !== req.x * req.z) {
    setStatus(`RAW 长度 ${state.raw.length} 字节与 X×Z=${req.x * req.z}（${req.x * req.z}）不一致，请重新载入正确尺寸的 RAW。`, true);
    return;
  }
  req.raw = bytesToBase64(state.raw);
  state.busy = true;
  $('solve').disabled = true;
  $('load-demo').disabled = true;
  setStatus('正在枚举分配并校验直抽/禁缝…');
  try {
    const r = await postJSON('/api/mold/solve', req);
    state.result = r;
    state.verify = null;
    showNoSolution(false);
    renderResultPanel(r);
    $('verify-banner').hidden = true;
    $('verify-summary').innerHTML = '';
    $('findings').innerHTML = '';
    setStatus(`求解完成：最少接缝 ${r.seamCount} 道；模腔 ${r.cavityCount} 格；候选 ${r.enumerated} 个；耗时 ${r.elapsedMs} ms。可下载两个 RAW 或载入外部件验件。`);
  } catch (e) {
    state.result = null;
    state.verify = null;
    showNoSolution(true, e.message);
    $('result-grid').innerHTML = '';
    setStatus(e.message, true);
  } finally {
    state.busy = false;
    $('solve').disabled = false;
    $('load-demo').disabled = false;
  }
}

async function verifyExternal() {
  if (state.busy) return;
  if (!state.extLow || !state.extHigh) {
    setStatus('请分别选择外部低 Z 与高 Z 半模 RAW。', true);
    return;
  }
  let req;
  try {
    req = readParams();
  } catch (e) {
    setStatus(e.message, true);
    return;
  }
  if (!state.raw) {
    setStatus('缺少当前坯料/模腔参数，请先载入坯料 RAW 或示例。', true);
    return;
  }
  if (state.extLow.length !== req.x * req.z || state.extHigh.length !== req.x * req.z) {
    setStatus(`外部 RAW 尺寸不符：低 ${state.extLow.length} / 高 ${state.extHigh.length} 字节，当前 X×Z=${req.x * req.z}=${req.x * req.z}。`, true);
    return;
  }
  req.raw = bytesToBase64(state.raw);
  const payload = { ...req, lowRaw: bytesToBase64(state.extLow), highRaw: bytesToBase64(state.extHigh) };
  state.busy = true;
  $('verify').disabled = true;
  setStatus('正在按当前模腔与禁缝核验外部实物…');
  try {
    const v = await postJSON('/api/mold/verify', payload);
    state.verify = v;
    renderVerifyPanel(v);
    renderResult();
    setStatus(v.accepted
      ? `验件合格（接缝 ${v.seamCount}，最优 ${v.optimalSeamCount}）。`
      : `验件不合格：${v.findings.map(f => f.title).join('、')}，已在图中与列表定位。`, !v.accepted);
  } catch (e) {
    setStatus(e.message, true);
  } finally {
    state.busy = false;
    $('verify').disabled = false;
  }
}

function applyDemo(req) {
  state.x = req.x;
  state.z = req.z;
  state.threshold = req.threshold || 1;
  state.margin = {
    xNeg: req.margin?.xNeg ?? 0,
    xPos: req.margin?.xPos ?? 0,
    zNeg: req.margin?.zNeg ?? 0,
    zPos: req.margin?.zPos ?? 0,
  };
  state.raw = base64ToBytes(req.raw);
  state.rawName = 'mold-demo';
  state.forbidden = new Map();
  for (const e of req.forbidden || []) state.forbidden.set(edgeKey(e), { ...e });
  state.viewLo = 0;
  state.viewHi = state.z - 1;
  state.result = null;
  state.verify = null;
  state.extLow = state.extHigh = null;
  state.extLowName = state.extHighName = '';
  $('ext-low-file').value = '';
  $('ext-high-file').value = '';
  $('ext-info').textContent = '尚未载入外部半模。';
  $('verify').disabled = true;
  syncInputsFromState();
  $('raw-info').textContent = `已载入示例坯料：${state.x}×${state.z}=${state.raw.length} 字节（X 最快），原件 ${countNonZero(state.raw, state.threshold)} 格达到阈值 ${state.threshold}。`;
}

function countNonZero(raw, th) {
  let n = 0;
  for (const b of raw) if (b >= th) n++;
  return n;
}

async function loadDemoAndSolve() {
  if (state.busy) return;
  setStatus('正在载入内置示例…');
  try {
    const req = await getJSON('/api/mold/demo');
    applyDemo(req);
    showNoSolution(false);
    renderEditor();
    $('result-grid').innerHTML = '';
    $('step-result').hidden = true;
    await solve();
  } catch (e) {
    setStatus(`载入示例失败：${e.message}`, true);
  }
}

/* ---------------- 事件绑定 ---------------- */

function bindNumberInputs() {
  const ids = [
    ['dim-x', v => { state.x = v; clampCrop(); pruneForbidden(); invalidateResult(); renderEditor(); }],
    ['dim-z', v => { state.z = v; clampCrop(); pruneForbidden(); invalidateResult(); renderEditor(); }],
    ['threshold', v => { state.threshold = v; invalidateResult(); renderEditor(); }],
    ['m-xn', v => { state.margin.xNeg = v; invalidateResult(); renderEditor(); }],
    ['m-xp', v => { state.margin.xPos = v; invalidateResult(); renderEditor(); }],
    ['m-zn', v => { state.margin.zNeg = v; invalidateResult(); renderEditor(); }],
    ['m-zp', v => { state.margin.zPos = v; invalidateResult(); renderEditor(); }],
    ['view-lo', v => { state.viewLo = v; renderEditor(); if (state.result) renderResult(); }],
    ['view-hi', v => { state.viewHi = v; renderEditor(); if (state.result) renderResult(); }],
  ];
  for (const [id, onchange] of ids) {
    $(id).addEventListener('change', () => {
      const v = $(id).valueAsNumber;
      if (!Number.isInteger(v)) { setStatus(`${id} 需要整数`, true); return; }
      onchange(v);
    });
  }
}

function clampCrop() {
  state.viewLo = Math.max(0, Math.min(state.viewLo, state.z - 1));
  state.viewHi = Math.max(state.viewLo, Math.min(state.viewHi, state.z - 1));
  $('view-lo').value = state.viewLo;
  $('view-hi').value = state.viewHi;
}

function pruneForbidden() {
  for (const [key, e] of [...state.forbidden]) {
    const ok = e.dir === 'H'
      ? (e.a >= 0 && e.a < state.x && e.b >= 0 && e.b <= state.z)
      : (e.a >= 0 && e.a < state.z && e.b >= 0 && e.b <= state.x);
    if (!ok) state.forbidden.delete(key);
  }
}

function bindFileInputs() {
  $('raw-file').addEventListener('change', async ev => {
    const file = ev.target.files[0];
    if (!file) return;
    try {
      const bytes = new Uint8Array(await file.arrayBuffer());
      state.raw = bytes;
      state.rawName = file.name;
      state.viewLo = 0;
      state.viewHi = state.z - 1;
      syncInputsFromState();
      const warn = bytes.length !== state.x * state.z
        ? `；但长度 ${bytes.length} 与当前 X×Z=${state.x * state.z} 不符，求解会被后端拒绝，请调整尺寸`
        : '';
      $('raw-info').textContent = `已载入 ${file.name}：${bytes.length} 字节${warn}。`;
      invalidateResult('坯料已更换，请重新求解。');
      renderEditor();
    } catch (e) {
      setStatus(`RAW 读取失败：${e.message}`, true);
    } finally {
      ev.target.value = '';
    }
  });

  const bindExt = (inputId, which) => {
    $(inputId).addEventListener('change', async ev => {
      const file = ev.target.files[0];
      if (!file) return;
      try {
        const bytes = new Uint8Array(await file.arrayBuffer());
        if (which === 'low') { state.extLow = bytes; state.extLowName = file.name; }
        else { state.extHigh = bytes; state.extHighName = file.name; }
        $('ext-info').textContent = `低 Z 半模：${state.extLowName || '未选'}（${state.extLow?.length ?? 0} 字节）；高 Z 半模：${state.extHighName || '未选'}（${state.extHigh?.length ?? 0} 字节）。`;
        $('verify').disabled = !(state.extLow && state.extHigh);
      } catch (e) {
        setStatus(`外部 RAW 读取失败：${e.message}`, true);
      } finally {
        ev.target.value = '';
      }
    });
  };
  bindExt('ext-low-file', 'low');
  bindExt('ext-high-file', 'high');
}

function bindGridInteraction() {
  $('edit-grid').addEventListener('click', ev => {
    const hit = ev.target.closest ? ev.target.closest('[data-edge]') : null;
    if (!hit) return;
    const key = hit.getAttribute('data-edge');
    if (state.forbidden.has(key)) {
      state.forbidden.delete(key);
    } else {
      const e = parseEdgeKey(key);
      if (e) state.forbidden.set(key, e);
    }
    invalidateResult('禁缝标记已修改，请重新求解。');
    renderEditor();
  });
}

function bindButtons() {
  $('load-demo').addEventListener('click', loadDemoAndSolve);
  $('solve').addEventListener('click', solve);
  $('verify').addEventListener('click', verifyExternal);
  $('clear-forbidden').addEventListener('click', () => {
    state.forbidden.clear();
    invalidateResult('禁缝已清除，请重新求解。');
    renderEditor();
  });
  $('view-reset').addEventListener('click', () => {
    state.viewLo = 0;
    state.viewHi = state.z - 1;
    syncInputsFromState();
    renderEditor();
    if (state.result) renderResult();
  });
  $('download-low').addEventListener('click', () => {
    if (!state.result) return;
    downloadBlob(`mold-low-X${state.result.x}Z${state.result.z}.raw`,
      new Blob([base64ToBytes(state.result.lowRaw)], { type: 'application/octet-stream' }));
  });
  $('download-high').addEventListener('click', () => {
    if (!state.result) return;
    downloadBlob(`mold-high-X${state.result.x}Z${state.result.z}.raw`,
      new Blob([base64ToBytes(state.result.highRaw)], { type: 'application/octet-stream' }));
  });
}

/* ---------------- 启动：渲染空编辑图并自动载入示例 ---------------- */

bindNumberInputs();
bindFileInputs();
bindGridInteraction();
bindButtons();
renderEditor();
// 自动载入内置示例并求解，打开页面即可看到模腔与分模线（失败时停留在手工状态）。
loadDemoAndSolve();
