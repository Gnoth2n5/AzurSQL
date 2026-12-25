export const MAX_HTML_TABLE_ROWS = 1000
export const MAX_IMAGE_TABLE_ROWS = 100
export const MAX_IMAGE_TABLE_COLS = 30

export interface TableCopyInput {
  headers: string[]
  rows: string[][]
  numericCols: boolean[]
}

function escapeHtml(s: string): string {
  return s
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;')
    .replace(/\r\n|\r|\n/g, '<br>')
}

function cleanSingleLine(s: string): string {
  return s.replace(/[\r\n\t]+/g, ' ')
}

function isSafeExcelNumber(raw: string, isNumCol: boolean): boolean {
  if (!isNumCol) return false
  const trimmed = raw.trim()
  if (!/^-?\d+(\.\d+)?$/.test(trimmed)) return false
  const unsigned = trimmed.replace(/^-/, '')
  if (/^0\d/.test(unsigned)) return false
  const digitsOnly = unsigned.replace('.', '')
  return digitsOnly.length <= 15
}

export function buildExcelHtmlAndTsv(input: TableCopyInput): { html: string; tsv: string } {
  const { headers, rows, numericCols } = input
  const tsvLines: string[] = [headers.map(cleanSingleLine).join('\t')]
  for (const row of rows) {
    tsvLines.push(row.map(cleanSingleLine).join('\t'))
  }
  const tsv = tsvLines.join('\n')

  const thStyle =
    'border:1px solid #c9d1d9;background:#eef2f6;color:#1f2328;font-weight:600;padding:4px 8px;text-align:left;white-space:nowrap;'
  const thHtml = headers.map((h) => `<th style="${thStyle}">${escapeHtml(h)}</th>`).join('')

  const bodyRowsHtml = rows
    .map((row, rIdx) => {
      const bg = rIdx % 2 === 1 ? '#f8fafc' : '#ffffff'
      const tds = headers
        .map((_, cIdx) => {
          const val = row[cIdx] ?? ''
          const safeNum = isSafeExcelNumber(val, Boolean(numericCols[cIdx]))
          const tdStyle = safeNum
            ? `border:1px solid #d0d7de;background:${bg};padding:4px 8px;vertical-align:top;white-space:nowrap;text-align:right;`
            : `border:1px solid #d0d7de;background:${bg};padding:4px 8px;vertical-align:top;white-space:nowrap;text-align:left;mso-number-format:'\\@';`
          return `<td style="${tdStyle}">${escapeHtml(val)}</td>`
        })
        .join('')
      return `<tr>${tds}</tr>`
    })
    .join('')

  const html =
    `<html><head><meta charset="utf-8"></head><body><!--StartFragment-->` +
    `<table style="border-collapse:collapse;font-family:Calibri,&quot;Segoe UI&quot;,Arial,sans-serif;font-size:11pt;color:#1f2328;">` +
    `<thead><tr>${thHtml}</tr></thead><tbody>${bodyRowsHtml}</tbody></table>` +
    `<!--EndFragment--></body></html>`

  return { html, tsv }
}

export async function writeExcelTableToClipboard(input: TableCopyInput): Promise<void> {
  const { html, tsv } = buildExcelHtmlAndTsv(input)
  if (typeof ClipboardItem !== 'undefined' && navigator.clipboard?.write) {
    await navigator.clipboard.write([
      new ClipboardItem({
        'text/html': new Blob([html], { type: 'text/html' }),
        'text/plain': new Blob([tsv], { type: 'text/plain' })
      })
    ])
    return
  }
  await navigator.clipboard.writeText(tsv)
}

function truncateForCanvas(s: string): string {
  const cleaned = cleanSingleLine(s)
  return cleaned.length > 80 ? cleaned.slice(0, 79) + '…' : cleaned
}

function fitTextWithEllipsis(ctx: CanvasRenderingContext2D, text: string, maxWidth: number): string {
  if (ctx.measureText(text).width <= maxWidth) return text
  const ell = '…'
  const ellW = ctx.measureText(ell).width
  if (ellW >= maxWidth) return ell
  let lo = 0
  let hi = text.length
  while (lo < hi) {
    const mid = Math.ceil((lo + hi) / 2)
    if (ctx.measureText(text.slice(0, mid)).width + ellW <= maxWidth) {
      lo = mid
    } else {
      hi = mid - 1
    }
  }
  return text.slice(0, lo) + ell
}

