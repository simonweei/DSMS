# 公共数字标牌系统

状态：已形成[技术架构与验收方案](../architecture.md)，已实现独立设备配对、凭据吊销、按屏发布，以及安卓和浏览器终端，见[本地开发](../development.md)。总体设计见[框架图](../overview.md)。

## 目标与范围
面向公共场所的运营、复核及运维人员。先完成一台受管安卓设备配对、图片和 MP4 上传、审批发布、首帧回报及离线重启，再验证两屏不同排期、断网跨日、停播和恢复补传。暂缓分屏、网页、广告结算和系统级远控。

## 技术与架构
管理端和浏览器播放器使用 Vue 3、TypeScript 和 Vite。服务端使用 Go 1.25 的 net/http、database/sql 和 modernc.org/sqlite，SQLite 启用 WAL。图片和视频封面缓存在本地，提取 MP4 封面需要 FFmpeg。安卓播放器使用 Kotlin 和 Media3。Debian、Compose、Caddy 为规划中的部署方案。

当前播放器轮询逐屏版本化清单，取得节目后校验素材。管理端按账号角色授权，播放器使用独立配对凭据。WSS 变更提示与站点授权仍属规划。

## 真实命令
| 用途 | 命令 | 当前状态 |
| --- | --- | --- |
| 安装依赖 | 在 server 运行 go mod download | 已配置 |
| 本地启动 | 在 server 运行 go run . | 需设置管理员用户名和至少 6 个字符的密码 |
| 测试 | 在 server 运行 go test ./... | 设备隔离、草稿发布、持久化和素材下载 |
| 静态检查 | 在 server 运行 go vet ./... | 服务端 |
| 构建 | 在 server 运行 go build ./... | 服务端 |
| 构建管理端 | 在 dashboard 运行 npm run build | Vue 管理端和浏览器播放器 |
| 启动前端开发服务 | 在 dashboard 运行 npm run dev | /admin/ 入口，/api 代理到本机 8080 |
| 构建安卓调试包 | 在 players/android 运行 gradle :app:assembleDebug | JDK 21、Gradle 9.7.1、Android SDK 37 |

管理端新增页面遵循[界面规范](../dashboard-ui.md)，复用共用主题变量和组件样式。

## 决策与待办
采用[完全自研架构](../engineering.md)，不依赖 ScreenTinker 或商业标牌平台。按单运营单位、多站点规划，先验证两屏，再做 100 屏容量测试。机型、离线授权期限和灾备指标待现场确认。
