import { element } from './dom.js';
import { gallery } from './images.js';
import { table } from './table.js';
import { histogram } from './histogram.js';
import { sampleRay } from './sampling.js';
import { download } from './download.js';
const fmt = (value, digits = 4) => Number(value).toFixed(digits);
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
  target.replaceChildren(element('h2', '投影与切片'), view, element('h3', '原始体素直方图'), histogram(data.histogram), element('h3', '探针沿程密度'));
  if (data.probe.length) target.append(table(['距离', '强度'], data.probe.map(p => [p.distance.toFixed(3), p.value.toFixed(3)])));else target.append(element('p', '当前探针射线未穿过保留区域。'));
  if (data.ballast) target.append(ballastSection(data.ballast));
}
function ballastSection(rep) {
  const box = element('div');
  box.className = 'ballast';
  box.append(element('h2', '浮水展件配重校样'));
  if (!rep.feasible) {
    box.append(element('p', rep.message || '未找到可行的配重装法。'));
    box.append(summary(rep));
    return box;
  }
  box.append(element('p', `可行：共 ${rep.slots.length} 件配重，总重 ${fmt(rep.totalWeight, 5)}，目标排水体积 ${fmt(rep.displacedVolume, 5)}。`));
  box.append(summary(rep));
  const poses = gallery(rep.poses.map(pose => ({
    data: pose.section,
    label: `下载「${pose.name}」水线截面 PNG`,
    name: `waterline-${pose.axis}-${pose.angle}.png`
  })));
  box.append(element('h3', '水线截面'), poses);
  box.append(element('h3', '姿态力矩'), table(['姿态', '倾角°', '水线 Z', '排水体积', 'X 力矩', 'Y 力矩', '回正'], rep.poses.map(pose => [pose.name, fmt(pose.angle, 2), fmt(pose.waterline), fmt(pose.displacedVolume, 5), fmt(pose.momentX, 5), fmt(pose.momentY, 5), pose.axis === 'Z' ? '—' : pose.rightingOk ? '合格' : '不合格'])));
  box.append(element('h3', '槽位清单'), table(['槽位', 'X', 'Y', 'Z', '配重', '质量'], rep.slots.map(slot => [slot.slot, fmt(slot.x, 4), fmt(slot.y, 4), fmt(slot.z, 4), slot.weight, fmt(slot.mass, 5)])));
  const csv = ['slot,x,y,z,weight,mass', ...rep.slots.map(s => [s.slot, s.x, s.y, s.z, s.weight, s.mass].join(','))].join('\n');
  const button = element('button', '下载槽位清单 CSV');
  button.type = 'button';
  button.addEventListener('click', () => download('ballast-slots.csv', csv, 'text/csv'));
  const row = element('div');
  row.className = 'inline';
  row.append(button);
  box.append(row);
  return box;
}
function summary(rep) {
  const rows = [['目标水线', fmt(rep.targetWaterline)], ['材料质量', fmt(rep.materialMass, 5)], ['配重质量', fmt(rep.ballastMass, 5)], ['总重', fmt(rep.totalWeight, 5)], ['平衡容差', fmt(rep.tolerance, 6)], ['最小回正力矩', fmt(rep.minRighting, 6)], ['侧倾角', `${fmt(rep.tilt, 2)}°`]];
  return table(['项目', '数值'], rows);
}
