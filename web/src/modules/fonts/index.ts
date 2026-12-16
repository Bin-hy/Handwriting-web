//! 共享字体模块：素材库字体清单/字节加载 + 本机字体访问与上传会话字体 + 字体名匹配。
//! 手写主站与 Word 编辑器两个模块只通过这里共用字体能力。

export * from "./assetFonts";
export * from "./fontMatch";
export * from "./localFonts";
