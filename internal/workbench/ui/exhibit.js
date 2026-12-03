// 体窗 · 镂空展品双屏影子设计 —— 页面逻辑（原生 ES Module，无外部依赖）。

const $ = id => document.getElementById(id);

const state = {
  x: 4, y: 4, z: 8,
  raw: null,        // Uint8Array，长度 X*Y*Z，格序 x 最快、y 次之、z 最后
  rawName: '',
  base: null,       // {x, y}，最低层 z=0
  xz: null,         // { rows: string[Z]（顶行在前）, name: string }
  yz: null,
  result: null,
  busy: false,
};

const statusEl = $('status');
function setStatus(message, kind = '') {
  statusEl.textContent = message;
  statusEl.className = kind;
}

/* ---------------- 编解码与绘图工具 ---------------- */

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

// 把顶行在前的 0/1 行数组画到 canvas：黑格=1，附带坐标刻度（左为 z，下为 x/y）。
function drawShadow(canvas, rows, width, height, cell = 30) {
  const ml = 34, mb = 22, mt = 12, mr = 10;
  canvas.width = ml + width * cell + mr;
  canvas.height = mt + height * cell + mb;
  const ctx = canvas.getContext('2d');
  ctx.fillStyle = '#ffffff';
  ctx.fillRect(0, 0, canvas.width, canvas.height);

  for (let i = 0; i < height; i++) {
    const row = rows[i] || '';
    for (let cx = 0; cx < width; cx++) {
      if (row[cx] === '1') {
        ctx.fillStyle = '#141414';
        ctx.fillRect(ml + cx * cell, mt + i * cell, cell, cell);
      }
    }
  }

  ctx.strokeStyle = 'rgba(0,0,0,0.30)';
  ctx.lineWidth = 1;
  ctx.beginPath();
  for (let cx = 0; cx <= width; cx++) {
    const px = ml + cx * cell + 0.5;
    ctx.moveTo(px, mt);
    ctx.lineTo(px, mt + height * cell);
  }
  for (let i = 0; i <= height; i++) {
    const py = mt + i * cell + 0.5;
    ctx.moveTo(ml, py);
    ctx.lineTo(ml + width * cell, py);
  }
  ctx.stroke();

  ctx.fillStyle = '#3a4642';
  ctx.font = `${Math.max(10, Math.round(cell * 0.42))}px system-ui, sans-serif`;
  ctx.textBaseline = 'middle';
  ctx.textAlign = 'center';
  for (let cx = 0; cx < width; cx++) {
    ctx.fillText(String(cx), ml + cx * cell + cell / 2, mt + height * cell + mb / 2 + 2);
  }
  ctx.textAlign = 'right';
  for (let i = 0; i < height; i++) {
    const z = height - 1 - i; // 顶行对应最高 Z
    ctx.fillText('z' + z, ml - 7, mt + i * cell + cell / 2);
  }
}

