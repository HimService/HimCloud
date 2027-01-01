<template>
  <div
    class="max-w-7xl mx-auto space-y-5"
    @dragover="handleDragOver"
    @dragleave="handleDragLeave"
    @drop="handleDrop"
  >
    <!-- Cloudflare 風格硬碟總覽卡片牆（未指定特定硬碟時顯示） -->
    <DriveOverviewGrid
      v-if="!selectedDriveId"
      :own-drives="auth.drives"
      :shared-drives="sharedDrives"
      :current-user-id="auth.user?.id"
      :is-system-admin="auth.isAdmin"
      @open="openDrive"
      @rename="openRenameModal"
      @members="openMembersModalForDrive"
      @quick-upload="handleOverviewQuickUpload"
    />

    <!-- 單一硬碟檔案瀏覽器 -->
    <template v-else>
      <div v-if="picker" class="panel flex gap-4 items-center"><label class="action cursor-pointer">{{picker==='directory'?'選取資料夾':picker==='camera'?'開啟相機':'選取檔案'}}<input type="file" class="hidden" :accept="picker==='camera'?'image/*':undefined" :capture="picker==='camera'?'environment':undefined" :multiple="picker!=='camera'" :webkitdirectory="picker==='directory'?true:undefined" @change="picker==='directory'?handleFolderUpload($event):handleFileInput($event);picker=''"></label><button @click="picker=''">取消</button></div>
      <!-- 頂部工具列 -->
      <div class="flex flex-wrap items-center justify-between gap-3">
        <div class="flex items-center gap-2.5 flex-wrap">
          <button
            type="button"
            class="inline-flex items-center gap-1.5 px-3 py-2 rounded-xl border border-slate-200 dark:border-slate-700 bg-white dark:bg-slate-900 hover:bg-slate-100 dark:hover:bg-slate-800 text-xs font-medium text-slate-600 dark:text-slate-300 transition-colors"
            title="返回所有硬碟總覽"
            @click="goToOverview"
          >
            <ArrowLeft class="w-4 h-4" />
            <span class="hidden sm:inline">所有硬碟</span>
          </button>

          <DriveSwitcher
            :own-drives="auth.drives"
            :shared-drives="sharedDrives"
            :selected-drive-id="selectedDriveId"
            :current-user-id="auth.user?.id"
            @select="switchDrive"
            @overview="goToOverview"
          />

          <div class="relative">
            <Search class="w-4 h-4 text-slate-400 absolute left-3 top-2.5" />
            <input
              v-model="searchQuery"
              type="text"
              placeholder="搜尋全部硬碟..."
              class="pl-9 pr-3 py-2 text-sm rounded-xl border border-slate-200 dark:border-slate-700 bg-white dark:bg-slate-900 w-52 focus:outline-none focus:ring-2 focus:ring-blue-500"
              @keyup.enter="runSearch"
            />
          </div>

          <button
            v-if="selectedIds.length > 0"
            type="button"
            :disabled="isPackingZip"
            class="inline-flex items-center gap-1.5 px-3 py-2 rounded-xl bg-blue-600 hover:bg-blue-700 disabled:opacity-50 text-white text-xs font-medium shadow-sm"
            @click="batchDownload"
          >
            <Download class="w-3.5 h-3.5" />
            {{ batchDownloadLabel }}
          </button>

          <button
            v-if="selectedIds.length > 0 && canWriteCurrentDrive"
            type="button"
            class="px-3 py-2 rounded-xl bg-rose-600 hover:bg-rose-700 text-white text-xs font-medium"
            @click="batchTrash"
          >
            批次刪除 ({{ selectedIds.length }})
          </button>
        </div>

        <div class="flex items-center gap-2 flex-wrap">
          <button
            type="button"
            class="inline-flex items-center gap-1.5 px-3 py-2 rounded-xl border border-slate-200 dark:border-slate-700 bg-white dark:bg-slate-900 hover:bg-slate-100 dark:hover:bg-slate-800 text-xs font-medium"
            @click="openMembersModal"
          >
            <Users class="w-4 h-4" /> 共用成員
          </button>
          <button
            v-if="canWriteCurrentDrive"
            type="button"
            class="inline-flex items-center gap-1.5 px-3 py-2 rounded-xl border border-slate-200 dark:border-slate-700 bg-white dark:bg-slate-900 hover:bg-slate-100 dark:hover:bg-slate-800 text-xs font-medium"
            @click="createFileRequest"
          >
            <Inbox class="w-4 h-4" /> 建立收集連結
          </button>
          <button
            v-if="canWriteCurrentDrive"
            type="button"
            class="inline-flex items-center gap-1.5 px-3 py-2 rounded-xl border border-slate-200 dark:border-slate-700 bg-white dark:bg-slate-900 hover:bg-slate-100 dark:hover:bg-slate-800 text-xs font-medium"
            @click="createFolderPrompt"
          >
            <FolderPlus class="w-4 h-4" /> 新增資料夾
          </button>

          <label
            v-if="canWriteCurrentDrive"
            class="inline-flex items-center gap-1.5 px-3 py-2 rounded-xl border border-slate-200 dark:border-slate-700 bg-white dark:bg-slate-900 hover:bg-slate-100 dark:hover:bg-slate-800 text-xs font-medium cursor-pointer"
          >
            <FolderUp class="w-4 h-4" /> 上傳資料夾
            <input type="file" webkitdirectory multiple class="hidden" @change="handleFolderUpload" />
          </label>

          <label
            v-if="canWriteCurrentDrive"
            class="inline-flex items-center gap-1.5 px-3.5 py-2 rounded-xl bg-blue-600 hover:bg-blue-700 text-white text-xs font-medium cursor-pointer shadow-sm"
          >
            <Upload class="w-4 h-4" /> 上傳檔案
            <input type="file" multiple class="hidden" @change="handleFileInput" />
          </label>

          <label
            v-if="canWriteCurrentDrive"
            class="inline-flex items-center gap-1.5 px-3 py-2 rounded-xl bg-slate-800 hover:bg-slate-700 text-white text-xs font-medium cursor-pointer"
            title="瀏覽器端 AES-GCM-256 端對端加密後上傳"
          >
            <Lock class="w-3.5 h-3.5" /> E2EE 加密上傳
            <input type="file" class="hidden" @change="handleE2EEUpload" />
          </label>
        </div>
      </div>

      <!-- 情境識別與容量資訊卡片 -->
      <div
        v-if="currentDrive"
        class="p-4 rounded-2xl border flex flex-wrap items-center justify-between gap-4 transition-colors"
        :class="
          currentDriveIsOwn
            ? 'bg-white dark:bg-slate-900 border-slate-200 dark:border-slate-800'
            : 'bg-purple-50/50 dark:bg-purple-950/20 border-purple-200 dark:border-purple-900/70'
        "
      >
        <div class="flex items-center gap-2.5 flex-wrap text-sm">
          <span class="font-bold text-slate-900 dark:text-slate-100">{{ currentDrive.name }}</span>

          <button
            v-if="canManageCurrentDrive"
            type="button"
            class="inline-flex items-center gap-1 px-2 py-0.5 rounded-lg text-xs text-slate-500 hover:text-blue-600 hover:bg-slate-100 dark:hover:bg-slate-800 transition-colors"
            title="重新命名硬碟"
            @click="openRenameModal(currentDrive)"
          >
            <Pencil class="w-3 h-3" /> 更名
          </button>

          <template v-if="!currentDriveIsOwn">
            <span class="inline-flex items-center gap-1 px-2.5 py-0.5 rounded-full text-xs font-medium bg-purple-100 text-purple-700 dark:bg-purple-950/80 dark:text-purple-300">
              <Users class="w-3 h-3" /> 共用硬碟 · 來自 {{ driveOwnerDisplay(currentDrive) }}
            </span>
            <span
              class="inline-flex items-center px-2.5 py-0.5 rounded-full border text-xs font-medium"
              :class="driveRoleBadgeClass(currentDriveRole)"
            >
              您的權限：{{ driveRoleLabel(currentDriveRole) }}
            </span>
          </template>
          <span
            v-else-if="(currentDrive.member_count || 0) > 0"
            class="inline-flex items-center gap-1 px-2 py-0.5 rounded-full border text-xs font-medium bg-purple-50 text-purple-700 border-purple-200 dark:bg-purple-950/60 dark:text-purple-300 dark:border-purple-800"
          >
            <Users class="w-3 h-3" /> 已共用 {{ currentDrive.member_count }} 人
          </span>

          <span class="text-slate-300 dark:text-slate-700">·</span>
          <span class="text-xs font-mono text-slate-500">{{ currentDrive.node_name || 'Local' }}</span>
          <span class="text-slate-300 dark:text-slate-700">·</span>
          <span class="text-slate-500">
            已用 {{ formatBytes(currentDrive.used_bytes) }} / 上限 {{ formatBytes(currentDrive.quota_bytes) }}
          </span>
          <span v-if="currentDrive.reserved_bytes > 0" class="text-xs text-blue-600">
            (預留 {{ formatBytes(currentDrive.reserved_bytes) }})
          </span>
        </div>
        <div class="text-xs text-slate-400">
          <template v-if="canWriteCurrentDrive">
            快捷鍵：Ctrl+A 全選 · F2 更名 · Delete 刪除 · Space 預覽 · Esc 取消
          </template>
          <template v-else>
            唯讀檢視模式：您可線上預覽與下載檔案（無寫入權限）
          </template>
        </div>
      </div>

    <!-- 即時上傳進度卡片（直接顯示於硬碟區塊，無須切換頁面即可掌握進度） -->
    <div
      v-if="visibleTransfers.length > 0 || transfers.preparingBatches.length > 0"
      class="p-4 rounded-2xl bg-white dark:bg-slate-900 border border-blue-200 dark:border-blue-900/60 shadow-sm space-y-2.5"
    >
      <div class="flex flex-wrap items-center justify-between gap-2 text-xs">
        <span class="font-semibold text-blue-700 dark:text-blue-300">
          <template v-if="visibleTransfers.length > 0">
            上傳 {{transfers.overallPercent}}% · 排隊 {{transfers.queuedCount}} · {{formatBytes(transfers.totalSpeedBps)}}/s
            <span v-if="transfers.preparingBatches.length > 0" class="ml-1.5 text-blue-500 dark:text-blue-400">
              · 準備中 {{ transfers.preparingBatches.length }} 批
            </span>
          </template>
          <template v-else>
            正在準備上傳佇列{{ transfers.preparingFileCount > 0 ? `（${transfers.preparingFileCount} 個檔案）` : '' }}...
          </template>
        </span>
        <div class="flex flex-wrap items-center gap-3">
          <template v-if="visibleTransfers.length > 0">
            <button @click="transfers.pauseAll()">全部暫停</button><button @click="transfers.resumeAll()">全部繼續</button>
          </template>
          <RouterLink to="/transfers" class="text-blue-600 hover:underline">前往傳輸中心</RouterLink>
          <button type="button" class="text-blue-600 hover:underline" :aria-expanded="!uploadsMinimized" @click="uploadsMinimized = !uploadsMinimized">
            {{ uploadsMinimized ? '展開' : '最小化' }}
          </button>
        </div>
      </div>
      <div v-show="!uploadsMinimized" v-for="batch in transfers.preparingBatches" :key="batch.id" class="space-y-1">
        <div class="flex items-center justify-between text-xs gap-3">
          <span class="font-medium truncate max-w-sm">{{ batch.label }}</span>
          <span class="shrink-0 font-semibold text-blue-600 dark:text-blue-400">
            {{ batch.detail }}
          </span>
        </div>
        <div class="meter-track overflow-hidden">
          <div
            v-if="batch.total > 0"
            class="h-full rounded-full bg-blue-500 transition-all duration-200"
            :style="{ width: `${Math.min(100, Math.round((batch.processed / batch.total) * 100))}%` }"
          />
          <div
            v-else
            class="h-full w-1/3 rounded-full bg-blue-500/80 animate-pulse"
          />
        </div>
      </div>
      <div v-show="!uploadsMinimized" v-for="t in visibleTransfers" :key="t.id" class="space-y-1">
        <div class="flex items-center justify-between text-xs gap-3">
          <span class="font-medium truncate max-w-sm">{{ t.fileName }}</span>
          <div class="flex items-center gap-2 shrink-0 text-slate-500">
            <span v-if="t.speedBps > 0">{{ formatBytes(t.speedBps) }}/s</span>
            <span>{{ t.completedChunks.length }}/{{ t.totalChunks }} 片</span>
            <span class="font-semibold" :class="t.status === 'failed' ? 'text-rose-600' : t.status === 'completed' ? 'text-emerald-600' : 'text-blue-600'">
              {{ t.status === 'paused' && !t.file ? '等待原檔' : t.waiting ? '等待網路' : transferStatusLabel(t.status) }} {{ transferPercent(t) }}%
            </span>
            <button v-if="t.status === 'uploading'" type="button" class="underline" @click="transfers.pauseTask(t.id)">暫停</button>
            <button v-if="t.status === 'paused' || t.status === 'failed'" type="button" class="underline text-blue-600" @click="transfers.resumeTask(t.id)">{{ t.file ? '繼續' : '選取原檔續傳' }}</button>
          </div>
        </div>
        <div class="meter-track">
          <div
            class="h-full rounded-full transition-all"
            :class="t.status === 'failed' ? 'bg-rose-500' : t.status === 'completed' ? 'bg-emerald-500' : 'bg-blue-600'"
            :style="{ width: `${transferPercent(t)}%` }"
          />
        </div>
        <div v-if="t.errorMessage" class="text-xs text-rose-500">{{ t.errorMessage }}</div>
      </div>
    </div>

    <!-- 麵包屑 -->
    <div class="flex items-center gap-1.5 text-sm text-slate-500 flex-wrap">
      <button type="button" class="hover:text-blue-600 font-medium" @dragover="allowMove($event)" @drop="dropItem($event)" @click="navigateBreadcrumb(-1)">根目錄</button>
      <template v-for="(crumb, idx) in breadcrumbs" :key="crumb.id">
        <span>/</span>
        <button type="button" class="hover:text-blue-600 font-medium" @dragover="allowMove($event)" @drop="dropItem($event,undefined,crumb.id)" @click="navigateBreadcrumb(idx)">
          {{ crumb.name }}
        </button>
      </template>
      <button v-if="inSearchMode" type="button" class="ml-3 text-xs text-blue-600 underline" @click="clearSearch">
        清除搜尋
      </button>
    </div>

    <!-- 拖曳提示 -->
    <div
      v-if="isDragging"
      class="p-10 rounded-2xl border-2 border-dashed border-blue-500 bg-blue-50/70 dark:bg-blue-950/40 text-center text-blue-700 dark:text-blue-300 font-medium"
    >
      放開滑鼠即可開始分片上傳至目前資料夾（支援 IndexedDB 跨重整斷點續傳）
    </div>

    <!-- 操作錯誤提示 -->
    <div
      v-if="actionError"
      class="p-3.5 rounded-2xl bg-rose-50 dark:bg-rose-950/40 border border-rose-300 dark:border-rose-800 flex items-center justify-between gap-3 text-sm text-rose-700 dark:text-rose-200"
    >
      <span>{{ actionError }}</span>
      <button type="button" class="text-xs px-2.5 py-1 rounded-lg border border-rose-400 hover:bg-rose-100 dark:hover:bg-rose-900/40 shrink-0" @click="actionError = ''">
        關閉
      </button>
    </div>

    <!-- 連結結果提示 -->
    <div v-if="shareResultUrl" class="p-4 rounded-2xl bg-emerald-50 dark:bg-emerald-950/40 border border-emerald-300 dark:border-emerald-800 flex flex-wrap items-center justify-between gap-4">
      <div class="text-sm min-w-0 flex-1">
        <div class="font-semibold text-emerald-800 dark:text-emerald-200">{{ shareResultTitle }}</div>
        <code class="text-xs break-all select-all">{{ shareResultUrl }}</code>
      </div>
      <div class="flex items-center gap-2 shrink-0">
        <button
          type="button"
          class="text-xs px-3 py-1.5 rounded-lg border border-emerald-500 text-emerald-700 dark:text-emerald-300 hover:bg-emerald-100 dark:hover:bg-emerald-900/40 font-medium"
          @click="copyShareUrl"
        >
          {{ shareCopied ? '已複製 ✓' : '複製連結' }}
        </button>
        <button type="button" class="text-xs px-3 py-1.5 rounded-lg bg-emerald-600 text-white" @click="shareResultUrl = ''">
          關閉
        </button>
      </div>
    </div>

    <div v-if="selectedDriveId" class="flex items-center flex-wrap gap-2 text-sm">
      <select class="field" v-model="view" aria-label="顯示模式"><option v-for="v in ['清單','緊湊','詳細','網格','大型縮圖']" :key="v">{{v}}</option></select>
      <select class="field" v-model="sort" aria-label="排序方式"><option>名稱</option><option>大小</option><option>更新時間</option></select>
      <button class="field" @click="desc=!desc">{{desc?'降冪':'升冪'}}</button>
      <span class="text-slate-500">{{files.length}} 個項目</span>
      <button v-if="selectedIds.length===1" class="field" @click="detail=files.find(x=>x.id===selectedIds[0])||null">詳細資料</button>
      <button class="field ml-auto" @click="help=true">快捷鍵</button>
    </div>
    <!-- 開發者模式：目前硬碟與資料夾的 ID / API 片段 -->
    <DevInfoPanel v-if="selectedDriveId" :snippets="currentDevSnippets" />
    <div v-if="help" class="fixed inset-0 z-50 bg-black/30 grid place-items-center" @click="help=false"><section class="panel leading-9">
    <b>鍵盤快捷鍵</b><p>Ctrl + A / C / X / V　全選、複製檔案、剪下、貼上</p><p>Ctrl + Z　復原　 ·　Ctrl + Shift + N　新增資料夾</p><p>F2　重新命名　 ·　Delete　移至垃圾桶</p><p>Enter　開啟　 ·　空白鍵　預覽　 ·　Alt + ↑　上一層</p><p>Ctrl + K　搜尋　 ·　Esc　關閉</p></section></div>
    <aside v-if="detail" class="fixed right-0 inset-y-0 z-40 w-96 max-w-full bg-white dark:bg-slate-900 shadow-2xl p-6 overflow-auto space-y-4 text-sm break-all">
      <button class="field float-right" @click="detail=null">關閉</button><h2 class="section-title">詳細資料</h2>
      <Thumb :file="detail" :key="detail.id" class="h-40"/>
      <b class="block">{{detail.name}}</b><p>{{detail.mime_type||'資料夾'}} · {{formatBytes(detail.size_bytes)}}</p>
      <p>{{currentDrive?.name}} / {{breadcrumbs.map(x=>x.name).join(' / ')}}</p>
      <p>擁有者　{{currentDrive?.owner_username||auth.user?.username}}</p>
      <p v-if="detail.created_at">建立　{{new Date(detail.created_at).toLocaleString()}}</p>
      <p>更新　{{new Date(detail.updated_at).toLocaleString()}}</p>
      <p v-if="detail.sha256">SHA-256<br>{{detail.sha256}}</p>
      <DevInfoPanel title="開發者資訊" :snippets="buildFileSnippets(origin, detail)" />
      <button class="field" @click="editTag(detail)">標籤　{{ux.prefs.tags[detail.id]||'新增'}}</button>
      <button v-if="!detail.is_dir" class="field ml-2" @click="openVersions(detail);detail=null">版本紀錄</button>
      <h3 class="font-semibold">近期活動</h3><p v-for="log in ux.logs.filter(l=>l.target_id===detail?.id)" :key="log.id">{{log.action}} · {{log.detail}}</p>
    </aside>
    <div v-if="box" class="fixed z-50 pointer-events-none bg-blue-500/15 border border-blue-500" :style="box"/>
    <!-- 檔案列表（空白處按右鍵可新增資料夾、新增文字檔或貼上） -->
    <div
      class="bg-white dark:bg-slate-900 rounded-2xl border border-slate-200 dark:border-slate-800 overflow-x-auto min-h-[260px]"
      @pointerdown="boxStart" @contextmenu.prevent="openBlankContextMenu($event)"
    >
      <p v-if="loading" class="p-8 animate-pulse">正在讀取資料夾…</p>
      <div v-else-if="grid && files.length" class="p-4">
       <div class="tile-grid" :style="view==='大型縮圖'?{gridTemplateColumns:'repeat(auto-fill,minmax(min(280px,100%),1fr))'}:{}">
       <div v-for="f in sorted.slice(page*60,page*60+60)" :key="f.id" class="rounded-xl p-2" :class="{'ring-2 ring-blue-500':chosen.has(f.id)}" @contextmenu.prevent.stop="openContextMenu($event,f)" :data-entry="f.id" :draggable="canWriteCurrentDrive" @dragenter.self="hoverFolder($event,f)" @dragleave.self="stopHover" @dragend="stopHover" @dragstart="startDrag($event,f)" @dragover="allowMove($event,f)" @drop="dropItem($event,f)" @click="choose($event,f)" @dblclick="activate(f)">
       <Thumb :file="f" :class="view==='大型縮圖'?'h-52':'h-32'"/><div class="flex gap-2 items-center mt-2"><input type="checkbox" :checked="chosen.has(f.id)" @click.stop @change="toggleSelect(f.id)"><button class="truncate text-sm" @click.stop="activate(f)">{{f.name}}</button><button class="ml-auto p-1" @click.stop="openContextMenu($event,f)">•••</button></div>
       </div></div>
       <div v-if="sorted.length>60" class="flex justify-center items-center gap-3 mt-4"><button class="field" :disabled="page===0" @click="page--">上一頁</button>{{page+1}} / {{Math.ceil(sorted.length/60)}}<button class="field" :disabled="(page+1)*60>=sorted.length" @click="page++">下一頁</button></div>
      </div>
      <div v-else ref="viewport" class="overflow-auto max-h-[65vh]" @scroll="scrollY=($event.target as HTMLElement).scrollTop">
      <table class="w-full text-sm text-left whitespace-nowrap file-table" :class="{'compact':view==='緊湊'}">
        <thead class="bg-slate-50 dark:bg-slate-800/60 text-xs uppercase text-slate-500">
          <tr>
            <th class="px-4 py-3 w-10">
              <input type="checkbox" :checked="allSelected" @change="toggleSelectAll" />
            </th>
            <th class="px-4 py-3">名稱</th>
            <th class="px-4 py-3">大小</th>
            <th class="px-4 py-3">更新時間</th>
            <th v-if="inSearchMode" class="px-4 py-3">檔案路徑（點擊複製）</th>
            <th class="px-4 py-3 text-right">操作</th>
          </tr>
        </thead>
        <tbody class="divide-y divide-slate-100 dark:divide-slate-800">
          <tr v-if="files.length === 0">
            <td :colspan="inSearchMode ? 6 : 5" class="px-5 py-12 text-center text-slate-400">
              {{
                canWriteCurrentDrive
                  ? '此資料夾目前是空的，請拖曳檔案至此處或點擊右上角按鈕上傳。'
                  : '此資料夾目前沒有任何檔案。'
              }}
            </td>
          </tr>
          <tr v-if="start" :style="{height:start*rowHeight+'px'}"><td colspan="6"/></tr>
          <tr
            v-for="f in sorted.slice(start,end)"
            :style="{height:rowHeight+'px'}"
            @click="choose($event,f)" @dblclick="activate(f)"
            :data-entry="f.id" :draggable="canWriteCurrentDrive" @dragenter.self="hoverFolder($event,f)" @dragleave.self="stopHover" @dragend="stopHover" @dragstart="startDrag($event,f)" @dragover="allowMove($event,f)" @drop="dropItem($event,f)"
            :key="f.id"
            class="hover:bg-slate-50 dark:hover:bg-slate-800/40"
            :class="chosen.has(f.id) ? 'bg-blue-50/50 dark:bg-blue-950/20' : ''"
            @contextmenu.prevent.stop="openContextMenu($event, f)"
          >
            <td class="px-4 py-3">
              <input type="checkbox" :checked="chosen.has(f.id)" @click.stop @change="anchor=f.id;toggleSelect(f.id)" />
            </td>
            <td class="px-4 py-3">
              <button
                type="button"
                class="flex items-center gap-3 text-left font-medium hover:text-blue-600"
                @click.stop="($event.shiftKey||$event.ctrlKey||$event.metaKey)?choose($event,f):activate(f)"
              >
                <Folder v-if="f.is_dir" class="w-5 h-5 text-amber-500 shrink-0" />
                <FileText v-else class="w-5 h-5 text-blue-500 shrink-0" />
                <span class="truncate max-w-[42vw] lg:max-w-md">{{ f.name }}</span><small class="text-blue-500">{{ux.prefs.tags[f.id]}}</small><small v-if="view==='詳細'">{{f.mime_type}} · {{f.sha256?.slice(0,10)}}</small>
                <span v-if="f.version_count > 1" class="text-xs px-1.5 py-0.5 rounded bg-slate-100 dark:bg-slate-800 text-slate-500">
                  v{{ f.version_count }}
                </span>
              </button>
            </td>
            <td class="lg:hidden"><button class="p-3" @click.stop="openContextMenu($event,f)">•••</button></td>
            <td class="px-4 py-3 text-slate-500">{{ formatBytes(f.size_bytes) }}</td>
            <td class="px-4 py-3 text-slate-500 whitespace-nowrap">{{ new Date(f.updated_at).toLocaleString('zh-TW') }}</td>
            <td v-if="inSearchMode" class="px-4 py-3 max-w-xs">
              <button
                type="button"
                class="inline-flex items-center gap-1.5 max-w-full px-2.5 py-1 rounded-lg text-xs font-mono transition border"
                :class="
                  copiedPathFileId === f.id
                    ? 'bg-emerald-50 dark:bg-emerald-950/50 border-emerald-400 text-emerald-700 dark:text-emerald-300'
                    : 'bg-slate-50 dark:bg-slate-800/70 border-slate-200 dark:border-slate-700 text-slate-600 dark:text-slate-300 hover:border-blue-400 hover:text-blue-600 dark:hover:text-blue-400'
                "
                :title="`點擊複製完整路徑：${f.path || '/' + f.name}`"
                @click.stop="copyFilePath(f)"
              >
                <span class="truncate">{{ copiedPathFileId === f.id ? '已複製路徑 ✓' : f.path || '/' + f.name }}</span>
              </button>
            </td>
            <td class="px-4 py-3 text-right">
              <div class="inline-flex items-center gap-1">
                <button type="button" class="p-1.5 rounded-lg hover:bg-slate-100 dark:hover:bg-slate-800" title="星號" @click="toggleStar(f)">
                  <Star class="w-4 h-4" :class="f.is_starred ? 'text-amber-400 fill-amber-400' : 'text-slate-400'" />
                </button>
                <button v-if="!f.is_dir" type="button" class="p-1.5 rounded-lg hover:bg-slate-100 dark:hover:bg-slate-800 text-slate-500" title="歷史版本" @click="openVersions(f)">
                  <History class="w-4 h-4" />
                </button>
                <button
                  type="button"
                  :disabled="isPackingZip"
                  class="p-1.5 rounded-lg hover:bg-slate-100 dark:hover:bg-slate-800 disabled:opacity-40 text-slate-500"
                  :title="f.is_dir ? '壓縮為 ZIP 下載' : '下載'"
                  @click="f.is_dir ? downloadFolderAsZip(f) : downloadFile(f)"
                >
                  <Download class="w-4 h-4" />
                </button>
                <button v-if="!f.is_dir" type="button" class="p-1.5 rounded-lg hover:bg-slate-100 dark:hover:bg-slate-800 text-slate-500" title="分享" @click="createShare(f)">
                  <Share2 class="w-4 h-4" />
                </button>
                <button v-if="canWriteCurrentDrive" type="button" class="p-1.5 rounded-lg hover:bg-slate-100 dark:hover:bg-slate-800 text-slate-500" title="重新命名" @click="renameFile(f)">
                  <Pencil class="w-4 h-4" />
                </button>
                <button v-if="canWriteCurrentDrive" type="button" class="p-1.5 rounded-lg hover:bg-rose-50 dark:hover:bg-rose-950/40 text-rose-500" title="移至垃圾桶" @click="trashFile(f)">
                  <Trash2 class="w-4 h-4" />
                </button>
              </div>
            </td>
          </tr>
      <tr v-if="end<sorted.length" :style="{height:(sorted.length-end)*rowHeight+'px'}"><td colspan="6"/></tr></tbody></table></div>
    </div>

    <!-- 右鍵快捷選單 -->
    <div
      v-if="contextMenu"
      ref="contextMenuEl"
      class="fixed z-50 max-h-[min(500px,90dvh)] overflow-y-auto w-48 py-1.5 rounded-xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-700 shadow-xl text-sm"
      :style="{ left: `${contextMenu.x}px`, top: `${contextMenu.y}px` }"
      @click.stop
    >
      <button v-if="contextMenu.file.mime_type?.startsWith('audio/')||/\.(mp3|wav|ogg|flac|m4a)$/i.test(contextMenu.file.name)" class="block w-full text-left px-3.5 py-2" @click="player.add(contextMenu.file);closeContextMenu()">加入播放清單</button>
      <button class="block w-full text-left px-3.5 py-2" @click="detail=contextMenu.file;closeContextMenu()">詳細資料</button>
      <button v-if="devMode" class="block w-full text-left px-3.5 py-2 font-mono text-blue-600 dark:text-blue-400" @click="copyDevId(contextMenu.file);closeContextMenu()">複製{{contextMenu.file.is_dir?'資料夾':'檔案'}} ID</button>
      <button class="block w-full text-left px-3.5 py-2" @click="ux.pin(contextMenu.file);closeContextMenu()">{{ux.prefs.pins.some(x=>x.id===contextMenu?.file.id)?'取消釘選':'釘選至首頁'}}</button>
      <button v-if="officeEnabled && canWriteCurrentDrive && !contextMenu.file.is_dir && /[.](docx?|xlsx?|pptx?|odt|ods|odp)$/i.test(contextMenu.file.name)" class="block w-full text-left px-3.5 py-2" @click="openOffice(contextMenu.file)">Office 線上編輯</button>
      <button class="block w-full text-left px-3.5 py-2" @click="editTag(contextMenu.file)">編輯標籤</button>
      <button
        type="button"
        class="w-full px-3.5 py-2 text-left hover:bg-slate-100 dark:hover:bg-slate-800"
        @click="runContextAction('open')"
      >
        {{ contextMenu.file.is_dir ? '開啟資料夾' : '線上預覽' }}
      </button>
      <button
        v-if="selectedIds.length > 1 && selectedIds.includes(contextMenu.file.id)"
        type="button"
        class="w-full px-3.5 py-2 text-left hover:bg-slate-100 dark:hover:bg-slate-800 font-medium text-blue-600 dark:text-blue-400"
        @click="runContextAction('batch-download')"
      >
        下載已選項目 ({{ selectedIds.length }} 項 ZIP)
      </button>
      <button
        type="button"
        class="w-full px-3.5 py-2 text-left hover:bg-slate-100 dark:hover:bg-slate-800"
        @click="runContextAction('download')"
      >
        {{ contextMenu.file.is_dir ? '下載資料夾 (ZIP)' : '下載檔案' }}
      </button>
      <button
        v-if="!contextMenu.file.is_dir"
        type="button"
        class="w-full px-3.5 py-2 text-left hover:bg-slate-100 dark:hover:bg-slate-800"
        @click="runContextAction('share')"
      >
        公開分享
      </button>
      <button
        v-if="!contextMenu.file.is_dir"
        type="button"
        class="w-full px-3.5 py-2 text-left hover:bg-slate-100 dark:hover:bg-slate-800"
        @click="runContextAction('versions')"
      >
        歷史版本
      </button>
      <button
        type="button"
        class="w-full px-3.5 py-2 text-left hover:bg-slate-100 dark:hover:bg-slate-800"
        @click="runContextAction('star')"
      >
        {{ contextMenu.file.is_starred ? '取消星號' : '加入星號' }}
      </button>
      <button
        v-if="canWriteCurrentDrive"
        type="button"
        class="w-full px-3.5 py-2 text-left hover:bg-slate-100 dark:hover:bg-slate-800"
        @click="runContextAction('rename')"
      >
        重新命名 (F2)
      </button>
      <button
        v-if="!contextMenu.file.is_dir && canWriteCurrentDrive"
        type="button"
        class="w-full px-3.5 py-2 text-left hover:bg-slate-100 dark:hover:bg-slate-800"
        @click="runContextAction('copy-clipboard')"
      >
        複製
      </button>
      <button
        v-if="canWriteCurrentDrive"
        type="button"
        class="w-full px-3.5 py-2 text-left hover:bg-slate-100 dark:hover:bg-slate-800"
        @click="runContextAction('cut-clipboard')"
      >
        剪下
      </button>
      <button
        v-if="!contextMenu.file.is_dir && canWriteCurrentDrive"
        type="button"
        class="w-full px-3.5 py-2 text-left hover:bg-slate-100 dark:hover:bg-slate-800"
        @click="runContextAction('copy')"
      >
        建立複本
      </button>
      <template v-if="contextMenu && matchedPluginActions(contextMenu.file).length > 0">
        <div class="my-1 border-t border-slate-100 dark:border-slate-800" />
        <button
          v-for="act in matchedPluginActions(contextMenu.file)"
          :key="act.plugin_id + ':' + act.action_id"
          type="button"
          class="w-full px-3.5 py-2 text-left text-indigo-600 dark:text-indigo-400 hover:bg-indigo-50 dark:hover:bg-indigo-950/30"
          :title="act.description || act.plugin_name"
          @click="runPluginFileAction(act, contextMenu.file)"
        >
          {{ act.label }}
        </button>
      </template>
      <template v-if="canWriteCurrentDrive">
        <div class="my-1 border-t border-slate-100 dark:border-slate-800" />
        <button
          type="button"
          class="w-full px-3.5 py-2 text-left text-rose-600 hover:bg-rose-50 dark:hover:bg-rose-950/30"
          @click="runContextAction('trash')"
        >
          移至垃圾桶 (Del)
        </button>
      </template>
    </div>

    <!-- 空白處右鍵選單 -->
    <div
      v-if="blankContextMenu"
      class="fixed z-50 w-52 py-1.5 rounded-xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-700 shadow-xl text-sm"
      :style="{ left: `${blankContextMenu.x}px`, top: `${blankContextMenu.y}px` }"
      @click.stop
    >
      <button
        v-if="canWriteCurrentDrive"
        type="button"
        class="w-full px-3.5 py-2 text-left hover:bg-slate-100 dark:hover:bg-slate-800"
        @click="runBlankContextAction('new-folder')"
      >
        新增資料夾
      </button>
      <button
        v-if="canWriteCurrentDrive"
        type="button"
        class="w-full px-3.5 py-2 text-left hover:bg-slate-100 dark:hover:bg-slate-800"
        @click="runBlankContextAction('new-text')"
      >
        新增文字檔案
      </button>
      <button
        v-if="canWriteCurrentDrive && clipboard && clipboard.items.length > 0 && clipboard.driveId === selectedDriveId"
        type="button"
        class="w-full px-3.5 py-2 text-left hover:bg-slate-100 dark:hover:bg-slate-800 font-medium text-blue-600 dark:text-blue-400"
        @click="runBlankContextAction('paste')"
      >
        貼上（{{ clipboard.mode === 'cut' ? '移動' : '複製' }} {{ clipboard.items.length }} 項）
      </button>
      <div class="my-1 border-t border-slate-100 dark:border-slate-800" />
      <button
        type="button"
        class="w-full px-3.5 py-2 text-left hover:bg-slate-100 dark:hover:bg-slate-800"
        @click="runBlankContextAction('refresh')"
      >
        重新整理
      </button>
    </div>

    </template>

    <!-- 建立／管理分享連結 Modal（取代 prompt，支援密碼驗證、已分享防重複與撤銷重建） -->
    <div v-if="shareModalFile" class="fixed inset-0 z-50 bg-black/60 flex items-center justify-center p-4" @click.self="closeShareModal">
      <div class="bg-white dark:bg-slate-900 rounded-2xl max-w-md w-full p-6 space-y-4 shadow-xl">
        <div class="flex items-center justify-between">
          <h3 class="font-bold text-base truncate">分享檔案：{{ shareModalFile.name }}</h3>
          <button type="button" class="text-xs px-2.5 py-1 rounded border" @click="closeShareModal">關閉</button>
        </div>

        <!-- 若已存在有效分享連結，提示並提供複製或撤銷重建 -->
        <div v-if="existingShareUrl" class="p-3.5 rounded-xl bg-amber-50 dark:bg-amber-950/40 border border-amber-300 dark:border-amber-800 space-y-2 text-xs">
          <div class="font-semibold text-amber-800 dark:text-amber-200">此檔案目前已有有效分享連結！</div>
          <code class="block break-all text-slate-700 dark:text-slate-300">{{ existingShareUrl }}</code>
          <div class="flex items-center gap-2 pt-1">
            <button type="button" class="px-2.5 py-1 rounded bg-amber-600 text-white" @click="copyText(existingShareUrl)">
              複製現有連結
            </button>
            <span class="text-amber-700 dark:text-amber-300">或於下方設定新密碼並撤銷重建</span>
          </div>
        </div>

        <form class="space-y-3" @submit.prevent="submitShareModal">
          <div>
            <label class="block text-xs font-medium mb-1">分享密碼（選填，留空不設密碼；若設定至少 4 個字元）</label>
            <input
              v-model="sharePasswordInput"
              type="password"
              placeholder="留空為無密碼，或輸入至少 4 碼"
              class="w-full px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent focus:outline-none focus:ring-2 focus:ring-blue-500"
            />
          </div>
          <p v-if="shareModalError" class="text-xs text-rose-600 font-medium">{{ shareModalError }}</p>
          <div class="flex justify-end gap-2 pt-1">
            <button type="button" class="px-4 py-2 text-xs rounded-lg border" @click="closeShareModal">取消</button>
            <button
              type="submit"
              :disabled="shareSubmitting"
              class="px-4 py-2 text-xs rounded-lg bg-blue-600 hover:bg-blue-700 disabled:opacity-50 text-white font-medium"
            >
              {{ existingShareUrl ? '撤銷舊連結並重新分享' : '建立公開分享連結' }}
            </button>
          </div>
        </form>
      </div>
    </div>

    <FilePreviewModal :file="previewTarget" :allow-edit="canWriteCurrentDrive" @close="previewTarget=null" @saved="loadFiles" @extract="file=>enqueueItemsWithConflictCheck(selectedDriveId,[{file,parentId:currentParentId,folderLabel:''}])" />
    <!-- 歷史版本 Modal -->
    <div v-if="versionsModalFile" class="fixed inset-0 z-50 bg-black/60 flex items-center justify-center p-4" @click.self="versionsModalFile = null">
      <div class="bg-white dark:bg-slate-900 rounded-2xl max-w-lg w-full p-6 space-y-4 shadow-2xl">
        <div class="flex items-start justify-between gap-3">
          <div class="min-w-0">
            <h3 class="font-bold break-all">歷史版本：{{ versionsModalFile.name }}</h3>
            <p class="text-xs text-slate-400 mt-0.5">
              目前為版本 v{{ versionsModalFile.version_count || 1 }} · 回滾時會自動保留現行版本為歷史紀錄
            </p>
          </div>
          <button
            type="button"
            class="text-xs px-3 py-1.5 rounded-lg border border-slate-300 dark:border-slate-700 hover:bg-slate-100 dark:hover:bg-slate-800 shrink-0 whitespace-nowrap"
            @click="versionsModalFile = null"
          >
            關閉
          </button>
        </div>
        <div v-if="fileVersions.length === 0" class="text-sm text-slate-400">目前僅有最新版本（尚未有舊版紀錄）</div>
        <div class="max-h-[55vh] overflow-y-auto divide-y divide-slate-100 dark:divide-slate-800">
          <div v-for="v in fileVersions" :key="v.id" class="flex items-center justify-between gap-3 text-sm py-2.5">
            <div class="min-w-0">
              <div class="font-medium flex items-center gap-2 flex-wrap">
                <span>版本 v{{ v.version_num }} · {{ formatBytes(v.size_bytes) }}</span>
                <span
                  v-if="isSameAsCurrentVersion(versionsModalFile, v)"
                  class="text-[11px] px-2 py-0.5 rounded-full bg-emerald-100 text-emerald-700 dark:bg-emerald-950/60 dark:text-emerald-300 font-semibold"
                >
                  與現行版本相同
                </span>
              </div>
              <div class="text-xs text-slate-400">{{ new Date(v.created_at).toLocaleString('zh-TW') }}</div>
            </div>
            <div class="flex items-center gap-1.5 shrink-0">
              <button
                v-if="canWriteCurrentDrive"
                type="button"
                :disabled="restoringVersionId === v.id || deletingVersionId === v.id || isSameAsCurrentVersion(versionsModalFile, v)"
                :title="isSameAsCurrentVersion(versionsModalFile, v) ? '目前檔案內容已與此版本相同，無需重複回滾' : '回滾至此版本'"
                class="text-xs px-2.5 py-1.5 rounded-lg bg-amber-600 hover:bg-amber-700 disabled:opacity-40 disabled:cursor-not-allowed text-white whitespace-nowrap"
                @click="restoreVersion(versionsModalFile, v)"
              >
                {{ restoringVersionId === v.id ? '回滾中...' : '回滾至此版' }}
              </button>
              <button
                type="button"
                class="text-xs px-2.5 py-1.5 rounded-lg bg-blue-600 hover:bg-blue-700 text-white whitespace-nowrap"
                @click="downloadVersion(versionsModalFile.id, v.id)"
              >
                下載此版
              </button>
              <button
                v-if="canWriteCurrentDrive"
                type="button"
                :disabled="deletingVersionId === v.id || restoringVersionId === v.id"
                class="text-xs px-2.5 py-1.5 rounded-lg border border-rose-300 dark:border-rose-800 text-rose-600 hover:bg-rose-50 dark:hover:bg-rose-950/40 disabled:opacity-40 whitespace-nowrap"
                @click="deleteVersion(versionsModalFile, v)"
              >
                {{ deletingVersionId === v.id ? '刪除中...' : '刪除' }}
              </button>
            </div>
          </div>
        </div>
      </div>
    </div>

    <!-- 上傳同名檔案衝突彈窗 -->
    <UploadConflictModal
      :visible="conflictModalOpen"
      :current="activeConflict"
      :current-index="conflictIndex"
      :total-conflicts="conflictQueue.length"
      @decide="handleConflictDecision"
    />

    <!-- 共用硬碟成員管理 Modal -->
    <div v-if="showMembersModal && membersTargetDrive" class="fixed inset-0 z-50 bg-black/60 flex items-center justify-center p-4" @click.self="closeMembersModal">
      <div class="bg-white dark:bg-slate-900 rounded-2xl max-w-lg w-full p-6 space-y-4">
        <div class="flex items-center justify-between gap-2">
          <div class="min-w-0">
            <h3 class="font-bold truncate">共用硬碟成員管理</h3>
            <p class="text-xs text-slate-400 truncate mt-0.5">
              {{ membersTargetDrive.name }}
              <span v-if="!isOwnDrive(membersTargetDrive, auth.user?.id)">
                · 擁有者 {{ driveOwnerDisplay(membersTargetDrive) }}
              </span>
            </p>
          </div>
          <button type="button" class="text-xs px-2.5 py-1 rounded border shrink-0" @click="closeMembersModal">關閉</button>
        </div>
        <form v-if="canManageMembersTarget" class="flex gap-2" @submit.prevent="addMember">
          <input v-model="newMemberIdentifier" required placeholder="輸入使用者帳號或 Email" class="flex-1 px-3 py-2 text-xs rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent" />
          <select v-model="newMemberRole" class="px-2 py-2 text-xs rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-900">
            <option value="viewer">檢視者</option>
            <option value="editor">編輯者</option>
            <option value="admin">管理員</option>
          </select>
          <button type="submit" class="px-3 py-2 text-xs rounded-lg bg-blue-600 text-white">新增</button>
        </form>
        <p v-if="membersError" class="text-xs text-rose-600 font-medium">{{ membersError }}</p>
        <div class="divide-y divide-slate-100 dark:divide-slate-800">
          <div v-if="driveMembers.length === 0" class="py-4 text-xs text-slate-400">尚未加入任何共用成員</div>
          <div v-for="m in driveMembers" :key="m.user_id" class="py-2.5 flex items-center justify-between text-sm">
            <div class="flex items-center gap-2">
              <span class="font-medium">{{ m.username || m.user_id }}</span>
              <span class="text-xs px-2 py-0.5 rounded-full border" :class="driveRoleBadgeClass(m.role)">
                {{ driveRoleLabel(m.role) }}
              </span>
            </div>
            <button v-if="canManageMembersTarget" type="button" class="text-xs text-rose-600 hover:underline" @click="removeMember(m.user_id)">移除</button>
          </div>
        </div>
      </div>
    </div>

    <!-- 硬碟重新命名 Modal -->
    <DriveRenameModal
      :drive="renameModalDrive"
      @close="renameModalDrive = null"
      @renamed="handleDriveRenamed"
    />
  </div>
