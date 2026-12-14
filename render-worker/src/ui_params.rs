//! 前端 UiParams ↔ 引擎参数的映射层。
//!
//! 与核心仓库 `crates/api/src/params.rs` 同源复制：部署镜像检出的 core 分支
//! （`CORE_REF`）不含 `crates/api`，worker 需自带该转换。

use handwrite_sim::core::models::{
    self, Align, HandwritingParams, HandwritingRole, MiswriteMode, Paragraph, StrikeoutStyle,
    TextRegion, TextRun, TextRunStyle,
};
use handwrite_sim::core::shapes::{ShapeKind, ShapeSpec};
use serde::{Deserialize, Serialize};

/// WORD JOINER 移除，NBSP/FFA0 还原普通空格。
fn clean_text(s: &str) -> String {
    s.replace('\u{2060}', "")
        .replace(['\u{00a0}', '\u{ffa0}'], " ")
}

#[derive(Serialize, Deserialize, Clone, Debug, Default, PartialEq)]
#[serde(rename_all = "camelCase", default)]
pub struct UiTextRunStyle {
    pub role_id: u32,
    pub highlight: Option<String>,
    pub font_path: Option<String>,
    pub font_family: Option<String>,
    pub font_size: Option<f32>,
    pub fill: Option<String>, // #RRGGBB
    pub printed: bool,
}

impl From<&TextRunStyle> for UiTextRunStyle {
    fn from(s: &TextRunStyle) -> Self {
        Self {
            role_id: s.role_id,
            highlight: s.highlight.clone(),
            font_path: s.font_path.clone(),
            font_family: s.font_family.clone(),
            font_size: s.font_size,
            fill: s
                .fill
                .map(|c| format!("#{:02x}{:02x}{:02x}", c[0], c[1], c[2])),
            printed: s.printed,
        }
    }
}

#[derive(Serialize, Deserialize, Clone, Debug, Default, PartialEq)]
#[serde(rename_all = "camelCase", default)]
pub struct UiTextRun {
    pub text: String,
    pub style: UiTextRunStyle,
}

impl From<&TextRun> for UiTextRun {
    fn from(r: &TextRun) -> Self {
        Self {
            text: r.text.clone(),
            style: UiTextRunStyle::from(&r.style),
        }
    }
}

#[derive(Serialize, Deserialize, Clone, Debug, Default, PartialEq)]
#[serde(rename_all = "camelCase", default)]
pub struct UiParagraph {
    pub text: String,
    /// 0 左对齐 / 1 居中 / 2 右对齐
    pub align: i32,
    /// 首行缩进（字符数 em；0 = 不缩进），渲染时 × 字号换算像素
    pub indent_em: f32,
    #[serde(default)]
    pub runs: Vec<UiTextRun>,
}

#[derive(Serialize, Deserialize, Clone, Debug, Default, PartialEq)]
#[serde(rename_all = "camelCase", default)]
pub struct UiHandwritingRole {
    pub id: u32,
    pub name: String,
    pub highlight: Option<String>,
    pub font_path: String,
    pub printed: bool,
    pub font_size: Option<f32>,
    pub fill: Option<String>, // #RRGGBB
    pub word_spacing: Option<f32>,
    pub line_spacing: Option<f32>,
    pub font_size_sigma: Option<f32>,
    pub word_spacing_sigma: Option<f32>,
    pub line_spacing_sigma: Option<f32>,
    pub perturb_x_sigma: Option<f32>,
    pub perturb_y_sigma: Option<f32>,
    pub perturb_theta_sigma: Option<f32>,
    pub miswrite_rate: Option<f32>,
    pub miswrite_strikeout_style_index: Option<i32>,
}

