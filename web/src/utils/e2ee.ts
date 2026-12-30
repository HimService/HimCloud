// 瀏覽器端端對端加密（E2EE）輔助模組：使用 Web Crypto API (PBKDF2-HMAC-SHA256 + AES-GCM-256)，
// 密碼與衍生金鑰完全留存於瀏覽器，伺服器與主機管理員皆無法解密檔案內容。

const MAGIC_HEADER_V1 = new Uint8Array([0x4d, 0x43, 0x45, 0x31]) // "MCE1"（150,000 次，僅供向下相容解密）
const MAGIC_HEADER_V2 = new Uint8Array([0x4d, 0x43, 0x45, 0x32]) // "MCE2"（600,000 次 + AAD 標頭驗證）
const SALT_LEN = 16
const IV_LEN = 12
const GCM_TAG_LEN = 16
const PBKDF2_ITERATIONS_V1 = 150_000
const PBKDF2_ITERATIONS_V2 = 600_000

/**
 * 瀏覽器端單次加密／解密檔案大小上限（256 MiB）：
 * Web Crypto API 的 AES-GCM 需將明文與密文完整載入記憶體，限制大小可避免大檔導致分頁崩潰。
 */
export const MAX_E2EE_FILE_BYTES = 256 * 1024 * 1024

export function isE2EEFileName(name: string): boolean {
  return /\.mce$/i.test(name)
}

export function stripE2EEExtension(name: string): string {
  const stripped = name.replace(/\.mce$/i, '')
  return stripped || `${name}.decrypted`
}

function hasPrefix(bytes: Uint8Array, prefix: Uint8Array): boolean {
  if (bytes.length < prefix.length) return false
  for (let i = 0; i < prefix.length; i++) {
    if (bytes[i] !== prefix[i]) return false
  }
  return true
}

async function deriveKey(password: string, salt: Uint8Array, iterations: number): Promise<CryptoKey> {
  const enc = new TextEncoder()
  const keyMaterial = await crypto.subtle.importKey('raw', enc.encode(password), 'PBKDF2', false, ['deriveKey'])
  // 使用 salt.slice().buffer 確保僅取目前視窗位元組，避免 subarray byteOffset 誤讀
  return crypto.subtle.deriveKey(
    {
      name: 'PBKDF2',
      salt: salt.slice().buffer as ArrayBuffer,
      iterations,
      hash: 'SHA-256',
    },
    keyMaterial,
    { name: 'AES-GCM', length: 256 },
    false,
    ['encrypt', 'decrypt'],
  )
}

export async function encryptFileForUpload(file: File, password: string): Promise<File> {
  if (file.size > MAX_E2EE_FILE_BYTES) {
    throw new Error('瀏覽器端 E2EE 加密單檔上限為 256 MiB，避免記憶體不足導致分頁崩潰')
  }
  const salt = crypto.getRandomValues(new Uint8Array(SALT_LEN))
  const iv = crypto.getRandomValues(new Uint8Array(IV_LEN))
  const key = await deriveKey(password, salt, PBKDF2_ITERATIONS_V2)
  const plain = await file.arrayBuffer()
  const aad = new Uint8Array(MAGIC_HEADER_V2.length + SALT_LEN)
  aad.set(MAGIC_HEADER_V2, 0)
  aad.set(salt, MAGIC_HEADER_V2.length)
  const cipher = await crypto.subtle.encrypt({ name: 'AES-GCM', iv, additionalData: aad }, key, plain)

  const out = new Uint8Array(MAGIC_HEADER_V2.length + SALT_LEN + IV_LEN + cipher.byteLength)
  out.set(MAGIC_HEADER_V2, 0)
  out.set(salt, MAGIC_HEADER_V2.length)
  out.set(iv, MAGIC_HEADER_V2.length + SALT_LEN)
  out.set(new Uint8Array(cipher), MAGIC_HEADER_V2.length + SALT_LEN + IV_LEN)

  return new File([out], `${file.name}.mce`, { type: 'application/octet-stream' })
}

export async function decryptBuffer(buffer: ArrayBuffer, password: string): Promise<ArrayBuffer> {
  const bytes = new Uint8Array(buffer)
  const isV2 = hasPrefix(bytes, MAGIC_HEADER_V2)
  const isV1 = !isV2 && hasPrefix(bytes, MAGIC_HEADER_V1)
  if ((!isV2 && !isV1) || bytes.length < 4 + SALT_LEN + IV_LEN + GCM_TAG_LEN) {
    throw new Error('無效的 E2EE 加密檔案格式')
  }
  const salt = bytes.slice(4, 4 + SALT_LEN)
  const iv = bytes.slice(4 + SALT_LEN, 4 + SALT_LEN + IV_LEN)
  const cipher = bytes.slice(4 + SALT_LEN + IV_LEN)
  const key = await deriveKey(password, salt, isV2 ? PBKDF2_ITERATIONS_V2 : PBKDF2_ITERATIONS_V1)
  if (isV2) {
    const aad = bytes.slice(0, 4 + SALT_LEN)
    return crypto.subtle.decrypt({ name: 'AES-GCM', iv, additionalData: aad }, key, cipher)
  }
  return crypto.subtle.decrypt({ name: 'AES-GCM', iv }, key, cipher)
}
