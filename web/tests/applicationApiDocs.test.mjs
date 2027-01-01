import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'

const docsSource = readFileSync(resolve('src/data/applicationApiDocs.ts'), 'utf8')

test('applicationApiDocs 定義完整章節與四種語言範例', () => {
  for (const sectionId of ['quickstart', 'scopes', 'overview', 'users', 'drives', 'plans', 'nodes', 'codes', 'errors-faq']) {
    assert.match(docsSource, new RegExp(`id:\\s*'${sectionId}'`), `缺少章節 ${sectionId}`)
  }
  for (const lang of ['cURL', 'PowerShell', 'Python', 'Node.js']) {
    assert.ok(docsSource.includes(`label: '${lang}'`), `缺少語言範例 ${lang}`)
  }
  assert.ok(docsSource.includes('/api/application/v1/meta'), '缺少 /meta 端點範例')
  assert.ok(docsSource.includes('mca_your_application_api_key_here'), '缺少 mca_ 預設佔位金鑰')
})