#[derive(Serialize, Deserialize, Clone, Debug, Default, PartialEq)]
#[serde(rename_all = "camelCase", default)]
pub struct UiRegion {
    /// 背景原始像素坐标
    pub x: i32,
    pub y: i32,
    pub w: i32,
    pub h: i32,
    /// 区域文字（空文字区域会被前端拒绝提交）
    pub text: String,
    /// 绑定的角色 ID（0 为默认角色）
    #[serde(default)]
    pub role_id: u32,
    /// 绑定的高亮颜色名称（如 "yellow", "cyan", "pink", None = 无高亮）
    #[serde(default)]
    pub highlight: Option<String>,
    /// 打印字体路径（空 = 使用主字体）
    pub font_path: String,
    /// true = 打印体（无笔画扰动、排版规整）
    pub printed: bool,
    /// 区域字号（0 = 跟随主设置）
    pub font_size: i32,
    /// 所在页（1 基）
    pub page: i32,
    /// 所属表格序号（1 基；None = 非表格区域）
    #[serde(default)]
    pub table_index: Option<u32>,
    /// 对齐方式：0 左 / 1 中 / 2 右
    pub align: i32,
    /// 首行缩进（字符数 em）
    pub indent_em: f32,
    /// 区域内各段落排版信息（各段独立设置对齐与缩进）
    pub paragraphs: Vec<UiParagraph>,

    // ---- 逐区域覆盖项（None = 跟随主设置）----
    pub word_spacing: Option<f32>,
    pub line_spacing: Option<f32>,
    pub font_size_sigma: Option<f32>,
    pub word_spacing_sigma: Option<f32>,
    pub line_spacing_sigma: Option<f32>,
    pub perturb_x_sigma: Option<f32>,
    pub perturb_y_sigma: Option<f32>,
    pub perturb_theta_sigma: Option<f32>,
    /// 错字率 0~1
    pub miswrite_rate: Option<f32>,
    /// 涂改方式索引（0 单横线 / 1 双横线 / 2 斜线 / 3 叉号）；None = 跟随主设置
    pub miswrite_strikeout_style_index: Option<i32>,
    /// 文字颜色 #RRGGBB；None = 跟随主设置
    pub fill: Option<String>,
    /// 区域上边距
    pub margin_top: Option<f32>,
    /// 区域下边距
    pub margin_bottom: Option<f32>,
    /// 区域左边距
    pub margin_left: Option<f32>,
    /// 区域右边距
    pub margin_right: Option<f32>,
}

fn strikeout_style_opt(idx: i32) -> Option<StrikeoutStyle> {
    (idx >= 0).then(|| strikeout_style_of(idx))
}

impl From<&TextRegion> for UiRegion {
    fn from(r: &TextRegion) -> Self {
        Self {
            x: r.x,
            y: r.y,
            w: r.w,
            h: r.h,
            text: r.text.clone(),
            role_id: r.role_id,
            highlight: r.highlight.clone(),
            font_path: r.font_path.clone(),
            printed: r.printed,
            font_size: r.font_size,
            page: r.page,
            table_index: r.table_index,
            align: r.align,
            indent_em: r.indent_em,
            paragraphs: r
                .paragraphs
                .iter()
                .map(|p| UiParagraph {
                    text: p.text.clone(),
                    align: match p.align {
                        Align::Center => 1,
                        Align::Right => 2,
                        _ => 0,
                    },
                    indent_em: if r.font_size > 0 {
                        p.first_line_indent / r.font_size as f32
                    } else {
                        0.0
                    },
                    runs: p.runs.iter().map(UiTextRun::from).collect(),
                })
                .collect(),
            word_spacing: r.word_spacing,
            line_spacing: r.line_spacing,
            font_size_sigma: r.font_size_sigma,
            word_spacing_sigma: r.word_spacing_sigma,
            line_spacing_sigma: r.line_spacing_sigma,
            perturb_x_sigma: r.perturb_x_sigma,
            perturb_y_sigma: r.perturb_y_sigma,
            perturb_theta_sigma: r.perturb_theta_sigma,
            miswrite_rate: r.miswrite_rate,
            miswrite_strikeout_style_index: r.miswrite_strikeout_style.map(|s| match s {
                StrikeoutStyle::Line => 0,
                StrikeoutStyle::DoubleLine => 1,
                StrikeoutStyle::Slash => 2,
                StrikeoutStyle::Cross => 3,
            }),
            fill: r
                .fill
                .map(|c| format!("#{:02x}{:02x}{:02x}", c[0], c[1], c[2])),
            margin_top: r.margin_top,
            margin_bottom: r.margin_bottom,
            margin_left: r.margin_left,
            margin_right: r.margin_right,
        }
    }
}

