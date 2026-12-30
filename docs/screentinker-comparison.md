# ScreenTinker 与公共数字标牌自研方案对比

项目采用[完全自研方案](engineering.md)。当前功能以[本地开发与部署](development.md)和仓库代码为准。ScreenTinker 的能力来自公开指南和上游仓库，现场镜像与 APK 的能力以实测为准。

终端支持清单、适配阶段和首批机型的验收要求见[终端支持计划](terminal-support.md)。

试点先记录镜像摘要、客户端版本、机型和固件。[自研设计目标与验收标准](architecture.md)覆盖后续阶段。

| 比较项 | ScreenTinker 上游 | 本项目当前能力 |
|---|---|---|
| 技术与终端 | Node.js、Express、SQLite、Socket.IO，覆盖多个终端平台 | Go 标准库 HTTP、SQLite、HTTP 轮询，支持 Android 和浏览器 |
| 节目制作 | 播放列表、分区布局、组件、视频墙和直播 | 全屏图片和 MP4，可调整顺序、图片时长和循环，支持按屏旋转 |
| 排期 | 支持日历、时区、重复规则、设备组和逐屏排期预览。设备排期覆盖组排期 | 支持单屏未来 24 小时预览、一次性跨午夜排期和重叠拒发。站点、分组和重复排期待实现 |
| 离线 | Android 和 Web 支持缓存。服务端可向支持的终端提供预计算时间线 | Android 和浏览器支持预缓存不同时间段的节目，离线按清单换片和到期保底。浏览器持久缓存依赖 localhost 或受信任的 HTTPS |
| 审批与恢复 | 工作区可启用审批，并查看或恢复内容历史版本 | 已有角色、草稿、逐屏发布历史和操作日志。普通发布审批与历史回滚待实现 |
| 插播与停播 | 支持触发器临时切换播放列表 | 支持管理员按屏停播、查看终端确认并恢复。限时插播和组控待实现 |
| 播出证据 | 按设备和内容统计、时段分析及 CSV 导出 | 有终端首帧回报、按素材显示的静态预览和播出事件补传。跨屏报表和异常告警待实现 |

依据包括[官方功能清单](https://github.com/screentinker/screentinker#readme)、[架构说明](https://github.com/screentinker/screentinker/blob/main/ARCHITECTURE.md)、[离线计划生成器](https://github.com/screentinker/screentinker/blob/main/server/lib/offline-schedule-plan.js)和[设备下发逻辑](https://github.com/screentinker/screentinker/blob/main/server/ws/deviceSocket.js)。计划跨度不代表素材已缓存，也不代表允许离线展示的期限。表中待验证项不能直接判定为上游缺失。

## 建议优先级

1. **逐屏排期预览已实现首版。** 发布前显示未来 24 小时的节目、空档和冲突，支持一次性和跨午夜时段。站点时区和分组排期留待后续迭代。 [使用说明](development.md#逐屏排期) · [ScreenTinker 排期指南](https://screentinker.com/guides/digital-signage-scheduling.html)
2. **扩大试点前补齐审批与发布回执。** 审批绑定素材版本、目标屏和播出时段。发布后逐屏显示等待终端、准备、首帧确认和失败，支持先发代表屏。历史回滚生成更高版本，并遵守当前停播锁。 [ScreenTinker 审批与历史指南](https://screentinker.com/guides/digital-signage-approvals-history.html)
3. **复用现有回报做运营巡检。** 首批覆盖离线、首帧迟迟未确认、节目即将到期和停播长时间未确认。按屏、节目和日期导出播放记录。面板关机、输入源异常等需要硬件遥测或现场确认。 [ScreenTinker 告警指南](https://screentinker.com/guides/digital-signage-alerts.html) · [播出报表指南](https://screentinker.com/guides/digital-signage-proof-of-play-reports.html)
4. **按实际使用频率补运营工具。** 跨部门投稿频繁时做投稿与审核入口，临时公告频繁时做有明确结束时间的插播。上新和到期维护可先加素材引用范围与到期提示。 [ScreenTinker 投稿指南](https://screentinker.com/guides/digital-signage-content-requests.html) · [触发器指南](https://screentinker.com/guides/digital-signage-triggers.html) · [内容维护指南](https://screentinker.com/guides/digital-signage-content-freshness.html)

## 两屏选型试验

使用隔离环境和测试素材。A 屏运行普通跨日节目，B 屏运行带截止时间的公告。每项留存预期时间线、设备日志、现场录像及后台导出结果。

1. 确认两屏实际收到未来窗口及素材，再停服 24 小时，跨午夜换片并断电重启。A 屏按计划播放，B 屏到期立即停止，重启不复播。另测缺少离线计划时的行为。
2. 下载新版途中断电、模拟满盘和坏文件。原有效节目继续播放或进入保底，恢复后无半成品激活。
3. 编辑员尝试自审，审批后改变目标组成员。未经复核的新增屏不得收到节目。核对操作审计。
4. 在线停播后重启并恢复历史版本，验证停播锁。断网屏须能识别为未确认，不能将命令已发视作撤播成功。
5. 断网播放后重连，模拟重复补传，核对录像、首帧记录与 CSV。单独记录漏计、重复和无法证明实际播放的情形。
