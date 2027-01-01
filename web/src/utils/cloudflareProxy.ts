/**
 * Cloudflare 受信任代理 IP / CIDR 驗證與一鍵修復輔助工具。
 * 保持純函式設計，方便單元測試與元件共用。
 */

const IPV4_OCTET_REGEX = /^(25[0-5]|2[0-4]\d|1\d\d|[1-9]?\d)$/

/**
 * 檢查字串是否為合法 IPv4 位址（例如 192.168.0.61）。
 */
export function isValidIPv4(value: string): boolean {
  const parts = value.trim().split('.')
  if (parts.length !== 4) return false
  return parts.every((part) => IPV4_OCTET_REGEX.test(part))
}

/**
 * 檢查字串是否為合法 IPv6 位址（支援 :: 縮寫與混合 IPv4 尾段）。
 */
export function isValidIPv6(value: string): boolean {
  const trimmed = value.trim()
  if (!trimmed || !trimmed.includes(':')) return false
  if (trimmed.includes(':::')) return false

  const doubleColonParts = trimmed.split('::')
  if (doubleColonParts.length > 2) return false

  const parseGroups = (segment: string): string[] | null => {
    if (!segment) return []
    const items = segment.split(':')
    const result: string[] = []
    for (let i = 0; i < items.length; i++) {
      const item = items[i]
      if (i === items.length - 1 && item.includes('.')) {
        if (!isValidIPv4(item)) return null
        // 混合 IPv4 尾段佔用兩個 16-bit 群組
        result.push('0', '0')
      } else if (/^[0-9a-fA-F]{1,4}$/.test(item)) {
        result.push(item)
      } else {
        return null
      }
    }
    return result
  }

  if (doubleColonParts.length === 1) {
    const groups = parseGroups(doubleColonParts[0])
    return groups !== null && groups.length === 8
  }

  const left = parseGroups(doubleColonParts[0])
  const right = parseGroups(doubleColonParts[1])
  if (left === null || right === null) return false
  return left.length + right.length < 8
}

/**
 * 驗證單筆受信任代理項目是否為合法 IPv4 / IPv6 或 CIDR 網段。
 */
export function isValidProxyEntry(raw: string): boolean {
  const entry = raw.trim()
  if (!entry) return true

  const slashIdx = entry.indexOf('/')
  if (slashIdx === -1) {
    return isValidIPv4(entry) || isValidIPv6(entry)
  }
  // 不允許出現多個斜線（例如 127.0.0.1/::1 或 10.0.0.0/8/16）
  if (entry.indexOf('/', slashIdx + 1) !== -1) {
    return false
  }

  const ipPart = entry.slice(0, slashIdx)
  const prefixPart = entry.slice(slashIdx + 1)
  if (!/^\d+$/.test(prefixPart)) {
    return false
  }
  const prefix = Number(prefixPart)

  if (isValidIPv4(ipPart)) {
    return prefix >= 0 && prefix <= 32
  }
  if (isValidIPv6(ipPart)) {
    return prefix >= 0 && prefix <= 128
  }
  return false
}

/**
 * 回傳所有格式不合法的代理項目清單，供表單即時提示使用。
 */
export function findInvalidProxyEntries(entries: readonly string[]): string[] {
  return entries
    .map((item) => item.trim())
    .filter((item) => item.length > 0 && !isValidProxyEntry(item))
}

/**
 * 合併一筆新的受信任代理 CIDR 至既有清單：
 * - 自動移除格式無效的殘留項目（例如誤填的 127.0.0.1/::1），避免阻礙一鍵修復預覽
 * - 自動去重，避免重複加入相同 IP / CIDR
 */
export function mergeTrustedProxyEntry(
  currentEntries: readonly string[],
  entryToAdd: string,
): { nextEntries: string[]; removedInvalid: string[] } {
  const normalizedTarget = entryToAdd.trim()
  const removedInvalid: string[] = []
  const validExisting: string[] = []

  for (const raw of currentEntries) {
    const trimmed = raw.trim()
    if (!trimmed) continue
    if (!isValidProxyEntry(trimmed)) {
      removedInvalid.push(trimmed)
      continue
    }
    if (!validExisting.includes(trimmed)) {
      validExisting.push(trimmed)
    }
  }

  if (normalizedTarget && isValidProxyEntry(normalizedTarget) && !validExisting.includes(normalizedTarget)) {
    validExisting.push(normalizedTarget)
  }

  return {
    nextEntries: validExisting,
    removedInvalid,
  }
}
