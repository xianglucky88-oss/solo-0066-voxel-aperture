'use strict';

/* 体窗探测器对照前端：无第三方依赖，直接使用 /api/detector/* JSON。 */
const $ = (id) => document.getElementById(id);

const CORNER_AXES = ['x', 'y', 'z'];
const CORNER_DEFS = [
  { index: 0, key: 'tl', label: '左上 TL' },
  { index: 1, key: 'tr', label: '右上 TR' },
  { index: 2, key: 'bl', label: '左下 BL' },
  { index: 3, key: 'br', label: '右下 BR' },
];
const PLANE_DEFS = [
  { key: 'near', label: '近端' },
  { key: 'far', label: '远端' },
];

const DEFAULT_NEAR = [
  { x: -0.15, y: -0.10, z: 1.2 + 0.05 * -0.15 - 0.03 * -0.10 },
  { x: 1.15, y: -0.08, z: 1.2 + 0.05 * 1.15 - 0.03 * -0.08 },
  { x: -0.10, y: 1.12, z: 1.2 + 0.05 * -0.10 - 0.03 * 1.12 },
  { x: 1.12, y: 1.10, z: 1.2 + 0.05 * 1.12 - 0.03 * 1.10 },
];
const DEFAULT_FAR = [
  { x: 0.05, y: 0.05, z: -0.20 + 0.04 * 0.05 + 0.02 * 0.05 },
  { x: 0.95, y: 0.04, z: -0.20 + 0.04 * 0.95 + 0.02 * 0.04 },
  { x: 0.04, y: 0.95, z: -0.20 + 0.04 * 0.04 + 0.02 * 0.95 },
  { x: 0.96, y: 0.96, z: -0.20 + 0.04 * 0.96 + 0.02 * 0.96 },
];

const state = {
  request: null,
  result: null,
  selected: null,
  imageB64: { sample: null, dark: null, blank: null },
  densityB64: null,
  probeText: '',
  revision: 0,
};

function setStatus(message, isError = false) {
  const el = $('status');
  el.textContent = message;
  el.classList.toggle('error', Boolean(isError));
}

function clamp(v, lo, hi) {
  return Math.max(lo, Math.min(hi, v));
}

function mixColor(a, b, t) {
  return [
    Math.round(a[0] + (b[0] - a[0]) * t),
    Math.round(a[1] + (b[1] - a[1]) * t),
    Math.round(a[2] + (b[2] - a[2]) * t),
  ];
}

function grayColor(v) {
  const c = Math.round(clamp(v, 0, 1) * 255);
  return `rgb(${c},${c},${c})`;
}

function residualColor(value, maxAbs) {
  const t = clamp(value / Math.max(maxAbs, 1e-12), -1, 1);
  const white = [245, 247, 250];
  const blue = [37, 99, 235];
  const red = [220, 38, 38];
  const rgb = t < 0 ? mixColor(white, blue, -t) : mixColor(white, red, t);
  return `rgb(${rgb[0]},${rgb[1]},${rgb[2]})`;
}

function fileToBase64(file) {
  return new Promise((resolve, reject) => {
    const reader = new FileReader();
    reader.onload = () => {
      const bytes = new Uint8Array(reader.result);
      let binary = '';
      const chunkSize = 0x8000;
      for (let i = 0; i < bytes.length; i += chunkSize) {
        binary += String.fromCharCode(...bytes.subarray(i, i + chunkSize));
      }
      resolve(btoa(binary));
    };
    reader.onerror = () => reject(reader.error || new Error('文件读取失败'));
    reader.readAsArrayBuffer(file);
  });
}

function imageFieldToBase64(field) {
  if (typeof field === 'string') return field;
  if (field && typeof field === 'object') {
    return field.data || field.raw || field.base64 || null;
  }
  return null;
}

function normalizePoint(value) {
  if (Array.isArray(value)) {
    return { x: Number(value[0]), y: Number(value[1]), z: Number(value[2]) };
  }
  if (value && typeof value === 'object') {
    return {
      x: Number(value.x ?? value.X ?? 0),
      y: Number(value.y ?? value.Y ?? 0),
      z: Number(value.z ?? value.Z ?? 0),
    };
  }
  return { x: 0, y: 0, z: 0 };
}

