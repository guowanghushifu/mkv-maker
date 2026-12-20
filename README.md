# mkv-remux-web

`mkv-remux-web` 是一个从蓝光盘 Remux 视频到 mkv 的 Web 工具。支持输入 **BDMV 目录** 和 `ISO 光盘`。

## 界面预览

| 1. 扫描片源 | 2. 粘贴 BDInfo |
| :---: | :---: |
| ![扫描片源](docs/images/01-scan.png) | ![粘贴 BDInfo](docs/images/02-bdinfo.png) |
| **3. 轨道编辑** | **4. 确认与执行** |
| ![轨道编辑](docs/images/03-tracks.png) | ![确认与执行](docs/images/04-remux.png) |

# 注意事项
- 必须提供 **BDInfo 文本** 来判断播放列表和音轨、字幕轨道名称。
- 本软件使用了Makemkv来处理蓝光盘，但Makemkv隔段时间就会更新版本，老版本会过期，[Beta key](https://forum.makemkv.com/forum/viewtopic.php?t=1053)也会过期，二者之一过期，Makemkv就无法正常工作；规避方法就是把系统日期改到过期之前。
- Debian系统建议禁用默认的NTP同步服务，安装Chrony替代，否则Docker里面刚修改日期，systemd-timesyncd又把日期纠正了，导致Makemkv认为版本过期： `sudo systemctl disable --now systemd-timesyncd && sudo apt update && sudo apt install -y chrony`。
- 如果上一条注意事项已经执行过，还是没解决，试试把环境变量MAKEMKV_EXPIRE_DATE设置到2026-01-01。
- 我只测试了Debian 12/13系统，各种NAS的系统，我没测试，有问题让AI帮你排查。

## Docker运行

服务端使用以下环境变量：
- `APP_PASSWORD`（必填）：Web 应用登录密码
- `MAKEMKV_EXPIRE_DATE`（默认：`Dockerfile中指定`）：如果设置为有效的 `YYYY-MM-DD`，且当前系统日期晚于该日期，在启动 `makemkvcon`（`guiserver` 会话）前，临时把系统日期调整到过期日期前 1 个月；命令启动满 10 秒后（或提前结束时）会恢复正常日期。此环境变量主要是为了解决Makemkv版本和Beta Key过期的问题，如果你不需要这个功能，你可以设置为2099-01-01，这样不会触发调整日期。
- `MAKEMKV_PAID_KEY`（默认：不设置）：MakeMKV 付费注册码。设置后，容器启动时直接将该 Key 写入 `/config/settings.conf`，跳过论坛 Beta Key 获取与定时刷新任务；后端调用 `makemkvcon` 时也会忽略 `MAKEMKV_EXPIRE_DATE`，不再比较过期时间或修改宿主机系统日期。
- `SESSION_COOKIE_SECURE`（默认：`0`）：是否为登录会话写入 `Secure` Cookie；通过 HTTPS 或反向代理访问时可显式设为 `1`
- `TRUSTED_PROXIES`（默认：空）：受信任的反向代理 IP 或 CIDR 列表（逗号分隔，例如 `127.0.0.1,::1,172.16.0.0/12`）。默认不信任任何代理，登录限流仅使用直连 TCP 地址；通过 Caddy / Nginx 反向代理访问时，请配合端口仅绑定本机（如 `127.0.0.1:18080:8080`）与 `SESSION_COOKIE_SECURE=1` 再配置该项，以便从 `X-Forwarded-For` 识别真实客户端 IP，避免扫描触发网桥/本机网关被连带封禁。

Docker Compose 示例：BDMV / ISO 通用场景：

```yaml
services:
  mkv-remux-web:
    image: guowanghushifu/mkv-remux-web:latest
    container_name: mkv-remux-web
    restart: unless-stopped
    ports:
      - "38080:8080"
    environment:
      APP_PASSWORD: "你的登录密码"
    cap_add:
      - SYS_TIME                   # 允许容器修改宿主机系统时间
    security_opt:
      - seccomp=unconfined         # 某些 Docker 默认 seccomp 会拦截 date/settimeofday
    volumes:
      - ./data:/app/data           # 日志目录
      - ./config:/config           # MakeMKV 配置目录，包含 /config/settings.conf 与 /config/data/*.mmcp.xml
      - /dld:/bd_input:ro,rshared  # 蓝光盘目录与 ISO 文件目录
      - /remux:/remux              # remux输出目录
```

## Docker构建和运行（本地测试使用，普通用户忽略）

构建：

```bash
./scripts/docker-build.sh
```

可选：自定义镜像标签：

```bash
IMAGE_TAG=mkv-remux-web:test ./scripts/docker-build.sh
```

可选：本地构建控制项：

- `NO_CACHE=1`：禁用 Docker 层缓存
- `PLATFORMS=linux/amd64,linux/arm64`：请求使用 Buildx 进行多架构构建
- `PUSH=1`：将生成的镜像推送出去，而不是加载到本地（需要带仓库前缀的 `IMAGE_TAG`）

示例：

```bash
./scripts/docker-build.sh
NO_CACHE=1 ./scripts/docker-build.sh
PLATFORMS=linux/amd64 ./scripts/docker-build.sh
PLATFORMS=linux/amd64,linux/arm64 PUSH=1 IMAGE_TAG=<registry>/<image>:test ./scripts/docker-build.sh
```

运行：

```bash
APP_PASSWORD=change-me ./scripts/docker-run.sh
```

默认情况下，`scripts/docker-run.sh` 会把 `CONFIG_HOST_DIR` 设为 `$PWD/.config`；上面的 Compose 示例则使用 `./config` 挂载到 `/config`。

可选：自定义宿主机配置目录：

```bash
APP_PASSWORD=change-me CONFIG_HOST_DIR=$PWD/my-config ./scripts/docker-run.sh
```