</template>

<script setup lang="ts">
import FilePreviewModal from '@/components/FilePreviewModal.vue'
import {usePlayer} from '@/stores/player'
const player=usePlayer()
import Thumb from '@/components/Thumb.vue'
import DevInfoPanel from '@/components/dev/DevInfoPanel.vue'
import { useDeveloperMode } from '@/composables/useDeveloperMode'
import { buildDriveSnippets, buildFileSnippets, buildFolderSnippets } from '@/utils/developerSnippets'
import {useExperience} from '@/stores/experience'
import { nextTick,ref, computed, watch, onMounted, onUnmounted } from 'vue'
import { getPluginsUIManifest, invokePluginAction, matchesMimePatterns, type UIFileAction } from '@/api/plugins'
import { RouterLink, useRoute, useRouter } from 'vue-router'
import {
  ArrowLeft,
  Search,
  FolderPlus,
  FolderUp,
  Upload,
  Lock,
  Users,
  Inbox,
  Folder,
  FileText,
  Star,
  History,
  Download,
  Share2,
  Pencil,
  Trash2,
} from 'lucide-vue-next'
import { apiRequest, formatBytes, type Drive } from '@/api/client'
import { useAuthStore } from '@/stores/auth'
import { useDownloadStore } from '@/stores/downloads'
import { useTransferStore, type TransferStatus, type TransferTask } from '@/stores/transfers'
import { useConfirm } from '@/composables/useConfirm'
import { useInputDialogStore } from '@/stores/inputDialog'
import { copyToClipboard } from '@/utils/clipboard'
import { encryptFileForUpload, MAX_E2EE_FILE_BYTES } from '@/utils/e2ee'
import {
  DEFAULT_CONFLICT_CHECK_CONCURRENCY,
  ensureFolderHierarchy,
  extractParentDir,
  runWithConcurrency,
} from '@/utils/folderUpload'
import {
  canManageDrive,
  canWriteDrive,
  driveOwnerDisplay,
  driveRoleBadgeClass,
  driveRoleLabel,
  getDriveAccessRole,
  isOwnDrive,
} from '@/utils/driveMeta'
import DriveOverviewGrid from '@/components/DriveOverviewGrid.vue'
import DriveSwitcher from '@/components/DriveSwitcher.vue'
import DriveRenameModal from '@/components/DriveRenameModal.vue'
import UploadConflictModal, {
  type ConflictChoice,
  type UploadConflictEntry,
} from '@/components/UploadConflictModal.vue'

