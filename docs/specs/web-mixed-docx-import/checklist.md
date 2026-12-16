# Web 混合填空模式 DOCX 导入修复 Checklist

> 每一项通过运行代码或观察行为验证，聚焦用户可观察结果。涉及浏览器的项目需在本地启动后端与前端 dev server 后，使用测试 DOCX 验证；测试文件使用临时文件，不提交仓库。

## 实现完整性

- [ ] Web WASM 解析器包含样式字体继承修复：导入仅由 `styles.xml` 的 `docDefaults` 或样式 `basedOn` 链声明字体的高亮 DOCX，未高亮 run 带有继承字体名，返回结果中的 `docFontFamily` 为该字体。（验证：通过 WASM 导入并在控制台检查返回的 `paragraphs[].runs[].style.fontFamily` 与 `docFontFamily`；同时 `.worktrees/web-mvp` 执行 `cargo test -p handwrite-sim --lib docx` 通过）
- [ ] 高亮/底纹识别正确：分别用 Word 高亮、run 级 `w:shd`、段落级 `w:shd` 标记的文字，混合模式分类为高亮手写角色（`printed=false, roleId>=2`）；未标记文字为印刷体（`roleId=1, printed=true`）。（验证：导入三种临时 DOCX，检查 run 分类及预览角色）
- [ ] 白色、空、`auto` 底纹被忽略，不触发混合模式；灰阶底纹文字按印刷体处理而非手写角色。（验证：构造白色底纹/灰阶底纹文档导入，前者不弹混合模式提示，后者灰阶文字仅参与印刷体分类）
- [ ] 近黑色正文处理正确：`#333333`/`#404040` 正文在有高亮填空的文档中保持印刷体；红色等其它彩色文字仍分配手写角色。（验证：导入包含 `#333333` 与红色文字的混合文档，观察预览与 run 分类）
- [ ] 文档无高亮/底纹/角色标记时不弹混合模式选项，全部 run 进入全文手写模式。（验证：导入纯正文 DOCX，观察无模式提示且全部手写渲染）
- [ ] Local Font Access 仅在混合模式且有打印体 run 时请求：用户确认混合模式后，支持的 Chromium 浏览器出现本机字体授权提示；纯手写导入与无打印体内容的文档不出现授权提示，也不调用 `queryLocalFonts`。（验证：在浏览器中分别执行上述导入，观察权限提示与调用时机）
- [ ] 本机字体匹配与读取成功时，Role 1 与每个打印体 run 的 `fontPath` 均为 `local-font://...` URI；不支持的浏览器、拒绝授权、无匹配或字体字节失败时均回退为 `asset://font/noto-serif-sc`。（验证：在 Chrome 授权与拒绝权限两种情况下导入同一文档，检查角色/run 的 `fontPath` 与渲染结果）
- [ ] 打印体不会回落到主手写字体：混合模式预览中未标记文字使用打印字形且不发生手写扰动，高亮文字仍使用手写字体与扰动。（验证：观察预览对比未标记与高亮区域；确保未标记字体与主字体不同）
- [ ] 内置 Noto Serif SC 通过独立 `printFonts` 清单提供，manifest 中包含 `noto-serif-sc` 条目且 `fileUrl`、`previewUrl`、`license`、`sha256`、`size` 完整；手写字体选择器只展示 `fonts` 列表，不出现“思源宋体 / Noto Serif SC”。（验证：请求 `/api/assets/manifest` 检查 `printFonts`；打开手写字体下拉检查不包含印刷兜底字体）
- [ ] `local-font://` 与 `asset://font/noto-serif-sc` 均可被 `readBytes` 读取并在导出时被 `collectAssetUris` 收集、上传、绑定；预加载的字体字节与预览读取的字节一致。（验证：执行一次混合文档 PDF 导出，检查导出请求/任务绑定的 assets 中包含对应字体 URI，且文件可成功生成）

## 集成

