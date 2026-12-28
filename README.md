# RecGram

自动监听直播, 录制直播流并发送到 Telegram 频道或群组.

[![License](https://img.shields.io/badge/license-GPL--3.0-blue.svg)](LICENSE)
[![Release](https://img.shields.io/github/v/release/Yeqingky/RecGram)](https://github.com/Yeqingky/RecGram/releases)

## 功能

- 支持 bililive-go 覆盖的直播平台 (Bilibili、抖音、斗鱼、虎牙、快手、小红书、Twitch 等), 自动检测开播并录制 FLV/HLS 流.
- 录制分片按单文件大小上限自动切分, FFmpeg 可用时无损封装为 MP4, 支持多分片合并与发送完成后自动清理.
- Telegram 多账号管理 (Bot/用户账号), 支持多个发送目标、单账号登录状态刷新、Premium 大文件上传与发送进度显示.
- 录制、转码、发送独立队列与并发控制, 支持任务关联查看、暂停与继续、任务删除、失败重试、转码失败处理设置和历史清理.
- Web 界面支持监听目标管理、任务队列实时推送、Telegram 账号和发送目标管理、全局与单目标设置.
- Cookie 登录鉴权, 有效期 30 天; 首次启动在日志中打印管理员 `admin` 与随机密码.
- 支持自定义录制文件名与发送描述模板, 提供内置变量与按监听目标填写的自定义变量.

## 界面

### 监听目标

![监听目标](docs/screenshots/targets.png)

### 任务队列

![录制队列](docs/screenshots/queue-recording.jpg)

![发送队列](docs/screenshots/queue-send.jpg)

## 快速开始

### 环境要求

- Go 1.27.5
- Node.js >= 22 与 pnpm
- FFmpeg (可选; 未安装时发送原始录制分片)

### 运行

启动后端:

```sh
go run .
```

启动前端:

```sh
cd web
pnpm install
pnpm dev
```

访问 `http://127.0.0.1:8000`. 首次启动时后端日志会输出登录用户名 `admin` 和随机密码.

默认监听端口 `8080`, 数据目录 `./data`, 可通过 `PORT` 与 `DATA_DIR` 环境变量覆盖.

### Docker

```sh
docker compose up -d
```

首次启动后查看日志获取管理员密码:

```sh
docker compose logs recgram
```

数据默认保存在当前目录的 `./data` 中. 也可以直接使用 `docker run`:

```sh
docker run -d --name recgram \
  -p 8080:8080 \
  -v recgram-data:/data \
  ghcr.io/yeqingky/recgram:v0.1.1
```

### 构建

先构建前端, 再构建内嵌前端资源的后端二进制:

```sh
cd web && pnpm install && pnpm build
cd ..
go build -o recgram .
```

启动后访问 `http://127.0.0.1:8080`.

## 测试

```sh
go test ./...
go test ./e2e
cd web && pnpm e2e
```

## 数据

- `data/recgram.db`: SQLite 数据库
- `data/recordings/`: 录制文件

## 平台说明

- 抖音平台由项目内 Go 实现直接解析直播页面与接口, 支持 `live.douyin.com` 直播间与 `v.douyin.com` 短链.
- 自定义 M3U8 直链按 HLS 流录制.

## 许可证与致谢

本项目基于 [GPL-3.0](LICENSE) 许可证开源.

- `internal/bililive/` 中的直播平台实现及相关框架代码裁剪自 [bililive-go](https://github.com/bililive-go/bililive-go) (GPL-3.0).
- 抖音平台实现参考了 [bililive-go](https://github.com/bililive-go/bililive-go)、[biliLive-tools](https://github.com/renmu123/biliLive-tools) 与 [DouyinLiveRecorder](https://github.com/ihmily/DouyinLiveRecorder).

## Star History

[![Star History Chart](https://api.star-history.com/svg?repos=yeqingky/RecGram&type=date&releases=&legend=bottom-right)](https://www.star-history.com/?repos=yeqingky%2FRecGram&type=date&releases=&legend=bottom-right)
