# 体窗 · 探测器实拍与预报对照台

    载入同尺寸、按行存放的 16 位无符号样品、暗场和空束图，以及近端/远端两面
    共面四角标定；按像素中心的双线性标定点构造视线，沿 Z 裁切用原中点步距
    积分密度透射率，再模拟同行曝光收集交换，最后与暗场/空束校正后的实拍值
    逐像素比较并点取数值。

## 运行

需要 Go 1.22 或更新版本；前端是原生 HTML/CSS/JavaScript，无需安装依赖。

```text
go test ./...
go build .
go run .
```

打开 `http://127.0.0.1:8166/` 即为探测器对照页。可用 `-addr 127.0.0.1:9090`
指定端口。原有的体素体绘制台保留在 `http://127.0.0.1:8166/volume.html`，
其 `/api/demo` 与 `/api/run` 行为不变。

## 页面操作

- “载入演示”会获取内置 24×24 探测器、16³ phantom 密度和略倾斜的双凸
  四边形标定，自动完成一次对照。演示中包含 10 个缺测像素和确定性残差图案。
- 三个文件选择器分别读入样品、暗场、空束的 uint16 行存放 RAW；默认小端，
  可切换大端。也可在高级 JSON 中粘贴 Base64 RAW 或 uint16 数组。
- 标定表按 **左上、右上、左下、右下** 编辑每面四个 3D 角点。后端按
  `TL → TR → BR → BL` 检查严格凸、共面、非退化，并要求近端所有角 `Z > 1`、
  远端所有角 `Z < 0`。
- `q ∈ [0,0.5]` 控制同行交换；`k` 是“衰减系数 = k × 密度”的标量；
  可选 U8 密度 RAW 及 X/Y/Z 网格尺寸。不提供密度场时所有射线为空射线，
  初始曝光取 1。
- 页面并列显示实拍校正、预报和“实拍−预报”残差。缺测像素用品红斜线标出；
  点击任意图的像素会同步高亮三张图，并显示原始计数、初始曝光、12 位小数
  浮点预报，以及可用残差或“缺测/不可用”。
- 标定或请求无效时接口返回中文错误；页面不清空当前结果，继续保留并展示
  上一次有效对照。

## 计算约定

1. 对像素 `(x,y)` 的中心取归一化坐标
   `u=(x+0.5)/W`、`v=(y+0.5)/H`（`v=0` 为顶行）。
2. 每面按数组顺序 `[TL, TR, BL, BR]` 做双线性插值：
   `P=(1-u)(1-v)TL+u(1-v)TR+(1-u)vBL+uvBR`。
3. 近、远两点确定视线；求该线段与 Z 裁切 `[zMin,zMax]`（默认 `[0,1]`，
   也接受旧 `clip` 表示 `[0,clip]`）的正段。
4. 密度网格使用与原体绘制台相同的夹取三线性插值和中点细分：
   `step=0.75/max(nx,ny,nz)-1)`，
   `count=ceil(length/step)`，`dt=length/count`，在每段中点采样。
   初始曝光 `E0=exp(-Σ k·ρ·dt)`；空段/无密度时 `E0=1`。
5. 每行独立做最终收集概率汇总。设 `q` 为转移总概率参数：每次处在一个像素时，
   以 `1-q` 被该处收集，向左/右邻位转移的概率各为 `q/2`；越界的方向份额
   留在原位；单列两个方向都越界，因此没有外流且预报等于初始曝光。
   实现求解 `F=(1-q)(I-K)^{-1}E0` 的三对角系统（Thomas 消元，机器精度），
   等价于无限次“收集/转移”的吸收马尔可夫过程，并保证每行质量守恒。
6. 实拍校正：
   `C=(Sample-Dark)/(Blank-Dark)`。
   当 `Blank <= Dark`，或 `Sample` 不在 `[min(Dark,Blank), max(Dark,Blank)]`
   内时记为缺测。缺测像素的 `C/Residual` 不参与残差显示，但其 `E0` 仍进入
   第 5 步的全帧交换。可用残差为 `R=C-F`。

