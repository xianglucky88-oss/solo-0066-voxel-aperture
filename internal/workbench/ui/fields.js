export const fields = [{
  key: 'mode',
  label: '投影',
  options: [['composite', '吸收合成'], ['max', '最大强度']]
}, {
  key: 'yaw',
  label: '方位角',
  min: -360,
  max: 360
}, {
  key: 'pitch',
  label: '俯仰角',
  min: -85,
  max: 85
}, {
  key: 'clip',
  label: 'Z 轴保留比例',
  min: 0.05,
  max: 1,
  step: 0.01
}, {
  key: 'resolution',
  label: '输出宽高',
  min: 32,
  max: 320
}, {
  key: 'density',
  label: '吸收系数',
  min: 0.1,
  max: 30,
  step: 0.1
}, {
  key: 'ballast.waterline',
  label: '目标水线（归一化 Z）',
  min: 0,
  max: 1,
  step: 0.01,
  optional: true,
  enable: ['ballast.slots', 'ballast.weights']
}, {
  key: 'ballast.tilt',
  label: '侧倾角（度）',
  min: 0.1,
  max: 89.9,
  step: 0.1,
  optional: true,
  enable: ['ballast.slots', 'ballast.weights']
}, {
  key: 'ballast.tolerance',
  label: '平衡容差',
  min: 0.000001,
  max: 2,
  step: 0.000001,
  optional: true,
  enable: ['ballast.slots', 'ballast.weights']
}, {
  key: 'ballast.minRighting',
  label: '最小回正力矩',
  min: 0.000001,
  max: 100,
  step: 0.000001,
  optional: true,
  enable: ['ballast.slots', 'ballast.weights']
}];