function normalizeQuad(value) {
  if (Array.isArray(value) && value.length === 4) return value.map(normalizePoint);
  if (value && typeof value === 'object') {
    return [value.tl ?? value.topLeft, value.tr ?? value.topRight, value.bl ?? value.bottomLeft, value.br ?? value.bottomRight]
      .map(normalizePoint);
  }
  return null;
}

function buildCalibrationTable() {
  const tbody = $('calRows');
  tbody.replaceChildren();
  for (const plane of PLANE_DEFS) {
    for (const corner of CORNER_DEFS) {
      const tr = document.createElement('tr');
      const planeTd = document.createElement('td');
      planeTd.textContent = plane.label;
      const cornerTd = document.createElement('td');
      cornerTd.className = 'corner-name';
      cornerTd.textContent = corner.label;
      tr.append(planeTd, cornerTd);
      for (const axis of CORNER_AXES) {
        const td = document.createElement('td');
        const input = document.createElement('input');
        input.type = 'number';
        input.step = 'any';
        input.dataset.plane = plane.key;
        input.dataset.corner = String(corner.index);
        input.dataset.axis = axis;
        input.value = String(DEFAULT_NEAR[corner.index][axis]);
        input.setAttribute('aria-label', `${plane.label}${corner.label}${axis.toUpperCase()}`);
        td.append(input);
        tr.append(td);
      }
      tbody.append(tr);
    }
  }
}

function readCalibrationInputs() {
  const out = {
    near: Array.from({ length: 4 }, () => ({ x: 0, y: 0, z: 0 })),
    far: Array.from({ length: 4 }, () => ({ x: 0, y: 0, z: 0 })),
  };
  document.querySelectorAll('.cal-table input').forEach((input) => {
    const plane = input.dataset.plane;
    const corner = Number(input.dataset.corner);
    const axis = input.dataset.axis;
    const value = Number(input.value);
    if (input.value.trim() === '' || !Number.isFinite(value)) {
      throw new Error(`标定输入 ${plane}.${corner}.${axis} 必须是有限数值`);
    }
    out[plane][corner][axis] = value;
  });
  return out;
}

function setCalibrationInputs(near, far) {
  const quads = { near: normalizeQuad(near) || DEFAULT_NEAR, far: normalizeQuad(far) || DEFAULT_FAR };
  document.querySelectorAll('.cal-table input').forEach((input) => {
    const plane = input.dataset.plane;
    const corner = Number(input.dataset.corner);
    const axis = input.dataset.axis;
    input.value = String(quads[plane][corner][axis]);
  });
}

function applyRequestToForm(req) {
  if (Number.isFinite(req.width)) $('width').value = req.width;
  if (Number.isFinite(req.height)) $('height').value = req.height;
  $('endian').value = req.imageEndian || req.endian || 'little';
  if (Number.isFinite(req.q)) {
    $('q').value = String(req.q);
    $('qOut').value = Number(req.q).toFixed(3);
  }
  const k = req.attenuation ?? req.attenuationScale ?? req.mu ?? req.k ??
    (typeof req.density === 'number' ? req.density : undefined);
  if (Number.isFinite(k)) $('attenuation').value = String(k);
  if (Number.isFinite(req.zMin)) $('zMin').value = String(req.zMin);
  if (Number.isFinite(req.zMax)) $('zMax').value = String(req.zMax);

  const near = normalizeQuad(req.near) || req.nearPlane || req.nearCorners;
  const far = normalizeQuad(req.far) || req.farPlane || req.farCorners;
  setCalibrationInputs(near, far);

  const density = req.density && typeof req.density === 'object' ? req.density : null;
  const size = req.densitySize || req.densityDimensions ||
    (Array.isArray(req.size) && req.size.length === 3 ? req.size : null) ||
    (density ? [density.x, density.y, density.z] : null);
  if (size && size.length === 3 && size.every(Number.isFinite)) {
    $('densityX').value = size[0];
    $('densityY').value = size[1];
    $('densityZ').value = size[2];
  }

  state.imageB64.sample = imageFieldToBase64(req.sample);
  state.imageB64.dark = imageFieldToBase64(req.dark);
  state.imageB64.blank = imageFieldToBase64(req.blank);
  $('sampleFileStatus').textContent = state.imageB64.sample ? '已使用请求中的样品 Base64 RAW' : '请求中的样品为数值数组或缺失';
  $('darkFileStatus').textContent = state.imageB64.dark ? '已使用请求中的暗场 Base64 RAW' : '请求中的暗场为数值数组或缺失';
  $('blankFileStatus').textContent = state.imageB64.blank ? '已使用请求中的空束 Base64 RAW' : '请求中的空束为数值数组或缺失';
}