function zeroRows(width, height) {
  return Array.from({ length: height }, () => '0'.repeat(width));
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

function exportPatternPNG(rows, width, height, filename) {
  const canvas = document.createElement('canvas');
  canvas.width = width;
  canvas.height = height;
  const ctx = canvas.getContext('2d');
  ctx.fillStyle = '#ffffff';
  ctx.fillRect(0, 0, width, height);
  ctx.fillStyle = '#000000';
  for (let top = 0; top < height; top++) {
    for (let x = 0; x < width; x++) {
      if ((rows[top] || '')[x] === '1') ctx.fillRect(x, top, 1, 1);
    }
  }
  canvas.toBlob(blob => {
    if (blob) downloadBlob(filename, blob);
  }, 'image/png');
}

/* ---------------- 坯料与底座 ---------------- */

function rawIndex(x, y, z) {
  return x + state.x * (y + state.y * z);
}

function firstAvailableBase() {
  for (let y = 0; y < state.y; y++) {
    for (let x = 0; x < state.x; x++) {
      if (state.raw && state.raw[rawIndex(x, y, 0)] !== 0) return { x, y };
    }
  }
  return null;
}

function renderBaseGrid() {
  const grid = $('base-grid');
  grid.style.setProperty('--cols', state.x);
  grid.innerHTML = '';
  for (let y = 0; y < state.y; y++) {
    for (let x = 0; x < state.x; x++) {
      const idx = rawIndex(x, y, 0);
      const available = !!state.raw && state.raw[idx] !== 0;
      const isBase = state.base && state.base.x === x && state.base.y === y;
      const btn = document.createElement('button');
      btn.type = 'button';
      btn.className = 'cell ' + (available ? 'avail' : 'off') + (isBase ? ' base' : '');
      btn.disabled = !available;
      btn.setAttribute('aria-pressed', String(!!isBase));
      btn.title = `最低层 z=0 格 (x=${x + 1}, y=${y + 1})${available ? '：RAW 有料' : '：RAW 为 0，不可选'}`;
      const coord = document.createElement('span');
      coord.className = 'coord';
      coord.textContent = `${x},${y}`;
      btn.appendChild(coord);
      if (available) {
        btn.addEventListener('click', () => {
          state.base = { x, y };
          renderBaseGrid();
          renderLayerStrip();
          updateBaseInfo();
          refreshSolve();
          setStatus(`已指定底座 (x=${x + 1}, y=${y + 1}, z=0)`, 'ok');
        });
      }
      grid.appendChild(btn);
    }
  }
  updateBaseInfo();
}

function updateBaseInfo() {
  const el = $('base-info');
  if (!state.base) {
    el.textContent = state.raw ? '请在上方最低层网格中点击一个非零格作为底座。' : '尚未载入 RAW。';
    return;
  }
  const b = state.base;
  const v = state.raw ? state.raw[rawIndex(b.x, b.y, 0)] : 0;
  el.textContent = `底座：x=${b.x + 1}，y=${b.y + 1}，z=0（RAW 字节值 ${v}，非零可用）。所有保留格都将经共享面连到该格。`;
}

function renderLayerStrip() {
  const strip = $('layer-strip');
  strip.innerHTML = '';
  for (let z = 0; z < state.z; z++) {
    const chip = document.createElement('div');
    chip.className = 'layer-chip';
    const tag = document.createElement('span');
    tag.className = 'layer-tag';
    tag.textContent = `z=${z}${z === 0 ? ' · 最低层' : z === state.z - 1 ? ' · 最高层' : ''}`;
    chip.appendChild(tag);
    const grid = document.createElement('div');
    grid.className = 'mini-grid';
    grid.style.setProperty('--cols', state.x);
    for (let y = 0; y < state.y; y++) {
      for (let x = 0; x < state.x; x++) {
        const cell = document.createElement('span');
        const idx = rawIndex(x, y, z);
        const on = !!state.raw && state.raw[idx] !== 0;
        cell.className = 'mini-cell' + (on ? ' on' : '');
        if (z === 0 && state.base && state.base.x === x && state.base.y === y) {
          cell.classList.add('base');
        }
        cell.title = `(x=${x}, y=${y}, z=${z}) RAW=${state.raw ? state.raw[idx] : '-'}`;
        grid.appendChild(cell);
      }
    }
    chip.appendChild(grid);
    strip.appendChild(chip);
  }
}

function updateDimLabels() {
  $('xz-expect').textContent = `${state.x} × ${state.z}`;
  $('yz-expect').textContent = `${state.y} × ${state.z}`;
  $('dim-x').value = state.x;
  $('dim-y').value = state.y;
  $('dim-z').value = state.z;
}

function resetScreens() {
  state.xz = null;
  state.yz = null;
  $('xz-file').value = '';
  $('yz-file').value = '';
  $('xz-file-info').textContent = '未导入。';
  $('yz-file-info').textContent = '未导入。';
  $('xz-export').disabled = true;
  $('yz-export').disabled = true;
  drawShadow($('xz-target'), zeroRows(state.x, state.z), state.x, state.z, 26);
  drawShadow($('yz-target'), zeroRows(state.y, state.z), state.y, state.z, 26);
}

function resetResult() {
  state.result = null;
  $('step-result').hidden = true;
  $('no-solution').hidden = true;
  $('download-raw').disabled = true;
}

function refreshSolve() {
  $('solve').disabled = state.busy || !(state.raw && state.base && state.xz && state.yz);
  $('download-raw').disabled = state.busy || !state.result;
}

/* ---------------- PNG 导入与解析 ---------------- */

async function decodePNG(file) {
  let bitmap;
  if (typeof createImageBitmap === 'function') {
    bitmap = await createImageBitmap(file);
  } else {
    const url = URL.createObjectURL(file);
    try {
      const img = new Image();
      await new Promise((resolve, reject) => {
        img.onload = resolve;
        img.onerror = () => reject(new Error('图片解码失败'));
      });
      img.src = url;
      bitmap = img;
    } finally {
      URL.revokeObjectURL(url);
    }
  }
  const canvas = document.createElement('canvas');
  canvas.width = bitmap.width;
  canvas.height = bitmap.height;
  const ctx = canvas.getContext('2d', { willReadFrequently: true });
  ctx.drawImage(bitmap, 0, 0);
  const data = ctx.getImageData(0, 0, bitmap.width, bitmap.height).data;
  const rows = [];
  for (let py = 0; py < bitmap.height; py++) {
    let row = '';
    for (let px = 0; px < bitmap.width; px++) {
      const o = (py * bitmap.width + px) * 4;
      const lum = (data[o] + data[o + 1] + data[o + 2]) / 3;
      const alpha = data[o + 3];
      // 黑影：像素偏暗（透明按白处理）。
      row += alpha >= 128 && lum < 128 ? '1' : '0';
    }
    rows.push(row);
  }
  if (bitmap.close) bitmap.close();
  return { width: bitmap.width, height: bitmap.height, rows };
}

function bindScreenFile(inputId, kind) {
  const input = $(inputId);
  input.addEventListener('change', async () => {
    const file = input.files && input.files[0];
    if (!file) return;
    const width = kind === 'xz' ? state.x : state.y;
    const height = state.z;
    const info = $(kind + '-file-info');
    try {
      const parsed = await decodePNG(file);
      if (parsed.width !== width || parsed.height !== height) {
        info.textContent = `尺寸不符：${file.name} 为 ${parsed.width}×${parsed.height}，应为 ${width}×${height}（像素与格数一一对应）。`;
        info.classList.add('error');
        setStatus(`${kind.toUpperCase()} 样张 PNG 尺寸必须是 ${width}×${height}`, 'error');
        input.value = '';
        return;
      }
      info.classList.remove('error');
      state[kind] = { rows: parsed.rows, name: file.name };
      info.textContent = `已导入 ${file.name}（${parsed.width}×${parsed.height}），解析为 ${height} 行、每行 ${width} 格；顶行对应最高 Z。`;
      drawShadow($(kind + '-target'), parsed.rows, width, height, kind === 'xz' ? 30 : 30);
      $(kind + '-export').disabled = false;
      resetResult();
      refreshSolve();
      setStatus(`${kind.toUpperCase()} 样张已载入`, 'ok');
    } catch (err) {
      info.textContent = 'PNG 解码失败：' + err.message;
      info.classList.add('error');
      setStatus('PNG 解码失败：' + err.message, 'error');
    }
  });
}

/* ---------------- 求解与结果 ---------------- */

async function solve() {
  if (!state.raw || !state.base || !state.xz || !state.yz) {
    setStatus('请先载入 RAW、指定底座并导入两张样张', 'error');
    return;
  }
  state.busy = true;
  refreshSolve();
  setStatus('正在精确求解最省料方案…', 'busy');
  $('no-solution').hidden = true;
  try {
    const payload = {
      x: state.x,
      y: state.y,
      z: state.z,
      raw: bytesToBase64(state.raw),
      base: state.base,
      xzTop: state.xz.rows,
      yzTop: state.yz.rows,
    };
    const res = await fetch('/api/shadow/solve', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(payload),
    });
    const data = await res.json().catch(() => null);
    if (!res.ok || !data || data.ok === false) {
      state.result = null;
      $('step-result').hidden = true;
      $('download-raw').disabled = true;
      if (data && data.kind === 'infeasible') {
        $('no-solution-reason').textContent = data.error || '两张样张无法同时满足。';
        $('no-solution').hidden = false;
        setStatus('无解：两张样张无法同时满足', 'error');
      } else {
        setStatus((data && data.error) || `求解请求失败（HTTP ${res.status}）`, 'error');
      }
      return;
    }
    state.result = data;
    renderResult(data);
    setStatus(`求解完成：最省料方案保留 ${data.cost} 格，服务端耗时 ${data.elapsedMs} ms。`, 'ok');
  } catch (err) {
    setStatus('求解请求出错：' + err.message, 'error');
  } finally {
    state.busy = false;
    refreshSolve();
  }
}

