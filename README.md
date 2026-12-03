# 体窗 · 体素体绘制台

    给标量体数据设置切面、视角和传递函数，检查投影和探针的沿程密度。

    载入演示或自定义 JSON。也可用页面的 RAW 选择器载入二进制体数据，尺寸沿用当前请求。体素按 X 最快、再 Y、最后 Z 排列，`voxels` 是 Base64 编码的无符号 8 位值。尺寸每轴 2–80，输出为 32–320 像素方图。用吸收合成观察分层组织，也可以使用最大强度投影寻找高值结构。点击画面可读取穿过该像素的密度剖面。坐标和切片位置使用 0–1 的归一化单位。

    ## 矩形加权基准比对

    在同一份 RAW 上选一个**待测矩形**和 **2–6 个参考矩形**：所有矩形共用同一个 N×N 画幅（`resolution`，32–320），每个矩形是画幅像素网格上的半开整数窗口 `[x0,x1)×[y0,y1)`，并各自设置 `yaw`（−360–360）、`pitch`（−85–85）、`clip`（Z 保留比例 0.05–1，保留 z∈[0,clip]）和 `absorption`（吸收倍率，0.1–30，沿用吸收系数范围）。全部矩形像素数之和不得超过一帧 N²。页面入口在首页顶部“矩形加权基准比对 →”，或直接打开 `http://127.0.0.1:8166/compare.html`；页面可编辑矩形、重建方差场、查看权重条与画幅窗口图并下载结果。

    后端 `internal/workbench/compare.go` 复用既有 `camera.through` 像素中心射线与 `march` 中点细分：沿裁后射线段对连续三线性标量 `volume.interpolate` 做光程积分 `L=Σ scalar·dt`，像素透射率 `τ=exp(-absorption·L)`；射线未穿过保留体时 `τ=1`，并照常开入矩形均值 `M=mean(τ)`。请求的 `variances` 与 `voxels` 同序同长，给出每个 RAW 格一个有限非负的**归一化标量误差方差**，格间独立。三线性权重与 exp 的一阶（delta 法）展开把矩形均值误差写成 `Σ_c g_{r,c} ε_c`，其中 `g_{r,c}=-(k_r/P_r)·Σ_p τ_{r,p}·U_{r,p,c}`，`U` 是沿该矩形全部像素射线累积的格三线性权重乘步长——同一 RAW 格引起的误差由所有用到它的像素和视角共担。

    以参考均值的加权和 `B=Σ_i w_i M_i` 为基准，约束 `w_i≥0`、`Σw_i=1`、`w_i≤1/2`（m=2 时只能各 1/2）。差值 `D=M_test-B` 的一阶方差为 `Σ_c v_c(g_test,c-Σ_i w_i g_ref,i,c)²`；求解器用 3^m 活跃集枚举加等式 KKT 在该凸二次型上求全局最小，最优不唯一时（如方差全零或灵敏度线性相关）按 `Σw_i²` 最小取唯一的最小范数解。返回 `weights`（与 `references` 同序）、有符号差值 `difference`（另有 `signedDifference`）、最小 `variance` 与一阶标准差 `std`（另有 `firstOrderStd`/`sigma`），以及各矩形均值与明细。

    `POST /api/compare/solve` 接收
    `{size:[x,y,z], voxels:"<base64 U8>", resolution:N, variances:[每格方差], test:{x0,y0,x1,y1,yaw,pitch,clip,absorption}, references:[…2–6 个同构矩形]}`；
    `GET /api/compare/demo` 返回内置 38³ phantom 示例（1 待测 + 4 参考，像素合计 5920 ≤ 96²）。接口同时接受同义键（`raw`、`frame`、`cellVariances`、`target`/`refs`、`azimuth`/`elevation`、`zClip`、`density`/`absorbMultiplier`、`bounds` 数组等）与 `/api/rect/solve`、`/api/rectangle/solve`、`/api/weights/solve` 等别名路由；非法输入返回 HTTP 400 与中文原因。`go test ./...` 中的 `TestCmpVerify*` 覆盖解析解、全透像素、权重解析/边界/tie-break、随机最优性、全部范围校验、HTTP 工作流、UI 资源与中等规模性能；数值还与仓库外的独立纯 Python 参考实现对拍（演示与 34 个随机/边界用例相对差 < 1e-12）。

    ## 构建与运行

    需要 Go 1.22 或更新版本和支持 ES Modules 的浏览器。项目使用 Go 标准库，网页资源嵌入可执行文件，前端使用原生 HTML、CSS、JavaScript。构建和运行无需安装前端依赖。

    ```text
    go test ./...
    go build .
    go run .
    ```

    打开 `http://127.0.0.1:8166`。可用 `go run . -addr 127.0.0.1:9090` 指定其他端口。默认只在本机提供服务。

    `GET /api/demo` 获取完整示例输入；`POST /api/run` 接受相同 JSON 结构并返回处理结果。浏览器中的高级输入可以粘贴或载入该结构。所有处理状态在请求或页面中，重启服务无需迁移数据。

## 平台

Linux、macOS 与 Windows 上均可直接运行 `go build .`。如果从其他系统为 Linux x86-64 创建可执行文件，可在 POSIX Shell 中执行 `CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build .`。同一源码支持 ARM64，把 `GOARCH` 改为 `arm64` 即可。
