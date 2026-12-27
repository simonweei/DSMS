# 本地开发与部署

## 启动与检查

需要 Go 1.25、Node.js 和 npm。服务端用 SQLite WAL，素材数据位于 SIGNAGE_DATA 指定目录。图片最多 32 MiB，MP4 最多 1 GiB。视频使用内容摘要命名的磁盘文件。备份或迁移时应同时保存 SQLite 一致性快照和 media 目录。

~~~powershell
Set-Location server
go test ./...
go vet ./...
$env:SIGNAGE_ADMIN_USERNAME = 'admin'
$env:SIGNAGE_ADMIN_PASSWORD = 'local-example-change-me'
go run .
~~~

另开 PowerShell，在 dashboard 执行 npm ci 和 npm run dev。生产构建使用 npm run build，并将 SIGNAGE_DASHBOARD 指向 dist。服务监听本地回环地址，默认端口 8080，可用 SIGNAGE_PORT 指定。在 Android 工程使用 JDK 21、Gradle 9.7.1 和 Android SDK API 37 执行 gradle :app:assembleDebug。Windows 如遇中文路径限制，将 players/android 复制至英文路径再编译。

## 现有 WSL 服务

Windows 本机管理地址是 http://127.0.0.1:8080/admin/。局域网浏览器终端访问 http://192.168.0.102:8081/admin/?view=player。Android 0.7 在设置填写 http://192.168.0.102:8081 和一次性配对码。调试 APK 支持 HTTP，正式 Android 构建要求 HTTPS。

~~~powershell
wsl.exe -d Ubuntu -- systemctl --user status signage-wsl.service
wsl.exe -d Ubuntu -- journalctl --user -u signage-wsl.service -n 30
curl.exe -fsS http://127.0.0.1:8080/health
~~~

数据目录为 ~/.local/share/signage-wsl/data/。首次启动从同级 service.env 初始化管理员，密码至少 6 个字符。用户和密码摘要保存到 SQLite。下面可复制初始密码。通过后台重置后以新密码为准。

~~~powershell
wsl.exe -d Ubuntu -- bash -c 'sed -n "s/^SIGNAGE_ADMIN_PASSWORD=//p" ~/.local/share/signage-wsl/service.env' | Set-Clipboard
~~~

## 当前工作流程

1. 管理员使用用户名和密码登录。用户与权限页由管理员新增和停用用户、重置密码。
2. 在终端管理新建终端，生成有效期 10 分钟的一次性配对码。每台 Android 或浏览器终端单独配对。终端详情可查看实际播放、缓存、播出历史及吊销凭据。
   管理员可在终端详情设置画面顺时针旋转 0°、90°、180° 或 270°。播放器下次轮询时生效，离线启动沿用上次收到的角度。屏幕已通过操作系统调整到正确方向时，保持 0°。发布选屏会按上次回报的屏幕尺寸和已保存的角度显示有效方向及分辨率，尚无尺寸回报时显示「尺寸待上报」。
   节目清单在 HTTP 200、204 和 304 响应中都通过 `X-Display-Rotation` 下发角度。播放器回报应用该设置之前的屏幕尺寸，服务端在 90° 和 270° 时交换宽高。
3. 在素材管理的素材库顶部上传图片或 MP4，列表显示上传时的文件名。在发布管理的节目详情添加素材，可设置顺序、图片时长和整组循环。移除素材只会将它从素材库和候选列表隐藏，已有节目及发布仍可使用。同一文件重新上传后会恢复显示，并使用本次上传的文件名。旧素材缺少原始文件名时，列表会用历史名称和摘要标识。
4. 在发布管理打开节目详情，在节目素材列表批量添加已上传素材并保存草稿。在发布终端列表勾选并添加已配对终端，再批量发布。每台终端只能分配给一个节目，移除后可加入其他节目。移除分配后，已下发内容仍按原有效期播放。发布读取已保存的草稿版本，为每台终端生成独立的历史版本。
5. Android 在全部素材校验完成后激活节目，未过期的节目可离线播放。浏览器持久缓存及断网重开需要 localhost 或受信任的 HTTPS。局域网 HTTP 下浏览器支持在线配对和播放。播出记录在客户端暂存并按事件 ID 补传。

## 当前协议与历史数据

管理入口统一使用登录会话。设备入口只接受独立配对凭据，终端只取得自己目标版本的 v2 节目清单。发布只通过已保存草稿完成，必须明确选择设备。已有独立配对设备可继续接收节目。曾使用共享凭据的试点终端须重新配对，并从素材库编排节目后发布。

原 SQLite 中的素材、历史发布和播出记录保留。没有设备归属的历史版本不作为终端播放目标，也不出现在已配对设备的播出历史中。

旧发布记录未保存节目编号。升级后已有终端继续使用已下发清单，运营人员可在发布管理中为这些终端补设节目归属。

终端详情根据播放器首帧回报显示素材图片或视频静态缩略图。浏览器播放器在画面切换时立即尝试回报，Android 播放器随心跳回报，管理页每 2 秒查询一次。正在准备、播放失败或回报过期时，保留上次确认的画面并注明。服务端首次请求视频缩略图时用 FFmpeg 提取一帧并按素材摘要缓存到 media/.covers。FFmpeg 可通过 PATH 或 SIGNAGE_FFMPEG 指定，缩略图生成失败时管理页显示不可用提示。

## 最新协议切换验收

已在 Windows 与 WSL 运行 Go 测试，覆盖配对、授权隔离、草稿再次发布及 1 GiB 素材。隔离 WSL 实例通过浏览器发布、播放和离线重开。安卓 0.7 调试包已构建和验签，真机重新配对待现场确认。正式服务拒绝旧凭据与旧发布接口，运行配置已移除无需使用的共享凭据。升级前 SQLite 快照位于 WSL 的 ~/.local/share/signage-wsl/backups/pre-current-only.sqlite。对照确认 5 项素材、8 条历史发布及 11 条播出记录均保留。

## 用户权限验收

管理员管理用户和终端，也可编辑与发布。素材编辑可查看、上传素材和维护节目草稿。节目发布可查看素材、草稿和终端，并发布已保存草稿。停用和密码重置使该账号旧会话失效。必须保留至少一个启用的管理员。

Windows 和 WSL 接口测试及隔离浏览器三角色流程已通过。正式服务已验证管理员登录和用户列表。保留 5 项素材、9 条发布和 13 条播出记录。已有草稿在备份与核对之间从版本 1 更新到版本 3，保留当前版本。