function buildRequestFromForm() {
  const width = Number($('width').value);
  const height = Number($('height').value);
  if (!Number.isInteger(width) || !Number.isInteger(height) || width <= 0 || height <= 0) {
    throw new Error('宽和高必须是正整数');
  }
  const q = Number($('q').value);
  if (!Number.isFinite(q) || q < 0 || q > 0.5) throw new Error('q 必须位于 [0,0.5]');
  const attenuation = Number($('attenuation').value);
  if (!Number.isFinite(attenuation) || attenuation < 0) throw new Error('衰减标量必须是非负有限数');
  const zMin = Number($('zMin').value);
  const zMax = Number($('zMax').value);
  if (!Number.isFinite(zMin) || !Number.isFinite(zMax) || zMax <= zMin) throw new Error('Z 裁切区间必须满足 zMax > zMin');

  const cal = readCalibrationInputs();
  const base = state.request ? JSON.parse(JSON.stringify(state.request)) : {};
  const req = base;
  req.width = width;
  req.height = height;
  req.imageEndian = $('endian').value;
  req.q = q;
  req.attenuation = attenuation;
  req.zMin = zMin;
  req.zMax = zMax;
  req.near = cal.near;
  req.far = cal.far;

  for (const key of ['clip', 'zClip', 'zclip', 'clipZ', 'zCrop', 'z_crop', 'cropZ', 'clipRatio',
    'zRange', 'zrange', 'zBounds', 'cropRange']) {
    delete req[key];
  }

  if (state.imageB64.sample) req.sample = state.imageB64.sample;
  if (state.imageB64.dark) req.dark = state.imageB64.dark;
  if (state.imageB64.blank) req.blank = state.imageB64.blank;

  if (state.densityB64) {
    const dx = Number($('densityX').value);
    const dy = Number($('densityY').value);
    const dz = Number($('densityZ').value);
    if (![dx, dy, dz].every((v) => Number.isInteger(v) && v > 0)) {
      throw new Error('密度网格 X/Y/Z 必须是正整数');
    }
    req.densityRaw = state.densityB64;
    req.densitySize = [dx, dy, dz];
    delete req.density;
  }
  return req;
}

function canvasCellSize(width, height) {
  return Math.max(1, Math.min(16, Math.floor(760 / Math.max(width, height))));
}

function paintDetectorCanvas(canvas, kind) {
  const result = state.result;
  const W = result.width;
  const H = result.height;
  const cell = canvasCellSize(W, H);
  canvas.width = W * cell;
  canvas.height = H * cell;
  const ctx = canvas.getContext('2d');
  ctx.imageSmoothingEnabled = false;
  ctx.fillStyle = '#0b1114';
  ctx.fillRect(0, 0, canvas.width, canvas.height);

  let residualMax = 1e-6;
  if (kind === 'residual') {
    for (let i = 0; i < result.count; i++) {
      if (result.residualAvailable[i]) residualMax = Math.max(residualMax, Math.abs(result.residual[i]));
    }
  }

  for (let y = 0; y < H; y++) {
    for (let x = 0; x < W; x++) {
      const i = y * W + x;
      const px = x * cell;
      const py = y * cell;
      let fill;
      let isMissing = Boolean(result.missing[i]);
      if (kind === 'observed') {
        fill = isMissing ? '#ff2bd6' : grayColor(result.corrected[i]);
      } else if (kind === 'forecast') {
        fill = grayColor(result.forecast[i]);
      } else {
        fill = result.residualAvailable[i] ? residualColor(result.residual[i], residualMax) : '#20262b';
      }
      ctx.fillStyle = fill;
      ctx.fillRect(px, py, cell, cell);

      if (isMissing && (kind === 'observed' || kind === 'residual')) {
        ctx.strokeStyle = kind === 'observed' ? 'rgba(18,0,24,0.82)' : 'rgba(255,43,214,0.55)';
        ctx.lineWidth = Math.max(1, cell / 7);
        ctx.beginPath();
        ctx.moveTo(px, py + cell);
        ctx.lineTo(px + cell, py);
        ctx.stroke();
      }
    }
  }

  if (state.selected) {
    const { x, y } = state.selected;
    ctx.strokeStyle = '#ffe66d';
    ctx.lineWidth = Math.max(1.5, cell / 5);
    ctx.strokeRect(x * cell + 1, y * cell + 1, cell - 2, cell - 2);
  }
}