interface FileItem {
  id: string
  drive_id: string
  parent_id: string
  name: string
  created_at?:string
  path?: string
  is_dir: boolean
  mime_type: string
  size_bytes: number
  sha256?: string
  version_count: number
  is_starred: boolean
  updated_at: string
}

const ux=useExperience()
const auth = useAuthStore()
const downloads = useDownloadStore()
const transfers = useTransferStore()
const route = useRoute()
const router = useRouter()
const { confirm, confirmDelete, isConfirmOpen } = useConfirm()
const inputDialog = useInputDialogStore()
const contextMenuEl = ref<HTMLElement | null>(null)

const sharedDrives = ref<Drive[]>([])
const allDrives = computed(() => {
  const seen = new Set<string>()
  const merged: Drive[] = []
  for (const d of [...auth.drives, ...sharedDrives.value]) {
    if (seen.has(d.id)) continue
    seen.add(d.id)
    merged.push(d)
  }
  return merged
})
const selectedDriveId = ref('')
const currentParentId = ref('')
// 開發者模式：目前硬碟 + 所在資料夾的可複製片段（根目錄時只有硬碟片段）
const origin = window.location.origin
const { enabled: devMode } = useDeveloperMode()
const currentDevSnippets = computed(() => [
  ...buildDriveSnippets(origin, { id: selectedDriveId.value }),
  ...buildFolderSnippets(origin, selectedDriveId.value, currentParentId.value),
])
async function copyDevId(f: FileItem) {
  ux.notify((await copyToClipboard(f.id)) ? `已複製 ID：${f.id}` : '無法存取剪貼簿，請從詳細資料手動複製')
}
const breadcrumbs = ref<{ id: string; name: string }[]>([])
const files = ref<FileItem[]>([])
const selectedIds = ref<string[]>([])
const isDragging = ref(false)
const searchQuery = ref('')
const inSearchMode = ref(false)
const shareResultUrl = ref('')
const shareResultTitle = ref('')
const shareCopied = ref(false)
const uploadsMinimized = ref(false)
const isPackingZip = ref(false)
const actionError = ref('')

