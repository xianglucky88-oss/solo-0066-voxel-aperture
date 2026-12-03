# 体窗 · 体素体绘制台

    给标量体数据设置切面、视角和传递函数，检查投影和探针的沿程密度。

    载入演示或自定义 JSON。也可用页面的 RAW 选择器载入二进制体数据，尺寸沿用当前请求。体素按 X 最快、再 Y、最后 Z 排列，`voxels` 是 Base64 编码的无符号 8 位值。尺寸每轴 2–80，输出为 32–320 像素方图。用吸收合成观察分层组织，也可以使用最大强度投影寻找高值结构。点击画面可读取穿过该像素的密度剖面。坐标和切片位置使用 0–1 的归一化单位。

    ## 构建与运行

    需要 Go 1.22 或更新版本和支持 ES Modules 的浏览器。项目使用 Go 标准库，网页资源嵌入可执行文件，前端使用原生 HTML、CSS、JavaScript。构建和运行无需安装前端依赖。

    ```text
    go test ./...
    go build .
    go run .
    ```

    打开 `http://127.0.0.1:8166`。可用 `go run . -addr 127.0.0.1:9090` 指定其他端口。默认只在本机提供服务。

    `GET /api/demo` 获取完整示例输入；`POST /api/run` 接受相同 JSON 结构并返回处理结果。浏览器中的高级输入可以粘贴或载入该结构。所有处理状态在请求或页面中，重启服务无需迁移数据。

## 条形展件 · 两片直抽模（`/mold.html`）

    在同一个“体窗”里为条形展件设计低 Z（沿 −Z 直抽）与高 Z（沿 +Z 直抽）两片模。
    页面入口在首页右上角“条形展件 · 两片直抽模 →”，或直接打开 `http://127.0.0.1:8166/mold.html`。

    规则（与 `internal/workbench/mold.go` 的实现逐句对应）：

    1. 坯料是 X×Z 的 U8 RAW，格序 X 最快：`index = x + X*z`，长度 `X*Z`；**X 最多 4 格、Z 最多 6 格**。字节值达到正阈值 `threshold`（默认 1，即所有非零格）的格是原件 P。
    2. 按 `xNeg/xPos/zNeg/zPos` 四个非负整格余量，把每个原件格外扩成轴对齐矩形，取并集（方向化膨胀）作为模腔 C。模腔为空，或模腔触及坯料任意外缘（x=0、x=X−1、z=0、z=Z−1）时返回 422 与中文原因，不出方案、不提供下载。
    3. 其余格 R 为 G 减去模腔（R=G\\C）必须恰好分给一侧半模：`assignment=0` 为低 Z 半模（−Z 抽出），`=1` 为高 Z 半模（+Z 抽出）。最低 Z 层 z=0 全部归低 Z 半模，最高 Z 层 z=Z−1 全部归高 Z 半模。
    4. 直抽校验：每个半模格沿抽移方向逐格平移出坯料，沿途不得遇到模腔 C 或另一半的格；两半初始共边贴合允许。
    5. 接缝：腔壁面是 C/R 之间的单位格边，由 R 侧格所属半模承托；在同一格点相接的每一对腔壁面（对应三维中共享一条格边的两个壁面）若由不同半模承托，计一道分模接缝。用户在格网上点击标出的禁缝格边（编码 `H:a:b` 横边 / `V:a:b` 竖边，也接受对象 `{dir,a,b}`）不得出现在任何接缝对中。
    6. 目标是接缝对数最少；并列时按 RAW 格序扫描受配格，第一个分配不同的格优先判给低 Z 半模（字典序 0<1）。

    因为可解实例中自由格至多 15 个（24 格减去至少 1 个内腔格与两层共 2X 个锚点格），`solveMold` 直接枚举全部锚点外分配，对每个候选做直抽扫掠、接缝计数与禁缝过滤，再按“接缝数 → RAW 字典序”选全局最优，因此结果是精确最优而非启发式。`mold_test.go` 内含独立的全子集暴力预言机（`bruteForceMold`），在数百个随机小实例上逐格对照最优接缝数与字典序归属，并覆盖空腔、触边、夹格列抽阻无解、禁缝无解、HTTP 工作流和全部五类验件缺陷。

    有解时页面渲染模腔（深色）、原件核（绿色）、两半归属（蓝/橙）、金色接缝壁面与交汇菱形、白色两半贴合分界和红色禁缝边，给出分层归属文本，并提供两个**同尺寸二值 RAW** 下载：`mold-low-X<x>Z<z>.raw` 与 `mold-high-X<x>Z<z>.raw`，均为 255=料、0=空，格序与输入一致。Z 查看裁切只改变 SVG 显示窗口，不进入请求，也不影响求解与验件。

    外部验件：在第 4 步分别载入外部制作的低/高 Z 半模 RAW（同 X×Z、X 最快），`POST /api/mold/verify` 按当前模腔与禁缝重新核算，**接受接缝更多但完全合格的实物**（`accepted` 只取决于五类缺陷是否为零，不比较接缝数），并定位：

    - `missing` 缺料：R 格在两半 RAW 中都不是料；
    - `intrusion` 侵入模腔：C 格被任一半写成料；
    - `overlap` 两半重叠：同一格在两个 RAW 中都是料；
    - `pull` 抽离受阻：扫掠碰撞事件（含移动格、阻挡格、步数与阻挡类型）；
    - `forbidden` 禁缝上的接缝：落在禁缝边上的接缝对明细。

    接口：`GET /api/mold/demo` 返回内置 4×6 条形示例请求（夹具另存于 `examples/mold/bar-4x6.raw`，24 字节，8 个原件格）；`POST /api/mold/solve` 请求体为 `{x,z,raw(base64),threshold,margin:{xNeg,xPos,zNeg,zPos},forbidden:["H:..","V:.."]|{...}[]}`，成功返回 `MoldResponse`（`seamCount/seams/seamEdges/assignment/lowRaw/highRaw/lowCells/highCells/...`），非法输入 400、无解 422，响应体均为 `{ok:false,kind,error}`；`POST /api/mold/verify` 在同一请求上追加 `lowRaw/highRaw`（Base64），返回 `MoldVerifyResponse`（`accepted/seamCount/optimalSeamCount/seamsMore/findings/summary/...`）。

## 平台

Linux、macOS 与 Windows 上均可直接运行 `go build .`。如果从其他系统为 Linux x86-64 创建可执行文件，可在 POSIX Shell 中执行 `CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build .`。同一源码支持 ARM64，把 `GOARCH` 改为 `arm64` 即可。
