# mihomo — ZTEPlus 智能分流代理插件

面向中兴路由器 **ZTEPlus 2.0+（RPKG v1）** 的 mihomo 透明分流代理插件（ARM64）。内嵌官方 [`mihomo`（Clash.Meta）v1.19.36](https://github.com/MetaCubeX/mihomo) ARM64 内核，外覆纯 Go 守护伴侣与 ZTEPlus 原生风格可视化面板。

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
- **双核亲和与内存隔离**：`cpu_affinity: "non_cpu0"`；伴侣 `GOMEMLIMIT=16MiB`、mihomo 内核 `72MiB`，安全运行在 `128 MiB` cgroup 内。

## 安装包版本选择（完整版 vs 精简版）

每个正式 Release 同时发布两个相同 `id: "mihomo"` 的安装包（ZTEPlus 面板会根据 `/Plugin` 闪存剩余空间自动推荐）：

- **`mihomo-arm64.rpkg`（完整离线版，约 18 MB）**：内嵌官方原版 `mihomo` ARM64 内核，完全离线开箱即用，适合首次安装或网络较差环境。
- **`mihomo-arm64-slim.rpkg`（精简版，约 2.5 MB）**：只携带管理后台，首次启动时后台自动从优选加速通道拉取并校验官方 `mihomo` 内核到内存盘（`/var/tmp` tmpfs）后运行。可节省约 16 MiB `/Plugin` 闪存空间，运行后与完整版功能完全一致。

## 构建与校验

```bash
go test ./...
# 构建完整版
python3 tools/pack_rpkg.py --out dist/mihomo-arm64.rpkg
# 构建精简版
python3 tools/pack_rpkg.py --slim --out dist/mihomo-arm64-slim.rpkg
```

## 开源许可

- 本项目代码基于 GPL-3.0（见 `LICENSE`）。
- 内嵌 [mihomo](https://github.com/MetaCubeX/mihomo) 遵循上游 GPL-3.0 许可（详见 `THIRD_PARTY_NOTICES.md`）。


## v1.3.0 新特性

- **链式代理（前置中转 → 落地节点）**：基于内核原生 `dialer-proxy` 合成独立链式虚拟节点，内置循环引用检测，可在「代理分组」直接选用，适合高速中转解锁原生落地 IP。
- **局域网共享代理端口（HTTP / SOCKS5 混合）**：默认关闭；开启后严格绑定 `${RPKG_LAN_IP}`，支持可选用户名/密码认证，并由独立 iptables 链 `ZTEPLUS_PLUG_MIHOMO_MIX` 限定仅 `lo` 与 LAN 网桥可达。
- **节点体检与一键清理**：按协议、地址、端口与凭据指纹查重，支持全池延迟探测与超时节点/重复副本一键移出分组或删除。
- **规则冲突与遮蔽体检**：自动识别被高优先级自定义规则遮蔽（永不生效）、跨场景重复覆盖及走向冲突的域名规则，并展示实际生效规则与走向。
- **升级后页面自动刷新**：静态资源启用 `no-store` 并内置 `build_id` 巡检，插件热升级后已打开的旧页面会自动重载，不再出现旧表格残留。


## v1.3.1 兼容性与精简版启动修复

- **修复中兴星云 MAX（ZXSLC SR1010）等小/标准内存盘机型安装精简版报错 dial tcp 192.168.5.1:7892: connect: connection refused 的问题**：内核下载或 UPX 自解压期间由伴侣进程临时托管声明的 TCP/DNS 就绪端口，确保 1 秒内通过宿主 30 秒端口检查；mihomo 启动前自动释放端口并平滑接管。
- **内核改为 14.1 MiB UPX 预压缩体积**：完整包内置 UPX 压缩内核，精简包首启优先拉取预压缩 UPX 内核（比官方 63 MB 裸二进制小 78%）；内核统一放入 96 MiB 的 ${RPKG_RUNTIME_DIR}/core-bin/ 独立内存盘，不再占用容量紧张的 /var/tmp。


## v1.4.0 更新说明

- **七大功能页布局升级**：拆分为实时连接、代理分组、代理节点、分流规则、警告通知、内核设置、配置备份七个独立页面，规则列表支持展开分页、点击标签切换走向与规则明细弹窗查看。
- **远程规则集明细与备份增强**：支持查看 MRS 规则集明文清单、单集更新与还原默认，新增配置构成统计与出厂重置入口。
- **实时速率显示修复**：KB 档四舍五入为整数（最多保留个位数 KB），MB 档固定保留两位小数，低于 1 KB 时显示整数 B/s，不再出现长串浮点小数。
