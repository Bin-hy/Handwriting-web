# 手写字体生态 Checklist

> 每一项通过运行命令或观察界面行为来验证；不逐行读代码。证据记录在验收报告中。

## 实现完整性

- [ ] manifest 含 14 款字体、18 套方案，10 款新字体字段齐全（验证：`python3 scripts/fonts/verify.py` 退出 0）
- [ ] 14 张样张存在且单张 ≤70KB、总计 ≤1MB（验证：脚本统计文件大小 + 肉眼抽查 3 张）
- [ ] 10 个字体 CDN 条目带 `?v=<sha8>`，本地副本存在时 SHA-256/size 与清单一致（验证：`verify.py`）
- [ ] `/api/` 重写为 `PUBLIC_API_BASE`、`/fonts/` 重写为 `FONT_CDN_BASE`（验证：`cd backend && go test ./internal/handwriting/api/...`）
- [ ] 素材库字体卡片用样张图，不再 FontFace 加载（验证：打开弹窗 Network 无 `.ttf/.otf` 请求）
- [ ] 「全部 18 套」入口存在，套用生效（验证：点选新方案后字体/纸张变化）
- [ ] 下载进度提示出现并在完成/失败后消失（验证：DevTools 限速选 28MB 字体）

## 集成

- [ ] `asset://font/<id>` 全链路可用：清单 → 下载 → 校验 → 渲染（验证：选 04 后预览为吴嘉睿字迹）
- [ ] `asset://preset/<id>` 全链路可用（验证：精选条与全部方案各套一套并渲染成功）
- [ ] 默认字体仅在 Web 的 systemFonts 含默认 URI 时生效（验证：浏览器首开自动选 04）

## 编译与测试

- [ ] `cd web && pnpm typecheck && pnpm build` 通过
- [ ] `cd backend && go test ./internal/handwriting/api/...` 通过
- [ ] `python3 scripts/fonts/verify.py` 通过

## 端到端场景

- [ ] 场景 1：全新浏览器打开站点 → 直接输入文字 → 预览即用手写字体（零上传）
- [ ] 场景 2：选「云游体」→ 下载完成 → 导出 PDF，PDF 内嵌 YunYou 子集（验证：`pdffonts`）
- [ ] 场景 3：手选 05 后刷新仍为 05；清空字体后回落到 04
- [ ] 场景 4：断网/限速 → 出现可读错误与「重试」→ 恢复后重试成功
- [ ] 场景 5：构建产物不含字体（`dist` ≤3MB），10 款字体可经 CDN 取回且带正确 CORS/缓存头（验证：`du -sh dist`；`curl -I` 带 Referer 取回字体）
- [ ] 场景 7：非白名单 Referer 直取字体被 CDN 拒绝（验证：`curl -I` 不带 Referer 或伪造其他域名 → 403）
- [ ] 场景 6：替换字体文件并更新 `?v=<sha8>` 后旧缓存不再命中（验证：Network 重新下载）
