package fontcat

import "sort"

// Preset IDs and their font bindings, mirrored from the embedded Web manifest.
// Changing the curated presets requires updating this table too; the unit test
// compares both sources.
var presetFonts = map[string]string{
	"tian-zuowen":      "tian-yingzhang-kai",
	"pang-letter":      "pang-zhonghua-xingshu",
	"zhutao-grid":      "fangzheng-zhutao",
	"wujiarui-a4":      "zhongqi-wujiarui",
	"qianrou-letter":   "qianrou",
	"yunyou-vintage":   "yunyou",
	"yafeng-cornell":   "huakang-yafeng",
	"xiaoxue-tianzige": "zhulang-xiaoxue",
	"jiashu-solid":     "hanyi-jiashu",
	"momo-a4":          "momo-xinjian",
	"ma-composition":   "ma-shan-zheng",
	"ma-a4white":       "ma-shan-zheng",
	"ma-cornell":       "ma-shan-zheng",
	"zhi-letter":       "zhi-mang-xing",
	"zhi-wrongbook":    "zhi-mang-xing",
	"long-exam":        "long-cang",
	"long-tianzige":    "long-cang",
	"liu-vintage":      "liu-jian-mao-cao",
}

var fontPresets = buildFontPresets()

func buildFontPresets() map[string][]string {
	out := make(map[string][]string)
	for presetID, fontID := range presetFonts {
		out[fontID] = append(out[fontID], presetID)
	}
	for fontID := range out {
		sort.Strings(out[fontID])
	}
	return out
}

func ReferencedPresets(fontID string) []string {
	ids := fontPresets[fontID]
	out := make([]string, len(ids))
	copy(out, ids)
	return out
}
