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

另开 PowerShell，在 dashboard 执行 npm ci。管理端使用 npm run dev，浏览器播放器可使用 npm run dev:player。生产构建执行 npm run build，将 SIGNAGE_DASHBOARD 和 SIGNAGE_PLAYER 分别指向 dist/admin 和 dist/player。两个 HTTP 监听均绑定回环地址，管理端默认 8080（SIGNAGE_PORT），终端默认 8090（SIGNAGE_PLAYER_PORT）。对局域网提供服务时只转发终端监听。在 Android 工程使用 JDK 21、Gradle 9.7.1 和 Android SDK API 37 执行 gradle :app:assembleDebug。Windows 如遇中文路径限制，将 players/android 复制至英文路径再编译。

## 终端版本发布

每次推送 `main`，GitHub Actions 从同一个提交构建终端包。标准 Android 与浏览器版本为 `0.N`，其中 `N` 为该工作流的运行序号加 11。标准 Android 使用 `N` 作为 `versionCode`，两个播放器都向管理端回报 `0.N`。Android 兼容版使用其工程中独立的版本号。重跑同一工作流保留这些版本号。

构建和检查通过后，工作流发布 `terminal-v0.N`。Release 提供标准版 `android-player.apk`、兼容版测试包 `android-legacy-player-debug.apk`、Windows 和 Raspberry Pi 启动脚本包 `kiosk-launchers.zip`、解压后可作为 `SIGNAGE_PLAYER` 目录的 `browser-player.zip`，以及记录提交号、版本、APK 类型和文件 SHA-256 的 `version.json`。如需配套的服务端和管理端，从同一个标签构建。将浏览器包部署到终端服务后，已打开的播放器需联网重新载入。

仓库未配置签名时会发布带调试 APK 的预发行版，签名由当前构建环境生成，仅供测试。持续覆盖安装需要使用与设备现有应用一致的签名，并选择更高的版本号。使用正式签名时，在仓库的 Actions Secrets 设置以下四项。全部设置后，工作流生成要求 HTTPS 的正式 APK。

- `SIGNAGE_ANDROID_KEYSTORE_BASE64` 保存签名库文件的 Base64 内容
- `SIGNAGE_ANDROID_STORE_PASSWORD` 保存签名库密码
- `SIGNAGE_ANDROID_KEY_ALIAS` 保存密钥别名
- `SIGNAGE_ANDROID_KEY_PASSWORD` 保存密钥密码

工作流负责生成和发布。设备安装 APK 和 Web 部署由现场运维流程执行。

兼容版发布资产使用该次运行环境生成的调试签名。替换现场测试包前需核对签名，签名不同时改用单独的测试设备，或先安排重新配对。

## 首批终端部署

