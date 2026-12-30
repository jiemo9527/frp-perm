# frp-perm 变更记录

## 0.73.0-perm.1

- 合入 [frp v0.73.0](https://github.com/fatedier/frp/releases/tag/v0.73.0)（`cf5e44eaebc896deb346bee2f5f5413f929ac9fb`），同步基准为 v0.66.0。保留独立仓库历史和本项目的镜像发布流程。
- 在新的连接生命周期中绑定设备证书、Token、用户及复用会话；受管隧道使用 V1，继续支持即时授权、撤销断流和热更新。适配上游的服务名称前缀处理。
- 更新 Android APK 为 1.2.0；桌面和移动构建排除上游 Web 仪表盘，保留内置管理页面。Windows 支持并发替换自定义 404 页面文件。
- 上游变更详见 [v0.66.0 至 v0.73.0](https://github.com/fatedier/frp/compare/v0.66.0...v0.73.0)。
