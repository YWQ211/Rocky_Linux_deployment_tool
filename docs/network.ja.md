# IPv4・DNS の設定

対象は CentOS 7/8、Rocky Linux 8/9/10 の x86_64/aarch64 です。NetworkManager が導入・起動済みで、選択する単独のイーサネットデバイスに有効な接続が必要です。CentOS 対応はネットワークコマンドのみで、パッケージのデプロイは引き続き Rocky 専用です。

## 対話式の入力

```sh
./rockdev network show
sudo ./rockdev network configure
```

メニューの項目 11 からも同じウィザードを開けます。デバイス、`static` または `dhcp`、IPv4 アドレス、サブネットマスク、ゲートウェイ、DNS を入力します。静的 IP は `192.0.2.10/24`、またはアドレスと `255.255.255.0`・`24` の組み合わせに対応します。ゲートウェイは空欄ならデフォルト経路なしです。静的設定には IPv4 DNS サーバーを一つ以上指定し、複数はカンマまたは空白で区切ります。

`static` は NetworkManager の `ipv4.method=manual`、DHCP は `auto` に対応します。永続化は NetworkManager に任せ、ifcfg、nmconnection、`/etc/resolv.conf` は直接編集しません。既存の IPv6、MTU、追加の静的経路は維持します。

## 引数で設定

例示のアドレスは、実際のネットワークで許可された未使用アドレスに置き換えてください。

```sh
# 入力の検証と表示のみ。デバイス読み取り、nmcli 実行、ファイル変更なし。root 不要
./rockdev network configure --device ens160 --method static \
  --ipaddress 192.0.2.10 --netmask 255.255.255.0 \
  --gateway 192.0.2.1 --dns 1.1.1.1,8.8.8.8 --dry-run

# 保存のみ。有効化は後で行う
sudo ./rockdev network configure --device ens160 --method static \
  --ipaddress 192.0.2.10/24 --gateway 192.0.2.1 --dns 1.1.1.1

# 今すぐ有効化。180 秒以内に別コマンドで確定が必要
sudo ./rockdev network configure --device ens160 --method static \
  --ipaddress 192.0.2.10/24 --gateway 192.0.2.1 --dns 1.1.1.1 \
  --apply --timeout 180

# アドレスと DNS を DHCP で取得
sudo ./rockdev network configure --device ens160 --method dhcp --apply

# DHCP アドレスと指定 DNS
sudo ./rockdev network configure --device ens160 --method dhcp --dns 1.1.1.1,8.8.8.8
```

引数をすべて指定した場合、既定では保存のみです。次の接続有効化または再起動時に反映されます。対話式では、今すぐ有効化するかを確認します。`--yes` は保存確認だけを省略し、`--apply` や有効化後の接続確認を代替しません。プレビューにはデバイス、方式、必要な静的設定を指定し、対話式入力は使えません。

## 確定と復元

変更前に既存設定、変更内容、バックアップ ID、復元コマンドを表示します。バックアップは `/var/lib/rockdev/network/<ID>/` に保存し、ディレクトリ権限は 0700、データは 0600 です。本機能が編集する IPv4 方式、アドレス、ゲートウェイ、DNS、自動 DNS 方針を保存します。

即時有効化には systemd、`systemd-run`、`systemctl`、`busctl`（systemd 218 以降）、util-linux の `flock`、NetworkManager 1.2 以降が必要です。初期の CentOS 7 では該当コンポーネントの更新が必要な場合があります。復元の基準は D-Bus 経由で読み取る現在適用済みの接続です。保存済みでも未適用の設定を、復元時に誤って使いません。取得に失敗した場合は変更しません。DoT サーバー名など拡張 DNS 構文がある場合も、情報を失わないよう即時有効化を拒否します。

独立した systemd タイマーを作成・確認してから設定を変更します。タイマーを作れない場合は変更しません。既定の制限時間は 120 秒で、60～600 秒を指定できます。スケジュールの許容幅は 1 秒ですが、負荷や再接続処理で復元に時間がかかる場合があります。

SSH が切断されたら、新しい IP に接続し直し、通信、必要なサービス、DNS を確認して、事前に表示されたコマンドを実行します。

```sh
sudo ./rockdev network confirm <ID>
```

確定しなければ、タイマーが元の適用済み IPv4 設定を復元して再接続を試みます。SSH や CLI の終了ではタイマーは停止しません。復元に失敗した場合は 30 秒間隔で再試行します。ログは `journalctl -u rockdev-net-<ID>.service` で確認できます。確定後もバックアップは残ります。

```sh
sudo ./rockdev network rollback <ID>
```

保存のみの変更を戻す場合も、rollback は復元した接続を有効化するため、一時的に通信が切れる場合があります。古いバックアップを戻すと、対象の IPv4 項目に行った後の変更を上書きします。別の未確定の変更がある場合は、それを先に確定または復元してください。

一時タイマーは再起動で消えます。未確定のまま再起動しないでください。仮想マシンのスナップショットや電源断からの復元機構ではありません。遠隔操作時はコンソールを確保してください。形式とサブネットの検証は行いますが、IP 重複の検出や到達性の保証は行いません。

現在は単一 IPv4 アドレスと単独のイーサネット接続に対応し、複数の既存 IPv4 アドレスは入力した一つに置き換わります。loopback、ブリッジ、bond、VLAN、従属ポート、NetworkManager の有効な接続がないデバイスは拒否します。管理外のデバイスを自動的に引き継いだり、依存ソフトウェアを導入したり、ネットワークサービスを再起動したりしません。DNS は接続単位で、他の接続、VPN、全体のポリシー、resolved の設定が最終的な選択に影響します。

CentOS 7/8 はサポート終了済みです。この対応でセキュリティ保守が再開されるわけではありません。単体テストは全 OS 小バージョンや ARM64 実機の検証を意味しません。実際の検証範囲はリリースのテスト報告を参照してください。

参考：[Rocky NetworkManager ガイド](https://docs.rockylinux.org/gemstones/network/network_manager/)、[nmcli マニュアル](https://networkmanager.dev/docs/api/latest/nmcli.html)。
