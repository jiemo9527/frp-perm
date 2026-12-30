# FRP LAN

基于 [fatedier/frp v0.66.0](https://github.com/fatedier/frp/tree/v0.66.0) 的独立修改版。保留上游 [Apache 2.0 许可证](LICENSE) 和[原始说明](README-upstream.md)。不是上游官方发行版。

使用 `lanfrps` 和本仓库构建的 `frpc`，由服务端集中控制私有隧道。管理端能访问所有被控端服务；被控端之间默认隔离，可按服务单向授权。支持 Windows、Linux、macOS 及 Android WADB 客户端。

**[部署、客户端打包、权限模型及测试说明](README-LAN.md)**

### 本地试用

安装 Go 1.24 或更新版本，在项目根目录运行：

```sh
go run ./cmd/lanfrps
```

打开 `http://127.0.0.1:7601`，选择本机生成的 `lan-data/admin.key`。首次运行生成独立 CA。完整客户端下载需要按部署文档另外构建 `frpc-all.zip`。本仓库只提供源码，不提供任何实例的配置、证书或签名材料。

**安全边界**：服务端受信，能为已接入设备配置本地转发。只连接你信任的服务器。不要开放管理端口到公网。每台设备单独创建身份，勿共享导出包。服务端数据目录含 CA 私钥和所有设备凭据，须严格限制访问。请勿将数据目录、客户端配置或导出文件上传到代码仓库。

### 相对上游的修改

新增 `cmd/lanfrps`、`cmd/lanhealth`、`server/lan`、`android`、`lancheck`，修改 `client`、`server` 和 `pkg/msg` 的接入控制与动态配置。上游 `frps` 不提供这里的访问控制；原版 `frpc` 不支持动态下发。上游原版构建示例及配置仅供参考。