/// 前端图形标注镜像（camelCase JSON，与 `UiRegion` 同风格）。
///
/// 与 core `ShapeSpec` 的差异只有两处（见冻结契约 §1/§3）：
/// - `kind` 用扁平字符串 id（`"brace_left"` 等），core 元组变体由 `from_id` 映射；
/// - `fill` 用 `"#RRGGBB"` 字符串，`None`/空 = 跟随主墨色。
#[derive(Serialize, Deserialize, Clone, Debug, PartialEq)]
#[serde(rename_all = "camelCase", default)]
pub struct UiShape {
    /// 图元 id：line/arrow/polyline/rect/ellipse/triangle/
    /// brace_left/brace_right/bracket_left/bracket_right/check/underline
    pub kind: String,
    /// 所在页（1 基）
    pub page: i32,
    /// 背景原始像素包围盒（允许负宽高，后端归一化）
    pub x: f32,
    pub y: f32,
    pub w: f32,
    pub h: f32,
    /// 显式顶点（line/arrow 至少两点；背景原始像素）
    #[serde(default)]
    pub points: Vec<[f32; 2]>,
    /// 线宽（原始像素）
    pub thickness: f32,
    /// 手绘抖动幅度（原始像素，0 = 直尺）
    pub jitter: f32,
    /// 实心（rect/ellipse/triangle 生效）
    pub filled: bool,
    /// "#RRGGBB"；null/缺省 = 跟随主墨色
    #[serde(default)]
    pub fill: Option<String>,
    /// 每图形随机种子
    pub seed: u64,
}

impl Default for UiShape {
    /// 缺省值对齐 core `ShapeSpec::new`：第 1 页、2.4px、1.4px 抖动；
    /// `kind` 为空字符串 → 转换时按未知类型跳过，不会画错东西。
    fn default() -> Self {
        Self {
            kind: String::new(),
            page: 1,
            x: 0.0,
            y: 0.0,
            w: 0.0,
            h: 0.0,
            points: Vec::new(),
            thickness: 2.4,
            jitter: 1.4,
            filled: false,
            fill: None,
            seed: 1,
        }
    }
}

#[derive(Serialize, Deserialize, Clone, Debug, PartialEq)]
#[serde(rename_all = "camelCase", default)]
pub struct UiParams {
    pub font_path: String,
    pub background_path: String,
    /// 多页文档底图（PDF/DOCX 导入的逐页 PNG 绝对路径）；背景被手动改走后前端清空
    pub background_pages: Vec<String>,
    pub font_size: f32,
    pub word_spacing: f32,
    pub line_spacing: f32,
    pub word_spacing_sigma: f32,
    pub line_spacing_sigma: f32,
    pub font_size_sigma: f32,
    pub perturb_x_sigma: f32,
    pub perturb_y_sigma: f32,
    pub perturb_theta_sigma: f32,
    pub margin_top: f32,
    pub margin_bottom: f32,
    pub margin_left: f32,
    pub margin_right: f32,
    /// 纸张物理尺寸（PDF 导出用；缺省 = 按像素推导）
    pub paper_width_mm: Option<f32>,
    pub paper_height_mm: Option<f32>,
    /// #RRGGBB 文字颜色
    pub fill: String,
    /// 错字率 0~1（前端以百分比显示）
    pub miswrite_rate: f32,
    /// 0 右上方重写 / 1 后文重写
    pub miswrite_mode_index: i32,
    /// 0 单横线 / 1 双横线 / 2 斜线 / 3 叉号
    pub miswrite_strikeout_style_index: i32,
    /// 纯文本模式内容（paragraphs 为空时的回退路径）
    pub text: String,
    pub paragraphs: Vec<UiParagraph>,
    pub regions: Vec<UiRegion>,
    #[serde(default)]
    pub shapes: Vec<UiShape>,
    #[serde(default)]
    pub roles: Vec<UiHandwritingRole>,
    pub end_chars: String,
    pub start_chars: String,
    /// 边界提示叠加（仅预览，不进导出/PDF）
    pub bounds_visible: bool,
    pub bounds_color: String,
    /// 是否把 `$…$` / `$$…$$` 识别为公式（缺省视为开启，旧工程文件不带该字段）
    pub math_enabled: bool,
}