接口返回的 `forecast`、`corrected`、`residual` 均为 `float64` 数组，
JSON 最短往返编码；页面点取显示 12 位小数，满足 `1e-6` 绝对误差要求。

## HTTP API

### `GET /api/detector/demo`

返回一个可直接 POST 的完整演示请求（图片为 Base64 的小端 uint16 RAW，
密度为 `{x,y,z,values}` 浮点网格）。

### `POST /api/detector/run`

规范 JSON：

```json
{
  "width": 24,
  "height": 24,
  "imageEndian": "little",
  "sample": "<base64 uint16 LE RAW> 或 [30000, ...]",
  "dark":   "<base64 uint16 LE RAW> 或 [1000, ...]",
  "blank":  "<base64 uint16 LE RAW> 或 [60000, ...]",
  "near": [
    {"x": -0.15, "y": -0.10, "z": 1.1955},
    {"x":  1.15, "y": -0.08, "z": 1.2599},
    {"x": -0.10, "y":  1.12, "z": 1.1614},
    {"x":  1.12, "y":  1.10, "z": 1.2230}
  ],
  "far": [
    {"x": 0.05, "y": 0.05, "z": -0.197},
    {"x": 0.95, "y": 0.04, "z": -0.1612},
    {"x": 0.04, "y": 0.95, "z": -0.1794},
    {"x": 0.96, "y": 0.96, "z": -0.1424}
  ],
  "q": 0.12,
  "attenuation": 10,
  "zMin": 0,
  "zMax": 1,
  "density": {"x": 16, "y": 16, "z": 16, "values": [0.0, 0.5]}
}
```

也支持 `densityRaw` + `densitySize:[x,y,z]`（默认 U8 `/255`，另支持
`densityEncoding:"u16le"/"f64le"`）、旧体绘制台的 `voxels` + `size:[x,y,z]`，
以及 `nearPlane/proximal/近端`、`farPlane/distal/远端`、`mu/k/absorption`、
`clip/zClip`、中文键和 `nearTL/nearTR/nearBL/nearBR` 等别名。

成功响应关键字段：

```json
{
  "ok": true,
  "width": 24,
  "height": 24,
  "initialExposure": [0.91, ...],
  "forecast": [0.90, ...],
  "corrected": [0.88, ...],
  "missing": [false, ...],
  "residualAvailable": [true, ...],
  "residual": [-0.02, ...],
  "missingCount": 10,
  "availableCount": 566,
  "rayCropStart": [{"x": 0.0, "y": 0.0, "z": 1.0}],
  "rayCropEnd": [{"x": 0.0, "y": 0.0, "z": 0.0}]
}
```

非法输入返回 HTTP 400 与 `{"ok":false,"kind":"invalid","error":"中文原因"}`。
同义路由包括 `/api/detector/compare`、`/api/detector/solve`、
`/api/detector/analyze`、`/api/detector-calibration/run` 等；
演示别名包括 `/api/detector/example`。

## 命令行

```text
go build -o /tmp/detectorcompare ./cmd/detectorcompare
/tmp/detectorcompare -request request.json -output result.json
/tmp/detectorcompare -request request.json | jq '.forecast'
```

## 测试与数值核对

`internal/workbench/detector_test.go` 覆盖：严格凸/共面/Z 侧校验、双线性
中心、常密度中点透射解析值、`q=0` 与单列边界、W=3 的吸收收集解析解、
随机行质量守恒、缺测像素仍参与交换、四类缺测规则、HTTP 演示工作流、非法
标定 400、别名/中文键和嵌入式 UI 资源。

当前实现已用仓库外独立纯 Python 预言机对内置演示和 80 个随机/边界用例
对拍，`initialExposure/forecast/corrected/residual` 最大绝对差约
`5.6e-16`，缺测掩码完全一致。

## 原有体绘制台

原项目的 JSON 请求、U8 RAW 体数据、切面、传递函数、PNG 输出、直方图和
探针功能保持不变；页面入口为 `/volume.html`，API 为 `GET /api/demo` 与
`POST /api/run`。
