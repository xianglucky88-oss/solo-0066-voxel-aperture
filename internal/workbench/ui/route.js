import { get, post } from './route-http.js';
import { element } from './dom.js';
import { status } from './status.js';

const byId = id => document.getElementById(id);
const textarea = byId('request');
const fileInput = byId('json-file');
const result = byId('result');
const message = status(byId('status'));

let baseRequest = null;
let plan = null;
let mileage = 0;
let lastPixel = null;
let frameToken = 0;

function readRequest() {
  const input = JSON.parse(textarea.value);
  if (input === null || typeof input !== 'object' || Array.isArray(input)) {
    throw new Error('请输入 JSON 对象');
  }
  return input;
}

function writeRequest(input) {
  textarea.value = JSON.stringify(input, null, 2);
}

fileInput.addEventListener('change', async () => {
  const file = fileInput.files[0];
  if (!file) return;
  try {
    if (file.size > 16 * 1024 * 1024) throw new Error('请求文件超过 16 MiB');
    writeRequest(JSON.parse(await file.text()));
  } catch (error) {
    message(error.message, true);
  } finally {
    fileInput.value = '';
  }
});

async function loadDemo() {
  const id = ++frameToken;
  message('载入演示中…');
  try {
    const demo = await get('/api/route/demo');
    if (id !== frameToken) return;
    writeRequest(demo);
    await doPlan(demo, id);
  } catch (error) {
    if (id === frameToken) message(error.message, true);
  }
}

async function doPlan(request, id) {
  message('规划中…');
  plan = null;
  baseRequest = null;
  lastPixel = null;
  result.replaceChildren(element('p', '规划中…'));
  const data = await post('/api/route/plan', request);
  if (id !== frameToken) return;
  baseRequest = request;
  plan = data;
  if (!data.feasible) {
    disableBrowse(data.reason || '不存在可行路线');
    return;
  }
  mileage = 0;
  message('规划完成，可沿里程浏览');
  renderPlanView();
  await refreshFrame(id);
}

function disableBrowse(reason) {
  message(`已停用浏览与拾取：${reason}`, true);
  result.replaceChildren(
    element('h2', '无可行路线'),
    element('p', reason),
    element('p', '请修正输入后重新点击「规划路线」。')
  );
}

function renderPlanView() {
  result.replaceChildren();
  result.append(element('h2', '路线结果'));
  const summary = element('div');
  summary.className = 'scroll';
  summary.append(
    element('p', `可行：是　总长度：${plan.length.toFixed(6)}　点序号序列：[${plan.sequence.join(', ')}]　球半径：${plan.radius}　最大转角：${plan.maxTurn}°`)
  );
  const table = element('table');
  const head = table.createTHead().insertRow();
  for (const label of ['角色', '点序号', '里程', '坐标']) {
    const th = element('th', label);
    th.scope = 'col';
    head.append(th);
  }
  const body = table.createTBody();
  for (const node of plan.path) {
    const tr = body.insertRow();
    tr.insertCell().textContent = node.role === 'entry' ? '入口' : node.role === 'exit' ? '出口' : '通行点';
    tr.insertCell().textContent = node.index < 0 ? '—' : String(node.index);
    tr.insertCell().textContent = node.mileage.toFixed(6);
    tr.insertCell().textContent = `(${node.point.map(v => v.toFixed(4)).join(', ')})`;
  }
  summary.append(table);
  result.append(summary);

  const controls = element('div');
  controls.className = 'inline';
  const slider = element('input');
  Object.assign(slider, { type: 'range', min: 0, max: plan.length, step: Math.max(1e-4, plan.length / 2000), value: 0 });
  slider.setAttribute('aria-label', '累计里程');
  const readout = element('output', '0.000000');
  slider.addEventListener('input', async () => {
    mileage = Number(slider.value);
    readout.textContent = mileage.toFixed(6);
    lastPixel = null;
    await refreshFrame(++frameToken);
  });
  controls.append(element('label', '累计里程'), slider, readout);
  result.append(controls);

  const frameBox = element('div');
  frameBox.id = 'frame-box';
  result.append(frameBox);
}

async function refreshFrame(id) {
  if (!plan || !baseRequest) return;
  const box = byId('frame-box');
  if (!box) return;
  const payload = { ...baseRequest, mileage };
  if (lastPixel) payload.pixel = lastPixel;
  box.setAttribute('aria-busy', 'true');
  try {
    const frame = await post('/api/route/frame', payload);
    if (id !== frameToken) return;
    presentFrame(box, frame);
    message('浏览中…');
  } catch (error) {
    if (id === frameToken) message(error.message, true);
  } finally {
    if (id === frameToken) box.removeAttribute('aria-busy');
  }
}

function presentFrame(box, frame) {
  box.replaceChildren();
  const img = element('img');
  img.src = `data:image/png;base64,${frame.render}`;
  img.alt = '球形探头沿里程视角';
  img.style.cursor = 'crosshair';
  img.tabIndex = 0;
  img.setAttribute('aria-label', '点击画面在该像素拾取剖面');
  img.addEventListener('click', event => {
    const rect = img.getBoundingClientRect();
    const n = baseRequest.resolution;
    const px = Math.max(0, Math.min(n - 1, Math.floor(((event.clientX - rect.left) / rect.width) * n)));
    const py = Math.max(0, Math.min(n - 1, Math.floor(((event.clientY - rect.top) / rect.height) * n)));
    lastPixel = [px, py];
    refreshFrame(++frameToken);
  });
  box.append(img);

  const info = element('div');
  info.className = 'scroll';
  const fmt = a => `(${a.map(v => v.toFixed(4)).join(', ')})`;
  info.append(
    element('p', `里程：${frame.mileage.toFixed(6)}　球心：${fmt(frame.position)}`),
    element('p', `前向：${fmt(frame.forward)}　上方：${fmt(frame.up)}　近裁：${frame.near.toFixed(4)}`)
  );
  if (frame.picked) {
    info.append(element('p', `拾取射线参数区间：[${frame.range[0].toFixed(4)}, ${frame.range[1].toFixed(4)}]，取样 ${frame.samples.length} 个`));
    if (frame.samples.length) {
      const tab = element('table');
      const h = tab.createTHead().insertRow();
      for (const label of ['距离参数', '强度']) {
        const th = element('th', label);
        th.scope = 'col';
        h.append(th);
      }
      const tb = tab.createTBody();
      for (const s of frame.samples) {
        const tr = tb.insertRow();
        tr.insertCell().textContent = s.distance.toFixed(5);
        tr.insertCell().textContent = s.value.toFixed(4);
      }
      info.append(tab);
    }
  } else {
    info.append(element('p', '该像素射线与 Z 裁切体盒无正长度交段，未取样。'));
  }
  box.append(info);
}

byId('demo').addEventListener('click', loadDemo);
byId('plan').addEventListener('click', async () => {
  const id = ++frameToken;
  try {
    await doPlan(readRequest(), id);
  } catch (error) {
    if (id === frameToken) message(error.message, true);
  }
});

loadDemo();
