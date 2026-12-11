# 1.1 网络功能验证

验证日期：2026-12-11。本报告覆盖新增网络功能及后续 1.1.1 下载兼容修复。旧版开发环境与离线包结果见 [1.0.1 报告](test-results-1.0.1.md)，不计作本轮网络功能的实测。

## 本地检查

- Windows x86_64、Go 1.27.1：完整 Go 测试和 vet 通过。
- 网络专用系统校验覆盖 CentOS 7/8 与 Rocky 8/9/10；CentOS 的软件部署仍被原系统校验拒绝。
- 输入测试覆盖连续掩码、CIDR 冲突、网段与广播地址、网关、DNS、参数拒绝及无副作用预览。
- 事务测试覆盖定时器先于修改、恢复命令先于断线、待确认冲突、失败后保留回退，以及现代与旧式 D-Bus DNS 表示。
- 独立只读审查发现的恢复基线、定时精度、旧备份冲突及 DNS 表示问题已修复复核。
- Windows 启动器初轮 22 项中 20 项通过，2 项符号链接用例因权限限制跳过。重复运行曾出现一项 30 秒超时，单独重试通过；Linux CI 全部用例通过，无跳过。

## 实际 Linux 验证

环境为 Rocky Linux 10.2 x86_64、NetworkManager 1.56、Go 1.26.10。Linux 完整 Go 测试和 vet 通过。

使用单独的 veth 网卡，另一端位于独立网络命名空间，由隔离的 DHCP 服务提供租约。测试不修改原有业务网卡，结束后回收临时网卡、命名空间、DHCP 进程、定时器及编译缓存。

| 实测项目 | 结果 |
|---|---|
| 创建独立的 Ethernet 活动连接并查看网卡 | PASS |
| 静态 IPv4 预览 | PASS |
| 仅保存配置，当前地址不变 | PASS |
| 激活静态地址并等待真实 systemd 超时回退 | PASS |
| 已保存 B、实际运行 A 时激活 C，超时恢复 A | PASS |
| 新变更待确认时拒绝恢复旧备份 | PASS |
| 独立确认保留配置并停止定时器 | PASS |
| 手动恢复并重新激活连接 | PASS |
| DHCP 实际获取租约及自动 DNS | PASS |
| 交互填写地址、点分掩码、网关及多个 DNS 后保存 | PASS |
| 日语预览 | PASS |
| 拒绝桥接网卡及非连续掩码 | PASS |
| 隔离测试资源回收检查 | PASS |

## 发布与安装验证

[1.1.0 CI](https://github.com/YWQ211/Rocky_Linux_deployment_tool/actions/runs/48737168303) 完成 Go 测试、vet、22 项启动器测试、两架构摘要复现及 Rocky 容器真实 ELF 启动检查。

公开仓库的匿名克隆成功。实际安装发现部分 HTTP/2 下载失败，而相同地址使用 HTTP/1.1 成功且摘要一致。修复发布为 [1.1.1](https://github.com/YWQ211/Rocky_Linux_deployment_tool/releases/tag/v1.1.1)：失败时对同一固定 HTTPS 地址重试一次 HTTP/1.1，仍按仓库固定 SHA256 决定是否执行；恢复命令使用实际程序路径。

[1.1.1 CI](https://github.com/YWQ211/Rocky_Linux_deployment_tool/actions/runs/48738739225) 全部成功，包括 24 项启动器测试、Go 测试/vet、amd64/arm64 摘要复现及 Rocky ELF smoke。标签 `v1.1.1` 指向代码提交 `a25bc94eb1e855b612cd3e7cde08f2a9f52f8fae`。

实际从公开仓库拉取后，未编译源码，普通用户和 sudo 均完成自动下载、摘要验证及 `1.1.1` 启动。网卡查看和中文静态 IP 预览通过；该安装验证不执行网络配置变更。

## 适配边界

| 系统/架构 | 本轮新增网络功能证据 |
|---|---|
| Rocky 10.2 x86_64 | 实际 NetworkManager、systemd 定时器及 DHCP 验证 |
| Rocky 8/9、CentOS 7/8 | 系统入口与参数测试；尚未完成整机网络测试 |
| Linux aarch64 | 交叉构建；未进行实机网络测试 |

早期 CentOS 7 可能缺少 NetworkManager 1.2、systemd 218 或 busctl 等必要组件。无法读取已应用配置或建立定时保护时，立即激活会在修改前失败。未验证所有小版本、复杂多网卡路由、真实 SSH 断线重连、整机重启或掉电恢复。

English: Network integration passed on Rocky 10.2 x86_64 with an isolated Ethernet and DHCP setup. Release 1.1.1 passed all 24 Linux launcher tests, builds and checksum checks. Anonymous installation, automatic download and user/sudo startup passed. CentOS 7/8, Rocky 8/9 and ARM64 full-machine network tests remain unverified.

日本語: Rocky 10.2 x86_64 の隔離ネットワークで、静的 IP、DHCP、タイマー復元、確定、手動復元を検証しました。1.1.1 は Linux の起動テスト 24 項目、ビルド、ハッシュ検証に合格し、匿名インストールと一般ユーザー・sudo での起動も確認しました。CentOS 7/8、Rocky 8/9、ARM64 の実機ネットワーク検証は未実施です。
