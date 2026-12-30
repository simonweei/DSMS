# 公共数字标牌系统

状态：已实现独立设备配对、凭据吊销、按屏发布、管理员停播与恢复、关键操作日志，以及安卓和浏览器终端，见[本地开发](../development.md)。总体设计见[框架图](../overview.md)，上线门槛见[技术架构与验收方案](../architecture.md)。

## 目标与范围
面向公共场所的运营、复核及运维人员。先完成一台受管安卓设备配对、图片和 MP4 上传、审批发布、首帧回报及离线重启，再验证两屏不同排期、断网跨日、停播和恢复补传。暂缓分屏、网页、广告结算和系统级远控。

终端扩展按[终端支持计划](../terminal-support.md)推进。首批适配 Android TV／安卓盒子、Windows 小主机和 Raspberry Pi，逐机型验证开机自启、断网播放和断电恢复。

## 技术与架构
管理端和浏览器播放器使用 Vue 3、TypeScript 和 Vite。服务端使用 Go 1.25 的 net/http、database/sql 和 modernc.org/sqlite，SQLite 启用 WAL。图片和视频封面缓存在本地，提取 MP4 封面需要 FFmpeg。标准安卓播放器使用 Kotlin 和 Media3。兼容版为独立的 Java APK，使用系统 MediaPlayer 和相同设备协议，最低 Android 4.4。Debian、Compose、Caddy 为规划中的部署方案。

当前播放器轮询逐屏版本化清单，取得节目后校验素材。管理端按账号角色授权，播放器使用独立配对凭据。停播锁优先于普通发布，终端持久化停播指令并回报，恢复时发布更高版本。

## 真实命令
| 用途 | 命令 | 当前状态 |
| --- | --- | --- |
| 安装依赖 | 在 server 运行 go mod download | 已配置 |
| 本地启动 | 在 server 运行 go run . | 需设置管理员用户名和至少 6 个字符的密码 |
| 测试 | 在 server 运行 go test ./... | 设备隔离、草稿发布、持久化和素材下载 |
| 静态检查 | 在 server 运行 go vet ./... | 服务端 |
| 构建 | 在 server 运行 go build ./... | 服务端 |
| 构建管理端 | 在 dashboard 运行 npm run build | Vue 管理端和浏览器播放器 |
| 启动前端开发服务 | 在 dashboard 运行 npm run dev 或 npm run dev:player | 管理端 /admin/ 代理到本机 8080，终端 /player/ 代理到本机 8090 |
| 构建安卓调试包 | 在 players/android 运行 gradle :app:assembleDebug | JDK 21、Gradle 9.7.1、Android SDK 37 |
| 构建安卓兼容版和配对验收 APK | 在 players/android-legacy 运行 gradle :app:assembleDebug :app:lintDebug :app:assembleDebugAndroidTest | 应用 ID local.signage.legacy，JDK 21、Gradle 9.7.1、Android SDK 37 |
| 同步生成终端版本 | 推送 main 触发 GitHub Actions | 两种 Android APK、浏览器播放器、启动脚本和版本清单，见[终端版本发布](../development.md#终端版本发布) |

管理端新增页面遵循[界面规范](../dashboard-ui.md)，复用共用主题变量和组件样式。

## 决策与待办
采用[完全自研架构](../engineering.md)，不依赖 ScreenTinker 或商业标牌平台。按单运营单位、多站点规划，先验证两屏，再做 100 屏容量测试。机型、离线授权期限和灾备指标待现场确认。

| 设计能力 | 当前进度 |
| --- | --- |
| 普通发布治理 | 已保存草稿可以直接按屏发布，日志保留投放账号、素材和目标终端。普通发布审批、审批快照、灰度分批、幂等批次及历史回滚待实现。 |
| 排期与插播 | 已实现单屏未来 24 小时预览、一次性跨午夜排期、重叠拒发、时段素材预缓存及到期保底。站点时区配置、设备分组、重复排期、独立插播通道和自动续发待实现。 |
| 多站点与通知 | 已有管理员、素材编辑和节目发布三个角色。站点和区域、站点授权以及 WSS 通知待实现。 |
| 媒体和终端可靠性 | 已有素材摘要校验、缓存、状态及播出记录补传。隔离探测与转码、可信时钟、首帧失败回退、断点续传、缓存回收和设备运维待完善。 |
| 运维与容量 | 生产部署、告警与报表、事件保留和汇总、异机备份恢复演练及 100 屏压测待完成。 |