const contextMenu = ref<{ x: number; y: number; file: FileItem } | null>(null)
const pluginActions = ref<UIFileAction[]>([])

function matchedPluginActions(file: FileItem): UIFileAction[] {
  if (file.is_dir) return []
  return pluginActions.value.filter((a) => matchesMimePatterns(file.mime_type, a.mime_patterns))
}

const officeEnabled = ref(false)
onMounted(async () => {
  try {
    const {features} = await apiRequest<{features:{wopi_enabled:boolean}}>('/api/v1/public/features')
    officeEnabled.value = features.wopi_enabled
  } catch { officeEnabled.value = false }
})

async function openOffice(file: FileItem) {
  closeContextMenu()
  actionError.value = ''
  const tab = window.open('', '_blank')
  if (!tab) { actionError.value = '請允許開啟 Office 編輯視窗'; return }
  tab.opener = null
  try {
    const info = await apiRequest<{url:string;token:string;ttl:number}>('/api/v1/files/'+encodeURIComponent(file.id)+'/office',{method:'POST'})
    if (new URL(info.url).protocol !== 'https:') throw Error('Office 網址需要 HTTPS')
    const form = tab.document.createElement('form')
    form.action = info.url
    form.method = 'POST'
    for (const [name,value] of Object.entries({access_token:info.token,access_token_ttl:String(info.ttl)})) {
      const input = tab.document.createElement('input')
      input.type='hidden'
      input.name=name
      input.value=value
      form.appendChild(input)
    }
    tab.document.body.appendChild(form)
    form.submit()
  } catch (e) {
    tab.close()
    actionError.value = e instanceof Error ? e.message : 'Office 服務無法使用'
  }
}

async function runPluginFileAction(act: UIFileAction, file: FileItem) {
  closeContextMenu()
  actionError.value = ''
  try {
    const res = await invokePluginAction(act.plugin_id, act.action_id, {
      file_id: file.id,
      drive_id: selectedDriveId.value,
      input: {},
    })
    ux.notify(res.message || `插件「${act.plugin_name}」動作執行完成`)
    void loadFiles()
  } catch (err) {
    actionError.value = err instanceof Error ? err.message : '執行插件動作失敗'
  }
}
const blankContextMenu = ref<{ x: number; y: number } | null>(null)
const clipboard = ref<{ mode: 'copy' | 'cut'; driveId: string; items: FileItem[] } | null>(null)
const restoringVersionId = ref('')
const deletingVersionId = ref('')
const copiedPathFileId = ref('')

const conflictModalOpen = ref(false)
const conflictQueue = ref<UploadConflictEntry[]>([])
const conflictIndex = ref(0)
const activeConflict = computed(() => conflictQueue.value[conflictIndex.value] || null)
let conflictResolver: ((payload: { choice: ConflictChoice; applyToAll: boolean }) => void) | null = null

const shareModalFile = ref<FileItem | null>(null)
const sharePasswordInput = ref('')
const shareModalError = ref('')
const shareSubmitting = ref(false)
const existingShareUrl = ref('')

const visibleTransfers = computed(() => {
  // The store prepends new tasks. Match the scheduler's oldest-first order.
  const rows: TransferTask[] = []
  const tasks = transfers.tasks
  for (const status of ['uploading', 'verifying', 'queued', 'failed', 'paused']) {
    for (let i = tasks.length - 1; i >= 0; i--) {
      if (tasks[i].status === status) rows.push(tasks[i])
      if (rows.length === 5) return rows
    }
  }
  return rows
})

function transferPercent(t: TransferTask): number {
  if (t.status === 'completed') return 100
  if (t.totalBytes <= 0) return t.completedChunks.length > 0 ? 100 : 0
  return Math.min(99, Math.round((t.uploadedBytes / t.totalBytes) * 100))
}

function transferStatusLabel(s: TransferStatus): string {
  const map: Record<TransferStatus, string> = {
    queued: '排隊中',
    uploading: '上傳中',
    paused: '已暫停',
    verifying: '背景校驗中',
    completed: '已完成',
    failed: '失敗',
    cancelled: '已取消',
  }
  return map[s]
}

function openContextMenu(e: MouseEvent, f: FileItem) {
  blankContextMenu.value = null
  if (!selectedIds.value.includes(f.id)) {
    selectedIds.value = [f.id]
  }
  const menuW = 200
  const estH = 320
  const x = Math.max(8, Math.min(e.clientX, window.innerWidth - menuW - 8))
  const y = Math.max(8, Math.min(e.clientY, window.innerHeight - estH - 8))
  contextMenu.value = { x, y, file: f }
  // 渲染後依實際選單高度精準夾制，避免靠近視窗底部時偏離游標或超出螢幕
  void nextTick(() => {
    if (!contextMenu.value || !contextMenuEl.value) return
    const rect = contextMenuEl.value.getBoundingClientRect()
    const clampedX = Math.max(8, Math.min(e.clientX, window.innerWidth - rect.width - 8))
    const clampedY = Math.max(8, Math.min(e.clientY, window.innerHeight - rect.height - 8))
    contextMenu.value = { ...contextMenu.value, x: clampedX, y: clampedY }
  })
}

