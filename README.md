# mihomo — ZTEPlus 智能分流代理插件

面向中兴路由器 **ZTEPlus 2.0+（RPKG v1）** 的 mihomo 透明分流代理插件（ARM64）。内嵌基于官方 [`mihomo`（Clash.Meta）v1.19.36](https://github.com/MetaCubeX/mihomo) 源码构建的低内存原生未压缩 ARM64 内核（启用官方 `with_low_memory` 并裁剪路由器无需的 gVisor / Tailscale / ZeroTier / EasyTier / Naive 组件，构建脚本见 `tools/build_lean_core.py`），外覆纯 Go 守护伴侣与 ZTEPlus 原生风格可视化面板。

- **插件 ID**：`mihomo`（`manifest.json`）
- **运行架构**：ARM64 / `cpu_affinity: "non_cpu0"` / `memory_mb: 192`
- **管理入口**：ZTEPlus 面板左侧菜单 **「分流代理」**（仅经宿主鉴权反代访问）
- **开源协议**：GPL-3.0

## 核心特性

### 1. 原厂 FFE/NPU 硬件加速保护

通过 `redirect_cidrs: ["198.18.128.0/17"]`（与 GitHub 加速等插件使用的 `198.18.64.0/24` 隔离） 与 `fake-ip-filter-mode: rule` 精准接管：国内与直连流量返回真实 IP，完整保留中兴原厂硬件直通转发能力；关闭总开关或卸载插件后 100% 恢复原厂直连，绝不改动全局 `ip_forward`。

### 2. 七大可视化功能页

1. **实时连接 & 内核日志**：设备名识别、按设备筛选、暂停刷新、查看命中规则与上下行流量、一键置顶加入自定义规则；内置实时内核日志流视图（分级筛选、关键字搜索、暂停、复制与清空）。
2. **代理分组**：一站式新建/编辑/删除策略组、正则筛选/排除关键字、就地挑选成员、切换出口、延迟测速、按分组实测下载带宽（持久化缓存）与**真实落地出口 IP / 归属地探测**。
3. **代理节点**：统一代理池汇总订阅源、全协议手动节点与链式代理：
   - 完整支持 mihomo 主流出站协议：`VLESS`、`VMess`、`Shadowsocks (SS)`、`ShadowsocksR (SSR)`、`Trojan`、`Hysteria`、`Hysteria2`、`TUIC`、`AnyTLS`、`Mieru`、`Snell`、`SSH`、`WireGuard (含 AmneziaWG)`、`ShadowQUIC`、`TrustTunnel`、`SOCKS5`、`HTTP/HTTPS`（改名无损保留全部传输参数）。
   - 伴侣内置万能解析器，兼容 Clash YAML / Base64 / 分享链接，自动提取订阅流量与到期时间，支持收藏与按默认 / 延迟 / 名称排序。
4. **分流规则**：可视化优先级链路、一键清理 Fake-IP 缓存、**分流模式弹窗**（三选一模式卡片：社区代理列表·其他直连 / 国内域名直连·其他代理 / 默认规则分流·保留直连例外；**额外代理与指定直连独立列表子弹窗**支持搜索、精确/后缀筛选、增删改、批量与文件导入；**社区代理列表源管理**支持内置离线列表 + 多个在线规则源 URL、推荐源一键添加、启停编辑与一键批量更新；支持游戏平台域名直连与域名匹配测试）、拖拽与一键置顶自定义规则、标准 Clash 规则批量导入、按局域网设备三模式分流（整机直连豁免 / 海外代理·国内直连 / 整机全代理，内置 SNI 防污染重写与 QUIC 回退）、场景分流与远程 MRS 规则库。
   - 自定义规则、设备策略、场景与 MRS 四类条目统一采用**长条列表 + 默认露出 3 条 + 展开分页（每页 10 条）**；
   - 走向以**可点击标签 + 弹窗选择**替代内联下拉框，场景域名与 MRS 条目均在详情弹窗内查看。
5. **警告通知**：独立页展示宿主通知中心接入状态、四类告警开关（主出口离线 / 内核崩溃 / 订阅全失败 / 内核热升级）与测试推送，并汇总内核日志环中的 `warning` / `error` 异常线索用于核对漏报。
6. **内核设置**：
   - 运行与网络接管诊断（含体检报告与快速排错）；
   - **局域网共享代理端口**（HTTP / SOCKS5，默认端口 `7890`，支持可选账号密码认证）；
   - **IPv6 解析开关** 与 **自定义 `fake-ip-filter` 管理**；
   - Sniffer / QUIC 拦截 / TCP 并发 / 统一延迟与测速地址配置；
   - mihomo 内核在线检查（支持自定义加速镜像）与本地上传 `.gz` / ARM64 ELF 无感热替换（自动校验与失败回滚）。
7. **配置备份**：导出前实时统计配置构成（分组 / 订阅 / 节点 / 规则 / 场景 / 设备策略 / 规则集条目数与启用数）、备份体积与闪存余量，支持设置 JSON 导出导入、内核 `config.yaml` 导出、Fake-IP 清理与出厂重置。

## 安装包选择（完整版 vs 精简版）

每个正式 Release 同时发布两个相同 `id: "mihomo"` 的签名安装包，ZTEPlus 面板会根据 `/Plugin` 闪存剩余空间自动推荐：

| 安装包 | 约体积 | 是否内嵌内核 | 适用场景 |
| --- | --- | --- | --- |
| `mihomo-arm64.rpkg`（完整离线版） | ~11.4 MiB | 是（内置低内存精简内核，内存盘 tmpfs 中仅占约 8.3 MiB） | 首次安装、离线部署或网络环境较差 |
| `mihomo-arm64-slim.rpkg`（精简版） | ~2.5 MiB | 否（首次启动流式拉取并校验同版本低内存内核） | `/Plugin` 闪存紧张，可节省约 9 MiB 闪存空间 |

- 精简版首次启动时会自动从本仓库 Release 优选加速通道**边下载边解压**同版本精简内核（内存盘 tmpfs 占用约 8.3 MiB），不在内存盘暂存额外压缩包，运行后与完整版完全一致；停止插件时会自动清理内存盘中的内核文件，将 tmpfs 空间完整释放给宿主与其它插件/系统升级。
- **在线热升级提示**：内核设置页中的「在线热升级 / 上传本地内核」可拉取或上传上游官方内核（解压后约 60 MiB），适合大内存路由器；512 MiB 小内存机型建议保持使用插件内置的低内存原生内核以获得最佳稳定性。

## 安装与快速上手

1. 从 [GitHub Releases](https://github.com/kaituai/zteplus-plugin-mihomo/releases) 下载对应版本安装包（`mihomo-arm64.rpkg` 或 `mihomo-arm64-slim.rpkg`），以及同版本的 `publisher.pub` 与 `SHA256SUMS.txt`（可选校验）。
2. 在 ZTEPlus 面板的插件管理页面上传并安装 `.rpkg`，确认插件启动成功。
3. 打开左侧菜单 **「分流代理」** 进入管理面板：
   - 在 **代理节点** 添加订阅链接或手动节点，更新成功后按需测速；
   - 在 **代理分组** 创建或选择策略组并确认当前出口；
   - 在 **分流规则** 按需配置自定义规则、设备分流策略与远程 MRS 规则集；
   - 如需为局域网内其他设备提供显式代理，可在 **内核设置** 中开启局域网共享代理端口（HTTP / SOCKS5）。
4. 若遇到网络异常，可在 **实时连接 & 内核日志** 查看命中规则与实时日志，或在 **内核设置** 使用体检与快速排错功能定位问题。

## 远程规则集（MRS）的查看与编辑边界

mihomo 的外部控制器**不会**导出规则集条目明文（`GET /providers/rules/{name}` 无路由，`ruleSetProvider.MarshalJSON()` 也省略 `payload`），`.mrs` 本身是 zstd 压缩二进制。因此本插件采用以下机制：

- **查看**：读取上游 `MetaCubeX/meta-rules-dat` 与 `.mrs` 同源的 `.list` 明文清单（`GET /api/rule-provider/entries`），结果缓存到 tmpfs，支持搜索与服务端分页，并与内核 `ruleCount` 交叉核对。
- **编辑**：可修改规则集的名称、说明、数据源链接、规则类型、下载通道与命中走向（`POST /api/rule-provider/edit`）。
- **还原**：内置规则集可一键恢复官方数据源与类型（`POST /api/rule-providers/reset`），**保留用户设置的走向与启用状态**，不会静默改变流量。
- **微调覆盖**：上游条目本身不可改写；如需微调个别域名，请在「① 自定义规则」中新增更高优先级规则覆盖（明细弹窗内「加规则」可一键完成）。

## 安全、性能与 ZTEPlus 规范红线

- **零外部端口暴露**：Web UI（`127.0.0.1:9119`，仅经 ZTEPlus 面板鉴权反代访问）、DNS（`127.0.0.1:1058`）与内部测速端口（`127.0.0.1:17890`）全部收口回环；透明 `redir-port: 7892` 与可选局域网共享代理端口受 `ZTEPLUS_PLUG_MIHOMO_*` 防火墙链保护（兼容路由器 `iptables 1.4.13`）。
- **闪存保护与 `/Plugin >= 2.5 MiB` 红线**：运行态日志、MRS 规则缓存与测速/落地缓存仅写入 tmpfs（`${RPKG_RUNTIME_DIR}`）；订阅断电备份仅在内容哈希变化且闪存剩余 ≥ 4 MiB 时写入 `${RPKG_DATA_DIR}`。
- **双核亲和与内存隔离**：`cpu_affinity: "non_cpu0"`；插件 `memory_mb: 192` cgroup 配额，伴侣 `GOMEMLIMIT=12MiB`、低内存未压缩内核 `GOMEMLIMIT=64MiB`；延迟测速全局限并发 ≤ 6 且自动选优分组 `lazy: true`，避免百级订阅节点并发握手触发 OOM。
- **订阅独立拉取通道**：内置回环专用监听器（`127.0.0.1:17892`，`proxy: SUB-UPDATE`），支持「自动（直连失败自动走代理分组）/ 仅直连 / 仅代理」三种更新模式，不受 `GLOBAL` 全局模式影响，拉订阅无需开启全屋全局代理。

## 本地构建与验签

环境要求：Go 工具链（用于交叉编译 ARM64 伴侣与低内存内核）、Python 3、`xz`（内嵌 ELF 压缩）。

```bash
# 1. 运行单元测试
go test ./...

# 2. 构建完整版（自动通过 tools/build_lean_core.py 编译或复用缓存的低内存未压缩内核）
python3 tools/pack_rpkg.py --out dist/mihomo-arm64.rpkg

# 3. 构建精简版
python3 tools/pack_rpkg.py --slim --out dist/mihomo-arm64-slim.rpkg

# 4. 可选：使用 Ed25519 私钥签名并导出公钥（切勿将 .key 私钥提交至仓库）
python3 tools/pack_rpkg.py --key /path/to/publisher.key --pub-out dist/publisher.pub --out dist/mihomo-arm64.rpkg

# 5. 校验安装包完整性与签名
python3 tools/verify_rpkg.py --in dist/mihomo-arm64.rpkg --pub dist/publisher.pub
```

说明：打包脚本默认使用 `tools/build_lean_core.py` 的构建标签 `with_low_memory no_tailscale no_zerotier no_easytier no_naive` 生成低内存 ARM64 内核，可通过环境变量 `MIHOMO_VERSION` 指定内核版本。

## 常见问题

- **完整版和精简版怎么选？** 闪存剩余充足（建议安装后仍保留 ≥ 2.5 MiB）时优先选完整离线版 `mihomo-arm64.rpkg`；闪存紧张时选精简版 `mihomo-arm64-slim.rpkg`，首次启动会自动拉取同版本内核。
- **为什么某些国内域名或内网服务走代理或解析异常？** 可在 **内核设置** 中将该域名加入自定义 `fake-ip-filter`（让其直接返回真实 IP），或在 **分流规则** 中添加更高优先级的 `DIRECT` 规则，必要时清理 Fake-IP 缓存后重试。
- **订阅更新失败怎么办？** 检查 **代理节点** 中的订阅更新模式：可切换为「自动（直连失败自动走代理分组）」或「仅代理」，并查看 **内核日志** 中的拉取报错信息。
- **如何完全恢复原厂网络直连？** 关闭插件总开关或在 ZTEPlus 面板停止/卸载插件，插件会自动清理 `ZTEPLUS_PLUG_MIHOMO_*` 规则并恢复原厂直连。

## 界面预览

![P1](docs/screenshots/p1.png)

![P2](docs/screenshots/p2.png)

![P3](docs/screenshots/p3.png)

![P4](docs/screenshots/p4.png)

![P5](docs/screenshots/p5.png)

## 开源许可

- 本项目代码基于 GPL-3.0（见 `LICENSE`）。
- 内嵌 [mihomo](https://github.com/MetaCubeX/mihomo) 遵循上游 GPL-3.0 许可（详见 `THIRD_PARTY_NOTICES.md`）。
