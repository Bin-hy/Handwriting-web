# 第三方开源许可说明（Web 端）

本文件记录 `web/` 引入的、需要随分发附带许可文本的第三方组件。完整许可原文保存在
`web/public/licenses/`，构建后会随站点一起发布。

## DOCX 编辑器（eigenpal/docx-editor）

- 项目：<https://github.com/eigenpal/docx-editor>
- 使用范围：仅使用 Apache-2.0 许可的编辑器核心与适配包：
  - `@docx-editor.dev/core`（Apache-2.0）
  - `@docx-editor.dev/vue`（Apache-2.0）
  - `@docx-editor.dev/i18n`（Apache-2.0）
  - `@docx-editor.dev/fonts`（Apache-2.0 AND OFL-1.1 AND LicenseRef-GUST-Font-License）
  - `@docx-editor.dev/fonts-cjk`（Apache-2.0 AND OFL-1.1）
- 未使用 EigenPal Pro 许可的模块：未安装、未引用 `@docx-editor.dev/pro`、
  `@docx-editor.dev/telemetry`、`@docx-editor.dev/editor-api`、`@docx-editor.dev/docx-to-pdf`
  （修订/批注/协作/PDF 导出等商业功能不启用）。
- 字体只通过 `packagedFonts()` 与 `cjkFonts()` 由本站同源分发，不启用 `googleFonts()` /
  `emojiFonts()`，不向第三方字体 CDN 发起请求。
- 许可原文与随包第三方声明见 `web/public/licenses/docx-editor/` 各子目录（`LICENSE`、
  `THIRD_PARTY_NOTICES.md`、`licenses/`）。

## 品牌标识字体

- 网站 Logo（`web/public/logo*.svg` 及 favicon）中的「手」「写」字形取自「演示秋鸿楷」
  （演示字体，免费商用），已转为矢量轮廓嵌入 SVG，不随站点分发字体文件；英文副标
  `HANDWRITING SIMULATOR` 取自系统字体 Avenir Next，同样仅以轮廓形式出现。
