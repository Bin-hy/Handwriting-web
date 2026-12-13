export const PREVIEW_WIDTH = 1120
export const PREVIEW_HEIGHT = 280

const SAMPLES = ['永字八法 春夏秋冬', 'Aa 123 期末复习']

let familySeq = 0

export async function sha256Hex(file: Blob): Promise<string> {
  const digest = await crypto.subtle.digest('SHA-256', await file.arrayBuffer())
  return Array.from(new Uint8Array(digest))
    .map((b) => b.toString(16).padStart(2, '0'))
    .join('')
}

export function fontContentType(filename: string): 'font/ttf' | 'font/otf' | null {
  const ext = filename.toLowerCase().split('.').pop()
  if (ext === 'ttf') return 'font/ttf'
  if (ext === 'otf') return 'font/otf'
  return null
}

async function loadFontFace(file: Blob): Promise<{ face: FontFace; family: string }> {
  const family = `font-sample-${Date.now()}-${familySeq++}`
  const face = new FontFace(family, await file.arrayBuffer())
  await face.load()
  document.fonts.add(face)
  return { face, family }
}

export async function renderFontPreview(file: Blob): Promise<Blob> {
  const { face, family } = await loadFontFace(file)
  try {
    const canvas = document.createElement('canvas')
    canvas.width = PREVIEW_WIDTH
    canvas.height = PREVIEW_HEIGHT
    const ctx = canvas.getContext('2d')
    if (!ctx) throw new Error('浏览器不支持 Canvas 渲染')

    ctx.fillStyle = '#ffffff'
    ctx.fillRect(0, 0, PREVIEW_WIDTH, PREVIEW_HEIGHT)
    ctx.fillStyle = '#1f2937'
    ctx.textAlign = 'center'
    ctx.textBaseline = 'middle'

    ctx.font = `64px "${family}"`
    ctx.fillText(SAMPLES[0], PREVIEW_WIDTH / 2, 108)
    ctx.font = `46px "${family}"`
    ctx.fillText(SAMPLES[1], PREVIEW_WIDTH / 2, 202)

    const blob = await new Promise<Blob | null>((resolve) => canvas.toBlob(resolve, 'image/png'))
    if (!blob) throw new Error('预览图生成失败')
    return blob
  } finally {
    document.fonts.delete(face)
  }
}
