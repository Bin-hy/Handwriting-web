const FONT_ALIAS_GROUPS: string[][] = [
  ["仿宋", "fangsong", "仿宋_gb2312", "fangsong_gb2312", "simfang", "stfangsong", "华文仿宋"],
  ["楷体", "kaiti", "楷体_gb2312", "kaiti_gb2312", "simkai", "stkaiti", "kaitisc", "华文楷体"],
  ["微软雅黑", "microsoftyahei", "microsoftyaheiui", "yahei", "msyh"],
  ["宋体", "simsun", "新宋体", "nsimsun", "songtisc", "songti", "stsong", "华文宋体"],
  ["黑体", "simhei", "heitisc", "heiti", "stxihei", "stheitilight", "stheitimedium", "华文细黑", "华文黑体"],
  ["等线", "dengxian", "deng"],
  ["幼圆", "youyuan", "simyou"],
  ["隶书", "lisu", "simli", "stliti", "华文隶书"],
  ["华文行楷", "stxingkai", "xingkai"],
  ["华文中宋", "stzhongsong"],
  ["华文琥珀", "sthupo"],
  ["华文彩云", "stcaiyun"],
  ["华文新魏", "stxinwei"],
  ["方正舒体", "fzshuti", "fzstk"],
  ["方正姚体", "fzyaoti", "fzytk"],
  ["苹方", "pingfang", "pingfangsc"],
  ["思源黑体", "notosanssc", "notosanscjk", "notosans", "sourcehansanscn", "sourcehansans"],
  ["思源宋体", "notoserifsc", "notoserifcjk", "notoserif", "sourcehanserifcn", "sourcehanserif"],
  ["文泉驿微米黑", "wenquanyimicrohei", "wqymicrohei"],
  ["文泉驿正黑", "wenquanyizenhei", "wqyzenhei"],
  ["arial", "arialmt"],
  ["timesnewroman", "times", "timeroman"],
  ["calibri"],
  ["couriernew", "courier"],
  ["tahoma"],
  ["verdana"],
  ["segoeui", "segoe"],
];

export function normalizeFontStr(s: string): string {
  return s.toLowerCase().replace(/[\s\-_]/g, "").replace(/gb2312|regular|normal|bold|italic|ui|sc|light/g, "");
}

function compactFontStr(s: string): string {
  return s.toLowerCase().replace(/[\s\-_]/g, "");
}

/** 智能模糊匹配字体（支持中英文别名、简写及规范化匹配） */
export function matchFontItem<T>(
  fontName: string | null | undefined,
  items: T[],
  fieldsOf: (item: T) => string[],
): T | undefined {
  if (!fontName || !fontName.trim() || items.length === 0) return undefined;
  const raw = fontName.trim();
  const rawLower = raw.toLowerCase();
  const rawNorm = compactFontStr(rawLower);

  // 1. 尝试完全/规范化精确匹配
  let found = items.find((item) =>
    fieldsOf(item).some((field) => {
      const lower = field.toLowerCase();
      return lower === rawLower || compactFontStr(lower) === rawNorm;
    }),
  );
  if (found) return found;

  // 2. 尝试别名组匹配
  for (const group of FONT_ALIAS_GROUPS) {
    const matchesInput = group.some(
      (alias) =>
        rawNorm === alias ||
        rawNorm.includes(alias) ||
        alias.includes(rawNorm) ||
        normalizeFontStr(raw) === normalizeFontStr(alias),
    );
    if (matchesInput) {
      for (const alias of group) {
        found = items.find((item) =>
          fieldsOf(item).some((field) => compactFontStr(field).includes(alias)),
        );
        if (found) return found;
      }
    }
  }

  // 3. 包含关系模糊匹配
  const stripped = normalizeFontStr(raw);
  if (stripped.length >= 2) {
    found = items.find((item) =>
      fieldsOf(item).some((field) => {
        const normalized = normalizeFontStr(field);
        return (
          normalized.length > 0 &&
          (normalized.includes(stripped) || stripped.includes(normalized))
        );
      }),
    );
    if (found) return found;
  }

  return undefined;
}