function rowsEqual(a, b) {
  return Array.isArray(a) && Array.isArray(b) && a.length === b.length && a.every((r, i) => r === b[i]);
}

function renderResult(data) {
  $('no-solution').hidden = true;
  $('step-result').hidden = false;
  $('m-cost').textContent = String(data.cost);
  $('m-rawused').textContent = String(data.rawUsed);
  $('m-time').textContent = data.elapsedMs > 0 ? `${data.elapsedMs} ms` : '< 1 ms';

  drawShadow($('xz-actual'), data.xzTop, data.x, data.z, 30);
  drawShadow($('yz-actual'), data.yzTop, data.y, data.z, 30);

  const xzOK = rowsEqual(data.xzTop, state.xz && state.xz.rows);
  const yzOK = rowsEqual(data.yzTop, state.yz && state.yz.rows);
  $('xz-match').textContent = xzOK ? '✓ 与导入样张逐格一致' : '✗ 与样张不一致';
  $('yz-match').textContent = yzOK ? '✓ 与导入样张逐格一致' : '✗ 与样张不一致';
  $('xz-match').style.color = xzOK ? '#9fe6b8' : '#ffb9a7';
  $('yz-match').style.color = yzOK ? '#9fe6b8' : '#ffb9a7';

  // 成品分层体窗：保留=金，底座=亮蓝，RAW 有料未保留=暗青，RAW 零=斜纹。
  const rawOut = base64ToBytes(data.raw);
  const strip = $('result-layers');
  strip.innerHTML = '';
  for (let z = 0; z < data.z; z++) {
    const chip = document.createElement('div');
    chip.className = 'layer-chip';
    const keptCount = data.voxels.filter(v => v.z === z).length;
    const tag = document.createElement('span');
    tag.className = 'layer-tag';
    tag.textContent = `z=${z} · 保留 ${keptCount}`;
    chip.appendChild(tag);
    const grid = document.createElement('div');
    grid.className = 'mini-grid';
    grid.style.setProperty('--cols', data.x);
    for (let y = 0; y < data.y; y++) {
      for (let x = 0; x < data.x; x++) {
        const idx = x + data.x * (y + data.y * z);
        const cell = document.createElement('span');
        let cls = 'mini-cell';
        if (rawOut[idx] === 255) {
          cls += ' keep';
          if (z === 0 && data.base.x === x && data.base.y === y) cls += ' keep-base';
        } else if (state.raw && state.raw[idx] !== 0) {
          cls += ' on';
        } else {
          cls += ' raw-off';
        }
        cell.className = cls;
        cell.title = `(x=${x}, y=${y}, z=${z}) ${rawOut[idx] === 255 ? '保留' : '未保留'}`;
        grid.appendChild(cell);
      }
    }
    chip.appendChild(grid);
    strip.appendChild(chip);
  }

  const name = `exhibit-raw-X${data.x}Y${data.y}Z${data.z}.raw`;
  $('raw-download-name').textContent = `下载文件：${name}（${data.x * data.y * data.z} 字节，格序 X 最快 → Y → Z）`;
  $('download-raw').disabled = false;
  $('step-result').scrollIntoView({ behavior: 'smooth', block: 'start' });
}