impl Default for UiParams {
    fn default() -> Self {
        let d = HandwritingParams::default();
        Self {
            font_path: String::new(),
            background_path: String::new(),
            background_pages: Vec::new(),
            font_size: d.font_size,
            word_spacing: d.word_spacing,
            line_spacing: d.line_spacing,
            word_spacing_sigma: d.word_spacing_sigma,
            line_spacing_sigma: d.line_spacing_sigma,
            font_size_sigma: d.font_size_sigma,
            perturb_x_sigma: d.perturb_x_sigma,
            perturb_y_sigma: d.perturb_y_sigma,
            perturb_theta_sigma: d.perturb_theta_sigma,
            margin_top: d.top_margin,
            margin_bottom: d.bottom_margin,
            margin_left: d.left_margin,
            margin_right: d.right_margin,
            paper_width_mm: None,
            paper_height_mm: None,
            fill: "#000000".into(),
            miswrite_rate: d.miswrite_rate,
            miswrite_mode_index: 0,
            miswrite_strikeout_style_index: 0,
            text: String::new(),
            paragraphs: Vec::new(),
            regions: Vec::new(),
            shapes: Vec::new(),
            roles: Vec::new(),
            end_chars: d.end_chars,
            start_chars: d.start_chars,
            bounds_visible: false,
            bounds_color: "#4ca6a6".into(),
            math_enabled: d.math_enabled,
        }
    }
}

fn align_of(idx: i32) -> Align {
    match idx {
        1 => Align::Center,
        2 => Align::Right,
        _ => Align::Left,
    }
}

fn miswrite_mode_of(idx: i32) -> MiswriteMode {
    match idx {
        1 => MiswriteMode::Rewrite,
        _ => MiswriteMode::Above,
    }
}

fn strikeout_style_of(idx: i32) -> StrikeoutStyle {
    match idx {
        1 => StrikeoutStyle::DoubleLine,
        2 => StrikeoutStyle::Slash,
        3 => StrikeoutStyle::Cross,
        _ => StrikeoutStyle::Line,
    }
}