function openBlankContextMenu(e: MouseEvent) {
  if (!selectedDriveId.value) return
  contextMenu.value = null
  const menuW = 216
  const menuH = 190
  const x = Math.min(e.clientX, window.innerWidth - menuW - 8)
  const y = Math.min(e.clientY, window.innerHeight - menuH - 8)
  blankContextMenu.value = { x: Math.max(8, x), y: Math.max(8, y) }
}

function closeContextMenu() {
  contextMenu.value = null
  blankContextMenu.value = null
}

async function runBlankContextAction(action: string) {
  closeContextMenu()
  switch (action) {
    case 'new-folder':
      await createFolderPrompt()
      break
    case 'new-text':
      await createTextFilePrompt()
      break
    case 'paste':
      await pasteFromClipboard()
      break
    case 'refresh':
      await loadFiles()
      break
  }
}

async function createTextFilePrompt() {
  if (!selectedDriveId.value) return
  const rawName = await inputDialog.prompt({
    title: '新增文字檔案',
    message: '請輸入新文字檔案名稱（例如 notes.txt 或 config.json）。',
    initialValue: '新文字文件.txt',
    placeholder: 'notes.txt',
    confirmText: '建立並編輯',
  })
  if (!rawName?.trim()) return
  actionError.value = ''
  try {
    const res = await apiRequest<{ file: FileItem }>('/api/v1/files/text', {
      method: 'POST',
      body: JSON.stringify({
        drive_id: selectedDriveId.value,
        parent_id: currentParentId.value,
        name: rawName.trim(),
        content: '',
      }),
    })
    await loadFiles()
    if (res.file) {
      await openPreview(res.file)
    }
  } catch (err) {
    actionError.value = err instanceof Error ? err.message : '建立文字檔案失敗'
  }
}

async function pasteFromClipboard() {
  if (!clipboard.value || !selectedDriveId.value || clipboard.value.driveId !== selectedDriveId.value) return
  actionError.value = ''
  const { mode, items } = clipboard.value
  const target=currentParentId.value
  try {
    for (const item of items) {
      if (mode === 'copy') {
        if (item.is_dir) continue
        await apiRequest(`/api/v1/files/${item.id}/copy`, {
          method: 'POST',
          body: JSON.stringify({ parent_id: target }),
        })
      } else {
        if (item.id === target) continue
        await apiRequest(`/api/v1/files/${item.id}`, {
          method: 'PATCH',
          body: JSON.stringify({ parent_id: target }),
        })
      }
    }
    if (mode === 'cut') {
      undoMove(items)
      clipboard.value = null
    }
    await loadFiles()
  } catch (err) {
    actionError.value = err instanceof Error ? err.message : '貼上失敗'
  }
}

async function runContextAction(action: string) {
  const f = contextMenu.value?.file
  closeContextMenu()
  if (!f) return
  switch (action) {
    case 'open':
      if (f.is_dir) enterFolder(f)
      else await openPreview(f)
      break
    case 'download':
      if (f.is_dir) await downloadFolderAsZip(f)
      else await downloadFile(f)
      break
    case 'batch-download':
      await batchDownload()
      break
    case 'share':
      createShare(f)
      break
    case 'versions':
      await openVersions(f)
      break
    case 'star':
      await toggleStar(f)
      break
    case 'rename':
      await renameFile(f)
      break
    case 'copy-clipboard': {
      const targets =
        selectedIds.value.length > 1 && selectedIds.value.includes(f.id)
          ? files.value.filter((item) => selectedIds.value.includes(item.id) && !item.is_dir)
          : [f]
      clipboard.value = { mode: 'copy', driveId: f.drive_id, items: targets }
      ux.notify(`已複製 ${targets.length} 個項目，請在同一硬碟中貼上`)
      break
    }
    case 'cut-clipboard': {
      const targets =
        selectedIds.value.length > 1 && selectedIds.value.includes(f.id)
          ? files.value.filter((item) => selectedIds.value.includes(item.id))
          : [f]
      clipboard.value = { mode: 'cut', driveId: f.drive_id, items: targets }
      ux.notify(`已剪下 ${targets.length} 個項目，請在同一硬碟中貼上`)
      break
    }
    case 'copy':
      actionError.value = ''
      try {
        await apiRequest(`/api/v1/files/${f.id}/copy`, {
          method: 'POST',
          body: JSON.stringify({ parent_id: currentParentId.value }),
        })
        ux.notify(`已建立「${f.name}」的複本`)
        await loadFiles()
      } catch (err) {
        actionError.value = err instanceof Error ? err.message : '建立複本失敗'
      }
      break
    case 'trash':
      await trashFile(f)
      break
  }
}

const previewTarget=ref<FileItem|null>(null)

const versionsModalFile = ref<FileItem | null>(null)
const fileVersions = ref<{ id: string; version_num: number; size_bytes: number; sha256?: string; created_at: string }[]>([])

const showMembersModal = ref(false)
const membersTargetDrive = ref<Drive | null>(null)
const membersError = ref('')
const driveMembers = ref<{ user_id: string; username: string; role: string }[]>([])
const newMemberIdentifier = ref('')
const newMemberRole = ref('editor')

const renameModalDrive = ref<Drive | null>(null)

const currentDrive = computed(() => allDrives.value.find((d) => d.id === selectedDriveId.value) || null)
const currentDriveIsOwn = computed(() => isOwnDrive(currentDrive.value, auth.user?.id))
const currentDriveRole = computed(() => getDriveAccessRole(currentDrive.value, auth.user?.id))
const canWriteCurrentDrive = computed(() => canWriteDrive(currentDrive.value, auth.user?.id, auth.isAdmin))
const canManageCurrentDrive = computed(() => canManageDrive(currentDrive.value, auth.user?.id, auth.isAdmin))
const canManageMembersTarget = computed(() => canManageDrive(membersTargetDrive.value, auth.user?.id, auth.isAdmin))
const allSelected = computed(() => files.value.length > 0 && selectedIds.value.length === files.value.length)
const batchDownloadLabel = computed(() => {
  if (isPackingZip.value) return '打包 ZIP 中...'
  if (selectedIds.value.length === 1) {
    const target = files.value.find((f) => f.id === selectedIds.value[0])
    return target?.is_dir ? '下載資料夾 (ZIP)' : '下載檔案'
  }
  return `下載 ZIP (${selectedIds.value.length})`
})

function toggleSelect(id: string) {
  if (selectedIds.value.includes(id)) {
    selectedIds.value = selectedIds.value.filter((x) => x !== id)
  } else {
    selectedIds.value.push(id)
  }
}

function toggleSelectAll() {
  selectedIds.value = allSelected.value ? [] : files.value.map((f) => f.id)
}

const detail=ref<FileItem|null>(null),help=ref(false),picker=ref(''),loading=ref(false)
const folderKey=computed(()=>selectedDriveId.value+':'+currentParentId.value)
const view=computed({get:()=>ux.prefs.folders[folderKey.value]||ux.prefs.view,set:(v:string)=>{ux.prefs.folders[folderKey.value]=v;void ux.save()}})
const sort=ref(''),desc=ref(false),page=ref(0)
watch(()=>ux.prefs.sort,s=>sort.value=s,{immediate:true})
const grid=computed(()=>['網格','大型縮圖'].includes(view.value))
const chosen=computed(()=>new Set(selectedIds.value))
const collator=new Intl.Collator('zh-TW',{numeric:true})
const sorted=computed(()=>[...files.value].sort((a,b)=>Number(b.is_dir)-Number(a.is_dir)||(desc.value?-1:1)*(sort.value==='大小'?a.size_bytes-b.size_bytes:sort.value==='更新時間'?a.updated_at.localeCompare(b.updated_at):collator.compare(a.name,b.name))))
const scrollY=ref(0),viewport=ref<HTMLElement>()
const rowHeight=computed(()=>view.value==='緊湊'?48:60)
const start=computed(()=>Math.max(0,Math.floor(scrollY.value/rowHeight.value)-8))
const end=computed(()=>Math.min(sorted.value.length,start.value+72))
let hoverTimer=0
function stopHover(){clearTimeout(hoverTimer)}
function hoverFolder(e:DragEvent,f:FileItem){
 if(!f.is_dir||!e.dataTransfer?.types.includes('application/x-mycloud')||dragged.some(x=>x.id===f.id))return
 stopHover()
 hoverTimer=window.setTimeout(()=>enterFolder(f),1000)
}
let anchor='',dragged:FileItem[]=[],loadID=0
const positions=new Map<string,number>()
watch(folderKey,(_,old)=>{positions.set(old,scrollY.value);detail.value=null;anchor='';page.value=0;scrollY.value=positions.get(folderKey.value)||0},{flush:'sync'})
watch([view,sort,desc],()=>{page.value=scrollY.value=0;if(viewport.value)viewport.value.scrollTop=0})
function activate(f:FileItem){if(f.is_dir)enterFolder(f);else void openPreview(f)}
function choose(e:MouseEvent,f:FileItem){
 if((e.target as HTMLElement).closest('button,input')&&e.currentTarget!==e.target&&!(e.shiftKey||e.ctrlKey||e.metaKey))return
 const i=sorted.value.findIndex(x=>x.id===anchor),j=sorted.value.indexOf(f)
 if(e.shiftKey&&i>=0)selectedIds.value=sorted.value.slice(Math.min(i,j),Math.max(i,j)+1).map(x=>x.id)
 else{anchor=f.id;if(e.ctrlKey||e.metaKey)toggleSelect(f.id);else selectedIds.value=[f.id]}
}
async function editTag(f:FileItem){
 closeContextMenu()
 const before=ux.prefs.tags[f.id]||''
 const text=await inputDialog.prompt({
  title:'編輯標籤',
  message:`為「${f.name}」設定自訂標籤（留空可移除標籤，最多 40 字）。`,
  initialValue:before,
  placeholder:'例如：重要、待整理',
  allowEmpty:true,
  confirmText:'儲存標籤',
 })
 if(text===null)return
 ux.prefs.tags[f.id]=text.trim().slice(0,40)
 void ux.save()
 ux.notify('標籤已更新',async()=>{ux.prefs.tags[f.id]=before;await ux.save()})
}
const box=ref<Record<string,string>|null>(null)
let stopBox=()=>{}
function boxStart(e:PointerEvent){
 if(e.button!==0||e.pointerType!=='mouse'||(e.target as HTMLElement).closest('button,input,select,[data-entry]'))return
 const root=e.currentTarget as HTMLElement
 const keep=e.ctrlKey?[...selectedIds.value]:[]
 const move=(p:PointerEvent)=>{
  const x=Math.min(p.clientX,e.clientX),y=Math.min(p.clientY,e.clientY),w=Math.abs(p.clientX-e.clientX),h=Math.abs(p.clientY-e.clientY)
  if(w+h<6)return
  box.value={left:x+'px',top:y+'px',width:w+'px',height:h+'px'}
  const ids=new Set(keep)
  root.querySelectorAll<HTMLElement>('[data-entry]').forEach(el=>{
    const r=el.getBoundingClientRect()
    if(r.left<=x+w&&r.right>=x&&r.top<=y+h&&r.bottom>=y)ids.add(el.dataset.entry!)
  })
  selectedIds.value=[...ids]
 }
 stopBox=()=>{box.value=null;window.removeEventListener('pointermove',move);window.removeEventListener('pointerup',stopBox);window.removeEventListener('pointercancel',stopBox)}
 window.addEventListener('pointermove',move);window.addEventListener('pointerup',stopBox);window.addEventListener('pointercancel',stopBox)
}
function startDrag(e:DragEvent,f:FileItem){
 if(inSearchMode.value||!canWriteCurrentDrive.value){e.preventDefault();return}
 dragged=chosen.value.has(f.id)?files.value.filter(x=>chosen.value.has(x.id)):[f]
 e.dataTransfer?.setData('application/x-mycloud',String(dragged.length))
}
function allowMove(e:DragEvent,f?:FileItem){
 if((!f||f.is_dir)&&e.dataTransfer?.types.includes('application/x-mycloud'))e.preventDefault()
}
async function dropItem(e:DragEvent,f?:FileItem,target=f?.id||''){
 if(e.defaultPrevented||!dragged.length||!e.dataTransfer?.types.includes('application/x-mycloud')||f&&!f.is_dir)return
 e.preventDefault();e.stopPropagation()
 stopHover();const items=dragged;dragged=[]
 if(items.some(x=>x.id===target||x.parent_id===target))return
 const moved:FileItem[]=[]
 try{for(const x of items){await patch(x.id,{parent_id:target});moved.push(x)}}
 catch(e){actionError.value=String(e)}
 if(moved.length)undoMove(moved)
 await loadFiles()
}
function patch(id:string,data:object){return apiRequest('/api/v1/files/'+id,{method:'PATCH',body:JSON.stringify(data)})}
function undoMove(items:FileItem[]){
 ux.notify('已移動 '+items.length+' 個項目',async()=>{for(const x of items)await patch(x.id,{parent_id:x.parent_id});await loadFiles()})
}
async function batchState(drive:string,ids:string[],trash:boolean){
 await apiRequest('/api/v1/files/batch-trash',{method:'POST',body:JSON.stringify({drive,ids,trash})})
}
function undoTrash(ids:string[],drive=selectedDriveId.value){
 ux.notify('已將 '+ids.length+' 個項目移至垃圾桶',async()=>{for(let i=0;i<ids.length;i+=10000)await batchState(drive,ids.slice(i,i+10000),false);await loadFiles()})
}
async function loadFiles(opts?: { silent?: boolean }) {
  if (!mounted || !selectedDriveId.value) return
  const silent = Boolean(opts?.silent)
  if (silent && inSearchMode.value) return
  const id = ++loadID
  if (!silent) {
    loading.value = true
    inSearchMode.value = false
    selectedIds.value = []
  }
  try {
    const res = await apiRequest<{ files: FileItem[] }>(
      '/api/v1/drives/' + selectedDriveId.value + '/files?parent_id=' + encodeURIComponent(currentParentId.value),
    )
    if (id !== loadID) return
    const nextFiles = res.files || []
    files.value = nextFiles
    if (silent && selectedIds.value.length > 0) {
      const validIds = new Set(nextFiles.map((f) => f.id))
      selectedIds.value = selectedIds.value.filter((sid) => validIds.has(sid))
    }
    scrollY.value = Math.min(scrollY.value, Math.max(0, files.value.length - 1) * rowHeight.value)
    page.value = Math.min(page.value, Math.max(0, Math.ceil(files.value.length / 60) - 1))
  } catch (e) {
    if (id === loadID && !silent) {
      files.value = []
      actionError.value = String(e)
    }
  } finally {
    if (id === loadID && !silent) {
      loading.value = false
      await nextTick()
      if (viewport.value) viewport.value.scrollTop = scrollY.value
    }
  }
}
async function runSearch(){
 if(searchQuery.value.trim())await router.push({path:'/search',query:{q:searchQuery.value.trim()}})
 else await loadFiles()
}