function downloadResultRAW() {
  const data = state.result;
  if (!data) return;
  const bytes = base64ToBytes(data.raw);
  const name = `exhibit-raw-X${data.x}Y${data.y}Z${data.z}.raw`;
  downloadBlob(name, new Blob([bytes], { type: 'application/octet-stream' }));
  setStatus(`已下载 ${name}`, 'ok');
}

/* ---------------- 示例载入 ---------------- */

async function loadDemo() {
  setStatus('正在载入示例…', 'busy');
  try {
    const res = await fetch('/api/shadow/demo');
    if (!res.ok) throw new Error('HTTP ' + res.status);
    const demo = await res.json();
    state.x = demo.x; state.y = demo.y; state.z = demo.z;
    state.raw = base64ToBytes(demo.raw);
    state.rawName = 'shadow_demo.json 内嵌示例坯料';
    state.base = { x: demo.base.x, y: demo.base.y };
    state.xz = { rows: demo.xzTop, name: '示例 XZ 样张' };
    state.yz = { rows: demo.yzTop, name: '示例 YZ 样张' };
    updateDimLabels();
    renderBaseGrid();
    renderLayerStrip();
    drawShadow($('xz-target'), state.xz.rows, state.x, state.z, 30);
    drawShadow($('yz-target'), state.yz.rows, state.y, state.z, 30);
    $('xz-file-info').textContent = `来自内置示例：${state.x}×${state.z} XZ 样张（可点“导出”保存为 PNG 后再导入）。`;
    $('yz-file-info').textContent = `来自内置示例：${state.y}×${state.z} YZ 样张（可点“导出”保存为 PNG 后再导入）。`;
    $('xz-file-info').classList.remove('error');
    $('yz-file-info').classList.remove('error');
    $('xz-export').disabled = false;
    $('yz-export').disabled = false;
    $('raw-info').textContent = `示例 RAW 已载入：${state.raw.length} 字节，原非零 ${state.raw.filter(b => b !== 0).length} 格；底座 (x=${state.base.x + 1}, y=${state.base.y + 1}, z=0)。`;
    resetResult();
    refreshSolve();
    setStatus('示例已载入，开始求解…', 'busy');
    await solve();
  } catch (err) {
    setStatus('载入示例失败：' + err.message, 'error');
  }
}

