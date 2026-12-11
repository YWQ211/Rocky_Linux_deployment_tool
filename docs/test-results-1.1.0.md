# 1.1.0 网络功能验证

日期：2026-12-11。本报告描述新增网络功能；旧版开发环境和离线包实测记录仍见 [1.0.1 报告](test-results-1.0.1.md)，不把旧结果计作本轮新增网络功能的实测。

## 代码与本地检查

- Windows x86_64，Go 1.27.1：`go test ./... -count=1` 和 `go vet ./...` 通过。
- 启动器 22 项测试：20 通过，2 项符号链接测试因 Windows 权限限制跳过；Linux CI 会执行这些用例。
- 重复运行时 Windows 的 CentOS 7.9 启动器夹具曾触发 30 秒超时，随后单独重试该用例通过；保留失败记录，不把重试当作从未失败。Linux 发布 CI 的 22 项全部通过（无跳过）。
- 覆盖 CentOS 7/8 与 Rocky 8/9/10 的网络专用系统校验，CentOS 的软件部署仍被原系统校验拒绝。
- 覆盖掩码连续性、CIDR 冲突、网段/广播地址、网关、DNS、参数注入拒绝、预览无依赖、定时器建立顺序、备份先于断线、待确认冲突、失败后保留回退，以及现代/旧式 D-Bus DNS 表示。
- 独立只读代码审查结束，发现的实际恢复基线、定时精度、旧备份冲突及 DNS 表示问题已修复复核。

## 实际虚拟机

Rocky Linux 10.2 x86_64，内核 `6.12.0-211.16.1.el10_2.0.1`，NetworkManager `1.56.0-1.el10`，Go `1.26.10`。源代码通过受控 ZIP 从本地工作区上传，未从 GitHub 重下载源码。VM 上完整 Go 测试及 vet 通过。

测试脚本：[test-network-vm.sh](../scripts/test-network-vm.sh)。使用专门的 `rdtest0` veth 网卡，另一端位于独立网络命名空间，由隔离的 dnsmasq 提供 DHCP。测试连接禁止默认路由，DNS 使用业务连接已有服务器。测试不修改业务网卡。

| 实测项目 | 结果 |
|---|---|
| 创建独立 Ethernet 活动连接 | PASS |
| 静态 IPv4 预览 | PASS |
| 保存静态配置，当前地址不变 | PASS |
| 激活静态 IP，等待真实 60 秒 systemd 回退 | PASS |
| 已保存 B、实际运行 A 时激活 C，超时恢复 A | PASS |
| 新变更待确认时拒绝恢复旧备份 | PASS |
| 独立确认保留配置并停止定时器 | PASS |
| 手动恢复原 IPv4 并重新激活 | PASS |
| DHCP 实际获取租约及自动 DNS | PASS |
| 交互填写 IP、点分掩码、空网关及多个 DNS 后保存 | PASS |
| 日语预览 | PASS |
| 拒绝 Docker 网桥及非连续掩码 | PASS |
| 业务连接配置、当前 IP、默认路由、resolver 文件前后相同 | PASS |
| Rewards 容器 ID、StartedAt、重启次数、healthy 状态前后相同 | PASS |
| 清理测试网卡、命名空间、DHCP 进程和回退定时器 | PASS |

脚本退出码 0，共 16 条 `PASS` 断言，另有日语输出检查。测试后没有活动的 `rockdev-net-*` 定时器。编译缓存 236 MB 已清理；保留源码、程序、少量备份与日志。不执行 Docker 全局清理、不重启业务服务。

本地原始证据包 `.cache/network-evidence-20261211.tar.gz`，SHA256：`1c160315552bc5c203b9f8c4010aaf63626aaa39b45c3cfb41543e55c3405ff2`。原始证据包含服务器网络信息，仅保留本地及测试机，不提交仓库。

## 发布验证

[GitHub Actions 48737168303](https://github.com/YWQ211/Rocky_Linux_deployment_tool/actions/runs/48737168303) 成功，完成 Go 测试、vet、全部 22 项启动器测试、两架构摘要复现和 Rocky 容器真实 ELF 启动检查。代码提交 `6da46413e345ad590432978a2ca399d31a08cdd7`，`v1.1.0` 标签指向同一提交。[Release](https://github.com/YWQ211/Rocky_Linux_deployment_tool/releases/tag/v1.1.0) 已正式发布，包含 amd64/arm64 程序、SHA256SUMS、MIT LICENSE 和第三方声明。

## 适配边界

| 系统/架构 | 本轮新增网络功能证据 |
|---|---|
| Rocky 10.2 x86_64 | 上述真实 VM、NetworkManager、systemd 定时器、DHCP 测试 |
| Rocky 8/9、CentOS 7/8 | 系统入口及参数测试；尚未完成这些系统的整机网络测试 |
| Linux aarch64 | 交叉构建；未进行 ARM64 实机网络测试 |

早期 CentOS 7 组件可能低于 NetworkManager 1.2、systemd 218 或缺少 `busctl`。不能读取当前应用配置或不能建立回退保护时，`--apply` 会在修改前失败。测试不是对所有小版本、复杂多网卡路由、真实 SSH 断线重连、整机重启或掉电恢复的保证。本次没有中断业务网卡验证 SSH 重连。

English: Real network integration passed on Rocky 10.2 x86_64 using an isolated veth and DHCP namespace. Static IP, DHCP, real timed recovery, confirmation and manual rollback passed. Business NIC configuration, IP, default route, resolver and Rewards container state were preserved. CentOS 7/8, Rocky 8/9 and ARM64 full-machine network tests remain unverified.

日本語: Rocky 10.2 x86_64 の隔離 veth・DHCP 名前空間で、静的 IP、DHCP、実タイマーによる復元、確定、手動復元を検証しました。業務用 NIC、IP、デフォルト経路、DNS ファイル、Rewards コンテナ状態は維持されています。CentOS 7/8、Rocky 8/9、ARM64 の実機ネットワーク検証は未実施です。
