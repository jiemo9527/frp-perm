# frp-perm

frp-perm 是一个带局域网管理面板的 frp 分支。电脑和手机接入后，你可以在面板上添加服务、修改端口，决定哪台设备能访问哪项服务，不用逐台编辑 `frpc.toml`。

[快速部署](#快速部署) · [接通第一个服务](#接通第一个服务) · [安卓扫码](#安卓扫码) · [使用与运维手册](README-LAN.md) · [Docker 镜像](https://github.com/jiemo9527/frp-perm/pkgs/container/frp-perm) · [更新记录](CHANGELOG.md)

<picture>
  <source media="(max-width: 600px)" srcset="doc/screenshots/mobile.png">
  <img src="doc/screenshots/connections.png" width="100%" alt="连接页：家庭存储上的相册和 SSH 共享一个独立 IP，分别使用不同的连接端口">
</picture>

比如，家庭存储上同时运行着相册和 SSH。你可以让工作笔记本访问两者，给外出笔记本只开相册。两台电脑用的是同一个相册地址，但只有工作笔记本能连 SSH。

> 截图来自隔离演示环境。设备、端口和流量仅作示例，实际连接请复制自己面板里的地址。

## 谁能访问谁

- **管理端**可从内网或外网接入，可以访问其他设备上所有已启用的服务，也能自己提供服务。两台管理端可以互访，不用加规则。
- **被控端**可以从外网接入。默认不能访问其他设备，需要时按服务单向放行。

**管理端是一台运行 `frpc` 的设备，不是面板管理员。** 登录网页要另用管理密钥。只打开网页，不会让这台电脑获得隧道入口。

- 每台设备有独立的证书、私钥和令牌。丢失一台设备时，只需重置那一台的身份。
- 每台提供服务的设备拥有独立的 `127.20.x.y` 地址。多台电脑都用 `3389` 提供远程桌面也能分别连接，Windows 可以按不同地址保存凭据。
- 服务端不为每项业务开放公网端口。TCP、UDP 可以分开用，也可以共用一项规则。HTTP、HTTPS 和 WebSocket 按原样转发。

## 快速部署

准备一台有固定局域网 IPv4 地址的 **Linux x86-64** 主机，安装 Docker 和 Compose 插件。镜像已包含管理面板、服务端和各平台客户端，无需编译。

下面是**全新安装**的例子。以 root 执行，先把 `LAN_IP` 和 `LAN_CIDR` 换成服务器实际的局域网地址和管理网段。已有实例请看[升级与迁移](README-LAN.md#升级与迁移)，不要覆盖原配置。

```sh
(
set -eu
umask 077
mkdir -p /root/frp && cd /root/frp || exit 1
[ ! -e compose.yaml ] && [ ! -e .env ] && [ ! -e lan-data ] || { echo "目录中已有配置或数据，请勿覆盖"; exit 1; }
curl -fsSL https://raw.githubusercontent.com/jiemo9527/frp-perm/main/docker/compose.yaml -o compose.yaml
cat > .env <<'EOF'
LAN_IP=10.85.40.10
LAN_CIDR=10.85.40.0/24
FRP_DATA_DIR=/root/frp/lan-data
EOF
mkdir -p lan-data
chown 65532:65532 lan-data
chmod 700 lan-data
docker compose config -q
docker compose pull
docker compose up -d --wait
docker compose ps
)
```

1. 等 `frps` 显示 `healthy`。首次启动会在 `lan-data/` 生成证书和管理密钥。
2. 通过可信渠道取得 `/root/frp/lan-data/ca.crt`，用它验证面板证书。用管理网段内的浏览器打开 `https://10.85.40.10:7500`，地址换成你的 `LAN_IP`。不要直接忽略证书警告。
3. 在服务器的私密终端查看 `/root/frp/lan-data/admin.key`，把内容粘贴到「管理密钥」，点「进入面板」。不要把这个文件发给客户端。

**异地设备接入**：只按需转发 `6000/TCP`，再到「设置 → 接入地址」填写从外部可达的域名和端口，管理端和被控端都会使用此地址。已导入旧内网 IP 的设备需重新扫码或导入配置，无需重置身份。面板不会替你设置路由器或防火墙。**不要把管理端口 `7500` 映射到公网。**

## 接通第一个服务

以工作笔记本访问家庭存储的相册为例。先在家庭存储本机确认 `http://127.0.0.1:8080` 能打开，再按以下步骤操作。

### 1. 分别接入两台设备

1. 在「连接 → 添加设备」里填备注 `工作笔记本`，勾选「这是管理端，用来连接其他设备」，保存。
2. 再添加 `家庭存储`，这次不勾选管理端。设备 ID 自动生成，备注可以随时改。
3. 分别点设备名 →「导出客户端」，选对应平台，下载 ZIP。在各自设备上用**自己的包**启动客户端，等两台都显示在线。

| 客户端 | 首次启动 |
| --- | --- |
| Windows x64 | 解压后双击 `Windows/启动.cmd`，停止用 `Windows/停止.cmd`。可以单独复制整个 `Windows/` 文件夹。 |
| Linux x64 / ARM64 / ARMv7 | 保留解压目录结构，在根目录运行 `sh Linux/start.sh`。 |
| macOS Intel / Apple Silicon | 在解压根目录运行 `sh macOS/启动.command`。 |
| Android 10+ ARM64 | 安装 `Android/FRP-WADB.apk`，扫码或直接导入该设备的 ZIP。非 Root 手机需要固定 TCP ADB 时，可另装同目录的 `Shizuku-Next.apk`。 |

### 2. 添加相册并打开网页

点「连接 → 添加服务」，提供服务的设备选 **家庭存储**，协议选 `HTTP`，服务名填 `相册`，设备上的端口填 `8080`。连接端口留空，点「保存服务」。

<p align="center">
  <img src="doc/screenshots/export.png" width="43%" alt="导出客户端：选择这台设备使用的平台，下载专属 ZIP">
  <img src="doc/screenshots/service.png" width="43%" alt="添加服务：家庭存储、HTTP、相册、设备端口 8080，连接端口留空">
</p>

在**工作笔记本**上打开「连接」页，点「打开网页」，或复制地址到浏览器。示例中的访问路径是：

```text
工作笔记本浏览器   http://127.20.0.2:23816
                       ↓ 本机 frpc 监听
                   lanfrps 转发
                       ↓ 家庭存储上的 frpc
家庭存储的相册     http://127.0.0.1:8080
```

`8080` 是相册本身的端口，`23816` 是示例中分配给访问端的端口。`127.20.0.2` 指向访问设备本机，不是家庭存储的局域网 IP。把这个地址发给没装客户端的电脑，对方打不开。

### 3. 只允许外出笔记本看相册

把外出笔记本作为**被控端**接入。在「互访权限 → 新增规则」中，来源选「外出笔记本」，目标选「家庭存储 的 相册」，点「确认放行」。如果它暂时离线，下次接入时会收到规则。

<p align="center"><img src="doc/screenshots/grant.png" width="470" alt="单向授权：外出笔记本只能访问家庭存储的相册服务"></p>

授权只对这个方向、这一项服务生效。要收回访问权，在规则旁点「撤销」。要临时让所有人都不能连接相册，用「更多 → 暂停服务」，恢复后仍用原地址和端口。

## 安卓扫码

1. 在面板为手机单独创建设备。已安装本项目 APK 的手机，直接点设备名 →「导出客户端 → 显示配置二维码」。
2. 手机打开 **FRP · WADB 1.4.4**，点「扫码导入」，对准这**一张**二维码。核对设备标识和接入地址后点「保存」，再点「启动隧道」。不方便扫码时可选「从 ZIP 文件导入」。
3. 需要无线调试时，先在系统里完成 ADB 配对。面板为手机添加 `TCP` 服务，例如 `wadb`，端口填当前的**连接端口**，不是配对端口。在管理端复制「ADB 命令」执行。
4. 手机按面板指定的设备端口转发。系统无线调试连接端口变化后，请在面板修改设备端口，管理端从面板复制当前「ADB 命令」重连。使用[手机投屏控制](README-LAN.md#手机投屏控制apk-144)时，目标机须启用固定 TCP ADB 并确认调试授权。

扫码在手机本地完成，不要求手机能打开管理面板。启动隧道时仍需能连到服务端。详见[无线调试、后台权限和配置保存](README-LAN.md#安卓无线调试)。

> **二维码和配置包都含设备私钥。** 二维码显示两分钟后自动隐藏，已经拍下的照片仍然有效。泄露后请在设备详情里「重置身份」，再给这台设备重新导入。

## 看连接和排查问题

「历史」顶部是正在使用的连接，下面是已结束的连接。按设备或时间筛选，可以查出谁连过哪个服务、持续多久、传了多少数据。切到「设备在线」查掉线时段，切到「操作」查配置变更。

![历史页：正在连接的两条隧道，以及今天已经结束的连接和双向流量](doc/screenshots/history.png)

- **设备在线，网页打不开**：先在提供服务的设备上检查 `127.0.0.1:端口`，再点面板里的「检测」。[按状态排查](README-LAN.md#按状态排查)
- **要连远程桌面**：添加 TCP 或 TCP + UDP 服务。点「远程桌面」下载 `.rdp`，默认勾选打印机和剪贴板，不含密码。只在信任的远端启用这些重定向。
- **手机上看面板**：窄屏自动切换为卡片。桌面端可在「列表」和「卡片」之间切换。

<details>
<summary>查看桌面卡片和手机浏览器效果</summary>

<p align="center">
  <img src="doc/screenshots/cards.png" width="61%" alt="桌面卡片视图，按分组展示服务">
  <img src="doc/screenshots/mobile.png" width="34%" alt="手机浏览器中的连接页，展示相册和 SSH 入口">
</p>

</details>

## 项目说明

`frp-perm` 基于 [fatedier/frp v0.73.0](https://github.com/fatedier/frp/tree/v0.73.0) 独立修改，沿用 [Apache 2.0 许可证](LICENSE)，不是上游官方发行版。当前核心版本 `0.73.0-perm.5`。请搭配本项目的 `lanfrps` 和 `frpc` 使用，原版客户端不支持面板下发的隧道配置。

[Compose 示例](docker/compose.yaml) · [使用与运维手册](README-LAN.md) · [Android 源码](android/) · [上游原始说明](README-upstream.md)
