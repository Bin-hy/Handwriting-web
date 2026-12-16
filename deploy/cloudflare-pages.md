# 公共 Web 部署到 Cloudflare Pages

字体包已迁到 CDN（见 [font-cdn.md](font-cdn.md)），Web 构建产物约 2.2MB，不再触发 Pages 单文件 25 MiB 限制。

## 1. Pages 项目配置

在 Cloudflare Pages 绑定仓库 `Bin-hy/Handwriting-web`，生产分支 `main`：

| 配置项 | 值 |
|---|---|
| 根目录 Root directory | `web` |
| 构建命令 Build command | `pnpm install --frozen-lockfile && VITE_API_BASE=https://hw-api.gataccay.com pnpm build` |
| 构建输出目录 Build output directory | `dist` |
| 环境变量 | `NODE_VERSION=22`、`PNPM_VERSION=12.23.0` |

说明：

- 输出目录相对「根目录」，根目录填 `web` 时输出填 `dist`；若根目录留空，则构建命令前加 `cd web &&`，输出填 `web/dist`。
- `VITE_API_BASE` 必须设置，否则生产包会请求同源 `/api`。
- 前端使用 vue-router history 路由（`/` 手写主站、`/word-editor` Word 编辑器）；`web/public/_redirects` 会把未知路径回退到 `/index.html`（状态码 200），保证 `/word-editor` 可直接访问与刷新。若删除该文件，需在 Pages 项目配置等效的 SPA 回退。

## 2. 缓存头

`web/public/_headers` 会复制到构建产物：

```
/index.html
  Cache-Control: no-cache

/assets/*
  Cache-Control: public, max-age=31536000, immutable
```

字体缓存由 CDN 域名负责，不再出现在 Pages 产物中。

## 3. 域名切换

1. Pages 项目绑定自定义域名 `hw-app.gataccay.com`；
2. 把 DNS 记录从 CloudBase 的 CNAME 改为 Pages 提供的目标；
3. 切换前保留 CloudBase 旧站点，确认新站可用后再解绑。

后端 CORS 已允许 `https://hw-app.gataccay.com`，无需改动；字体 CDN 的 Referer 白名单需包含该域名。

## 4. 验收

```bash
curl -sI https://hw-app.gataccay.com/ | head -5
curl -s https://hw-app.gataccay.com/ | grep -o '/assets/index-[^"]*\.js'
```

- `index.html` 引用新的 hash 资源；
- 浏览器打开站点，字体请求指向 `hw-cos.gataccay.com`；
- 强制刷新后仍命中 CDN/浏览器缓存，无 404。

## 5. 回滚

DNS 切回 CloudBase 的 CNAME 即可；CloudBase 站点保留旧构建直到新站验收完成。