function renderAllCanvases() {
  if (!state.result) return;
  paintDetectorCanvas($('observedCanvas'), 'observed');
  paintDetectorCanvas($('forecastCanvas'), 'forecast');
  paintDetectorCanvas($('residualCanvas'), 'residual');
}

function decodeU16At(field, index, endian) {
  if (Array.isArray(field)) return Number(field[index]);
  let b64 = null;
  if (typeof field === 'string') b64 = field;
  else if (field && typeof field === 'object') b64 = field.data || field.raw || field.base64 || null;
  if (!b64) return null;
  try {
    let s = String(b64).trim();
    if (s.startsWith('data:')) s = s.slice(s.indexOf(',') + 1);
    const binary = atob(s);
    const j = index * 2;
    if (j + 1 >= binary.length) return null;
    const b0 = binary.charCodeAt(j);
    const b1 = binary.charCodeAt(j + 1);
    return endian === 'big' ? ((b0 << 8) | b1) & 0xffff : ((b1 << 8) | b0) & 0xffff;
  } catch {
    return null;
  }
}

function missingReason(req, i) {
  const endian = req.imageEndian || req.endian || 'little';
  const s = decodeU16At(req.sample, i, endian);
  const d = decodeU16At(req.dark, i, endian);
  const b = decodeU16At(req.blank, i, endian);
  if (d === null || b === null) return '满足服务端缺测判定';
  if (b <= d) return '空束不高于暗场';
  if (s !== null && (s < Math.min(d, b) || s > Math.max(d, b))) return '样品超出暗场/空束区间';
  return '输入值触发缺测规则';
}

function updateProbe() {
  const box = $('probe');
  const copyBtn = $('copyProbeBtn');
  if (!state.result || !state.selected) {
    box.textContent = '点击任一画面中的像素，这里会显示浮点预报和可用残差。';
    copyBtn.disabled = true;
    state.probeText = '';
    return;
  }
  const { x, y } = state.selected;
  const r = state.result;
  const i = y * r.width + x;
  const forecast = r.forecast[i];
  const missing = Boolean(r.missing[i]);
  const residual = r.residual[i];
  const req = state.request || {};
  const endian = req.imageEndian || req.endian || 'little';
  const rawS = decodeU16At(req.sample, i, endian);
  const rawD = decodeU16At(req.dark, i, endian);
  const rawB = decodeU16At(req.blank, i, endian);

  const residualClass = residual < 0 ? 'residual-neg' : 'residual-pos';
  const rows = [
    ['像素位置', `列 ${x + 1} / 行 ${y + 1}（零基索引 ${x},${y}，i=${i}）`],
    ['原始样品 / 暗场 / 空束', `${rawS ?? '—'} / ${rawD ?? '—'} / ${rawB ?? '—'}`],
    ['初始曝光 E0', forecast === null ? '—' : r.initialExposure[i].toFixed(12)],
    ['浮点预报', forecast.toFixed(12)],
  ];
  if (missing) {
    rows.push(['实拍校正', '缺测（' + missingReason(req, i) + '）']);
    rows.push(['可用残差', '不可用；该像素仍参与预报交换']);
  } else {
    rows.push(['实拍校正', r.corrected[i].toFixed(12)]);
    rows.push(['残差（实拍−预报）', `${residual >= 0 ? '+' : ''}${residual.toFixed(12)}`]);
  }

  box.innerHTML = `<div class="probe-grid">${rows.map(([k, v]) => {
    let cls = 'probe-value';
    if (k === '浮点预报') cls += ' forecast';
    if (k === '残差（实拍−预报）') cls += ' ' + residualClass;
    if (k === '实拍校正' && missing) cls += ' missing';
    if (k === '可用残差') cls += ' missing';
    return `<div class="probe-item"><span class="probe-key">${k}</span><span class="${cls}">${v}</span></div>`;
  }).join('')}</div>`;

  state.probeText = [
    `pixel=(${x},${y}) index=${i}`,
    `forecast=${forecast.toFixed(12)}`,
    missing ? 'corrected=missing residual=unavailable' :
      `corrected=${r.corrected[i].toFixed(12)} residual=${residual.toFixed(12)}`,
    rawS !== null ? `sample=${rawS} dark=${rawD} blank=${rawB}` : '',
  ].filter(Boolean).join('\n');
  copyBtn.disabled = false;
}