export async function renderTableToPngBlob(input: TableCopyInput): Promise<Blob> {
  const { headers, rows, numericCols } = input
  const padX = 10
  const hdrH = 28
  const rowH = 26
  const minColW = 48
  const maxColW = 320
  const bodyFont = '12px "Segoe UI", Consolas, Arial, sans-serif'
  const hdrFont = '600 12px "Segoe UI", Consolas, Arial, sans-serif'

  const measureCanvas = document.createElement('canvas')
  const mctx = measureCanvas.getContext('2d')
  if (!mctx) {
    throw new Error('Canvas 2D context unavailable.')
  }

  const cleanHeaders = headers.map(truncateForCanvas)
  const cleanRows = rows.map((r) => headers.map((_, c) => truncateForCanvas(r[c] ?? '')))

  const colW = headers.map((_, c) => {
    mctx.font = hdrFont
    let w = mctx.measureText(cleanHeaders[c]).width + padX * 2
    mctx.font = bodyFont
    for (const r of cleanRows) {
      const cw = mctx.measureText(r[c]).width + padX * 2
      if (cw > w) w = cw
    }
    return Math.ceil(Math.min(maxColW, Math.max(minColW, w)))
  })

  const totalW = colW.reduce((sum, w) => sum + w, 0) + 1
  const totalH = hdrH + cleanRows.length * rowH + 1
  const scale = totalW * 2 > 8192 || totalH * 2 > 8192 ? 1 : 2

  const canvas = document.createElement('canvas')
  canvas.width = totalW * scale
  canvas.height = totalH * scale
  const ctx = canvas.getContext('2d')
  if (!ctx) {
    throw new Error('Canvas 2D context unavailable.')
  }
  ctx.scale(scale, scale)

  // Base background
  ctx.fillStyle = '#ffffff'
  ctx.fillRect(0, 0, totalW, totalH)

  // Header fill
  ctx.fillStyle = '#eef2f6'
  ctx.fillRect(0.5, 0.5, totalW - 1, hdrH)

  // Zebra row fills
  ctx.fillStyle = '#f8fafc'
  for (let r = 0; r < cleanRows.length; r++) {
    if (r % 2 === 1) {
      ctx.fillRect(0.5, hdrH + r * rowH + 0.5, totalW - 1, rowH)
    }
  }

  // Inner gridlines
  ctx.strokeStyle = '#d0d7de'
  ctx.lineWidth = 1
  ctx.beginPath()
  // Horizontal lines
  ctx.moveTo(0.5, hdrH + 0.5)
  ctx.lineTo(totalW - 0.5, hdrH + 0.5)
  for (let r = 1; r < cleanRows.length; r++) {
    const y = hdrH + r * rowH + 0.5
    ctx.moveTo(0.5, y)
    ctx.lineTo(totalW - 0.5, y)
  }
  // Vertical lines
  let x = 0
  for (let c = 0; c < colW.length - 1; c++) {
    x += colW[c]
    ctx.moveTo(x + 0.5, 0.5)
    ctx.lineTo(x + 0.5, totalH - 0.5)
  }
  ctx.stroke()

  // Outer border
  ctx.strokeStyle = '#b6c2cf'
  ctx.strokeRect(0.5, 0.5, totalW - 1, totalH - 1)

  // Header text
  ctx.fillStyle = '#1f2328'
  ctx.font = hdrFont
  ctx.textBaseline = 'middle'
  ctx.textAlign = 'left'
  x = 0
  for (let c = 0; c < cleanHeaders.length; c++) {
    const txt = fitTextWithEllipsis(ctx, cleanHeaders[c], colW[c] - padX * 2)
    ctx.fillText(txt, x + padX, hdrH / 2 + 0.5)
    x += colW[c]
  }

  // Body text
  ctx.font = bodyFont
  for (let r = 0; r < cleanRows.length; r++) {
    const cy = hdrH + r * rowH + rowH / 2 + 0.5
    x = 0
    for (let c = 0; c < cleanHeaders.length; c++) {
      const raw = cleanRows[r][c]
      const isNum = Boolean(numericCols[c]) && /^-?\d+(\.\d+)?$/.test(raw.trim())
      const txt = fitTextWithEllipsis(ctx, raw, colW[c] - padX * 2)
      if (isNum) {
        ctx.textAlign = 'right'
        ctx.fillText(txt, x + colW[c] - padX, cy)
      } else {
        ctx.textAlign = 'left'
        ctx.fillText(txt, x + padX, cy)
      }
      x += colW[c]
    }
  }

  return new Promise<Blob>((resolve, reject) => {
    canvas.toBlob((blob) => {
      if (!blob) {
        reject(new Error('Failed to encode PNG image.'))
        return
      }
      resolve(blob)
    }, 'image/png')
  })
}

export async function writeTableImageToClipboard(input: TableCopyInput): Promise<void> {
  if (typeof ClipboardItem === 'undefined' || !navigator.clipboard?.write) {
    throw new Error('Clipboard image writing is not supported in this environment.')
  }
  const blob = await renderTableToPngBlob(input)
  await navigator.clipboard.write([new ClipboardItem({ 'image/png': blob })])
}