function clearSearch() {
  searchQuery.value = ''
  void loadFiles()
}

function syncFolderUrl(folderId: string, label?: string) {
  if (!selectedDriveId.value) return
  const currentQ = typeof route.query.folder === 'string' ? route.query.folder : ''
  if (currentQ === folderId) return
  const nextQuery: Record<string, string> = {}
  if (folderId) {
    nextQuery.folder = folderId
    if (label) nextQuery.label = label
  }
  void router.push({ name: 'drive-detail', params: { driveId: selectedDriveId.value }, query: nextQuery })
}

function resetToRoot() {
  currentParentId.value = ''
  breadcrumbs.value = []
  syncFolderUrl('')
  void loadFiles()
}

function enterFolder(f: FileItem) {
  currentParentId.value = f.id
  breadcrumbs.value.push({ id: f.id, name: f.name })
  syncFolderUrl(f.id, f.name)
  void loadFiles()
}

function navigateBreadcrumb(idx: number) {
  if (idx < 0) {
    resetToRoot()
    return
  }
  breadcrumbs.value = breadcrumbs.value.slice(0, idx + 1)
  const target = breadcrumbs.value[idx]
  currentParentId.value = target.id
  syncFolderUrl(target.id, target.name)
  void loadFiles()
}

function askConflictDecision(): Promise<{ choice: ConflictChoice; applyToAll: boolean }> {
  return new Promise((resolve) => {
    conflictResolver = resolve
  })
}

function handleConflictDecision(payload: { choice: ConflictChoice; applyToAll: boolean }) {
  const resolver = conflictResolver
  conflictResolver = null
  if (resolver) {
    resolver(payload)
  }
}

// 統一上傳前同名衝突預檢與批次彈窗決策（支援單檔、多檔、拖曳與資料夾合併上傳）
// 改為分組受控併發檢查，每檢查完一個資料夾就立即將無衝突檔案排入上傳佇列，不需等全部資料夾掃完才開始上傳
async function enqueueItemsWithConflictCheck(
  driveId: string,
  items: Array<{ file: File; parentId: string; folderLabel: string }>,
  existingBatchId?: string,
) {
  if (items.length === 0) return

  // 依目標資料夾分組，批次向後端預檢同名檔案
  const byParent = new Map<string, Array<{ file: File; parentId: string; folderLabel: string }>>()
  for (const item of items) {
    const list = byParent.get(item.parentId) || []
    list.push(item)
    byParent.set(item.parentId, list)
  }

  const groups = Array.from(byParent.entries())
  const batchId =
    existingBatchId ||
    transfers.beginPrepareBatch({
      label: items.length === 1 ? items[0].file.name : `準備上傳 ${items.length} 個檔案`,
      stage: 'conflicts',
      detail: '正在檢查同名檔案...',
      totalFiles: items.length,
      total: groups.length,
    })

  if (existingBatchId) {
    transfers.updatePrepareBatch(batchId, {
      stage: 'conflicts',
      detail: `正在檢查同名檔案（0/${groups.length}）`,
      processed: 0,
      total: groups.length,
      totalFiles: items.length,
    })
  }

  const conflicts: UploadConflictEntry[] = []
  let checkedGroups = 0

  try {
    await runWithConcurrency(groups, DEFAULT_CONFLICT_CHECK_CONCURRENCY, async ([parentId, group]) => {
      const res = await apiRequest<{
        conflicts: Array<{
          name: string
          existing_file_id: string
          existing_size_bytes: number
          existing_updated_at: string
          suggested_name: string
        }>
      }>(`/api/v1/drives/${driveId}/files/check-conflicts`, {
        method: 'POST',
        body: JSON.stringify({
          parent_id: parentId,
          names: group.map((g) => g.file.name),
        }),
      })

      const conflictByName = new Map((res.conflicts || []).map((c) => [c.name, c]))
      const cleanFiles: File[] = []
      for (const g of group) {
        const hit = conflictByName.get(g.file.name)
        if (hit) {
          conflicts.push({
            file: g.file,
            parentId,
            folderLabel: g.folderLabel,
            existingFileId: hit.existing_file_id,
            existingSizeBytes: hit.existing_size_bytes,
            existingUpdatedAt: hit.existing_updated_at,
            suggestedName: hit.suggested_name,
          })
        } else {
          cleanFiles.push(g.file)
        }
      }

      // 無衝突檔案立即進入上傳佇列並開始傳輸，不需等待其餘資料夾檢查完畢
      if (cleanFiles.length > 0) {
        transfers.enqueueFiles(driveId, parentId, cleanFiles, 'replace')
      }

      checkedGroups += 1
      transfers.updatePrepareBatch(batchId, {
        processed: checkedGroups,
        total: groups.length,
        detail: `正在檢查同名檔案（${checkedGroups}/${groups.length}）`,
      })
    })
  } catch {
    actionError.value = '無法確認同名檔案，已暫停加入佇列。請確認連線後重試。'
    return
  } finally {
    transfers.endPrepareBatch(batchId)
  }

  if (conflicts.length === 0) return

  // 有同名衝突時逐一（或套用至全部）詢問使用者選擇「取代 / 另存 / 略過」
  conflictQueue.value = conflicts
  conflictIndex.value = 0
  conflictModalOpen.value = true

  let batchChoice: ConflictChoice | null = null
  try {
    for (let i = 0; i < conflicts.length; i++) {
      conflictIndex.value = i
      const entry = conflicts[i]
      let choice: ConflictChoice
      if (batchChoice) {
        choice = batchChoice
      } else {
        const decision = await askConflictDecision()
        choice = decision.choice
        if (decision.applyToAll) {
          batchChoice = choice
        }
      }
      if(choice==='newer')choice=entry.file.lastModified>Date.parse(entry.existingUpdatedAt)?'replace':'skip'
      if (choice === 'skip') continue
      transfers.enqueueFiles(driveId, entry.parentId, [entry.file], choice)
    }
  } finally {
    conflictModalOpen.value = false
    conflictQueue.value = []
    conflictIndex.value = 0
  }
}

async function handleFileInput(e: Event) {
  const input = e.target as HTMLInputElement
  if (input.files && input.files.length > 0 && selectedDriveId.value) {
    const selected = Array.from(input.files)
    input.value = ''
    await enqueueItemsWithConflictCheck(
      selectedDriveId.value,
      selected.map((file) => ({ file, parentId: currentParentId.value, folderLabel: '' })),
    )
  }
}

// 整個資料夾上傳：同名資料夾自動合併（reuse_existing: true），內部同名檔案再逐一觸發衝突彈窗
async function handleFolderUpload(e: Event) {
  const input = e.target as HTMLInputElement
  if (!input.files || input.files.length === 0 || !selectedDriveId.value) return
  const selected = Array.from(input.files)
  input.value = ''

  await uploadTree(selected.map(file=>({file,rel:file.webkitRelativePath||file.name})))
}

async function uploadTree(selected: { file: File; rel: string }[], existingBatchId?: string) {
  if (selected.length === 0) {
    if (existingBatchId) transfers.endPrepareBatch(existingBatchId)
    return
  }

  const driveId = selectedDriveId.value
  const rootFolder = currentParentId.value
  const firstRootName = selected[0].rel.split('/')[0] || '資料夾'
  const batchLabel = `資料夾「${firstRootName}」（${selected.length} 個檔案）`
  const batchId =
    existingBatchId ||
    transfers.beginPrepareBatch({
      label: batchLabel,
      stage: 'folders',
      detail: '正在準備建立資料夾結構...',
      totalFiles: selected.length,
    })

  if (existingBatchId) {
    transfers.updatePrepareBatch(batchId, {
      label: batchLabel,
      stage: 'folders',
      detail: '正在準備建立資料夾結構...',
      totalFiles: selected.length,
      processed: 0,
      total: 0,
    })
  }

  // 先讓出一個微任務/繪製週期，確保「準備中佇列卡片」立即渲染到畫面上
  await nextTick()

  let handedOffToConflictCheck = false
  try {
    const folderCache = await ensureFolderHierarchy({
      rootParentId: rootFolder,
      relativePaths: selected.map((item) => item.rel),
      createFolder: async (parentId, name) => {
        const res = await apiRequest<{ file: FileItem }>('/api/v1/folders', {
          method: 'POST',
          body: JSON.stringify({
            drive_id: driveId,
            parent_id: parentId,
            name,
            reuse_existing: true,
          }),
        })
        return res.file.id
      },
      onProgress: (created, total) => {
        transfers.updatePrepareBatch(batchId, {
          stage: 'folders',
          processed: created,
          total,
          detail: total > 0 ? `正在建立資料夾結構（${created}/${total}）` : '正在檢查同名檔案...',
        })
      },
      onTopLevelReady: () => {
        // 頂層資料夾建好即非同步刷新列表，不阻塞後續檔案排入上傳佇列
        void loadFiles()
      },
    })

    const uploadPlan = selected.map(({ file, rel }) => {
      const dirPart = extractParentDir(rel)
      const targetParent = folderCache.get(dirPart) ?? rootFolder
      return { file, parentId: targetParent, folderLabel: dirPart }
    })

    handedOffToConflictCheck = true
    await enqueueItemsWithConflictCheck(driveId, uploadPlan, batchId)
  } catch (err) {
    actionError.value = err instanceof Error ? err.message : '建立資料夾結構失敗，請確認連線後重試'
  } finally {
    if (!handedOffToConflictCheck) {
      transfers.endPrepareBatch(batchId)
    }
  }
}

async function handleE2EEUpload(e: Event) {
  const input = e.target as HTMLInputElement
  const rawFile = input.files?.[0]
  input.value = ''
  if (!rawFile || !selectedDriveId.value) return
  actionError.value = ''
  if (rawFile.size > MAX_E2EE_FILE_BYTES) {
    actionError.value = '瀏覽器端 E2EE 加密單檔上限為 256 MiB，避免記憶體不足導致分頁崩潰'
    return
  }
  const pw = await inputDialog.prompt({
    title: '設定 E2EE 端對端加密密碼',
    message: `即將在瀏覽器端以 AES-GCM-256 加密「${rawFile.name}」。伺服器不儲存此密碼亦無法代為復原，請務必牢記並再次確認。`,
    placeholder: '請輸入加密密碼（至少 4 個字元）',
    confirmPlaceholder: '請再次輸入加密密碼以確認',
    inputType: 'password',
    requireConfirm: true,
    minLength: 4,
    confirmText: '加密並上傳',
  })
  if (!pw) return
  try {
    ux.notify('正在於瀏覽器端加密檔案...')
    const encrypted = await encryptFileForUpload(rawFile, pw)
    await enqueueItemsWithConflictCheck(selectedDriveId.value, [
      { file: encrypted, parentId: currentParentId.value, folderLabel: '' },
    ])
  } catch (err) {
    actionError.value = err instanceof Error ? err.message : 'E2EE 加密上傳失敗'
  }
}

function handleDragOver(e: DragEvent) {
  if (!selectedDriveId.value || !canWriteCurrentDrive.value) return
  allowMove(e)
  // 僅當拖曳內容包含本機檔案（Files）時才進入拖曳上傳狀態，避免網頁選取文字拖動誤觸
  const types = e.dataTransfer?.types
  if (!types || !Array.from(types).includes('Files')) return
  e.preventDefault()
  isDragging.value = true
}

function handleDragLeave(e: DragEvent) {
  if (e.currentTarget === e.target) {
    isDragging.value = false
  }
}