使用固定、受信任的 HTTPS 终端入口。Android 配置服务根地址，Windows 和 Raspberry Pi 配置同一入口下的完整 `/player/` 地址。首次联网完成配对，等管理端确认首帧和缓存后再断网测试。浏览器安装页面缓存需要成功在线打开播放器，现场切换域名、浏览器配置目录或系统账户后要重新配对。验收步骤见[终端支持计划](terminal-support.md#首批验收)。

### Android TV 与安卓盒子

安装 APK，在电视应用列表打开 **Signage Player**，用遥控器完成配对。播放时长按遥控器确认键打开设置，选择「系统开机启动设置」。在系统的默认主屏幕应用中选择 **Signage Player**，然后重启验证。恢复原桌面时，在同一系统设置中选回原启动器。

部分固件锁定默认主屏幕或上电后停在待机、锁屏或 HDMI 输入选择界面。现场须用支持切换主屏幕或提供指定应用自启的机型，并同时验证屏幕和盒子的上电行为。系统重启后需要输入锁屏凭据的设备须按现场运维策略解决解锁，才能验收为无人值守。 [Android 专用设备指南](https://developer.android.com/work/dpc/dedicated-devices/cookbook)

### Android 4.4–7 兼容版

兼容版工程位于 `players/android-legacy`，应用 ID 为 `local.signage.legacy`，最低 API 19，目标 API 25，按机型验收。使用与标准版相同的后台和一次性配对码，支持全屏图片及系统 MediaPlayer 可解码的 MP4。首批验收使用 H.264 Baseline 640×360 MP4。兼容版目前按系统画面方向全屏显示。

在该工程用 JDK 21、Gradle 9.7.1 和 Android SDK 37 执行 `gradle :app:assembleDebug :app:lintDebug :app:assembleDebugAndroidTest`。测试 APK 为 `app/build/outputs/apk/debug/app-debug.apk`。安装前用 `apksigner verify --verbose --min-sdk-version 19` 核对 v1 签名。Windows 仓库路径含中文时可复制工程到英文临时路径编译。

首次打开输入终端服务根地址和配对码，可勾选「开机后自动进入播放器」。播放中长按遥控器确认键或按菜单键进入设置。若固件限制开机广播，可按机型选择系统默认桌面或在现有桌面配置开机时打开 **Signage Player 兼容版**。兼容版的正式构建使用系统信任的 HTTPS；调试包也允许在隔离验收环境使用 HTTP。等待后台确认首帧和完整排期缓存后再测试离线。该机型验证结果见[旧版安卓样机](terminal-support.md#旧版安卓样机)。

小米盒子 1S 的验收固件使用 Aerial Lite 桌面。选中兼容版磁贴，按遥控器菜单键，选择「开机时打开」。可在同一菜单选择「开机时不再打开」撤销。

独立的配对验收 APK 仅用于测试。将两份同签名的调试 APK 安装到未配对的测试设备后，可执行以下命令驱动真实配对对话框，再正常打开播放器。

~~~sh
adb shell am instrument -w -e address '<测试服务根地址>' -e code '<一次性配对码>' local.signage.legacy.test/local.signage.legacy.PairingTest
~~~

### Windows 小主机

在 Windows 11 的专用播放账户中安装 Chrome，将 [kiosk.ps1](../players/windows/kiosk.ps1) 放在固定目录。在允许执行该脚本的 Windows PowerShell 环境中，以播放账户运行以下命令注册登录任务。任务从该路径启动播放器，并复用该账户的 `%LOCALAPPDATA%\SignagePlayer\ChromeProfile`。浏览器退出后脚本等待五秒再启动。

~~~powershell
.\kiosk.ps1 -Install -PlayerUrl 'https://signage.example.com/player/'
Start-ScheduledTask -TaskName "Signage Player ($env:USERNAME)"
~~~

按现场策略设置播放账户的开机自动登录、禁止睡眠及 BIOS／UEFI 来电自动上电。需要维护时，在任务计划程序中禁用该任务并结束运行实例，再关闭播放窗口。重新启用任务即可恢复，保留原账户及配置目录。

### Raspberry Pi

首批目标为 Raspberry Pi 4／5 和带 labwc 的 Raspberry Pi OS Desktop。启用桌面自动登录与常亮，确保 Chromium 和 `flock` 可用。将 [kiosk.sh](../players/raspberry-pi/kiosk.sh) 保存到播放账户的 `~/signage/kiosk.sh`，把下面一行追加到 `~/.config/labwc/autostart`：

~~~sh
sh "$HOME/signage/kiosk.sh" 'https://signage.example.com/player/' &
~~~

重新登录或重启。脚本使用固定的 `${XDG_DATA_HOME:-$HOME/.local/share}/signage-player/chromium`，无需等待网络即可启动 Chromium。维护时可移除上述自启行后退出桌面会话。Pi 来电启动后还需验证显示器自动恢复电源和正确的 HDMI 输入。 [Raspberry Pi 官方 Kiosk 指南](https://www.raspberrypi.com/tutorials/how-to-use-a-raspberry-pi-in-kiosk-mode/)

## 现有 WSL 服务

WSL 分离入口使用 8080 作为终端监听。Windows 局域网地址的 8081 需通过端口转发指向 `127.0.0.1:8080`。用 `Get-NetIPAddress -AddressFamily IPv4` 和 `netsh interface portproxy show v4tov4` 核对当前地址和转发。如果 DHCP 地址变更，更新转发需要 Windows 管理员权限。浏览器终端访问当前局域网地址的 `:8081/player/`，Android 在设置填写该地址的 `:8081` 和一次性配对码。

Windows 本机管理使用 http://127.0.0.1:8090/admin/。终端入口提供播放器、健康检查和设备接口，请求管理页面或管理接口会返回 404。更换地址端口或协议会改变浏览器的存储来源，需重新配对。同一来源从旧书签改用 /player/ 可以继续使用原凭据。调试 APK 支持 HTTP，正式 Android 构建要求 HTTPS。

~~~powershell
wsl.exe -d Ubuntu -- systemctl --user status signage-wsl.service
wsl.exe -d Ubuntu -- journalctl --user -u signage-wsl.service -n 30
curl.exe -fsS http://127.0.0.1:8080/health
curl.exe -fsS http://127.0.0.1:8090/health
~~~

数据目录为 ~/.local/share/signage-wsl/data/。首次启动从同级 service.env 初始化管理员，密码至少 6 个字符。用户和密码摘要保存到 SQLite。下面可复制初始密码。通过后台重置后以新密码为准。

~~~powershell
wsl.exe -d Ubuntu -- bash -c 'sed -n "s/^SIGNAGE_ADMIN_PASSWORD=//p" ~/.local/share/signage-wsl/service.env' | Set-Clipboard
~~~

## 当前工作流程

1. 管理员使用用户名和密码登录。用户与权限页由管理员新增和停用用户、重置密码。
2. 在终端管理点击「配对新终端」，生成有效期 10 分钟的一次性配对码。每台 Android 或浏览器终端单独配对。点击在线、离线或等待配对的统计卡可筛选终端。终端详情可查看实际播放、缓存、播出历史及吊销凭据。
   管理员可在终端详情设置画面顺时针旋转 0°、90°、180° 或 270°。播放器下次轮询时生效，离线启动沿用上次收到的角度。屏幕已通过操作系统调整到正确方向时，保持 0°。发布选屏会按上次回报的屏幕尺寸和已保存的角度显示有效方向及分辨率，尚无尺寸回报时显示「尺寸待上报」。
   节目清单在 HTTP 200、204 和 304 响应中都通过 `X-Display-Rotation` 下发角度。播放器回报应用该设置之前的屏幕尺寸，服务端在 90° 和 270° 时交换宽高。
3. 在素材管理上传图片或 MP4，默认以网格预览，切换列表可查看上传时间。节目详情可设置顺序、图片时长和整组循环。移除素材只会将它从素材库和候选列表隐藏，已有节目及发布仍可使用。同一文件重新上传后会恢复显示，并使用本次上传的文件名。旧素材缺少原始文件名时，列表会用历史名称和摘要标识。
4. 在发布管理打开节目详情，在节目素材列表批量添加已上传素材并保存草稿。在发布终端列表勾选并添加已配对终端，再批量发布。每台终端只能分配给一个节目，移除后可加入其他节目。移除分配后，已下发内容仍按原有效期播放。发布读取已保存的草稿版本，为每台终端生成独立的历史版本。
5. Android 在全部素材校验完成后激活节目，未过期的节目可离线播放。浏览器持久缓存及断网重开需要 localhost 或受信任的 HTTPS。局域网 HTTP 下浏览器支持在线配对和播放。播出记录在客户端暂存并按事件 ID 补传。
6. Android 0.9 播放中长按画面或长按遥控器确认键可打开连接设置。浏览器播放中点击画面或按 F2 可打开操作栏，点击「收起」或按 Esc 可关闭。正常播放时，两种终端均隐藏设置和版本信息，版本仍可在管理端终端详情查看。
7. 管理员可在已配对终端详情点击「停播」。状态区显示该终端是否已回报切换到保底画面。终端列表可筛选「停播待确认」和「已停播」。发起停播的账号也可以点击「恢复播放」，确认当前分配的节目和有效期后发布。停播期间，普通或批量发布会跳过锁定终端，直接请求发布会被服务端拒绝。
8. 管理员可进入「操作日志」，按操作类型筛选，按账号、素材名、节目或终端搜索。日志记录发布、停播、恢复、上传或移除素材、分配或移除终端以及吊销终端凭据。发布和恢复记录保留当时的节目版本、素材顺序、文件摘要、逐屏下发版本和有效期。

## 逐屏排期

在「终端管理 → 终端详情 → 逐屏排期」查看未来 24 小时已发布的节目和保底时段。点击「编辑排期」可编排 1–12 个一次性时段。管理端按浏览器时区输入和显示日期，服务端存储绝对时间。跨午夜时选择次日的结束日期。相邻时段可以首尾相接，重叠时预览提示冲突，服务端拒绝发布。

每次发布为所选节目保存逐屏版本快照，并替换该屏的时间线。空档和最后一段到期后显示保底。直接发布节目或停播后从终端详情恢复会签发更高版本并取代原排期。停播锁优先，已离线终端继续执行最后收到的有效清单，直到重连或时段到期。

播放器通过 `GET /api/v1/device/manifest?schedule=1` 取得整份排期，验证全部仍有效时段的素材后保存。管理端收到整份排期的缓存版本回报后显示「终端已缓存全部有效时段」。浏览器持久缓存要求 localhost 或受信任的 HTTPS。部署时同步更新管理端、服务端和播放器。Android 使用 0.11 或以上，已打开的浏览器播放器需要联网重新载入。排期依赖终端系统时间，现场应保持时钟同步。

两屏验收时，A 屏添加结束于午夜的节目，再添加从午夜开始的节目。B 屏发布有明确结束时间的公告。先记录两屏缓存确认与首帧，再断网重开两端。核对 A 屏换片、B 屏到期保底，重连后在终端详情核对 A 屏新节目的首帧和 B 屏播出记录。

隔离环境使用两个独立的浏览器终端验收。通过管理端预览冲突并分别发布，断开两个终端的网络后重开，以模拟终端时钟跨午夜和公告截止，再验证到期后重开仍显示保底。重连后确认 A 屏新首帧和两屏播出事件已回传。Android 0.11 调试包已构建，实体屏验收待现场进行。

## 停播与恢复协议

- 部署这项功能时同步更新服务端、管理端和播放器。Android 从 0.8 开始处理停播指令。已打开的浏览器播放器需重新载入。旧播放器可能继续播放已缓存的节目。
- `POST /api/v1/devices/{id}/stop` 保存停播锁，重复操作返回当前 `stop_id`。设备的清单查询返回 `stopped`、`stop_id` 和 `revision_floor`。锁定期间素材下载接口返回 404，其他设备的授权不受影响。
- 播放器把停播指令写入离线清单槽位，切到内置画面后以 `idle` 和 `details.stop_id` 回报。后台保留首次确认时间，供等待重连时对账。断网期间只能继续执行已收到的有效期和停播指令。
- `POST /api/v1/devices/{id}/resume` 接受 `stop_id`、`program_id`、`version` 和 `valid_until`。服务器检查管理权限、停播指令、分配与版本，同一事务内解除锁定、签发更高版本并写入操作日志。客户端收到新版本并校验素材后恢复播放。

## 操作日志

管理端通过 `GET /api/v1/operations` 读取记录，仅管理员可访问。可传入 `action`、`q` 和上一页返回的 `next` 作为 `before`。业务写入与日志在同一个 SQLite 事务提交。日志从部署后开始记录成功操作，历史发布保留原有版本和播出记录。

## 素材缩略图

管理端和服务端需同步更新。管理端通过 `GET /api/v1/assets/{digest}/thumbnail` 按需获取 JPEG 封面。接口要求管理会话具备节目读取权限，每次读取都检查素材仍在库中。已移除的素材在旧节目编排中只显示类型图标，已下发节目的播放和终端预览沿用原有接口。

JPEG 和 PNG 等比缩放到 480 × 320 以内。原图超过 2400 万像素或单边超过 32768 像素时不生成缩略图。MP4 复用 FFmpeg 封面。两类缓存均位于 `media/.covers`，生成失败时可点击素材管理页的刷新按钮重试。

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