function updateSummary() {
  const r = state.result;
  $('summaryText').textContent =
    `画面 ${r.width}×${r.height}（${r.count} 像素）｜有效校正 ${r.availableCount}｜缺测 ${r.missingCount}｜q=${r.q}｜k=${r.attenuation}｜服务端耗时 ${r.elapsedMs || 0} ms` +
    `｜残差范围 [${r.residualMin.toFixed(6)}, ${r.residualMax.toFixed(6)}]`;
}

async function runRequest(request) {
  const revision = ++state.revision;
  setStatus('正在运行对照…');
  try {
    const response = await fetch('/api/detector/run', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(request),
    });
    const data = await response.json();
    if (!response.ok || data.ok === false) {
      throw new Error(data.error || `HTTP ${response.status}`);
    }
    if (revision !== state.revision) return;
    state.result = data;
    state.request = request;
    state.selected = null;
    updateSummary();
    renderAllCanvases();
    updateProbe();
    $('downloadJsonBtn').disabled = false;
    $('downloadPngBtn').disabled = false;
    setStatus(`对照完成：保留当前有效画面；${data.missingCount} 个缺测已标出。`);
  } catch (error) {
    if (revision !== state.revision) return;
    // Deliberately do not clear state.result/canvases: invalid calibration or
    // a bad request keeps the last successful comparison on screen.
    setStatus(`错误：${error.message}。已保留上次有效对照。`, true);
  }
}

async function loadDemo() {
  const revision = ++state.revision;
  setStatus('正在载入内置演示…');
  try {
    const response = await fetch('/api/detector/demo');
    const request = await response.json();
    if (!response.ok) throw new Error(request.error || `HTTP ${response.status}`);
    if (revision !== state.revision) return;
    state.request = request;
    state.imageB64 = { sample: null, dark: null, blank: null };
    state.densityB64 = null;
    applyRequestToForm(request);
    $('jsonRequest').value = JSON.stringify(request, null, 2);
    await runRequest(request);
  } catch (error) {
    setStatus(`演示载入失败：${error.message}`, true);
  }
}

function downloadBlob(filename, blob) {
  const url = URL.createObjectURL(blob);
  const a = document.createElement('a');
  a.href = url;
  a.download = filename;
  document.body.append(a);
  a.click();
  a.remove();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}

function downloadCombinedPng() {
  const cards = [
    { canvas: $('observedCanvas'), label: '实拍校正（品红=缺测）' },
    { canvas: $('forecastCanvas'), label: '预报' },
    { canvas: $('residualCanvas'), label: '残差 实拍-预报' },
  ];
  const pad = 18;
  const labelH = 34;
  const gap = 18;
  const totalW = pad * 2 + cards.reduce((s, c) => s + c.canvas.width, 0) + gap * (cards.length - 1);
  const maxH = Math.max(...cards.map((c) => c.canvas.height));
  const out = document.createElement('canvas');
  out.width = totalW;
  out.height = pad * 2 + labelH + maxH;
  const ctx = out.getContext('2d');
  ctx.fillStyle = '#10191d';
  ctx.fillRect(0, 0, out.width, out.height);
  ctx.fillStyle = '#f0f3ed';
  ctx.font = '700 20px system-ui, sans-serif';
  let x = pad;
  for (const card of cards) {
    ctx.fillText(card.label, x, pad + 22);
    ctx.drawImage(card.canvas, x, pad + labelH);
    x += card.canvas.width + gap;
  }
  out.toBlob((blob) => {
    if (blob) downloadBlob('detector-comparison.png', blob);
  }, 'image/png');
}

