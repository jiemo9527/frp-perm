# frp-perm

基于 [fatedier/frp v0.73.0](https://github.com/fatedier/frp/tree/v0.73.0) 的独立修改版。保留上游 [Apache 2.0 许可证](LICENSE) 和[上游说明](https://github.com/fatedier/frp/blob/v0.73.0/README.md)。不是上游官方发行版。

使用 `lanfrps` 和本仓库构建的 `frpc`，由服务端集中控制私有隧道。管理端能访问所有被控端服务；被控端之间默认隔离，可按服务单向授权。支持 Windows、Linux、macOS 及 Android WADB 客户端。

**[部署、客户端打包、权限模型及测试说明](README-LAN.md)**

### Docker · GitHub Packages

镜像 `ghcr.io/jiemo9527/frp-perm:latest`（Linux amd64），也可指定 `sha-<完整提交号>`。镜像内含管理面板、服务端、健康检查以及可按平台选择的客户端，不包含设备身份、实例证书或管理员密钥。

在 Linux 主机上使用 [Compose 示例](docker/compose.yaml)，把下面的示例地址换成主机自己的局域网 IPv4 和对应网段：

```sh
cd docker
export LAN_IP=10.85.40.10 LAN_CIDR=10.85.40.0/24
sudo install -d -m 0700 -o 65532 -g 65532 ./data
docker compose pull
docker compose up -d
docker compose ps
```

管理地址为 `https://<LAN_IP>:7500`，FRP 连接端口为 `6000/tcp`。使用可信渠道获取 `data/ca.crt` 验证面板证书，再使用 `data/admin.key` 登录。使用主机网络，不会代为设置防火墙。**不要把 7500 或数据目录暴露到公网。** 管理端使用局域网地址；异地设备请先在面板中设置被控端接入域名和端口。

自行构建：仓库根目录执行 `python3 docker/build.py amd64`，然后 `docker build -t frp-perm:local bin/image-amd64`。安装 Go、Python 3 和 Docker 后运行。仅用生成的专用构建目录，不要用数据目录构建。Windows、macOS、Linux 客户端从源码构建；Android 内置经 SHA-256 校验的签名 APK 1.2.0，源码位于 `android/`，重新签名后需要同步更新 `docker/build.py` 中的校验值。绝不把签名私钥放入仓库或镜像。

### 本地试用

当前源码版本 `0.73.0-perm.1`。`lanfrps` 使用 V1 通信协议与独立设备凭据，不启用 V2。`-tags=noweb` 只排除上游仪表盘，不影响本项目的内置管理面板。

安装 Go 1.26 或更新版本，在项目根目录运行：

```sh
go run ./cmd/lanfrps
```

打开 `http://127.0.0.1:7601`，选择本机生成的 `lan-data/admin.key`。首次运行生成独立 CA。完整客户端下载需要按部署文档另外构建 `frpc-all.zip`。仓库不提供任何实例的配置、证书或签名私钥。

**安全边界**：服务端受信，能为已接入设备配置本地转发。只连接你信任的服务器。不要开放管理端口到公网。每台设备单独创建身份，勿共享导出包。服务端数据目录含 CA 私钥和所有设备凭据，须严格限制访问。请勿将数据目录、客户端配置或导出文件上传到代码仓库。

### 相对上游的修改

新增 `cmd/lanfrps`、`cmd/lanhealth`、`server/lan`、`android`、`lancheck`，修改 `client`、`server` 和 `pkg/msg` 的接入控制与动态配置。上游 `frps` 不提供这里的访问控制；原版 `frpc` 不支持动态下发。上游原版构建示例及配置仅供参考。