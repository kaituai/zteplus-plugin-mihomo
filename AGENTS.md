# 项目协作规范（AGENTS.md）

本文件约定所有参与本仓库开发与维护的 AI 助手或开发者必须遵守的规则。

## 1. ZTEPlus 插件开发与技能规范

1. **必须参考 ZTEPlus 全局技能与插件契约**：
   - 开发、调试与适配本插件时，优先遵循已安装的 ZTEPlus 全局技能（`zteplus-plugin-adapt`、`zteplus-router`、`zteplus-device-adapt`）及 ZTEPlus RPKG v1 插件开发规范。
   - 严禁修改路由器全局 `/proc/sys/net/ipv4/ip_forward`（保护原厂 FFE/NPU 硬件加速）；防火墙链统一以 `ZTEPLUS_PLUG_MIHOMO_*` 命名并兼容 `iptables 1.4.13`（不使用 `-w` / `--comment` / `-m conntrack`）。
   - 严禁向 `/Plugin` 闪存高频写入日志或缓存（运行态与缓存放 `${RPKG_RUNTIME_DIR}` tmpfs，持久化写入 `${RPKG_DATA_DIR}` 必须严守闪存余量底线）；压缩内嵌 ELF 必须使用 `xz -9e --lzma2=dict=2MiB --check=crc32`。
   - 复用宿主注入的 `RPKG_UPSTREAM_DNS`、`RPKG_NOTIFY_URL`/`RPKG_NOTIFY_TOKEN` 与 `/api/v1/rpkg-sdk/theme.css` + `bridge.js`；保持同源 `SAMEORIGIN` 与 `script-src 'self'` 兼容。

## 2. Git 提交与版本发布规范

1. **Git 提交描述（Commit Message）一律使用中文**：
   - 格式建议：`类型: 中文简明标题`，例如 `feat: 新增局域网共享代理端口`、`fix: 修复链式节点保存自死锁问题`；
   - 标题下方建议附上中文要点列表，说明本次改动内容与修复原因（可保留 `feat` / `fix` / `perf` / `chore` / `docs` 英文类型前缀，但标题与正文描述必须为中文）。
2. **先验证、后发版（硬规则）**：
   - 每次发布正式版本前，必须先在本地完成单元测试、跨平台静态检查、**签名打包**与 `tools/verify_rpkg.py` 验签（以及必要的实机/MCP 回归验证），确认完全无问题后再推送 GitHub、打中文附注 tag 并发布正式 Release。
3. **Git 标签（Tag）与版本发布说明一律使用中文**：
   - 创建带附注标签（`git tag -a`）时，附注信息必须包含详细的**中文版本更新说明**（新增功能、优化修复、升级说明）；
   - 创建或更新 GitHub Release 时，**发行版名称（标题）只写版本号**（如 `v1.4.9`，不加「版本更新」「功能名」等额外描述），正文（Notes）必须使用完整、清晰的中文版本更新说明；
   - `README.md` 只维护功能说明、使用与构建文档，**不在底部追加各版本更新特性说明段落**（更新说明统一放在 Release 正文与标签附注中）。
4. **插件签名与敏感信息红线**：
   - 正式发布必须使用同一把 Ed25519 发布者私钥签名（升级版本时严格递增 `manifest.json` 的 `revision`），GitHub Release 附件必须包含完整包 `mihomo-arm64.rpkg`、精简包 `mihomo-arm64-slim.rpkg`、公钥 `publisher.pub` 及 `SHA256SUMS.txt`；
   - Ed25519 私钥仅存放在本机仓库外安全路径及 GitHub Actions Secret `RPKG_SIGN_KEY`，**严禁将 `.key` 私钥提交到仓库**；
   - 提交前必须检查 `git diff --cached`，严禁提交真实节点密码、UUID、订阅链接或路由器管理员密码。
