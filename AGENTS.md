# RecGram AGENTS.md

## 项目结构

- 根目录存放 Go 后端, 使用 Go 1.27.5, Gin, SQLite (`modernc.org/sqlite`) 和 `gotd/td`.
- `main.go` 是后端入口, 监听 `PORT` 环境变量, 默认 `8080`; 数据目录由 `DATA_DIR` 控制, 默认 `./data`.
- `internal/bililive/`: 从 bililive-go 裁剪复制的全部直播平台实现、平台框架、配置与工具函数, 遵循 GPL-3.0.
- `internal/bililive/adapter.go`: 将上游平台实现适配为 `recorder.Live` 接口.
- `internal/recorder/platform.go`: 最小平台接口 (`PlatformName`, `GetInfo`, `GetStreamInfos`) 与流信息类型.
- `internal/recorder/`: 监听目标管理与开播自动录制.
- `internal/stream/`: FLV 解析录制与 HLS (TS/fMP4) 录制, 按设置的单文件大小上限分片.
- `internal/ffmpeg/`: FFmpeg 自动检测、MP4 无损封装与分片合并.
- `internal/templating/`: 文件名与发送描述模板的变量渲染.
- `internal/telegram/`: 基于 `gotd/td` 的多账号登录与文件/文本发送.
- `main.go` 与 `web_embed.go`: 后端入口与内嵌 `web/dist` 前端资源, 同一端口提供 Web 页面与 `/api`.
- `internal/server/`: HTTP API, 内嵌前端 SPA 托管, 录制事件落库与录制/转码/发送队列.
- `internal/store/`: SQLite 表结构与数据访问.
- `web/`: 前端, 使用 pnpm, React, Vite, React Router, Tailwind CSS, shadcn/ui, Lucide 图标, 要求 Node >= 22.
- `web/vite.config.ts`: Vite 配置, 开发服务器监听 `8000` 端口并将 `/api` 代理到 `http://127.0.0.1:8080`, 可通过 `API_TARGET` 环境变量覆盖代理目标.
- `web/pnpm-workspace.yaml`: pnpm 12 的 `allowBuilds` 配置.
- `e2e/`: 后端端到端测试, 使用临时 SQLite 与 `httptest` 启动完整服务.
- `web/e2e/` 与 `web/playwright.config.ts`: Playwright 浏览器端到端测试, 自动启动隔离后端与 Vite 开发服务器.
- `Dockerfile`, `docker-entrypoint.sh` 与 `.dockerignore`: 多阶段构建包含内嵌前端资源的后端 Docker 镜像, 支持 `linux/amd64` 与 `linux/arm64`; 启动时修正数据目录权限后以 `recgram` 用户运行.
- `docker-compose.yml`: 直接拉取 GHCR 镜像启动 RecGram, 暴露 `8080` 端口并通过路径挂载 `./data:/data` 持久化数据, 同一端口提供前端与 API.
- `web/dist/.gitkeep`: 保证未构建前端时 Go 嵌入目录存在; 本地 Go 构建前需执行 `cd web && pnpm build`, 发布工作流先构建前端产物再传给二进制与 Docker 构建.
- `.github/workflows/release.yml`: 推送 `v*` tag 触发发布, 先构建前端并上传 `web-dist` 产物, 再构建内嵌前端的四平台二进制与多架构镜像并创建 GitHub Release.

## 常用命令

- 后端开发: `go run .`
- 后端构建: `go build .`
- 后端测试: `go test ./...`
- 后端端到端测试: `go test ./e2e`
- 前端安装: `cd web && pnpm install`
- 前端端到端测试: `cd web && pnpm e2e`
- 前端开发: `cd web && pnpm dev`
- 前端构建: `cd web && pnpm build`
- 前端类型检查: `cd web && pnpm exec tsc --noEmit`
- 前端格式化: `cd web && pnpm format`

## 接口

