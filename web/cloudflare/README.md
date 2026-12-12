# Cloudflare Workers 私人片库

[![Deploy to Cloudflare](https://deploy.workers.cloudflare.com/button)](https://deploy.workers.cloudflare.com/?url=https://github.com/cropflre/nowen-video/tree/main/web)

## 网页部署

1. 登录 Cloudflare，打开 **Storage & databases → R2 → Overview**，按提示开通 R2。R2 有月度免费额度，超额按用量计费。[R2 使用入门](https://developers.cloudflare.com/r2/get-started/) · [R2 价格](https://developers.cloudflare.com/r2/pricing/)
2. 点击部署按钮，按提示授权 GitHub。Cloudflare 会将 `web` 子目录复制到你的 GitHub 账号。确认 Worker 名称，保留默认构建命令，点击 **Deploy**，等待 Cloudflare 创建本 Worker 的 D1 数据库和私有 R2 存储桶。
3. 打开刚创建的 Worker，前往 **Settings → Variables and Secrets**，新增类型为 **Secret** 的 `ADMIN_PASSWORD`，填写至少 12 个字符的独立密码并部署。之后从同一个位置更换密码，旧会话会过期。
4. 打开部署生成的 `*.workers.dev` 地址。输入密码登录，在 **管理片库** 上传影片。

## 可以做什么

- 上传、编辑和删除影片，可上传 JPEG、PNG、WebP 封面。视频单文件上限为 16 GiB，上传失败后可在同一页面继续。
- 浏览和搜索私人片库，使用收藏、片单、观看历史与续播。浏览器直接播放 MP4、M4V、WebM，兼容性取决于编码，推荐 H.264 视频与 AAC 音频的 MP4。
- 片库、片单和观看数据存于 D1，视频与封面存于私有 R2。视频与封面通过同源的登录会话访问，无需开启 R2 公共访问。
- 单管理员模式适合个人片库。NAS 扫描、元数据自动刮削、按需转码、投屏与多用户管理请使用 [Docker / NAS 完整部署](../../README.md#一docker-部署推荐)。

部署失败时，先检查 R2 是否已开通，以及 Worker 构建日志中是否成功创建了 D1 和 R2 绑定。打开网站仍提示设置密码时，检查 `ADMIN_PASSWORD` 是运行时 **Secret**，并确认已完成部署。修改绑定或删除资源前，可在 Worker 的 **Bindings** 中找到片库使用的数据库和存储桶。

## 命令行部署

需要 Git 和 [Cloudflare CLI 支持的 Node.js 版本](https://developers.cloudflare.com/cf/get-started/)，例如 Node.js 24.22.1。

```bash
git clone https://github.com/cropflre/nowen-video.git
cd nowen-video/web
npm ci
npx cf auth login
npm run deploy
```

在网页部署过程中自动创建的 GitHub 仓库里，从仓库根目录运行安装和部署命令。首次部署后，按上面的步骤添加管理员密码，也可使用 `npm run deploy -- --secrets-file /path/to/nowen-secrets.env` 上传仓库外的机密文件。

## 公开演示版

[官方公开演示](https://video.nowen.cn/)包含 100 部奥斯卡获奖片目、演职员照片与样片。要在独立 Worker 部署同一份演示，在 Web 项目目录运行 `npm run deploy:demo`。演示版不需要 R2、D1 或管理员密码。