async function handleDrop(e: DragEvent) {
  if (!selectedDriveId.value || !canWriteCurrentDrive.value) return
  if(e.dataTransfer?.types.includes('application/x-mycloud')){await dropItem(e,undefined,currentParentId.value);return}
  const types = e.dataTransfer?.types
  if (!types || !Array.from(types).includes('Files')) return
  e.preventDefault()
  isDragging.value = false
  if (e.dataTransfer?.files && e.dataTransfer.files.length > 0 && selectedDriveId.value) {
    const roots=Array.from(e.dataTransfer.items).map(x=>x.webkitGetAsEntry?.())
    if(roots.some(x=>x?.isDirectory)){
      const firstDirName = roots.find((x) => x?.isDirectory)?.name || '資料夾'
      const batchId = transfers.beginPrepareBatch({
        label: `資料夾「${firstDirName}」`,
        stage: 'scanning',
        detail: '正在掃描拖曳的資料夾內容...',
      })
      const tree:{file:File;rel:string}[]=[]
      let lastScanUpdate = 0
      const visit=async(x:FileSystemEntry,prefix:string):Promise<void>=>{
        if(x.isFile){
         const file=await new Promise<File>((resolve,reject)=>(x as FileSystemFileEntry).file(resolve,reject))
         tree.push({file,rel:prefix+x.name})
         const now = Date.now()
         if (now - lastScanUpdate >= 120) {
           lastScanUpdate = now
           transfers.updatePrepareBatch(batchId, {
             totalFiles: tree.length,
             detail: `正在掃描資料夾內容（已找到 ${tree.length} 個檔案）...`,
           })
         }
         return
        }
        const reader=(x as FileSystemDirectoryEntry).createReader()
        while(true){
         const group=await new Promise<FileSystemEntry[]>((resolve,reject)=>reader.readEntries(resolve,reject))
         if(!group.length)break
         for(const child of group)await visit(child,prefix+x.name+'/')
        }
      }
      const target=folderKey.value
      let handedOff = false
      try{
       for(const root of roots)if(root)await visit(root,'')
       if(target!==folderKey.value)throw Error('目標資料夾已變更，請重新拖曳')
       handedOff = true
       await uploadTree(tree, batchId)
      }catch(err){actionError.value=String(err)}
      finally{
       if (!handedOff) transfers.endPrepareBatch(batchId)
      }
      return
    }
    const dropped = Array.from(e.dataTransfer.files)
    await enqueueItemsWithConflictCheck(
      selectedDriveId.value,
      dropped.map((file) => ({ file, parentId: currentParentId.value, folderLabel: '' })),
    )
  }
}

async function copyShareUrl() {
  if (!shareResultUrl.value) return
  const ok = await copyToClipboard(shareResultUrl.value)
  if (!ok) {
    actionError.value = '無法存取剪貼簿，請手動選取網址複製'
    return
  }
  shareCopied.value = true
  setTimeout(() => {
    shareCopied.value = false
  }, 2000)
}

async function createFolderPrompt() {
  if (!selectedDriveId.value) return
  const name = await inputDialog.prompt({
    title: '新增資料夾',
    placeholder: '請輸入新資料夾名稱',
    confirmText: '建立資料夾',
  })
  if (!name?.trim()) return
  actionError.value = ''
  try {
    await apiRequest('/api/v1/folders', {
      method: 'POST',
      body: JSON.stringify({ drive_id: selectedDriveId.value, parent_id: currentParentId.value, name: name.trim() }),
    })
    await loadFiles()
  } catch (err) {
    actionError.value = err instanceof Error ? err.message : '新增資料夾失敗'
  }
}

async function renameFile(f: FileItem) {
  const name = await inputDialog.prompt({
    title: `重新命名${f.is_dir ? '資料夾' : '檔案'}`,
    initialValue: f.name,
    placeholder: '請輸入新名稱',
    confirmText: '確認更名',
  })
  if (!name?.trim() || name.trim() === f.name) return
  actionError.value = ''
  try {
    await apiRequest(`/api/v1/files/${f.id}`, {
      method: 'PATCH',
      body: JSON.stringify({ name: name.trim() }),
    })
    const pinned=ux.prefs.pins.find(item=>item.id===f.id)
    if(pinned){pinned.name=name.trim();void ux.save()}
    ux.notify('已重新命名',async()=>{await patch(f.id,{name:f.name});if(pinned){pinned.name=f.name;await ux.save()}await loadFiles()})
    await loadFiles()
  } catch (err) {
    actionError.value = err instanceof Error ? err.message : '重新命名失敗'
  }
}

async function toggleStar(f: FileItem) {
  actionError.value = ''
  try {
    await apiRequest(`/api/v1/files/${f.id}`, {
      method: 'PATCH',
      body: JSON.stringify({ is_starred: !f.is_starred }),
    })
    const before=f.is_starred
    f.is_starred = !before
    ux.notify(before?'已取消星號':'已加星號',async()=>{await patch(f.id,{is_starred:before});await loadFiles()})
  } catch (err) {
    actionError.value = err instanceof Error ? err.message : '更新星號狀態失敗'
  }
}

async function trashFile(f: FileItem) {
  const itemKind = f.is_dir ? '資料夾' : '檔案'
  const confirmed = await confirmDelete({
    title: `確認刪除${itemKind}`,
    message: `確定要將${itemKind}「${f.name}」移至垃圾桶嗎？`,
    detail: f.is_dir
      ? '此資料夾及其中的子項目將一併移至垃圾桶，後續可於垃圾桶還原或永久刪除。'
      : '檔案將移至垃圾桶，後續可於垃圾桶還原或永久刪除。',
    confirmText: '移至垃圾桶',
  })
  if (!confirmed) return
  actionError.value = ''
  try {
    await apiRequest(`/api/v1/files/${f.id}`, { method: 'DELETE' })
    undoTrash([f.id])
    await loadFiles()
  } catch (err) {
    actionError.value = err instanceof Error ? err.message : `刪除${itemKind}失敗`
  }
}

async function batchTrash() {
  if (selectedIds.value.length === 0) return
  const selectedNames = files.value
    .filter((f) => selectedIds.value.includes(f.id))
    .map((f) => f.name)
  const MAX_PREVIEW_NAMES = 3
  const previewText = selectedNames.slice(0, MAX_PREVIEW_NAMES).join('、')
  const suffix = selectedNames.length > MAX_PREVIEW_NAMES ? ` 等共 ${selectedIds.value.length} 個項目` : ''

  const confirmed = await confirmDelete({
    title: '確認批次刪除',
    message: `確定要將已勾選的 ${selectedIds.value.length} 個項目移至垃圾桶嗎？`,
    detail: previewText ? `包含：${previewText}${suffix}` : '所有勾選項目將移至垃圾桶，後續可於垃圾桶還原或永久刪除。',
    confirmText: `移至垃圾桶 (${selectedIds.value.length})`,
  })
  if (!confirmed) return
  const ids=[...selectedIds.value],drive=selectedDriveId.value
  const completed:string[]=[]
  try{
    for(let i=0;i<ids.length;i+=10000){const batch=ids.slice(i,i+10000);await batchState(drive,batch,true);completed.push(...batch)}
    undoTrash(completed,drive)
  }
  catch(e){ux.notify(String(e))}
  await loadFiles()
}

async function downloadFile(f: FileItem) {
  actionError.value = ''
  try {
    await downloads.startFileDownload(f.id, f.name, f.size_bytes)
  } catch (err) {
    actionError.value = err instanceof Error ? err.message : '下載檔案失敗'
  }
}

async function downloadFolderAsZip(f: FileItem) {
  if (isPackingZip.value) return
  actionError.value = ''
  isPackingZip.value = true
  try {
    await downloads.startArchiveDownload([f.id], `${f.name}.zip`)
  } catch (err) {
    actionError.value = err instanceof Error ? err.message : '打包資料夾為 ZIP 失敗'
  } finally {
    isPackingZip.value = false
  }
}

async function batchDownload() {
  if (selectedIds.value.length === 0 || isPackingZip.value) return
  actionError.value = ''

  // 若僅勾選單一檔案，直接下載原檔；若為資料夾或多選項目，則打包為 ZIP 串流下載
  if (selectedIds.value.length === 1) {
    const single = files.value.find((f) => f.id === selectedIds.value[0])
    if (single && !single.is_dir) {
      await downloadFile(single)
      return
    }
    if (single && single.is_dir) {
      await downloadFolderAsZip(single)
      return
    }
  }

  isPackingZip.value = true
  try {
    const currentFolderName =
      breadcrumbs.value.length > 0
        ? breadcrumbs.value[breadcrumbs.value.length - 1].name
        : currentDrive.value?.name || 'mycloud'
    await downloads.startArchiveDownload(selectedIds.value, `${currentFolderName}-選取項目.zip`)
  } catch (err) {
    actionError.value = err instanceof Error ? err.message : '批次打包 ZIP 下載失敗'
  } finally {
    isPackingZip.value = false
  }
}

async function openPreview(f:FileItem){previewTarget.value=f}

async function openVersions(f: FileItem) {
  versionsModalFile.value = f
  const res = await apiRequest<{ versions: { id: string; version_num: number; size_bytes: number; sha256?: string; created_at: string }[] }>(
    `/api/v1/files/${f.id}/versions`,
  )
  fileVersions.value = res.versions || []
}

function isSameAsCurrentVersion(
  file: FileItem | null,
  ver: { sha256?: string },
): boolean {
  return Boolean(file?.sha256 && ver.sha256 && file.sha256 === ver.sha256)
}

async function deleteVersion(
  file: FileItem,
  ver: { id: string; version_num: number; size_bytes: number; created_at: string },
) {
  const confirmed = await confirmDelete({
    title: '確認刪除歷史版本',
    message: `確定要永久刪除「${file.name}」的歷史版本 v${ver.version_num}（${formatBytes(ver.size_bytes)}）嗎？`,
    detail: '刪除後將無法再回滾或下載此歷史版本，且會立即釋放該版本所佔用的儲存空間（不影響目前現行版本）。',
    confirmText: `永久刪除 v${ver.version_num}`,
  })
  if (!confirmed) return

  actionError.value = ''
  deletingVersionId.value = ver.id
  try {
    await apiRequest(`/api/v1/files/${file.id}/versions/${ver.id}`, { method: 'DELETE' })
    await openVersions(file)
    await refreshDrivesMeta()
  } catch (err) {
    actionError.value = err instanceof Error ? err.message : '刪除歷史版本失敗'
  } finally {
    deletingVersionId.value = ''
  }
}

async function downloadVersion(fileId: string, versionId: string) {
  const res = await apiRequest<{ url: string }>(`/api/v1/files/${fileId}/download-ticket`, {
    method: 'POST',
    body: JSON.stringify({ purpose: 'download', version_id: versionId }),
  })
  window.open(res.url, '_blank', 'noopener,noreferrer')
}

async function restoreVersion(
  file: FileItem,
  ver: { id: string; version_num: number; size_bytes: number; created_at: string },
) {
  const confirmed = await confirm({
    title: '確認回滾至歷史版本',
    message: `確定要將「${file.name}」回滾至版本 v${ver.version_num} 嗎？`,
    detail: '目前的現行版本會自動保留為一筆新的歷史紀錄，日後仍可隨時再切換回來。',
    confirmText: `回滾至 v${ver.version_num}`,
    severity: 'warning',
  })
  if (!confirmed) return

  actionError.value = ''
  restoringVersionId.value = ver.id
  try {
    const res = await apiRequest<{ file: FileItem }>(`/api/v1/files/${file.id}/versions/${ver.id}/restore`, {
      method: 'POST',
    })
    if (res.file) {
      versionsModalFile.value = res.file
    }
    await openVersions(res.file || file)
    await loadFiles()
  } catch (err) {
    actionError.value = err instanceof Error ? err.message : '回滾歷史版本失敗'
  } finally {
    restoringVersionId.value = ''
  }
}

async function createShare(f: FileItem) {
  shareModalFile.value = f
  sharePasswordInput.value = ''
  shareModalError.value = ''
  existingShareUrl.value = ''

  // 先檢查此檔案是否已有進行中的分享連結
  try {
    const res = await apiRequest<{ shares: { file_id: string; token: string; share_type: string }[] }>('/api/v1/shares')
    const found = (res.shares || []).find((s) => s.share_type === 'file' && s.file_id === f.id)
    if (found) {
      existingShareUrl.value = `${window.location.origin}/s/${found.token}`
    }
  } catch {
    // 忽略預檢錯誤，提交時後端仍會做 409 驗證
  }
}

function closeShareModal() {
  shareModalFile.value = null
  sharePasswordInput.value = ''
  shareModalError.value = ''
  existingShareUrl.value = ''
}

async function submitShareModal() {
  if (!shareModalFile.value) return
  shareModalError.value = ''

  const pw = sharePasswordInput.value.trim()
  if (pw.length > 0 && pw.length < 4) {
    shareModalError.value = '分享密碼至少需要 4 個字元（若不設密碼請留空）'
    return
  }

  if (existingShareUrl.value !== '') {
    const confirmed = await confirm({
      title: '撤銷舊分享連結並重新建立',
      message: `確定要撤銷「${shareModalFile.value.name}」現有的公開分享連結並建立新連結嗎？`,
      detail: '舊連結將立即失效，已取得舊連結的人員將無法再存取此檔案。',
      confirmText: '撤銷並重建',
      severity: 'warning',
    })
    if (!confirmed) return
  }

  shareSubmitting.value = true
  try {
    const res = await apiRequest<{ share_url: string }>('/api/v1/shares', {
      method: 'POST',
      body: JSON.stringify({
        share_type: 'file',
        drive_id: shareModalFile.value.drive_id,
        file_id: shareModalFile.value.id,
        password: pw,
        allow_preview: true,
        allow_download: true,
        replace_existing: existingShareUrl.value !== '',
      }),
    })
    shareResultTitle.value = existingShareUrl.value
      ? '已撤銷舊連結並建立新的公開分享連結'
      : '公開分享連結已建立'
    shareResultUrl.value = `${window.location.origin}${res.share_url}`
    closeShareModal()
  } catch (err) {
    shareModalError.value = err instanceof Error ? err.message : '建立分享連結失敗'
  } finally {
    shareSubmitting.value = false
  }
}

async function copyFilePath(f: FileItem) {
  const text = f.path || `/${f.name}`
  const ok = await copyToClipboard(text)
  if (!ok) {
    actionError.value = '無法存取剪貼簿，請手動複製路徑'
    return
  }
  copiedPathFileId.value = f.id
  setTimeout(() => {
    if (copiedPathFileId.value === f.id) {
      copiedPathFileId.value = ''
    }
  }, 1800)
}

async function copyText(text: string) {
  const ok = await copyToClipboard(text)
  if (!ok) {
    actionError.value = '無法存取剪貼簿，請手動選取網址複製'
    return
  }
  shareResultTitle.value = '已複製現有分享連結'
  shareResultUrl.value = text
  shareCopied.value = true
  setTimeout(() => {
    shareCopied.value = false
  }, 2000)
}

