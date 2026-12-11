# IP 与 DNS 配置

网络功能适配目标：CentOS 7、8，Rocky Linux 8、9、10；x86_64 和 aarch64。必须安装并启用 NetworkManager，且所选网卡已有活动连接。CentOS 的支持仅限本页网络命令；镜像、软件安装和 RPM 仓库功能仍限 Rocky Linux。

## 交互填写

```sh
./rockdev network show
sudo ./rockdev network configure
```

也可进入主菜单的 `11. IP 与 DNS 网络配置`。依次选择网卡，填写 `static` 或 `dhcp`、IP 地址、子网掩码、网关及 DNS。DNS 支持多个 IPv4 地址，用逗号或空格分隔。静态 IP 支持 `192.0.2.10/24`，也支持单独填写 `192.0.2.10` 和 `255.255.255.0` 或 `24`。网关可以留空，表示该连接不提供默认网关。静态模式要求至少一个 DNS。

`static` 对应 NetworkManager 的 `ipv4.method=manual`；DHCP 对应 `auto`。不直接编辑 ifcfg 或 nmconnection 文件，也不覆盖 `/etc/resolv.conf`，由系统 NetworkManager 后端持久化配置。IPv6、MTU 和额外静态路由保留原配置。

## 参数方式与预览

以下地址是文档示例，实际运行时换成所在网络允许且未被占用的地址。

```sh
./rockdev network configure --device ens160 --method static \
  --ipaddress 192.0.2.10 --netmask 255.255.255.0 \
  --gateway 192.0.2.1 --dns 1.1.1.1,8.8.8.8 --dry-run
```

`--dry-run` 只检查输入并显示计划，不调用 nmcli、不读网卡、不写备份、不修改网络，不需要 root。交互模式不能与该选项组合，需要完整提供网卡、模式及必要参数。

```sh
# 保存到现有连接，不立即激活
sudo ./rockdev network configure --device ens160 --method static \
  --ipaddress 192.0.2.10/24 --gateway 192.0.2.1 --dns 1.1.1.1

# 立即激活，180 秒内需另行确认
sudo ./rockdev network configure --device ens160 --method static \
  --ipaddress 192.0.2.10/24 --gateway 192.0.2.1 --dns 1.1.1.1 \
  --apply --timeout 180

# 恢复 DHCP，DNS 也自动获取
sudo ./rockdev network configure --device ens160 --method dhcp --apply

# DHCP 地址 + 指定 DNS
sudo ./rockdev network configure --device ens160 --method dhcp --dns 1.1.1.1,8.8.8.8
```

完整参数方式默认只保存；新配置会在下次连接激活或重启时生效。交互模式会询问是否立即激活。`--yes` 仅跳过保存确认，不代替 `--apply`，也不代替激活后的连接确认。

## 断线保护与恢复

修改前会显示旧配置、计划和备份 ID，并提前打印恢复与确认命令。备份存放在 `/var/lib/rockdev/network/<ID>/`，目录权限 0700，备份文件 0600。仅备份本功能会修改的 IPv4 字段：地址获取方式、地址、默认网关、DNS 和自动 DNS 策略。

使用 `--apply` 时，必须有正在运行的 systemd、`systemd-run`、`systemctl`、`busctl`（systemd 218+）和 util-linux 的 `flock`，NetworkManager 至少为 1.2。CentOS 7 的早期安装可能需要先更新这些组件。工具通过 D-Bus 读取当前已应用的 IPv4 配置作为回退基线，避免把“已保存但尚未激活”的配置误当成可用配置；无法读取时拒绝修改。现有 DNS 若使用 IPv4 以外的扩展语法，例如 DoT 服务器名称，会拒绝立即激活，避免恢复时丢失信息。

先建立并检查独立回退定时器，再修改和激活连接。无法建立定时器则拒绝修改。超时默认 120 秒，可设置为 60～600 秒；定时器允许约 1 秒调度窗口，系统负载和重新激活本身也会影响恢复所需时间。

若原 SSH 中断，用新 IP 重新登录，检查 SSH、所需服务和 DNS 是否正常，然后执行此前打印的命令：

```sh
sudo ./rockdev network confirm <ID>
```

不确认就会尝试恢复原 IPv4 配置并重新激活原连接。回退失败时，定时器每 30 秒重试；日志可用 `journalctl -u rockdev-net-<ID>.service` 查看。SSH 或 rockdev 进程结束不会取消定时器。备份保留，确认后也可从本机控制台手动恢复：

```sh
sudo ./rockdev network rollback <ID>
```

仅保存的修改也可以用 rollback 恢复；该命令会激活恢复后的连接，可能短暂中断网络。恢复旧备份会覆盖该备份之后对上述 IPv4 字段做的修改，应选择正确的 ID。

定时器属于 systemd 临时单元，重启会清除它。不要在待确认期间重启；这不是整机快照或掉电恢复机制。建议远程操作前保留虚拟机控制台。工具校验地址格式和网段关系，不探测地址冲突，也不保证网关、DNS 或新 IP 可达。

## 边界

当前支持单个 IPv4 地址、独立以太网连接；拒绝 loopback、桥接、bond、VLAN、从属端口和没有活动 NetworkManager 连接的网卡。现有多个 IPv4 地址会替换成所填的一个；请先看旧配置。网络服务未交由 NetworkManager 管理时，不会自动接管、安装软件或重启服务。DNS 是连接级设置，系统最终选择哪些 DNS 仍受其他活动连接、VPN、全局策略及 resolved 配置影响。

CentOS 7/8 已结束生命周期，添加网络命令不使其重新获得安全维护。支持范围与实测证据请区分：本地参数及事务测试不等于所有发行版、所有小版本和 ARM64 整机实测。

参考：[Rocky NetworkManager 文档](https://docs.rockylinux.org/gemstones/network/network_manager/)、[NetworkManager nmcli 手册](https://networkmanager.dev/docs/api/latest/nmcli.html)。