- [ ] `importDocx` 与 `importDocxToDraft` 两个导入入口均调用统一的印刷字体绑定逻辑，不再对打印体 run 使用手写字体匹配；Role 1 始终有非空 `fontPath`。（验证：分别触发常规导入与编辑草稿导入，检查两者混合模式结果与实际调用）
- [ ] 预览渲染链路支持新打印字体 URI：渲染 worker 通过 `putAsset` 收到打印字体字节并完成页面渲染，不出现字体缺失/回退主字体。（验证：浏览器导入后打开预览并检查渲染结果与控制台无错误）
- [ ] 导出链路无需新协议即可处理打印字体：`/api/v1/assets` 上传的字体类型为 `font`，`render-worker` 按 URI 精确重写 `fontPath` 后成功渲染导出文件。（验证：运行导出任务并查看任务状态为成功；后端任务日志/记录包含字体资产绑定）
- [ ] 后端字体 provider 启用时，`/api/assets/manifest` 的 `fonts` 可被数据库字体源替换，但 `printFonts` 仍保留内置 `noto-serif-sc`；`publicBase` 配置下 `printFonts` 的 URL 正确改写并可下载。（验证：`go test ./internal/handwriting/api/...` 中新增用例覆盖并通过）
- [ ] 纯手写模式与现有角色编辑/导出流程无回归：无标记 DOCX 导入后仍全手写；已有手写字体切换、角色设置与 PDF/PNG 导出正常。（验证：导入无标记 DOCX 后切换主手写字体并执行一次导出，结果成功且全手写）

## 编译与测试

- [ ] DOCX 解析核心测试通过，包含字体继承、底纹/段落底纹、近黑色与白色底纹忽略等新增用例。（验证：`.worktrees/web-mvp` 执行 `cargo test -p handwrite-sim --lib docx`）
- [ ] 共享类型与后端测试通过。（验证：`.worktrees/web-mvp` 执行 `cargo test -p handwrite-shared`；`Handwriting-sim-web/backend` 执行 `go build ./...` 与 `go test ./...`）
- [ ] 服务端渲染 worker 可编译。（验证：`Handwriting-sim-web/render-worker` 执行 `cargo check`）
- [ ] Web 类型检查与生产构建通过。（验证：`Handwriting-sim-web/web` 执行 `pnpm typecheck` 与 `pnpm build`）
- [ ] WASM 产物与源码一致：`web/src/wasm/pkg` 中的文件与 `.worktrees/web-mvp/crates/wasm/pkg` 重新构建产物一致。（验证：`cmp` 对比 5 个生成文件无差异）

## 端到端场景

- [ ] 场景 1（Chrome/Edge 授权本机字体）：导入含 `docDefaults`/样式字体、黄色高亮填空、近黑正文、未标记印刷正文的 DOCX → 选择混合模式 → 允许本机字体权限 → 未标记文字以匹配本机印刷字体（或回退字体）零扰动渲染，高亮文字以手写字形和扰动渲染；控制台无错误。
- [ ] 场景 2（拒绝授权/无匹配）：导入同一 DOCX 并拒绝本机字体权限（或在无对应本机字体环境）→ 导入成功不阻塞 → 未标记文字使用内置思源宋体渲染，仍保持印刷体外观，高亮文字手写。
- [ ] 场景 3（不支持浏览器降级）：在 Safari/Firefox 或通过删除/屏蔽 `window.queryLocalFonts` 模拟不支持 → 导入混合 DOCX 成功，Role 1 与打印体 run 均绑定 `asset://font/noto-serif-sc`，未标记文字不呈现为主手写字体。
- [ ] 场景 4（纯手写不授权）：导入无标记 DOCX 或选择纯手写模式 → 不出现本机字体权限提示、不触发字体读取 → 全文手写渲染；切换主手写字体后预览正常。
- [ ] 场景 5（预览与导出一致）：在场景 1 或场景 2 的混合文档上执行 PDF（及 PNG 如可用）导出 → 导出任务成功 → 导出文件中的印刷体字形与预览一致、未标记文字零扰动，且导出资产绑定包含实际使用的打印字体资源。
- [ ] 场景 6（异常回退）：模拟本机字体读取失败或返回非法字节（例如在控制台拦截 `blob()` 抛错）→ 再次导入混合 DOCX → 导入与混合分类不中断，打印体自动回退到内置思源宋体，预览无空白/崩溃。
- [ ] 场景 7（资源缓存）：同一会话内多次预览混合文档与再次导入使用同一字体 → 内置字体通过网络面板/缓存读取一次，已注册本机字体不重复读取 `blob()`，无重复下载。