/* ---------------- 尺寸变更与事件绑定 ---------------- */

function onDimChange() {
  const clamp = (id, min, max, key) => {
    let v = parseInt($(id).value, 10);
    if (!Number.isFinite(v)) v = state[key];
    v = Math.max(min, Math.min(max, v));
    state[key] = v;
    $(id).value = v;
  };
  clamp('dim-x', 1, 4, 'x');
  clamp('dim-y', 1, 4, 'y');
  clamp('dim-z', 1, 8, 'z');
  updateDimLabels();
  // 尺寸变化后既有 RAW / 样张的格序不再对应，全部清空以免错配。
  state.raw = null;
  state.base = null;
  state.rawName = '';
  $('raw-file').value = '';
  $('raw-info').textContent = '尺寸已变更，请重新载入对应 X·Y·Z 长度的 RAW。';
  renderBaseGrid();
  renderLayerStrip();
  resetScreens();
  resetResult();
  refreshSolve();
  setStatus(`尺寸更新为 X=${state.x} Y=${state.y} Z=${state.z}，请重新载入 RAW 与两张 PNG。`);
}

$('dim-x').addEventListener('change', onDimChange);
$('dim-y').addEventListener('change', onDimChange);
$('dim-z').addEventListener('change', onDimChange);

$('raw-file').addEventListener('change', async () => {
  const file = $('raw-file').files && $('raw-file').files[0];
  if (!file) return;
  try {
    const buf = await file.arrayBuffer();
    const bytes = new Uint8Array(buf);
    const expected = state.x * state.y * state.z;
    if (bytes.length !== expected) {
      $('raw-info').textContent = `RAW 长度 ${bytes.length} 字节，与当前 X·Y·Z=${expected} 不符；请调整尺寸或选择正确文件。`;
      setStatus('RAW 长度与尺寸不符', 'error');
      $('raw-file').value = '';
      return;
    }
    state.raw = bytes;
    state.rawName = file.name;
    state.base = firstAvailableBase();
    const nonzero = bytes.reduce((n, b) => n + (b !== 0 ? 1 : 0), 0);
    $('raw-info').textContent = `已载入 ${file.name}：${bytes.length} 字节，原非零 ${nonzero} 格。已自动选中第一个最低层非零格作为底座，可点击更改。`;
    renderBaseGrid();
    renderLayerStrip();
    resetResult();
    refreshSolve();
    setStatus('RAW 坯料已载入，请指定底座并导入两张样张', 'ok');
  } catch (err) {
    setStatus('RAW 读取失败：' + err.message, 'error');
  }
});

bindScreenFile('xz-file', 'xz');
bindScreenFile('yz-file', 'yz');

$('xz-export').addEventListener('click', () => {
  if (state.xz) exportPatternPNG(state.xz.rows, state.x, state.z, `sample-xz-X${state.x}Z${state.z}.png`);
});
$('yz-export').addEventListener('click', () => {
  if (state.yz) exportPatternPNG(state.yz.rows, state.y, state.z, `sample-yz-Y${state.y}Z${state.z}.png`);
});

$('load-demo').addEventListener('click', loadDemo);
$('solve').addEventListener('click', solve);
$('download-raw').addEventListener('click', downloadResultRAW);
$('download-raw-2').addEventListener('click', downloadResultRAW);

/* ---------------- 初始化 ---------------- */
updateDimLabels();
renderBaseGrid();
renderLayerStrip();
resetScreens();
refreshSolve();
// 首次打开自动载入示例并求解，直接展示完整工作流。
loadDemo();