impl UiParams {
    /// 转换为引擎参数。只做映射，不做校验（校验由调用方 validate_with 完成），
    /// 颜色解析失败返回可读错误。
    pub fn to_handwriting_params(&self) -> Result<HandwritingParams, String> {
        let font_path = self.font_path.trim().to_string();
        let background_path = self.background_path.trim().to_string();
        let background_pages = self.background_pages.clone();
        let fill = models::parse_color(self.fill.trim()).map_err(|e| format!("文字颜色：{e}"))?;
        let mut text = clean_text(&self.text);

        // 角色转换
        let roles = self
            .roles
            .iter()
            .enumerate()
            .map(|(i, r)| -> Result<HandwritingRole, String> {
                let fill = match &r.fill {
                    Some(hex) if !hex.trim().is_empty() => Some(
                        models::parse_color(hex.trim())
                            .map_err(|e| format!("角色 {} 文字颜色：{e}", i + 1))?,
                    ),
                    _ => None,
                };
                Ok(HandwritingRole {
                    id: r.id,
                    name: r.name.trim().to_string(),
                    highlight: r.highlight.clone(),
                    font_path: r.font_path.trim().to_string(),
                    printed: r.printed,
                    font_size: r.font_size,
                    fill,
                    word_spacing: r.word_spacing,
                    line_spacing: r.line_spacing,
                    font_size_sigma: r.font_size_sigma,
                    word_spacing_sigma: r.word_spacing_sigma,
                    line_spacing_sigma: r.line_spacing_sigma,
                    perturb_x_sigma: r.perturb_x_sigma,
                    perturb_y_sigma: r.perturb_y_sigma,
                    perturb_theta_sigma: r.perturb_theta_sigma,
                    miswrite_rate: r.miswrite_rate,
                    miswrite_strikeout_style: r
                        .miswrite_strikeout_style_index
                        .and_then(strikeout_style_opt),
                })
            })
            .collect::<Result<Vec<_>, String>>()?;

        // 段落路径：非空即走段落（单段无格式的回退由前端负责——它只填 text）
        let paragraphs = self
            .paragraphs
            .iter()
            .filter(|row| {
                !clean_text(&row.text).trim().is_empty()
                    || row
                        .runs
                        .iter()
                        .any(|r| !clean_text(&r.text).trim().is_empty())
            })
            .map(|row| -> Result<Paragraph, String> {
                let runs: Result<Vec<TextRun>, String> = row
                    .runs
                    .iter()
                    .map(|r| {
                        let fill = match &r.style.fill {
                            Some(hex) if !hex.trim().is_empty() => Some(
                                models::parse_color(hex.trim())
                                    .map_err(|e| format!("段落片段文字颜色：{e}"))?,
                            ),
                            _ => None,
                        };
                        Ok(TextRun {
                            text: clean_text(&r.text),
                            style: TextRunStyle {
                                role_id: r.style.role_id,
                                highlight: r.style.highlight.clone(),
                                font_path: r
                                    .style
                                    .font_path
                                    .clone()
                                    .filter(|s| !s.trim().is_empty()),
                                font_family: r
                                    .style
                                    .font_family
                                    .clone()
                                    .filter(|s| !s.trim().is_empty()),
                                font_size: r.style.font_size,
                                fill,
                                printed: r.style.printed,
                            },
                        })
                    })
                    .collect();
                let runs = runs?;
                let text = if row.text.is_empty() && !runs.is_empty() {
                    runs.iter().map(|r| r.text.as_str()).collect()
                } else {
                    clean_text(&row.text)
                };
                Ok(Paragraph {
                    text,
                    align: align_of(row.align),
                    first_line_indent: row.indent_em * self.font_size,
                    font_family: None,
                    runs,
                })
            })
            .collect::<Result<Vec<_>, String>>()?;
        if !paragraphs.is_empty() {
            text.clear(); // 段落模式优先
        }
        let regions = self
            .regions
            .iter()
            .map(|r| -> Result<TextRegion, String> {
                let fill = match &r.fill {
                    Some(hex) if !hex.trim().is_empty() => Some(
                        models::parse_color(hex.trim())
                            .map_err(|e| format!("区域文字颜色：{e}"))?,
                    ),
                    _ => None,
                };
                let region_fs = if r.font_size > 0 {
                    r.font_size as f32
                } else {
                    self.font_size
                };
                let region_paras: Vec<Paragraph> = r
                    .paragraphs
                    .iter()
                    .filter(|row| {
                        !clean_text(&row.text).trim().is_empty()
                            || row
                                .runs
                                .iter()
                                .any(|r| !clean_text(&r.text).trim().is_empty())
                    })
                    .map(|row| -> Result<Paragraph, String> {
                        let runs: Result<Vec<TextRun>, String> = row
                            .runs
                            .iter()
                            .map(|r| {
                                let fill = match &r.style.fill {
                                    Some(hex) if !hex.trim().is_empty() => Some(
                                        models::parse_color(hex.trim())
                                            .map_err(|e| format!("区域段落片段文字颜色：{e}"))?,
                                    ),
                                    _ => None,
                                };
                                Ok(TextRun {
                                    text: clean_text(&r.text),
                                    style: TextRunStyle {
                                        role_id: r.style.role_id,
                                        highlight: r.style.highlight.clone(),
                                        font_path: r
                                            .style
                                            .font_path
                                            .clone()
                                            .filter(|s| !s.trim().is_empty()),
                                        font_family: r
                                            .style
                                            .font_family
                                            .clone()
                                            .filter(|s| !s.trim().is_empty()),
                                        font_size: r.style.font_size,
                                        fill,
                                        printed: r.style.printed,
                                    },
                                })
                            })
                            .collect();
                        let runs = runs?;
                        let text = if row.text.is_empty() && !runs.is_empty() {
                            runs.iter().map(|r| r.text.as_str()).collect()
                        } else {
                            clean_text(&row.text)
                        };
                        Ok(Paragraph {
                            text,
                            align: align_of(row.align),
                            first_line_indent: row.indent_em * region_fs,
                            font_family: None,
                            runs,
                        })
                    })
                    .collect::<Result<Vec<_>, String>>()?;
                Ok(TextRegion {
                    x: r.x,
                    y: r.y,
                    w: r.w,
                    h: r.h,
                    text: r.text.trim().to_string(),
                    role_id: r.role_id,
                    highlight: r.highlight.clone(),
                    font_path: r.font_path.trim().to_string(),
                    printed: r.printed,
                    font_size: r.font_size,
                    page: r.page.max(1),
                    table_index: r.table_index,
                    align: r.align,
                    indent_em: r.indent_em,
                    paragraphs: region_paras,
                    word_spacing: r.word_spacing,
                    line_spacing: r.line_spacing,
                    font_size_sigma: r.font_size_sigma,
                    word_spacing_sigma: r.word_spacing_sigma,
                    line_spacing_sigma: r.line_spacing_sigma,
                    perturb_x_sigma: r.perturb_x_sigma,
                    perturb_y_sigma: r.perturb_y_sigma,
                    perturb_theta_sigma: r.perturb_theta_sigma,
                    miswrite_rate: r.miswrite_rate,
                    miswrite_strikeout_style: r
                        .miswrite_strikeout_style_index
                        .and_then(strikeout_style_opt),
                    fill,
                    margin_top: r.margin_top,
                    margin_bottom: r.margin_bottom,
                    margin_left: r.margin_left,
                    margin_right: r.margin_right,
                })
            })
            .collect::<Result<Vec<_>, String>>()?;

        // 图形标注：`kind` 无法识别的整条跳过（不画错东西），其余照常；
        // `fill` 解析失败按 None（跟随主墨色）处理，不整体报错（冻结契约 §3）。
        let shapes: Vec<ShapeSpec> = self
            .shapes
            .iter()
            .filter_map(|s| {
                let kind = ShapeKind::from_id(s.kind.trim())?;
                let fill = s
                    .fill
                    .as_deref()
                    .map(str::trim)
                    .filter(|hex| !hex.is_empty())
                    .and_then(|hex| models::parse_color(hex).ok());
                Some(ShapeSpec {
                    kind,
                    page: s.page.max(1),
                    x: s.x,
                    y: s.y,
                    w: s.w,
                    h: s.h,
                    points: s.points.clone(),
                    thickness: s.thickness,
                    fill,
                    jitter: s.jitter,
                    seed: s.seed,
                    filled: s.filled,
                })
            })
            .collect();

        let mut params = HandwritingParams {
            font_path,
            background_path,
            background_pages,
            fill,
            text,
            roles,
            paragraphs,
            regions,
            shapes,
            font_size: self.font_size,
            word_spacing: self.word_spacing,
            line_spacing: self.line_spacing,
            left_margin: self.margin_left,
            right_margin: self.margin_right,
            top_margin: self.margin_top,
            bottom_margin: self.margin_bottom,
            word_spacing_sigma: self.word_spacing_sigma,
            line_spacing_sigma: self.line_spacing_sigma,
            font_size_sigma: self.font_size_sigma,
            perturb_x_sigma: self.perturb_x_sigma,
            perturb_y_sigma: self.perturb_y_sigma,
            perturb_theta_sigma: self.perturb_theta_sigma,
            miswrite_rate: self.miswrite_rate,
            miswrite_rewrite_mode: miswrite_mode_of(self.miswrite_mode_index),
            miswrite_strikeout_style: strikeout_style_of(self.miswrite_strikeout_style_index),
            end_chars: self.end_chars.clone(),
            start_chars: self.start_chars.clone(),
            math_enabled: self.math_enabled,
            ..Default::default()
        };
        apply_paper_size(&mut params, self.paper_width_mm, self.paper_height_mm)?;
        Ok(params)
    }
}

/// 纸张尺寸字段只在较新的 core 分支上存在；用 JSON 往返写入，
/// 旧分支会忽略这两个键。
fn apply_paper_size(
    params: &mut HandwritingParams,
    width: Option<f32>,
    height: Option<f32>,
) -> Result<(), String> {
    if width.is_none() && height.is_none() {
        return Ok(());
    }
    let mut value = serde_json::to_value(&*params).map_err(|e| e.to_string())?;
    let Some(obj) = value.as_object_mut() else {
        return Err("参数序列化失败".into());
    };
    if let Some(w) = width {
        obj.insert("paper_width_mm".into(), w.into());
    }
    if let Some(h) = height {
        obj.insert("paper_height_mm".into(), h.into());
    }
    *params = serde_json::from_value(value).map_err(|e| e.to_string())?;
    Ok(())
}