- `GET /api/health`: 返回 `{"status":"ok"}`, 无需登录.
- `POST /api/auth/login`, `GET /api/auth/status`: 管理员登录与登录状态查询, 登录成功设置有效期 30 天的 `recgram_session` HttpOnly Cookie; 除健康检查与这两个接口外, 所有 `/api` 路由均需携带有效 Cookie.
- `GET /api/events/targets`: SSE 每 5 秒推送一次监听目标列表及主播、房间与运行状态快照, 连接建立时立即推送一次, 监听目标新增、编辑、启停与删除后立即推送; 支持与 `GET /api/targets` 相同的 `search`、`sort_by`、`sort_order` 查询参数并在服务端过滤排序.
- `GET /api/events/task-queue`: SSE 仅推送进行中与排队中任务的动态字段 (`queue_task_id`、`state`、`status`、`error`、`file_size`、`finished_at`、`retryable`、`send_progress`) 及 `meta_version`, 不包含历史任务和文件名等静态字段; 前端通过 `GET /api/task-queue` 获取静态元数据与历史任务, 并在 `meta_version` 变化时重新拉取; 每秒轮询只构建进行中与排队中的轻量动态队列, 不执行队列同步、历史查询与关联历史重试判断.
- `GET /api/targets`, `POST /api/targets`, `PATCH /api/targets/:id`, `PUT /api/targets/:id/config`, `DELETE /api/targets/:id`: 监听目标管理与独立配置, `GET /api/targets` 支持 `search` (匹配主播、房间与直播间地址)、`sort_by` (`platform`/`status`) 与 `sort_order` (`asc`/`desc`) 服务端全局搜索排序, `PATCH` 支持 `enabled` 与 `telegram_account_id`/`telegram_target_id`, `PUT .../config` 更新该目标的 `monitor_interval_seconds`、自动清理覆盖项 `auto_delete_original_after_convert`、`auto_delete_converted_after_send`、`auto_delete_original_after_send` 与自定义变量值 `custom_variables`.
- `POST /api/recordings/:id/retry`: 失败或未发送的发送历史任务重试上传, 可选请求体 `queue_task_id` 指定复用的发送队列任务行 (未指定时复用最近一条), 重试时该任务行重置为排队中而不新建任务行.
- `POST /api/queue-tasks/:id/pause`, `POST /api/queue-tasks/:id/resume`, `POST /api/queue-tasks/:id/retry`, `DELETE /api/queue-tasks/:id`: 队列任务操作; `pause` 暂停正在运行的转码或发送任务, `resume` 将已暂停任务重新入队, `retry` 重试失败的转码任务并清除旧转码输出, `DELETE` 删除已暂停任务或失败/已完成/未发送的转码与发送历史任务.
- `GET /api/task-queue`: 返回 `recording` / `convert` / `send` 三个队列, 每个包含 `active` (进行中)、`queued` (排队中) 与 `history` (已完成历史) 列表; 任务带有独立于内部自增 ID 的 6 位随机 `task_code` (小写字母与数字); 进行中的发送任务带有 `send_progress` (`sent_files`、`total_files`、`uploaded`、`total`、`speed`), 表示已发送文件数量与当前文件上传进度; 同时返回按 `task_code` 分组的 `associations` 关联任务列表供二级弹窗直接展示.
- `GET /api/task-queue/:code`: 按 6 位随机 `task_code` 返回该录制任务及关联的转码/发送任务状态.
- `GET /api/settings`, `PUT /api/settings`: 设置读取与保存, 支持全局队列设置 `max_recording_concurrency` (0-16, 0 不限制, 默认 0), `max_convert_concurrency` (0-16, 0 不限制, 默认 1), `max_send_concurrency` (0-16, 0 不限制, 默认 3), `queue_cleanup_days` (1-365, 默认 7), 单文件大小设置 `premium_4gb_upload` (Premium 大文件上传开关, 默认开启) 与 `single_file_size_percent` (10-95, 默认 90), 偏好设置 `send_target_display_mode` (`name`/`id`, 默认 `name`), `ffmpeg_path`, 转码失败处理 `convert_failure_action` (`send_original` 发送源文件, `fail` 失败, 默认 `send_original`), 监听默认配置 `monitor_interval_seconds` (1-3600, 默认 30) 与自动清理开关 `auto_delete_original_after_convert`, `auto_delete_converted_after_send`, `auto_delete_original_after_send`; 同时开启 1 与 3 时返回错误拦截; 返回 FFmpeg 检测状态; FFmpeg 路径与版本号检测结果按配置缓存, 保存设置时使缓存失效; 支持 `filename_template`、`description_template` 与 `custom_variables` 模板配置.
- `GET /api/telegram/accounts`, `POST /api/telegram/accounts`, `PUT /api/telegram/accounts/:id`, `DELETE /api/telegram/accounts/:id`: Telegram 账号管理; 前端账号列表右侧操作区打开发送目标二级弹窗.
- `POST /api/telegram/accounts/:id/refresh`: 主动从 Telegram 刷新并持久化账号登录状态.
- `POST /api/telegram/accounts/:id/login/start`, `POST /api/telegram/accounts/:id/login/code`, `POST /api/telegram/accounts/:id/login/password`: 用户账号登录流程.
- `POST /api/telegram/accounts/:id/targets`, `DELETE /api/telegram/targets/:id`, `POST /api/telegram/targets/:id/test`: 账号下的发送目标管理与测试.

