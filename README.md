# RecGram

基于 Go 的自动直播录制并发送至 Telegram 频道/群组的工具.

## 功能

- 支持 bililive-go 的全部直播平台, 自动检测开播并录制 FLV 或 HLS (TS/fMP4) 流, 每个录制文件按单文件大小设置自动分片 (普通账号 2GB 基准的 90%, 默认 1800 MiB); 超大 HLS TS 媒体段按 188 字节包边界切分, 超大单个 HLS fMP4 媒体段会报错.
- 通过 Web 页面添加、删除、启停监听目标.
- 使用 SQLite 保存监听目标、录制记录 (可包含多个分片)、队列任务、Telegram 账号与发送目标.
- Telegram 支持管理多个机器人和用户账号, 每个账号可添加多个发送目标并单独测试; 发送目标会解析并显示频道/群组名称.
- 每个监听目标可选择发送账号及其发送目标, 录制完成后自动发送到对应会话.
- 发送 MP4 时以 Telegram 视频消息推送, 其他格式按文件发送.
- 设置页顶部新增偏好 (显示偏好: 发送目标显示名字或 ID).
- FFmpeg 可用时自动将分片无损封装为 MP4, 开启 Premium 大文件上传的 Telegram Premium 账号每两个分片可合并为一个不超过 4GB 基准单文件目标上限 (按单文件大小百分比计算) 的 MP4; 未检测到 FFmpeg 或转换失败时按序发送原始分片.
- Telegram 发送单文件大小按账号当前登录状态与 Premium 大文件上传开关限制: 普通账号和 bot 为 2000 MiB, Premium 账号开启时为 4000 MiB, 关闭时为 2000 MiB.
- 设置页"基础配置"包含全局 FFmpeg 配置、队列管理 (最大录制/转码/发送并发, 0 表示不限制; 定期清理已完成队列, 默认 7 天) 与单文件大小 (Premium 大文件上传开关与单文件大小百分比输入, 范围 10-95, 默认 90%, 描述中分别显示普通账号与 Premium 预估文件大小); "监听默认配置"包含监听间隔与自动清理 (转码完成后删除原始文件、发送完成后删除转码文件、发送完成后删除原始文件); 每个监听目标只保存监听间隔与自动清理中与默认值不同的覆盖项, 可在编辑弹窗中单独设置.
- 任务队列页面使用标签页分为录制队列、转码队列与发送队列, 每个队列按进行中、排队中、已完成历史展示; 每条录制任务按分片顺序转换并上传, 状态使用圆点心跳样式; 点击任务卡片可查看该任务关联的转码/发送任务状态, 发送历史支持失败或未发送任务重试 (复用当前发送队列任务行).
- 监听目标、任务队列与 Telegram 列表支持分页, 默认每页 20 条, 可选 10/20/50/100.
- 左侧导航栏固定于视口, 设置页右侧目录固定, 主内容区独立滚动并隐藏右侧滚动条.
- Telegram 账号状态使用圆点心跳样式 (已登录绿色, 未登录橙色); 账号列默认显示 `@用户名`, 悬停显示用户 ID, 会员账号显示 `Premium` 气泡; 未登录用户账号仍显示手机号; 添加与编辑账号弹窗不因点击空白区域关闭; 普通用户账号登录验证在添加/编辑账号弹窗中完成, 新建用户账号保存后保持弹窗可直接验证, 发送验证码按钮位于手机号输入框右侧.
- Telegram 账号状态 (`authorized`、`account`、`user_id`、`premium`) 持久化到数据库, 账号列表直接读取数据库; Telegram 页面操作列提供单账号刷新按钮主动同步登录状态, 账号未登录或发送失败时直接返回错误.

## 技术栈

- 后端: Go 1.27.5, Gin, SQLite (`modernc.org/sqlite`), `gotd/td`
- 前端: pnpm (Node >= 22), React, Vite, React Router, Tailwind CSS, shadcn/ui, Lucide

## 目录结构

- `main.go`: 后端入口.
- `internal/bililive/`: 从 bililive-go 裁剪的全部平台实现、平台框架与适配器.
- `internal/recorder/`: 最小平台接口、监听目标与录制管理.
- `internal/stream/`: FLV 与 HLS 流录制.
- `internal/ffmpeg/`: FFmpeg 检测与 MP4 转换.
- `internal/telegram/`: 多账号 Telegram 登录与消息/文件发送.
- `internal/server/`: HTTP API 与录制/转码/发送队列.
- `internal/store/`: SQLite 存储.
- `e2e/`: 后端端到端测试.
- `web/`: 前端项目, `web/e2e/` 为 Playwright 浏览器端到端测试.

## 快速开始

### 后端

```sh
go run .
```

服务默认监听 `8080` 端口, 可通过 `PORT` 环境变量覆盖. 数据目录默认为 `./data`, 可通过 `DATA_DIR` 环境变量覆盖.

健康检查:

```sh
curl http://127.0.0.1:8080/api/health
```

### 前端

```sh
cd web
pnpm install
pnpm dev
```

开发服务器默认监听 `8000` 端口, `/api` 请求会代理到 `http://127.0.0.1:8080`.

前端构建:

```sh
cd web
pnpm build
```

## 测试

后端端到端测试:

```sh
go test ./e2e
```

前端 Playwright 端到端测试 (首次运行如缺少浏览器, 先执行 `cd web && pnpm exec playwright install chromium`):

```sh
cd web
pnpm e2e
```

## 平台说明

- 抖音平台由项目内 Go 实现直接请求抖音直播页面与接口, 支持 `live.douyin.com` 直播间与 `v.douyin.com` 短链.
- 自定义 M3U8 直链会按 HLS 流录制.

## 数据

- `data/recgram.db`: SQLite 数据库.
- `data/recordings/`: 录制文件.

## 致谢

- `internal/bililive/` 中的直播平台实现及相关框架代码裁剪自 [bililive-go](https://github.com/bililive-go/bililive-go) (GPL-3.0), 仅保留 RecGram 需要的部分.
- 抖音平台的原生 Go 实现参考了 bililive-go v0.7.x 的 `src/live/douyin` 实现, [biliLive-tools](https://github.com/renmu123/biliLive-tools) 的接口参数与页面解析思路, 以及 [DouyinLiveRecorder](https://github.com/ihmily/DouyinLiveRecorder) 的 `webcast/room/web/enter` 请求参数.
