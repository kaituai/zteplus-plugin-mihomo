# mihomo — ZTEPlus 智能分流代理插件

面向中兴路由器 **ZTEPlus 2.0+（RPKG v1）** 的 mihomo 透明分流代理插件（ARM64）。内嵌基于官方 [`mihomo`（Clash.Meta）v1.19.36](https://github.com/MetaCubeX/mihomo) 源码构建的低内存原生未压缩 ARM64 内核（启用官方 `with_low_memory` 并裁剪路由器不用的 gVisor / Tailscale / ZeroTier / EasyTier / Naive 组件，构建脚本见 `tools/build_lean_core.py`），外覆纯 Go 守护伴侣与 ZTEPlus 原生风格可视化面板。

## 核心特性

- **原厂 FFE/NPU 硬件加速保护**：通过 `redirect_cidrs: ["198.18.0.0/15"]` 与 `fake-ip-filter-mode: rule` 精准接管——国内与直连流量返回真实 IP 完整保留硬件直通，关闭总开关后 100% 恢复原厂直连。
- **七大功能页**：
  1. **实时连接 & 内核日志**：设备名识别、按设备筛选、暂停刷新、显示命中规则与上下行流量、一键置顶加入自定义规则；内置实时内核日志流视图（分级筛选、关键字搜索、暂停、复制与清空）。
  2. **代理分组**：一站式新建/编辑/删除策略组、正则筛选/排除关键字、就地挑选成员、切换出口、延迟测速、按分组实测下载带宽（持久化缓存）与**真实落地出口 IP / 归属地探测**。
  3. **代理节点**：统一代理池汇总订阅源与全协议手动节点——完整支持 mihomo 全部主流出站协议（`VLESS`、`VMess`、`Shadowsocks (SS)`、`ShadowsocksR (SSR)`、`Trojan`、`Hysteria`、`Hysteria2`、`TUIC`、`AnyTLS`、`Mieru`、`Snell`、`SSH`、`WireGuard (含 AmneziaWG)`、`ShadowQUIC`、`TrustTunnel`、`SOCKS5`、`HTTP/HTTPS`，改名无损保留全部传输参数）；伴侣统一万能解析 Clash YAML / Base64 / 分享链接并提取订阅流量与到期时间。
  4. **分流规则**：可视化优先级链路、一键清理 Fake-IP 缓存、拖拽与一键置顶自定义规则、标准 Clash 规则批量导入、按局域网设备三模式分流（整机直连豁免 / 海外代理·国内直连 / 整机全代理，内置 SNI 防污染重写与 QUIC 回退）、场景分流与远程 MRS 规则库。四类条目统一采用**长条列表 + 默认露出 3 条 + 展开分页（每页 10 条）**；走向以**可点击标签 + 弹窗选择**替代内联下拉框；场景域名与 MRS 条目均在详情弹窗内查看。
  5. **警告通知**：独立页展示宿主通知中心接入状态、四类告警开关（主出口离线 / 内核崩溃 / 订阅全失败 / 内核热升级）与测试推送，并汇总内核日志环中的 warning / error 异常线索用于核对漏报。
  6. **内核设置**：运行与网络接管诊断、局域网共享代理端口（HTTP / SOCKS5）、Sniffer / QUIC 拦截 / TCP 并发 / 统一延迟与测速地址配置、mihomo 内核在线检查（自定义加速镜像）与本地上传 `.gz` / ARM64 ELF 无感热替换（自动校验回滚）。
  7. **配置备份**：导出前实时统计配置构成（分组 / 订阅 / 节点 / 规则 / 场景 / 设备策略 / 规则集条目数与启用数）与备份体积、闪存余量，支持设置 JSON 导出导入、内核 `config.yaml` 导出、Fake-IP 清理与出厂重置。

### 远程规则集（MRS）的查看与编辑边界

mihomo 的外部控制器**不会**导出规则集条目明文（`GET /providers/rules/{name}` 无路由，`ruleSetProvider.MarshalJSON()` 也省略 `payload`），`.mrs` 本身是 zstd 压缩二进制。因此本插件：

- **查看**：读取上游 `MetaCubeX/meta-rules-dat` 与 `.mrs` 同源的 `.list` 明文清单（`GET /api/rule-provider/entries`），结果缓存到 tmpfs，支持搜索与服务端分页，并与内核 `ruleCount` 交叉核对。
- **编辑**：可改规则集的名称、说明、数据源链接、规则类型、下载通道与命中走向（`POST /api/rule-provider/edit`）。
- **还原**：内置规则集可一键恢复官方数据源与类型（`POST /api/rule-providers/reset`），**保留用户设置的走向与启用状态**，不会静默改变流量。
- 上游条目本身不可改写；如需微调个别域名，请在「① 自定义规则」中新增更高优先级规则覆盖（明细弹窗内「加规则」可一键完成）。


## 安全与 ZTEPlus 规范红线

- **零外部端口暴露**：Web UI（`127.0.0.1:9119`，仅经 ZTEPlus 面板鉴权反代访问）、DNS（`127.0.0.1:1058`）与内部测速端口（`127.0.0.1:17890`）全部收口回环；透明 `redir-port: 7892` 受 `ZTEPLUS_PLUG_MIHOMO_GUARD` 保护。
- **闪存保护与 `/Plugin >= 2.5 MiB` 红线**：MRS 规则缓存与测速/落地缓存只写入 tmpfs；订阅断电备份仅在内容哈希变化且闪存剩余 ≥ 4 MiB 时写入。
- **双核亲和与内存隔离**：`cpu_affinity: "non_cpu0"`；插件 `memory_mb: 192` cgroup 配额，伴侣 `GOMEMLIMIT=12MiB`、低内存未压缩内核 `GOMEMLIMIT=64MiB`；延迟测速全局限并发 ≤ 6 且自动选优分组 `lazy: true`，避免百级订阅节点并发握手触发 OOM。
- **订阅独立拉取通道**：内置回环专用监听器（`127.0.0.1:17892`，`proxy: SUB-UPDATE`），支持「自动（直连失败自动走代理分组）/ 仅直连 / 仅代理」三种订阅更新模式，不受 `GLOBAL` 全局模式影响，拉订阅无需开启全屋全局代理。

## 安装包版本选择（完整版 vs 精简版）

每个正式 Release 同时发布两个相同 `id: "mihomo"` 的安装包（ZTEPlus 面板会根据 `/Plugin` 闪存剩余空间自动推荐）：

- **`mihomo-arm64.rpkg`（完整离线版，约 11.5 MiB）**：内置低内存原生未压缩 `mihomo` ARM64 内核（解压到 tmpfs 中约 35.1 MiB，自动选择空间充足的内存盘目录），完全离线开箱即用，适合首次安装或网络较差环境。
- **`mihomo-arm64-slim.rpkg`（精简版，约 2.5 MiB）**：只携带管理后台，首次启动时后台自动从本仓库 Release 优选加速通道流式拉取并校验同版本低内存内核（边下载边解压，不在内存盘暂存额外压缩包）后运行。可节省约 9 MiB `/Plugin` 闪存空间，运行后与完整版内核完全一致。
- **在线热升级说明**：内核设置页中的「在线热升级 / 上传本地内核」可拉取或上传上游官方内核（解压后约 60 MiB），在大内存路由器的 tmpfs 空间充足时可正常使用；512 MiB 小内存机型建议保持使用插件内置的低内存原生内核以获得最佳稳定性。

## 构建与校验

```bash
go test ./...
# 构建完整版（自动通过 tools/build_lean_core.py 编译或复用缓存的低内存未压缩内核）
python3 tools/pack_rpkg.py --out dist/mihomo-arm64.rpkg
# 构建精简版
python3 tools/pack_rpkg.py --slim --out dist/mihomo-arm64-slim.rpkg
```

## 界面预览

![P1](docs/screenshots/p1.png)

![P2](docs/screenshots/p2.png)

![P3](docs/screenshots/p3.png)

![P4](docs/screenshots/p4.png)

![P5](docs/screenshots/p5.png)

## 开源许可

- 本项目代码基于 GPL-3.0（见 `LICENSE`）。
- 内嵌 [mihomo](https://github.com/MetaCubeX/mihomo) 遵循上游 GPL-3.0 许可（详见 `THIRD_PARTY_NOTICES.md`）。
