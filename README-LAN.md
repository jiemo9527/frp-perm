# FRP LAN · 设备与访问

基于官方 fatedier/frp v0.73.0，在服务端加访问控制。使用专用程序 `lanfrps`，原生 `frps` 并不会开启这些限制。客户端必须用本仓库构建的 `frpc`：登录后由服务端下发隧道列表（`pkg/msg/managed.go`、`client/managed.go`、`server/lan/deliver.go`），官方 frpc 和旧导出包会被拒绝登录。面板内置，不加载外部资源。旧实例、旧端口不归此面板控制。

## 运行状态与身份管理

- 新版客户端在登录时声明回执能力，配置版本绑定本次连接。面板显示同步进度、监听失败及服务注册错误。缺失或失败的回执会触发重发；只接收当前会话与版本的回执。老客户端显示不支持回执，不假定成功。
- 在线不等于服务可用。客户端定期检查被控端本机回环 TCP 端口；连通不代表业务登录成功。UDP 只能确认隧道已注册。管理端监听失败和被控端服务异常分开显示。
- 设备详情列出 IP、版本、操作系统、架构、心跳、断线和重复登录记录。单设备只接受一个控制会话；重复登录不挤掉原连接。「断开连接」允许重连；阻止重连用「停用」。泄露时使用「重置身份」，设备与规则保留，旧证书、Token 和导出包失效，必须重新导入。
- 速率按约 2 秒取样，流量按设备统计经过隧道的双向字节，不等于网卡或运营商计费。今日采用 UTC+8，累计和今日数据定期写入 `traffic.json`，异常退出可能损失最近约 30 秒增量。连接列表和最近登录事件只保存在当前服务进程。

## 多平台导出

设备页点「导出」可单选「仅配置」（四文件 ZIP），也可勾选 Windows、Android、macOS、Linux（可多选或全选），确认后下载 `<备注或设备ID>_YYYYMMDD_HHMMSS.zip`（UTC+8）。每个包只属于一个设备，不要混用身份。Windows 只提供 x64：复制整个 `Windows/` 即可，内含 frpc.exe、启动.cmd、停止.cmd 和该设备配置与证书。根目录的 frpc.toml、client.crt、client.key、ca.crt 供其他平台使用。macOS 用 macOS/启动.command，Linux 用 sh Linux/start.sh，iOS 暂不支持。

HTTPS 管理页还可生成一次性二维码，在相同管理网段用浏览器扫码，确认管理证书可信后点击下载，随后在客户端导入 ZIP。二维码不直接包含私钥，但持有者可领取该身份，切勿转发。有效 120 秒，仅可领取一次，再次生成会作废旧码，服务端重启也会失效。

### Android 10+ ARM64（WADB 被控端）

1. 手机打开无线调试。面板新建被控设备，添加 TCP 服务，端口填无线调试的连接端口（不是配对端口）。WADB 不需要 UDP。
2. 安装 `Android/FRP-WADB.apk`，直接导入该设备的整个 ZIP 并启动。APP 只读取 ZIP 开头的 frpc.toml、ca.crt、client.crt、client.key，服务由服务端下发。端口变化只改面板。
3. 管理端执行 `adb connect 127.0.0.1:<访问端口>`。APK 不开启系统调试、不代替配对，也不隔离 adbd 的其他网络接口；用完停止隧道并关闭无线调试。

### 构建导出包

准备 Windows x64 的 `bin/frpc.exe`。在仓库根目录交叉编译 `CGO_ENABLED=0 GOOS=android GOARCH=arm64 go build -tags=noweb -trimpath -buildvcs=false -ldflags="-s -w" -o bin/clients/android-arm64 ./cmd/frpc`。进入 android/，使用 JDK 17、Android SDK 35、Gradle 8.7，执行 `gradle testReleaseUnitTest lintRelease assembleRelease`。用同一仓库外签名密钥和 Android SDK apksigner 签署 `app/build/outputs/apk/release/app-release-unsigned.apk` 到 `../bin/FRP-WADB.apk`，执行 `apksigner verify --verbose ../bin/FRP-WADB.apk` 并检查原生库与目标一致。不要提交签名材料。回到仓库根目录运行 `python lancheck/pack_clients.py --build` 编译 macOS/Linux 并打包。`bin/frpc-all.zip` 不含设备凭据，放在 lanfrps 同目录，镜像内为 `/frpc-all.zip`。/api/bundle 运行时把四个配置文件放在 ZIP 最前面并附 Windows 副本；/api/profile 只有四个文件。验证 `lancheck/windows_zip.py` 独立启停、`lancheck/ui.py` 单按钮和 APK Java 导入器读取真实试验 ZIP。

## 本机使用

在项目目录运行 `bin\lanfrps.exe`，浏览器打开 http://127.0.0.1:7601 ，输入或粘贴数据目录 `lan-data` 下 `admin.key` 中的密钥字符串。默认只有本机可访问管理页及接入端口 6001，不能把该默认配置包直接用于异地接入。退出面板不结束服务；控制台 Ctrl+C 停止本实例。不要并发启动两个使用同一数据目录的进程。

1. 添加设备，ID 自动生成。管理端（勾选局域网管理端）只发起访问且只能从管理网段接入，其余为被控端。
2. 给被控端添加服务。每台设备导出一次并启动客户端。

权限规则只有三条：管理端可访问所有启用的被控端的全部服务；被控端之间默认隔离，在「访问规则」单向放行；停用的设备不能访问也不能被访问，规则保留。判断都在服务端数据面 `State.Allowed` 执行，客户端拿到的列表只决定监听哪些端口。服务、端口、协议、规则的修改立即下发，未变化的隧道和现有连接不受影响；被修改服务的连接会断开，规则跟随服务改名。只有接入地址、「编辑配置」的五项和证书写在导出包里，改动后需重新导出。