async function createFileRequest() {
  if (!selectedDriveId.value) return
  const password = await inputDialog.prompt({
    title: '建立檔案收集連結',
    message: '外部人士透過此連結僅可上傳檔案至目前資料夾，無法檢視既有檔案。密碼可留空免密碼；若設定密碼則至少 4 個字元。',
    placeholder: '留空為無密碼，或輸入至少 4 碼',
    inputType: 'password',
    allowEmpty: true,
    minLength: 4,
    confirmText: '建立收集連結',
  })
  if (password === null) return
  actionError.value = ''
  try {
    const res = await apiRequest<{ share_url: string }>('/api/v1/shares', {
      method: 'POST',
      body: JSON.stringify({
        share_type: 'request',
        drive_id: selectedDriveId.value,
        file_id: currentParentId.value,
        password: password.trim(),
        allow_upload: true,
      }),
    })
    shareResultTitle.value = '檔案收集連結已建立（外部人士僅可上傳、不可檢視既有檔案）'
    shareResultUrl.value = `${window.location.origin}${res.share_url}`
  } catch (err) {
    actionError.value = err instanceof Error ? err.message : '建立檔案收集連結失敗'
  }
}

async function refreshDrivesMeta() {
  await Promise.all([
    auth.loadUserDrives().catch(() => {}),
    apiRequest<{ drives: Drive[] }>('/api/v1/drives/shared')
      .then((sh) => {
        sharedDrives.value = sh.drives || []
      })
      .catch(() => {}),
  ])
}

function openDrive(drive: Drive) {
  void router.push({ name: 'drive-detail', params: { driveId: drive.id } })
}

function switchDrive(driveId: string) {
  void router.push({ name: 'drive-detail', params: { driveId } })
}

function goToOverview() {
  void router.push({ name: 'drives', query: { overview: '1' } })
}

function handleOverviewQuickUpload(payload: { drive: Drive; files: File[] }) {
  if (!payload.files.length) return
  // 先送入全域上傳佇列（不受 route.name 切換重新掛載影響），再導向該硬碟根目錄檢視進度
  void transfers.enqueueFiles(payload.drive.id, '', payload.files)
  void router.push({ name: 'drive-detail', params: { driveId: payload.drive.id } })
}

function openRenameModal(drive: Drive) {
  renameModalDrive.value = drive
}

function handleDriveRenamed(updated: Drive) {
  // 即時更新本地快取，讓卡片牆、切換器與容量條立即同步新名稱
  const ownIdx = auth.drives.findIndex((d) => d.id === updated.id)
  if (ownIdx >= 0) {
    auth.drives[ownIdx] = { ...auth.drives[ownIdx], ...updated }
  }
  const sharedIdx = sharedDrives.value.findIndex((d) => d.id === updated.id)
  if (sharedIdx >= 0) {
    sharedDrives.value[sharedIdx] = { ...sharedDrives.value[sharedIdx], ...updated }
  }
  if (membersTargetDrive.value?.id === updated.id) {
    membersTargetDrive.value = { ...membersTargetDrive.value, ...updated }
  }
  renameModalDrive.value = null
}

async function openMembersModal() {
  if (!currentDrive.value) return
  await openMembersModalForDrive(currentDrive.value)
}

async function openMembersModalForDrive(drive: Drive) {
  membersTargetDrive.value = drive
  membersError.value = ''
  showMembersModal.value = true
  try {
    const res = await apiRequest<{ members: { user_id: string; username: string; role: string }[] }>(
      `/api/v1/drives/${drive.id}/members`,
    )
    driveMembers.value = res.members || []
  } catch (err) {
    driveMembers.value = []
    membersError.value = err instanceof Error ? err.message : '讀取共用成員失敗'
  }
}

function closeMembersModal() {
  showMembersModal.value = false
  membersTargetDrive.value = null
  membersError.value = ''
}

async function addMember() {
  if (!membersTargetDrive.value) return
  membersError.value = ''
  try {
    await apiRequest(`/api/v1/drives/${membersTargetDrive.value.id}/members`, {
      method: 'POST',
      body: JSON.stringify({
        identifier: newMemberIdentifier.value,
        role: newMemberRole.value,
        can_download: true,
        can_delete: newMemberRole.value !== 'viewer',
        can_share: newMemberRole.value === 'admin',
      }),
    })
    newMemberIdentifier.value = ''
    await openMembersModalForDrive(membersTargetDrive.value)
    await refreshDrivesMeta()
  } catch (err) {
    membersError.value = err instanceof Error ? err.message : '新增共用成員失敗'
  }
}

async function removeMember(userId: string) {
  if (!membersTargetDrive.value) return
  const member = driveMembers.value.find((m) => m.user_id === userId)
  const memberLabel = member?.username || userId
  const confirmed = await confirmDelete({
    title: '移除共用硬碟成員',
    message: `確定要將成員「${memberLabel}」移出此共用硬碟嗎？`,
    detail: '移除後該使用者將立即失去此共用硬碟的存取權限。',
    confirmText: '確認移除',
  })
  if (!confirmed) return
  membersError.value = ''
  try {
    await apiRequest(`/api/v1/drives/${membersTargetDrive.value.id}/members/${userId}`, { method: 'DELETE' })
    await openMembersModalForDrive(membersTargetDrive.value)
    await refreshDrivesMeta()
  } catch (err) {
    membersError.value = err instanceof Error ? err.message : '移除共用成員失敗'
  }
}

// 鍵盤快捷鍵（Ctrl+A / F2 / Delete / Space / Esc）
function onKeyDown(e: KeyboardEvent) {
  // 當全域二次確認或輸入對話框開啟時，阻擋底層檔案瀏覽器快捷鍵以避免誤觸
  if (isConfirmOpen() || inputDialog.isOpen) return
  const tag = (e.target as HTMLElement)?.tagName
  if (tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT') return

  if(e.key==='Escape'){detail.value=null;help.value=false}
  if (e.key === 'Escape') {
    if(previewTarget.value)return
    versionsModalFile.value = null
    closeMembersModal()
    renameModalDrive.value = null
    closeShareModal()
    closeContextMenu()
    selectedIds.value = []
    return
  }
  if (!selectedDriveId.value) return

  if(previewTarget.value||versionsModalFile.value||showMembersModal.value||shareModalFile.value||conflictModalOpen.value)return
  const key=e.key.toLowerCase()
  if(e.shiftKey&&key==='delete'&&selectedIds.value.length&&canWriteCurrentDrive.value){
    e.preventDefault()
    const ids=[...selectedIds.value]
    void (async()=>{
     if(!await confirmDelete({title:'永久刪除',message:'將永久刪除 '+ids.length+' 個項目，不會進入垃圾桶。',confirmText:'永久刪除'}))return
     try{for(const id of ids)await apiRequest('/api/v1/files/'+id+'?permanent=true',{method:'DELETE'})}
     catch(e){ux.notify(String(e))}
     finally{await loadFiles()}
    })()
    return
  }
  if(key==='?'){help.value=true;return}
  if(e.altKey&&key==='arrowup'){e.preventDefault();navigateBreadcrumb(breadcrumbs.value.length-2);return}
  if(key==='enter'&&selectedIds.value.length===1&&tag!=='BUTTON'){const f=files.value.find(x=>chosen.value.has(x.id));if(f)activate(f);return}
  if(e.ctrlKey||e.metaKey){
   if(key==='z'&&ux.undo){e.preventDefault();void ux.revert();return}
   if(canWriteCurrentDrive.value){
    if(key==='n'&&e.shiftKey){e.preventDefault();void createFolderPrompt();return}
    if(key==='v'&&clipboard.value){
     e.preventDefault()
     if(clipboard.value.driveId!==selectedDriveId.value){ux.notify('目前僅支援在同一個硬碟內貼上檔案');return}
     void pasteFromClipboard();return
    }
    if((key==='c'||key==='x')&&chosen.value.size){
     e.preventDefault()
     const items=files.value.filter(f=>chosen.value.has(f.id))
     if(key==='c'&&items.some(f=>f.is_dir)){ux.notify('目前只能複製檔案，資料夾可用剪下移動');return}
     clipboard.value={mode:key==='c'?'copy':'cut',driveId:selectedDriveId.value,items}
     ux.notify('已選取 '+items.length+' 個項目，請在同一硬碟貼上');return
    }
   }
  }
  if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'a') {
    e.preventDefault()
    selectedIds.value = files.value.map((f) => f.id)
    return
  }
  if (selectedIds.value.length === 1) {
    const target = files.value.find((f) => f.id === selectedIds.value[0])
    if (!target) return
    if (e.key === 'F2' && canWriteCurrentDrive.value) {
      e.preventDefault()
      void renameFile(target)
    } else if (e.key === ' ' && !target.is_dir) {
      e.preventDefault()
      void openPreview(target)
    } else if (e.key === 'Delete' && canWriteCurrentDrive.value) {
      e.preventDefault()
      void trashFile(target)
    }
  } else if (selectedIds.value.length > 1 && e.key === 'Delete' && canWriteCurrentDrive.value) {
    e.preventDefault()
    void batchTrash()
  }
}

async function syncRouteDrive() {
  const param = typeof route.params.driveId === 'string' ? route.params.driveId : ''
  if (!param) {
    // 當使用者直接點擊「我的硬碟」且僅有單一可用硬碟時，自動進入該硬碟以便直接上傳與瀏覽
    if (route.query.overview !== '1' && allDrives.value.length === 1) {
      await router.replace({ name: 'drive-detail', params: { driveId: allDrives.value[0].id } })
      return
    }
    selectedDriveId.value = ''
    currentParentId.value = ''
    breadcrumbs.value = []
    files.value = []
    selectedIds.value = []
    searchQuery.value = ''
    inSearchMode.value = false
    actionError.value = ''
    return
  }
  // 驗證該硬碟存在於使用者可存取清單中；若無效則導回硬碟總覽
  const exists = allDrives.value.some((d) => d.id === param)
  if (!exists) {
    selectedDriveId.value = ''
    void router.replace({ name: 'drives' })
    return
  }
  if (selectedDriveId.value !== param) {
    selectedDriveId.value = param
    currentParentId.value = typeof route.query.folder==='string'?route.query.folder:''
    breadcrumbs.value = currentParentId.value?[{id:currentParentId.value,name:String(route.query.label||'資料夾')}]:[]
    searchQuery.value = ''
    inSearchMode.value = false
    actionError.value = ''
    await loadFiles()
  }
}

watch(
  () => route.params.driveId,
  () => {
    void syncRouteDrive()
  },
)

// 監聽瀏覽器上一頁／下一頁導致的 folder query 變化，還原對應資料夾與麵包屑
watch(
  () => route.query.folder,
  (qFolder) => {
    if (!selectedDriveId.value) return
    const nextFolder = typeof qFolder === 'string' ? qFolder : ''
    if (nextFolder === currentParentId.value) return
    currentParentId.value = nextFolder
    if (!nextFolder) {
      breadcrumbs.value = []
    } else {
      const existingIdx = breadcrumbs.value.findIndex((c) => c.id === nextFolder)
      if (existingIdx >= 0) {
        breadcrumbs.value = breadcrumbs.value.slice(0, existingIdx + 1)
      } else {
        breadcrumbs.value = [{ id: nextFolder, name: String(route.query.label || '資料夾') }]
      }
    }
    void loadFiles()
  },
)

// 監聽手機底部「+」按鈕觸發的 action query，讓使用者留在原資料夾即可快速上傳
watch(
  () => route.query.action,
  (action) => {
    if (!action || !selectedDriveId.value || !canWriteCurrentDrive.value) return
    const act = String(action)
    const cleanQuery = { ...route.query }
    delete cleanQuery.action
    void router.replace({ path: route.path, query: cleanQuery })
    if (act === 'text') void createTextFilePrompt()
    else if (act === 'folder') void createFolderPrompt()
    else if (act === 'request') void createFileRequest()
    else if (act === 'upload' || act === 'directory' || act === 'camera') picker.value = act
  },
)

let mounted=true,refreshTimer=0
onMounted(async () => {
  window.addEventListener('keydown', onKeyDown)
  window.addEventListener('click', closeContextMenu)
  getPluginsUIManifest()
    .then((m) => {
      pluginActions.value = m.file_actions || []
    })
    .catch(() => {
      pluginActions.value = []
    })
  await refreshDrivesMeta()
  if(!mounted)return
  await syncRouteDrive()
  if(!mounted)return
  if(selectedDriveId.value&&canWriteCurrentDrive.value&&route.query.action){
    const action=route.query.action
    await router.replace({path:route.path})
    if(action==='text')void createTextFilePrompt()
    if(action==='folder')void createFolderPrompt()
    if(action==='request')void createFileRequest()
    if(action==='upload'||action==='directory'||action==='camera')picker.value=action
  }
  transfers.onAnyCompleted = () => {
    if (selectedDriveId.value) {
      clearTimeout(refreshTimer)
      // 背景靜默刷新 + 防抖，避免批次上傳時每個檔案完成都閃爍「正在讀取資料夾…」
      refreshTimer = window.setTimeout(() => void loadFiles({ silent: true }), 500)
    }
  }
})

onUnmounted(() => {
  mounted=false;stopHover();stopBox();clearTimeout(refreshTimer);transfers.onAnyCompleted=null;loadID++
  window.removeEventListener('keydown', onKeyDown)
  window.removeEventListener('click', closeContextMenu)
})
</script>
<style scoped>
@media(max-width:1023px){.file-table tr[data-entry] td:nth-child(n+4),.file-table th:nth-child(n+3){display:none}.file-table td{padding-inline:6px}.file-table td:nth-child(3){text-align:right}}
.compact td{padding-block:2px}
</style>
