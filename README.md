# 体窗 · 体素体绘制台

    给标量体数据设置切面、视角和传递函数，检查投影和探针的沿程密度。

    载入演示或自定义 JSON。也可用页面的 RAW 选择器载入二进制体数据，尺寸沿用当前请求。体素按 X 最快、再 Y、最后 Z 排列，`voxels` 是 Base64 编码的无符号 8 位值。尺寸每轴 2–80，输出为 32–320 像素方图。用吸收合成观察分层组织，也可以使用最大强度投影寻找高值结构。点击画面可读取穿过该像素的密度剖面。坐标和切片位置使用 0–1 的归一化单位。

    ## 三投影基准点核对（`/crosscheck.html`）

    在同一个“体窗”里用三张投影核对样品中的基准点：首页右上角“三投影基准点核对 →”，或直接打开 `http://127.0.0.1:8166/crosscheck.html`。页面可编辑核对单、点击投影图添加标记、叠加投影与认领连线，并按点/图/标记给出最优关联的共有与歧义分类。

    输入为一个 JSON 对象（`GET /api/crosscheck/demo` 返回内置完整示例；页面“高级 JSON 输入”可粘贴/载入）：

    ```text
    {
      "size": [X, Y, Z],                 // 与体数据一致，每轴 2–80
      "voxels": "<Base64 U8>",           // X 最快、Y 次之、Z 最后
      "threshold": 0.01,                 // 点前段透射率阈值（0–1），T >= threshold 才可见
      "tolerance": 8,                    // 标记认领容差（连续像素距离，>=0）
      "points": [ {"x":..,"y":..,"z":..} ],   // 1–12 个单位体盒坐标
      "views": [ 三张图，每张：
        { "name": "...", "yaw":..,"pitch":..,"clip":..,"resolution":..,"density":..,
          "palette": [ 2–8 个传递函数节点，端点 value=0/1 ],
          "markers": [ {"x":..,"y":..} ] } ]  // 每图 0–6 个未标注来源标记
    }
    ```

    标记坐标是连续像素坐标：原点在图片左上角，`x` 向右、`y` 向下；像素边长即 `resolution`（32–320 方图）。每张图的 `yaw/pitch` 复用现有正交取景 `look`/`camera.through`（连续像素 `px` 对应归一化 `u=px/resolution`，与渲染时像素中心 `(i+.5)/n` 的约定一致），`clip` 复用 Z 裁切平板，`palette/density` 复用吸收合成的材质与 Beer-Lambert 模型；三张图的 PNG 仍由现有 `render` 吸收合成管线生成并随响应返回。

    一个点在某张图上**可见**必须同时满足：

    1. 投影落在画幅内：`0 <= px < resolution` 且 `0 <= py < resolution`（含左、上边，不含右、下边）；
    2. 落在**闭合保留体**内：`0 <= x,y <= 1` 且 `0 <= z <= clip`（与 `ray.inside(clip)` 的 Z 平板一致，边界计入）；
    3. 从保留体入射面沿投射线到该点的整段，按现有吸收模式的中点取样计算的透射率 `T` 达到阈值。采样细分与 `march` 相同（步长 `v.step()`、段长均分、每段中点双线性插值取标量，`alpha=1-exp(-density*opacity*dt)`，`T=exp(-Σ density*opacity*dt)`）；**整段都计入**，不受画面合成 `through>0.004` 提前终止影响；零长度段（点在入射面上）视为全透 `T=1`。

    确认与匹配规则：确认点须在**至少两张图**可见，并且在**每张可见图**上各认领一个像素距离 `<= tolerance` 的标记；同一图内每个标记最多被一个点认领。优化为字典序——先最大化确认点数，再最小化全部认领关联的像素距离平方和。求解用按点推进的三图标记位掩码动态规划（前向保留每状态最优前缀、后向求最优后缀，再用 F+B 组合判定每个局部选择是否属于某个全局最优解），并在返回前按 `(点, 图, 标记)` 分类：

    - `common`：所有最优结果都包含该关联（页面绿色实线/徽章“共有 · 所有最优”）；
    - `partial`：只在部分最优结果中出现（橙色虚线/徽章“部分 · 部分最优”，图上另以细橙点线画出未被代表方案选中的备选关联）；
    - `unused`：距离合格但不进入任何最优结果（灰色徽章）。

    `POST /api/crosscheck/solve` 接受上述 JSON，返回 `{ok, confirmed, cost, views:[{index,name,resolution,image(base64 PNG)}], points:[{index,x,y,z,visibleCount,confirmed,views:[{view,visible,inFrame,inBody,transmittance,zeroLength,px,py,reason,markers:[{marker,mx,my,distance,distanceSq,eligible}]}]}], edges:[{point,view,marker,mx,my,distance,distanceSq,status}], commonEdges, partialEdges, assignment}`。输入非法返回 HTTP 400 与中文 `error`；内置示例构造了 6 个基准点（3 个样体团块中心、盒心、高 Z 点与仅单图可见的远点）和一组对称互换歧义：默认参数下确认 5 点、12 条共有、4 条部分最优关联。`go test ./...` 中的 `TestCrosscheckMatchingMatchesBruteForce` 用 240 组随机小实例把 DP 的确认数、最优代价与三类关联分类和全枚举暴力对照，`TestCrosscheckDemoFixture` 校验内置示例的端到端结果与页面资源。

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
