export interface DownloadedFile {
  filename: string
  blob: Blob
}

function pad2(value: number): string {
  return String(value).padStart(2, '0')
}

function sanitizeFilename(raw: string): string | null {
  const cleaned = raw
    .replace(/[\u0000-\u001f\u007f]/g, '')
    .replace(/[\\/]/g, '-')
    .trim()
  return cleaned || null
}

export function parseContentDispositionFilename(header: string | null): string | null {
  if (!header) {
    return null
  }
  const extended = /filename\*\s*=\s*(?:utf-8''|UTF-8'')([^;]+)/i.exec(header)
  if (extended?.[1]) {
    try {
      const decoded = decodeURIComponent(extended[1].trim().replace(/^"|"$/g, ''))
      const filename = sanitizeFilename(decoded)
      if (filename) {
        return filename
      }
    } catch {
      // Fall through to the plain filename parameter.
    }
  }
  const quoted = /filename\s*=\s*"([^"]*)"/i.exec(header)
  if (quoted?.[1]) {
    const filename = sanitizeFilename(quoted[1])
    if (filename) {
      return filename
    }
  }
  const bare = /filename\s*=\s*([^;]+)/i.exec(header)
  if (bare?.[1]) {
    return sanitizeFilename(bare[1].trim().replace(/^"|"$/g, ''))
  }
  return null
}

export function getBrowserTimeZone(): string | undefined {
  try {
    const timeZone = Intl.DateTimeFormat().resolvedOptions().timeZone
    return typeof timeZone === 'string' && timeZone.trim() ? timeZone.trim() : undefined
  } catch {
    return undefined
  }
}

export function localDateStamp(date = new Date()): string {
  return `${date.getFullYear()}-${pad2(date.getMonth() + 1)}-${pad2(date.getDate())}`
}

export function triggerBlobDownload(filename: string, blob: Blob): void {
  const objectUrl = URL.createObjectURL(blob)
  const anchor = document.createElement('a')
  anchor.href = objectUrl
  anchor.download = filename
  anchor.rel = 'noopener'
  anchor.style.display = 'none'
  document.body.appendChild(anchor)
  anchor.click()
  anchor.remove()
  window.setTimeout(() => URL.revokeObjectURL(objectUrl), 1000)
}
