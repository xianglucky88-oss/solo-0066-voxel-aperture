import { get } from './http.js';
import { element } from './dom.js';
import { table } from './table.js';
import { status } from './status.js';
import { download, fileLink } from './download.js';

const byId = id => document.getElementById(id);
const requestBox = byId('stamp-request');
const result = byId('stamp-result');
const saveBtn = byId('stamp-save');
const jsonBtn = byId('stamp-json');
const message = status(byId('stamp-status'));
let output = null;

function readRequest() {
  const input = JSON.parse(requestBox.value);
  if (input === null || typeof input !== 'object' || Array.isArray(input)) {
    throw new Error('请输入 JSON 对象');
  }
  return input;
}

async function verify() {
  saveBtn.disabled = true;
  jsonBtn.disabled = true;
  message('核验中…');
  try {
    const input = readRequest();
    const data = await get('/api/stamp', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(input)
    });
    output = data;
    present(data);
    saveBtn.disabled = !data.feasible || !data.diagram;
    jsonBtn.disabled = false;
    message(data.feasible ? `核验完成：换片 ${data.spareUsed} 件` : '核验完成：无解');
  } catch (error) {
    message(error.message, true);
  }
}

function present(data) {
  result.replaceChildren();
  const summary = element('h2', data.feasible ? '合格装法' : '无合格装法');
  result.append(summary);

  const facts = table(
    ['项目', '值'],
    [
      ['外露格面数', String(data.faceCount)],
      ['是否可行', data.feasible ? '是' : '否'],
      ['换片数量', String(data.spareUsed)],
      ['搜索节点数', String(data.nodes)]
    ]
  );
  result.append(facts);

  if (!data.feasible) {
    result.append(element('p', data.error || '没有合格装法。'));
    return;
  }

  if (data.spares.length) {
    const head = element('h3', '用到的备片（换片）');
    const list = element('ul');
    for (const name of data.spares) list.append(element('li', name));
    result.append(head, list);
  } else {
    result.append(element('p', '全部原片即可贴满，无需换片。'));
  }

  if (data.diagram) {
    const figure = element('figure');
    const img = element('img');
    img.src = `data:image/png;base64,${data.diagram}`;
    img.alt = '贴装图';
    const caption = element('figcaption');
    caption.append(fileLink('assembly.png', data.diagram, 'image/png', '下载贴装图 PNG'));
    figure.append(img, caption);
    result.append(element('h3', '贴装图'), figure);
  }

  result.append(element('h3', '每个纸格的贴位'));
  for (const piece of data.placement) {
    const title = element('h4', `${piece.group} / ${piece.piece}${piece.spare ? '（备片）' : '（原片）'}`);
    result.append(title);
    const rows = piece.cells.map(c => [
      c.cell,
      `(${c.v[0]}, ${c.v[1]}, ${c.v[2]})`,
      c.face
    ]);
    result.append(table(['纸格', '原格坐标', '面朝向'], rows));
  }
}

byId('stamp-run').addEventListener('click', verify);

byId('stamp-demo').addEventListener('click', async () => {
  try {
    const data = await get('/api/stamp-demo');
    requestBox.value = JSON.stringify(data, null, 2);
    await verify();
  } catch (error) {
    message(error.message, true);
  }
});

byId('stamp-file').addEventListener('change', async event => {
  const file = event.target.files[0];
  if (!file) return;
  try {
    if (file.size > 16 * 1024 * 1024) throw new Error('请求文件超过 16 MiB');
    requestBox.value = await file.text();
    readRequest();
  } catch (error) {
    message(error.message, true);
  } finally {
    event.target.value = '';
  }
});

byId('stamp-raw').addEventListener('change', async event => {
  const file = event.target.files[0];
  if (!file) return;
  try {
    const input = readRequest();
    if (!Array.isArray(input.size) || input.size.length !== 3 ||
      input.size.some(n => !Number.isInteger(n) || n < 1 || n > 80)) {
      throw new Error('请先在 JSON 中设置三个体素维度，各为 1–80');
    }
    if (input.size.reduce((a, n) => a * n, 1) !== file.size) {
      throw new Error('RAW 字节数与体素尺寸不一致');
    }
    const bytes = new Uint8Array(await file.arrayBuffer());
    let binary = '';
    for (let i = 0; i < bytes.length; i += 8192) {
      binary += String.fromCharCode(...bytes.subarray(i, i + 8192));
    }
    input.voxels = btoa(binary);
    requestBox.value = JSON.stringify(input, null, 2);
  } catch (error) {
    message(error.message, true);
  } finally {
    event.target.value = '';
  }
});

saveBtn.addEventListener('click', () => {
  if (output && output.diagram) {
    const binary = atob(output.diagram);
    const bytes = new Uint8Array(binary.length);
    for (let i = 0; i < binary.length; i++) bytes[i] = binary.charCodeAt(i);
    download('assembly.png', bytes, 'image/png');
  }
});

jsonBtn.addEventListener('click', () => {
  if (output) download('stamp-result.json', JSON.stringify(output, null, 2));
});