## 面板栏目与端口

「设备」管理身份和导出；「服务」从被控设备中选择发布者；「访问规则」可按来源、目标、协议、服务名或端口搜索，再新增或撤销单向放行。「系统设置」仅修改后续导出的被控端 serverAddr / serverPort，管理端默认使用启动入口；设备独立配置优先于全局设置。填入默认值后保存可撤销覆盖。页面不修改监听、NAT 或管理网段。

FRP 接入端口可以共用。两台被控设备都可发布其各自的 127.0.0.1:6000（须真的有服务监听），访问端使用 127.0.0.1:16001 和 127.0.0.1:16002 分别连接。本实例为同一传输协议全局预留访问端口；TCP 与 UDP 单独使用时可同号，组合服务同时占用两者。新增服务时留空访问端本地端口，服务端在保存时从 20000–29999 随机分配并持久化，跳过已登记的访问端口和服务端口。编辑时保留原值，点「重新随机」后保存才换端口。改端口后立即下发。访问端还应检查本机是否已有其他程序占用端口。

## 编辑现有设备及客户端配置

- 「设备 → 编辑设备」可改备注及角色，设备 ID 和证书保持不变。切换角色会断开设备、清理授权并清除独立配置；须先移除该设备已发布的服务。
- 「设备 → 编辑配置」提供 `frpc.toml` 的可写部分（serverAddr、serverPort、loginFailExit、log.level 和 transport.dialServerTimeout）。管理的身份、TLS、代理、访问者区只读预览，不返回真实密钥。按设备持久化校验后的参数值，不保存原始文本和注释；「恢复默认」后保存即可重新跟随默认设置。配置被其他页面更改时请重新打开编辑器。保存后重新导出，替换客户端配置并重启对应 frpc，不自动推送。
- 「服务 → 编辑服务」的任何修改立即下发。改名、改协议或改被控端口会轮换隧道密钥并断开该服务的现有连接，访问规则保留。

## 生产前必须核验

- 示例参数：`lanfrps -bind <本机LAN IPv4> -port 6001 -admin <本机LAN IPv4>:7601 -lan 10.85.40.0/24 -endpoint <接入域名> -data <私有目录>`。使用独立目录、专门的低权限用户和防火墙。不要覆盖原服务。先排查端口占用。非回环管理监听强制 HTTPS，通过可信通道核对 ca.crt 或服务证书，不要忽略证书警告。客户端固定校验 CA 和 hub.frp.internal。管理端应走真实 LAN 地址，必要时给域名做内网解析，不能通过公网回流。
- `7601` 仅允许可信 LAN 接口、可信网段；禁用公网映射、IPv6 转发和反代，不接受会把公网来访伪装为 LAN 的 SNAT。仅接入端口可以按需开放。来源判断使用实际对端地址，不读取转发头。仅靠来源地址无法识别被 NAT 或中继隐藏的来源。
- 本实例仅开放私密隧道。TCP、HTTP(S)、SSH、RDP 等走 STCP，UDP、QUIC 等走 SUDP。添加服务不按业务分类。协议类型可选 TCP、UDP、TCP + UDP、HTTP、HTTPS、WebSocket、WebSocket TLS。选择「TCP + UDP」可用同一个服务端口与访问端口生成 STCP 和 SUDP 两条私密隧道，分别用独立密钥，一条规则统一授权和撤销。若要分开授权，仍可分别添加两项单协议服务。已有服务不会自动合并，同端口冲突会拒绝整个新增操作。HTTP(S) 透明转发，不改写 Host、域名、SNI 或证书。不会在 frps 上开放公网业务端口，不支持原生域名路由、TCPMUX 和 XTCP 打洞。旧映射仍有自己的暴露面。迁移前留原通道和回滚方案，实测新通道可用后再单独决定如何处理原端口。不得把在线等同于服务可达。
- 每台设备独立证书、token，服务单独密钥；本实例在 mTLS 后绑定用户与控制连接，检查代理类型、名称和密钥，每次访问按来源设备和目标服务重新判定。禁止导出管理端自身的服务。配置包泄露应立即重置该设备身份。设备证书有效期 1 年，支持回执的在线客户端在到期前 30 天自动续期，成功保存并回执后切换证书；长期离线至过期的设备请重置并重新导入。CA 有效期 5 年，CA 轮换仍需单独安排。服务端每次启动重签服务证书。
- `policy.json` 含 CA 私钥、设备密钥与规则，`admin.key` 为管理员凭据；保护整个数据目录、备份和配置包，不外传或提交。建议专用目录权限 0700 或等效 ACL。服务端是可信中继。服务名和端口描述的是配置意图，无法约束不受信任的发布端将服务实际转发到哪儿，也不能阻止已获授权的设备再转发。其他网络、直连、旧 FRPS 和设备自身监听口均不受本实例保护。保留 RDP 登录、ADB 配对和主机防火墙。

## 复测

```sh
go test ./server/... ./client/...
go vet ./server/... ./cmd/lanfrps
go build -o bin/lanfrps.exe ./cmd/lanfrps
go build -tags=noweb -o bin/frpc.exe ./cmd/frpc
python lancheck/e2e.py <lanfrps绝对路径> <frpc绝对路径>
python lancheck/runtime.py <lanfrps绝对路径> <frpc绝对路径>
# 需要 Playwright、Edge 和已存在的截图输出目录
python lancheck/ui.py <lanfrps绝对路径> <截图输出目录>
```

测试使用临时数据、随机回环端口和 TCP 回显，不接入真实手机或生产主机。Linux amd64 版只做交叉编译，部署前需在目标架构实测，并复核上游版本的安全更新。