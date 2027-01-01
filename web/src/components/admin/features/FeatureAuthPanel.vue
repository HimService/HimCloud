<template>
  <section class="p-6 rounded-2xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 space-y-5">
    <div>
      <h2 class="font-semibold text-base">進階認證（OIDC / Passkey）</h2>
      <p class="text-xs text-slate-500 mt-0.5">整合外部 OIDC / OAuth2 單一登入，或開啟 WebAuthn Passkey 無密碼登入</p>
    </div>

    <div class="grid grid-cols-1 sm:grid-cols-2 gap-3 text-sm">
      <label class="flex items-center gap-2.5 p-3.5 rounded-xl bg-slate-50 dark:bg-slate-800/60 cursor-pointer">
        <input v-model="model.auth.oidc_enabled" type="checkbox" class="size-4 accent-blue-600" />
        <span>啟用 OIDC / OAuth2 單一登入</span>
      </label>
      <label class="flex items-center gap-2.5 p-3.5 rounded-xl bg-slate-50 dark:bg-slate-800/60 cursor-pointer">
        <input v-model="model.auth.passkey_enabled" type="checkbox" class="size-4 accent-blue-600" />
        <span>啟用 WebAuthn Passkey 無密碼登入</span>
      </label>
    </div>

    <div v-if="model.auth.oidc_enabled" class="space-y-3 pt-4 border-t border-slate-100 dark:border-slate-800">
      <h3 class="text-sm font-semibold">OIDC 提供者設定</h3>
      <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
        <input
          v-model="model.auth.oidc_provider_name"
          type="text"
          placeholder="顯示名稱（例：Google / Authentik）"
          class="px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent"
        />
        <input
          v-model="model.auth.oidc_issuer_url"
          type="text"
          placeholder="OIDC Issuer URL"
          class="px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent"
        />
        <input
          v-model="model.auth.oidc_client_id"
          type="text"
          placeholder="OIDC Client ID"
          class="px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent"
        />
        <input
          v-model="model.auth.oidc_client_secret"
          type="password"
          :placeholder="model.auth.has_oidc_client_secret ? 'OIDC Client Secret（已設定，留空不變）' : 'OIDC Client Secret'"
          class="px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent"
        />
      </div>
      <label class="inline-flex items-center gap-2 text-sm cursor-pointer">
        <input v-model="model.auth.oidc_auto_register" type="checkbox" class="size-4 accent-blue-600" />
        <span>首次透過 OIDC 登入時自動建立帳號</span>
      </label>
    </div>

    <div v-if="model.auth.passkey_enabled" class="space-y-3 pt-4 border-t border-slate-100 dark:border-slate-800">
      <h3 class="text-sm font-semibold">Passkey Relying Party 進階設定（選填）</h3>
      <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
        <input
          v-model="model.auth.passkey_rp_id"
          type="text"
          placeholder="RP ID（留空自動依網域推斷，例：cloud.example.com）"
          class="px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent"
        />
        <input
          v-model="model.auth.passkey_rp_origin"
          type="text"
          placeholder="RP Origin（留空自動推斷，例：https://cloud.example.com）"
          class="px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent"
        />
      </div>
    </div>
  </section>
</template>

<script setup lang="ts">
import type { FeatureSettings } from '@/types/adminFeatures'

const model = defineModel<FeatureSettings>({ required: true })
</script>