function bindCanvasClicks() {
  for (const id of ['observedCanvas', 'forecastCanvas', 'residualCanvas']) {
    $(id).addEventListener('click', (event) => {
      if (!state.result) return;
      const canvas = event.currentTarget;
      const rect = canvas.getBoundingClientRect();
      const x = Math.floor(((event.clientX - rect.left) / rect.width) * state.result.width);
      const y = Math.floor(((event.clientY - rect.top) / rect.height) * state.result.height);
      if (x < 0 || y < 0 || x >= state.result.width || y >= state.result.height) return;
      state.selected = { x, y };
      renderAllCanvases();
      updateProbe();
    });
  }
}

function bindFileInputs() {
  const bindImage = (inputId, statusId, key) => {
    $(inputId).addEventListener('change', async (event) => {
      const file = event.target.files && event.target.files[0];
      if (!file) return;
      try {
        state.imageB64[key] = await fileToBase64(file);
        $(statusId).textContent = `已选择 ${file.name}（${file.size} 字节），运行时按 ${$('endian').value} 解析`;
        setStatus(`已读入 ${key} 文件：${file.name}`);
      } catch (error) {
        setStatus(`文件读取失败：${error.message}`, true);
      }
    });
  };
  bindImage('sampleFile', 'sampleFileStatus', 'sample');
  bindImage('darkFile', 'darkFileStatus', 'dark');
  bindImage('blankFile', 'blankFileStatus', 'blank');

  $('densityFile').addEventListener('change', async (event) => {
    const file = event.target.files && event.target.files[0];
    if (!file) return;
    try {
      state.densityB64 = await fileToBase64(file);
      $('densityFileStatus').textContent = `已选择 ${file.name}（${file.size} 字节），按 U8 密度与 X/Y/Z 尺寸解析`;
    } catch (error) {
      setStatus(`密度文件读取失败：${error.message}`, true);
    }
  });

  $('jsonFile').addEventListener('change', (event) => {
    const file = event.target.files && event.target.files[0];
    if (!file) return;
    const reader = new FileReader();
    reader.onload = () => {
      $('jsonRequest').value = String(reader.result || '');
      setStatus('JSON 文件已载入文本框，点击“解析 JSON 并填入表单”');
    };
    reader.onerror = () => setStatus('JSON 文件读取失败', true);
    reader.readAsText(file);
  });
}

function bindUi() {
  buildCalibrationTable();
  $('q').addEventListener('input', () => {
    $('qOut').value = Number($('q').value).toFixed(3);
  });
  $('detectorForm').addEventListener('submit', (event) => {
    event.preventDefault();
    try {
      const request = buildRequestFromForm();
      $('jsonRequest').value = JSON.stringify(request, null, 2);
      void runRequest(request);
    } catch (error) {
      setStatus(`输入无效：${error.message}。已保留上次有效对照。`, true);
    }
  });
  $('demoBtn').addEventListener('click', () => void loadDemo());
  $('parseJsonBtn').addEventListener('click', () => {
    try {
      const request = JSON.parse($('jsonRequest').value);
      state.request = request;
      state.imageB64 = {
        sample: imageFieldToBase64(request.sample),
        dark: imageFieldToBase64(request.dark),
        blank: imageFieldToBase64(request.blank),
      };
      state.densityB64 = null;
      applyRequestToForm(request);
      setStatus('JSON 已解析并填入表单；点击“运行对照”。');
    } catch (error) {
      setStatus(`JSON 解析失败：${error.message}`, true);
    }
  });
  $('downloadJsonBtn').addEventListener('click', () => {
    if (!state.result) return;
    downloadBlob('detector-result.json', new Blob([JSON.stringify(state.result, null, 2)], { type: 'application/json' }));
  });
  $('downloadPngBtn').addEventListener('click', downloadCombinedPng);
  $('copyProbeBtn').addEventListener('click', async () => {
    if (!state.probeText) return;
    try {
      await navigator.clipboard.writeText(state.probeText);
      setStatus('点取数值已复制');
    } catch {
      const ta = document.createElement('textarea');
      ta.value = state.probeText;
      document.body.append(ta);
      ta.select();
      document.execCommand('copy');
      ta.remove();
      setStatus('点取数值已复制');
    }
  });
  bindCanvasClicks();
  bindFileInputs();
}

bindUi();
void loadDemo();