## 约定

- 支持 bililive-go 的全部直播平台; 抖音平台由项目内 Go 实现直接请求抖音直播页面与 `webcast/room/web/enter` 接口, 参考 bililive-go v0.7.x, biliLive-tools 与 DouyinLiveRecorder 的实现思路, 文件头保留来源说明.
- FLV、HLS TS 与 HLS fMP4 在录制落盘时按普通账号单文件大小上限分片, 上限为 2000 MiB 乘以 `single_file_size_percent`% (默认 90%, 即 1800 MiB); 超大 HLS TS 媒体段按 188 字节包边界切分, 超大单个 HLS fMP4 媒体段会报错; FLV 录制忽略重复的 AVC SPS/PPS 序列头, 编码参数变化时自动切换到新的 FLV 分片 (首个视频帧前变化则重写当前分片头) 而不中断录制; 每条数据库录制记录保存有序原始分片和有序发送输出; 流录制异常结束且存在已录制分片时保留分片并标记录制队列任务为 `interrupted` (前端显示黄色"异常中断"), 继续转码与发送并记录原始错误; 无已录制分片时录制队列任务标记失败并记录实际错误; 正常停止或直播结束时标记完成; FFmpeg 可用时先写入 `.part-*.mp4` 临时文件, 完成后 fsync 并原子改名到最终路径, 失败或中断时删除临时文件, 服务启动时清理残留的 `.part-*.mp4`、`.concat-*.txt` 与录制目录中的 `.hls-segment-*.tmp`; FFmpeg 无损封装为 MP4 (`-c copy -movflags +faststart`), 开启 `premium_4gb_upload` 的 Telegram Premium 账号按 `1+2, 3+4` 配对合并且合并后不超过 4000 MiB 乘以该百分比 (默认 3600 MiB); 未检测到 FFmpeg 时发送原始分片, FFmpeg 转换失败时按 `convert_failure_action` 设置发送原始分片或标记转码任务与录制记录失败.
- 设置页基础配置最后提供"文件名与描述"模板: 文件名模板用于录制输出文件名 (默认 `[{四位年}-{月}-{日} {时}-{分}-{秒}][{主播名}][{房间名}]`), 描述模板用于发送附带文字 (默认 `{主播名} - {房间名}\n{文件名}`); 内置变量包含 `{主播名}`、`{房间名}`、`{平台}`、`{四位年}`、`{月}`、`{日}`、`{日期-天}`、`{日期-秒}`、`{时}`、`{分}`、`{秒}`、`{时间}`、`{时间戳}`、`{日期紧凑}`, 描述额外支持 `{文件名}`; 自定义变量由小写字母变量名与任意显示名称组成, 监听目标编辑页基础配置按显示名称渲染输入框, 模板通过 `{key}` 引用目标值.
- 队列管理 (最大录制/转码/发送并发, 0 不限制, 默认最大发送并发 3; 定期清理已完成队列天数) 与单文件大小设置 (Premium 大文件上传开关, 单文件大小百分比输入与描述中的普通账号和 Premium 预估文件大小) 位于设置页基础配置且为全局设置; 发送并发按正在上传的文件计数, 同一任务的多个文件可同时上传并与排队任务按录制顺序共享并发名额, 文件完成后自动补位; 暂停发送或单个文件失败时保留已完成文件状态并停止调度同任务剩余文件, 同任务已开始的上传等待完成 (暂停时取消), 成功结果持久化后恢复或重试仅上传未完成文件; 暂停提交队列状态后取消在途上传, 在途上传退出释放并发名额后立即触发调度; 同一 Telegram 账号的 worker 并发分发全部命令, 授权检查与用户账号登录流程加锁串行化避免并发登录状态竞争; 发送调度与完成处理的数据库操作不持有全局发送任务锁.
- 设置页监听默认配置中的自动清理以开关控制: 转码完成后自动删除原始文件, 发送完成后自动删除转码文件, 发送完成后自动删除原始文件; 开启第一项后第三项自动关闭并禁用, 后端同时拦截两项同时开启; 每个监听目标可在编辑弹窗中覆盖自动清理选项, 仅在对应阶段成功完成后按开关删除文件.
- 设置页顶部"偏好"中的"显示偏好"支持设置发送目标的显示方式 (`name` 显示频道/群组名称, `id` 显示会话 ID), 应用于监听目标"发送到"选择器与 Telegram 账号发送目标列表.
- 监听目标页面在添加直播间地址区域后提供搜索框, 搜索主播、房间与直播间地址; 平台与状态列标题支持点击切换升序/降序排序; 搜索与排序通过服务端 `GET /api/targets` 与 `GET /api/events/targets` 查询参数全局处理后再分页展示.
- 发布二进制与 Docker 镜像内嵌 `web/dist` 前端资源, Go 后端在同一端口提供 SPA 静态托管 (未知非 `/api` 路径回退到 `index.html`) 与 `/api` 接口; 发布工作流先构建一次前端并上传 `web-dist` 产物供所有二进制与镜像任务复用.
- 监听目标页面与任务队列页面通过 `useEventStream` 订阅 SSE 推送, 不再定时轮询; 监听目标 SSE 每 5 秒推送一次快照, 录制中显示 `录制中(时长)`, 前端基于 `last_start_time` 每秒本地计算已录制时长; 任务队列 SSE 只推送进行中与排队中任务的状态、错误、大小、结束时间与是否可重试等动态字段, 不推送历史任务; 历史任务以及文件名、主播、房间等静态字段由前端通过 `GET /api/task-queue` 获取并按 `queue_task_id` 合并, 静态元数据或历史任务变化时 SSE 的 `meta_version` 递增并触发前端重新请求.
- 任务队列页面使用 shadcn Radix Tabs 分为录制队列、转码队列与发送队列, 每个队列按进行中、排队中、已完成历史排列; 内部录制/转码/发送任务使用自增整型 ID 并通过整型 `task_id` 关联录制根任务, 录制根任务额外生成唯一的 6 位随机编号 (小写字母与数字, 冲突自动重试) 存入 `queue_history.task_code` 供前端展示和查询, 点击任务卡片 (整行) 在二级弹窗查看该任务关联的其他队列任务状态; 录制中任务预生成并显示文件名; 队列状态使用与监听目标一致的圆点心跳样式 (绿/灰黑/黄/红); 发送队列进行中任务的"发送中"状态在鼠标悬停时于下方弹出进度浮层, 展示已发送文件数量与当前文件上传进度 (字节与速度); 发送历史支持失败或未发送任务重试, 重试复用当前发送队列任务行并重置为排队中, 不新建任务行; 转码队列与发送队列的右侧操作列仅显示图标按钮, 悬停通过 Tooltip 显示操作文字, 支持暂停进行中任务 (状态变为黄色"已暂停", 取消当前 FFmpeg 或上传并清理转码临时文件), 已暂停任务支持运行与删除 (运行后重新入队, 发送已完成的文件状态保留), 失败、已完成与未发送的历史任务支持删除, 失败的转码任务支持重试并复用当前转码任务行; 发送目标弹窗操作列按钮同样仅显示图标并悬停显示文字.
- 发送进度通过 gotd uploader 的 `WithProgress` 回调获取: 每个文件上传时记录已确认字节数并按时间差计算速度, 保存在服务内存中, 任务结束或服务重启后清空; 同一发送任务并行上传多个文件时, 已发送文件数量按已完成输出计数, 当前上传进度与速度聚合该任务所有正在上传的文件.
- 队列清理只删除已结束且超过 `queue_cleanup_days` 天的任务记录, 不重置 `sqlite_sequence`; 清理录制任务时保留仍存在关联转码/发送任务的根任务.
- 监听间隔默认 30 秒; 设置页的"监听默认配置" (监听间隔、自动清理) 是监听目标的默认配置; 每个目标仅把与默认值不同的覆盖项存入数据库, 相同值不落库, 未覆盖的选项跟随当前默认值; 可在监听目标操作列的编辑弹窗中单独修改.
- 复制代码保持来源说明, 上游更新时手动比对并替换所需改动, 不整体引入上游模块.
- 数据库使用 SQLite (WAL, `synchronous=FULL`), 运行数据默认在 `./data/`, 不提交.
- 后端路由统一使用 `/api` 前缀; 前端请求统一使用 `/api` 路径; 未登录时前端显示登录页.
- 首次启动在日志中打印登录凭据: 用户名固定为 `admin`, 密码为随机 14~18 位大小写字母与数字混合字符串; 凭据与 Cookie 签名密钥持久化在 `admin_auth` 表, 密码保存 bcrypt 哈希, 后续启动不再打印密码; 测试可通过 `RECGRAM_ADMIN_PASSWORD` 在首次启动时覆盖随机密码.
- 每个监听目标可关联一个 Telegram 账号及其一个发送目标; 录制结束后按该关联入队发送.
- Telegram 发送目标支持 @username、t.me 链接和 -100... 数字会话 ID; 机器人数字频道 ID 通过 `channels.getChannels` 解析 access_hash; 发送目标会解析并展示频道/群组名称.
- Telegram 账号状态使用圆点心跳样式 (已登录绿色, 未登录橙色); 账号信息默认显示 `@用户名`, 悬停显示用户 ID, 会员账号显示 `Premium` 气泡; 添加与编辑账号弹窗不因点击空白区域关闭; 普通用户账号登录验证在添加/编辑账号弹窗中进行, 新建用户账号保存后保持弹窗以便继续验证, 发送验证码按钮位于手机号输入框右侧.
- Telegram 账号状态 `authorized`、`account`、`user_id`、`premium` 持久化在 `telegram_accounts` 表; `GET /api/telegram/accounts` 与队列逻辑直接读取数据库, 不访问 Telegram; 登录成功, worker 初始化/鉴权与账号刷新按钮同步更新这些字段; 账号未登录或发送失败时发送流程直接返回错误; Telegram 页面操作列提供单账号刷新按钮.
- 发送队列按页跳过未登录 Telegram 账号的待发送记录, 不阻塞其他账号任务; 删除 Telegram 账号时将该账号关联的全部未结束录制记录及转码/发送队列任务标记失败; 服务启动时清理指向已删除账号的存量未结束录制记录与队列任务; 转码结果保存前校验账号仍存在.
- Telegram 发送单文件大小按账号当前登录状态和 `premium_4gb_upload` 设置限制: 普通账号和 bot 为 2000 MiB, Premium 账号在开启 Premium 大文件上传时为 4000 MiB, 关闭时为 2000 MiB.
- Telegram 发送 MP4 文件时以视频消息推送 (附带时长和分辨率元数据, 支持流式播放); 其他格式以普通文件发送.
- 前端图标统一使用 `lucide-react`, 按需导入.
- 前端状态标签只用于异常或需关注状态, 普通状态使用文本; 表格加载使用骨架屏; 表格统一使用分页, 默认每页 20 条, 可选 10/20/50/100, 最大 100 条 (任务关联弹窗不显示分页); 横向滚动容器统一使用共享 `ScrollContainer` 组件, 支持平滑的 Shift + 滚轮横向滚动; 左侧导航固定于视口高度, 设置页右侧目录固定于视口, 主内容区独立滚动并隐藏右侧滚动条; 弹窗内操作使用内联确认, 不嵌套弹窗; 弹窗内容保持固定定位与合成层稳定, 避免入场动画结束后出现像素位移.
- 前端使用 pnpm 管理依赖, 不提交 `node_modules` 和构建产物.
- 端到端测试分为后端 `e2e/` Go 测试与前端 `web/e2e/` Playwright 测试; Playwright 测试自动启动使用临时 `DATA_DIR` 的后端 (`18080`) 与 Vite (`18000`), 可通过 `RECGRAM_E2E_BACKEND_PORT` / `RECGRAM_E2E_FRONTEND_PORT` 覆盖端口, 发送进度浮层通过模拟任务队列 SSE 验证.
- 发布通过推送 `vX.Y.Z` tag 触发 `.github/workflows/release.yml`; 版本段落必须位于 `CHANGELOG.md` 且标题与 tag 一致, Release 内容直接提取对应版本段落, 二进制产物覆盖 `linux`/`windows` 的 `amd64`/`arm64`, Docker 镜像推送至 `ghcr.io/<owner>/<repo>` 并覆盖 `linux/amd64` 与 `linux/arm64`.
