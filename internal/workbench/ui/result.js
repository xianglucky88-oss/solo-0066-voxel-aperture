import { element } from './dom.js';
import { gallery } from './images.js';
import { table } from './table.js';
import { histogram } from './histogram.js';
import { sampleRay } from './sampling.js';
import { rawLink } from './download.js';

export function present(target, data, input, replace) {
  const view = gallery([{
    data: data.render,
    label: '下载体绘制 PNG',
    name: 'volume.png'
  }, {
    data: data.slice,
    label: '下载裁切位置的 Z 切片',
    name: 'slice.png'
  }]);
  sampleRay(view.querySelector('img'), input, replace);
  const downloads = element('div');
  downloads.className = 'inline';
  downloads.append(rawLink('下载当前 RAW'));
  downloads.append(element('span', `样品版本 ${data.version}`));
  target.replaceChildren(
    element('h2', '投影与切片'),
    view,
    downloads,
    element('h3', '原始体素直方图'),
    histogram(data.histogram),
    element('h3', '探针沿程密度')
  );
  if (data.probe.length) target.append(table(['距离', '强度'], data.probe.map(p => [p.distance.toFixed(3), p.value.toFixed(3)])));
  else target.append(element('p', '当前探针射线未穿过保留区域。'));
}
