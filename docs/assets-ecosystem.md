# 素材生态与采购指南

## 已内置

- 4 款 OFL 免费商用字体：马善政毛笔楷书、志莽行书、龙藏体、柳建毛草。
- 17 张纸张：A4 白纸/横线/方格、田字格、米字格、作文纸、康奈尔、点阵、试卷、复古信纸、错题本，以及项目原有纸张。
- 8 套精选方案：字体 + 纸张 + 版式一键套用。
- 清单接口：`/api/assets/manifest`；文件：`/api/assets/files/...`。

内置资产位于：

```
backend/internal/handwriting/assets/builtin/
├── fonts/<id>/{font.ttf,OFL.txt}
├── backgrounds/{paper.png,paper.thumb.png}
├── presets/<id>.json
└── manifest.json
```

## 淘宝采购方向

> 链接为淘宝搜索页，具体店铺/价格会变化；优先官方字库旗舰店并索要授权文件与发票。

### 字体

- [手写字体 · 商用 · 网页授权](https://s.taobao.com/search?q=%E6%89%8B%E5%86%99%E5%AD%97%E4%BD%93%20%E5%95%86%E7%94%A8%20%E7%BD%91%E9%A1%B5%E6%8E%88%E6%9D%83)
- [硬笔楷书 · 字库 · 商用](https://s.taobao.com/search?q=%E7%A1%AC%E7%AC%94%E6%A5%B7%E4%B9%A6%20%E5%AD%97%E5%BA%93%20%E5%95%86%E7%94%A8)
- [毛笔手写体 · 字库 · 商用](https://s.taobao.com/search?q=%E6%AF%9B%E7%AC%94%20%E6%89%8B%E5%86%99%E4%BD%93%20%E5%AD%97%E5%BA%93%20%E5%95%86%E7%94%A8)
- [方正字库官方旗舰店](https://s.taobao.com/search?q=%E6%96%B9%E6%AD%A3%E5%AD%97%E5%BA%93%20%E5%AE%98%E6%96%B9%E6%97%97%E8%88%B0%E5%BA%97)

采购时确认三件事：

1. **商用授权**：允许用于你销售的产品/服务。
2. **网页嵌入（Webfont）授权**：字体文件会通过网页下发到用户浏览器；只买“个人使用/桌面使用”不够。
3. **可再分发范围**：是否允许把字体文件放进你的私有对象存储/CDN；保留授权书、发票、授权期限与订单号。

### 纸张

- [A4 信纸 · 高清背景 · 商用](https://s.taobao.com/search?q=A4%20%E4%BF%A1%E7%BA%B8%20%E8%83%8C%E6%99%AF%20%E9%AB%98%E6%B8%85%20%E5%95%86%E7%94%A8)
- [田字格/米字格 · 练字纸 · 高清](https://s.taobao.com/search?q=%E7%94%B0%E5%AD%97%E6%A0%BC%20%E7%B1%B3%E5%AD%97%E6%A0%BC%20%E7%BB%83%E5%AD%97%E7%BA%B8%20%E9%AB%98%E6%B8%85)
- [康奈尔笔记模板 · 高清](https://s.taobao.com/search?q=%E5%BA%B7%E5%A5%88%E5%B0%94%E7%AC%94%E8%AE%B0%20%E6%A8%A1%E6%9D%BF%20%E9%AB%98%E6%B8%85)
- [复古牛皮纸信纸 · 高清](https://s.taobao.com/search?q=%E5%A4%8D%E5%8F%A4%20%E7%89%9B%E7%9A%AE%E7%BA%B8%20%E4%BF%A1%E7%BA%B8%20%E8%83%8C%E6%99%AF%20%E9%AB%98%E6%B8%85)

纸张优先选择：300 DPI、A4 竖版、无第三方商标/版权图案、允许商用。试卷/教材扫描件不要直接商用。

## 新增素材流程

### 1. 字体

```bash
ID=my-handwriting
NAME="我的手写体"
mkdir -p backend/internal/handwriting/assets/builtin/fonts/$ID
cp /path/to/font.ttf backend/internal/handwriting/assets/builtin/fonts/$ID/font.ttf
cp /path/to/LICENSE backend/internal/handwriting/assets/builtin/fonts/$ID/OFL.txt
```

在 `manifest.json` 的 `fonts` 里追加：

```json
{
  "id": "my-handwriting",
  "name": "我的手写体",
  "tags": ["手写", "商用", "已授权"],
  "fileUrl": "/api/assets/files/fonts/my-handwriting/font.ttf",
  "previewUrl": "",
  "license": {"name": "商业授权", "url": "https://你的授权页", "spdx": "LicenseRef-Proprietary"},
  "sha256": "<sha256sum>",
  "size": 1234567
}
```

### 2. 纸张

```bash
ID=my-paper
cp /path/to/paper.png backend/internal/handwriting/assets/builtin/backgrounds/$ID.png
sips -Z 480 -s format png backend/internal/handwriting/assets/builtin/backgrounds/$ID.png \
  --out backend/internal/handwriting/assets/builtin/backgrounds/$ID.thumb.png
```

`manifest.json` 的 `backgrounds` 追加 `id/name/category/tags/fileUrl/thumbUrl/width/height/sha256/size`。

### 3. 预设

在 `presets/<id>.json` 写一个 `UiParams`，字体用 `asset://font/<fontId>`，纸张用 `asset://image/<backgroundId>`；manifest 的 `presets` 追加：

```json
{"id":"my-preset","name":"我的方案","url":"/api/assets/files/presets/my-preset.json","tags":["推荐"],"fontId":"my-handwriting","backgroundId":"my-paper"}
```

### 4. 构建与验证

```bash
cd backend && go test ./internal/handwriting/api && go build ./...
cd ../web && VITE_API_BASE= pnpm build
```

启动后端后访问：

```bash
curl http://127.0.0.1:8082/api/assets/manifest
```

## 版本控制

- 素材与清单一起提交；一次采购/一组素材一个 commit。
- 商用字体文件只进私有仓库/私有对象存储，不要发公开仓库或公开 CDN。
- 清单 `version` 递增；删除素材前先确认预设不再引用。
- 字体/纸张的授权书与订单号单独归档，不写入公开仓库。
